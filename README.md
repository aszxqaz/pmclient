# pmclient (Go)

This repository contains a lightweight Go client for a subset of the Polymarket APIs:

- `gamma/`: public market discovery via Gamma (`https://gamma-api.polymarket.com`)
- `clob/`: CLOB market-data endpoints + authenticated trading endpoints (`https://clob.polymarket.com`)
- `ws/`: WebSocket clients for both public market updates (`/ws/market`) and authenticated user order/trade updates (`/ws/user`)

It is intentionally not a full SDK. It is meant to be a practical building block with explicit, test-covered behavior for signing/auth and message formats.

## Project layout

- `gamma/`
  - `NewClient`
  - `Client.ListMarkets`
  - `Client.GetMarketByID`
  - Helpers for Gamma fields returned as JSON-encoded strings (example: `outcomes`, `outcomePrices`, `clobTokenIds`)
- `clob/`
  - Public market-data:
    - `Client.GetOrderBook` (GET `/book`)
    - `Client.GetPrice` (GET `/price`)
    - `Client.GetMidpoint` (GET `/midpoint`)
  - Auth/trading:
    - `Client.CreateAPIKey` (POST `/auth/api-key`)
    - `Client.DeriveAPIKey` (GET `/auth/derive-api-key`)
    - `Client.CreateAndPostLimitOrder` (builds & signs an EIP-712 order, then POST `/order`)
    - `Client.CancelOrder` (DELETE `/order`)
    - `Client.CancelAll` (DELETE `/cancel-all`)
  - Internal signing:
    - L1: EIP-712 signature for L1 authentication (private key)
    - L2: HMAC-SHA256 signature for authenticated REST calls (derived API secret)
- `ws/`
  - `DialMarket` + `MarketClient.Subscribe` + `MarketClient.UpdateSubscription`
  - `DialUser` + `UserClient.Subscribe` + `UserClient.UpdateSubscription`
  - Event decoding helpers for the most important event types (`book`, `price_change`, `last_trade_price`, `order`, `trade`)
- `cmd/example-gamma-markets/`
  - Example program (no auth) that:
    - Fetches markets from Gamma
    - Prints outcomes, outcome prices, and CLOB token IDs
- `cmd/example-clob-public/`
  - Example program (no auth) that:
    - Fetches public CLOB orderbook, price, and midpoint for a `token_id`
- `cmd/example-ws-market/`
  - Example program (no auth) that:
    - Connects to the public market WebSocket
    - Subscribes to asset IDs and prints incoming events

## Requirements

- Go 1.22+ (see your local Go version)

## Install

From the repository root (the directory containing `go.mod`):

```bash
go mod tidy
```

## Run the tests

```bash
go test ./...
```

Tests are fully offline using `httptest` and a local websocket test server.

## HTTP client configuration (timeouts + GET retries)

For Gamma and public CLOB reads, the client supports conservative GET retries on network errors and retryable HTTP status codes (e.g. `429`, `5xx`).

The shared options type is `pmclient/httpx.ClientOptions`.

- Gamma:
  - `gamma.NewClientWithOptions(httpClient, httpx.ClientOptions)` (or keep using `gamma.NewClient` for defaults)
- CLOB public endpoints and GETs inside the authenticated client:
  - `clob.NewClient(clob.ClientOptions{ HTTPOptions: httpx.ClientOptions{...} })`

When a request ultimately fails with a non-2xx status, the error returned by the retry helper is a `*httpx.HTTPError` (wrapped with additional context).

## Example usage

### 1) Fetch a market from Gamma (public HTTP, no auth)

```go
g := gamma.NewClient(nil)

active := true
closed := false

markets, err := g.ListMarkets(ctx, gamma.ListMarketsParams{
	Limit:  1,
	Offset: 0,
	Active: &active,
	Closed: &closed,
})
if err != nil { /* handle */ }

if len(markets) > 0 {
	m := markets[0]
	outcomes, _ := m.OutcomesList()
	prices, _ := m.OutcomePricesList()
	tokenIDs, _ := m.ClobTokenIDsList()
	_ = outcomes
	_ = prices
	_ = tokenIDs
}
```

Important note: Gamma’s `outcomes`, `outcomePrices`, and `clobTokenIds` fields are returned as JSON-encoded strings (not nested JSON arrays). The helper methods (`OutcomesList()`, `OutcomePricesList()`, `ClobTokenIDsList()`) decode them.

### 2) Fetch public CLOB market data (no auth)

The `clob/` package includes public endpoints for reading:

- order book summary (`GET /book`)
- best bid/ask price (`GET /price`)
- midpoint (`GET /midpoint`)

Run the example:

```bash
go run ./cmd/example-clob-public -token <token_id> -side BUY
```

Minimal Go usage:

```go
c, _ := clob.NewClient(clob.ClientOptions{ChainID: 137})
book, _ := c.GetOrderBook(ctx, tokenID)
best, _ := c.GetPrice(ctx, tokenID, clob.SideBUY)
mid, _ := c.GetMidpoint(ctx, tokenID)
_ = book
_ = best
_ = mid
```

### 3) WebSocket usage (market updates)

WebSocket clients use Polymarket’s subscription model (public market channel):

- Market channel: `wss://ws-subscriptions-clob.polymarket.com/ws/market`
  - Subscription message type is `"market"`
  - You must send `"PING"` periodically (the client does this automatically) and respond to `"PING"` with `"PONG"` (the client does this automatically too).

Run the market websocket example:

```bash
go run ./cmd/example-ws-market -assets <token_id_1>,<token_id_2> -n 5
```

Minimal Go usage:

```go
mc, _ := ws.DialMarket(ctx, "")
err := mc.Subscribe(ctx, ws.MarketSubscribeRequest{
	AssetsIDs: []string{"<tokenId>"},
	// InitialDump/Level are optional; defaults are set by Subscribe().
})
if err != nil { /* handle */ }

for ev := range mc.Events() {
	if ev.EventType == "book" {
		book, _ := ev.DecodeBook()
		fmt.Println(book.AssetID, book.Bids, book.Asks)
	}
}
```

Note: authenticated user WebSocket updates (`/ws/user`) require API credentials, so this repo does not ship an unauthenticated example for that channel.

## Caveats and important considerations

### 1) Auth/signing caveats (REST trading)

- L1 authentication uses an EIP-712 “ClobAuth” typed data signature over:
  - `address`, `timestamp`, `nonce`, and a fixed message: `"This message attests that I control the given wallet"`.
- L2 authentication for REST calls uses an HMAC-SHA256 signature over:
  - `timestamp + method + requestPath + body(optional)`
  - The generated HMAC is URL-safe base64 (replaces `+` with `-` and `/` with `_` while preserving padding rules).
- The derived L2 credentials (`secret` + `passphrase`) must match the signer address for your API key.

### 2) Nonce handling

- If you call `DeriveAPIKey(ctx, nonce)` you must provide the nonce originally used to create/derive the API key.
- If you use the wrong nonce, you will get auth failures.

### 3) Order signature caveats (EIP-712 order)

`CreateAndPostLimitOrder` currently:

- Builds the CTF exchange order signature using EIP-712 domain:
  - `name="Polymarket CTF Exchange"`, `version="1"`, `chainId`, `verifyingContract`
  - verifying contract depends on `NegRisk` (`exchange` vs `negRiskExchange`)
- Computes maker/taker “fixed-math with 6 decimals” amounts using the same rounding strategy as the Polymarket TS SDK’s order-builder (ported logic).
- Supports only the “limit order” path and only the simplified inputs in `CreateLimitOrderOptions`.

Important: the code comments assume `SignatureType=0` (EOA) semantics. Other signature types may require additional proxy/safe-specific logic not implemented here.

### 4) JSON-encoded arrays from Gamma

Gamma returns some “array-ish” fields as JSON strings (example: `outcomes: "[\"Yes\",\"No\"]"`). The helpers decode them.

If you extend `Market` with more fields, verify whether Gamma returns real arrays vs JSON strings.

### 5) WebSocket message handling

- The websocket stream is asynchronous; events are delivered via channel.
- The websocket client:
  - sends `"PING"` every ~10 seconds
  - replies with `"PONG"` when it receives `"PING"`
- The code uses a lightweight approach: it parses `event_type` from each incoming message and stores the raw JSON payload for further decoding.
- Some event types or optional fields may be absent depending on server feature flags (example: `best_bid_ask`, `new_market`, `market_resolved` require `custom_feature_enabled=true`).

## Security (strongly recommended)

Never commit:

- `POLY_PRIVATE_KEY`
- `POLY_SECRET`
- `POLY_PASSPHRASE`

Keep secrets in environment variables or a secret manager.

## License

This project is provided under the MIT license. See `LICENSE`.

