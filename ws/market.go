package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultMarketHost = "ws-subscriptions-clob.polymarket.com"
	defaultMarketPath = "/ws/market"
)

func defaultMarketWSURL() string {
	return "wss://" + defaultMarketHost + defaultMarketPath
}

type MarketSubscribeRequest struct {
	AssetsIDs            []string `json:"assets_ids"`
	Type                 string   `json:"type"` // must be "market"
	InitialDump          *bool    `json:"initial_dump,omitempty"`
	Level                *int     `json:"level,omitempty"`
	CustomFeatureEnabled *bool    `json:"custom_feature_enabled,omitempty"`
}

type MarketSubscriptionUpdateRequest struct {
	Operation            string   `json:"operation"` // "subscribe" or "unsubscribe"
	AssetsIDs            []string `json:"assets_ids"`
	Level                *int     `json:"level,omitempty"`
	CustomFeatureEnabled *bool    `json:"custom_feature_enabled,omitempty"`
}

type PriceLevel struct {
	Price string `json:"price"`
	Size  string `json:"size"`
}

type BookEvent struct {
	EventType string       `json:"event_type"`
	AssetID   string       `json:"asset_id"`
	Market    string       `json:"market"`
	Bids      []PriceLevel `json:"bids"`
	Asks      []PriceLevel `json:"asks"`
	Timestamp string       `json:"timestamp"`
	Hash      string       `json:"hash"`
}

type PriceChangeItem struct {
	AssetID string `json:"asset_id"`
	Price   string `json:"price"`
	Size    string `json:"size"`
	Side    string `json:"side"`
	Hash    string `json:"hash"`
	BestBid string `json:"best_bid,omitempty"`
	BestAsk string `json:"best_ask,omitempty"`
}

type PriceChangeEvent struct {
	EventType    string            `json:"event_type"`
	Market       string            `json:"market"`
	PriceChanges []PriceChangeItem `json:"price_changes"`
	Timestamp    string            `json:"timestamp"`
}

type LastTradePriceEvent struct {
	EventType       string `json:"event_type"`
	AssetID         string `json:"asset_id"`
	Market          string `json:"market"`
	Price           string `json:"price"`
	Size            string `json:"size"`
	FeeRateBps      string `json:"fee_rate_bps,omitempty"`
	Side            string `json:"side"`
	Timestamp       string `json:"timestamp"`
	TransactionHash string `json:"transaction_hash,omitempty"`
}

type BestBidAskEvent struct {
	EventType string `json:"event_type"`
	AssetID   string `json:"asset_id"`
	Market    string `json:"market"`
	BestBid   string `json:"best_bid"`
	BestAsk   string `json:"best_ask"`
	Spread    string `json:"spread"`
	Timestamp string `json:"timestamp"`
}

type NewMarketEvent struct {
	EventType   string   `json:"event_type"`
	ID          string   `json:"id"`
	Question    string   `json:"question"`
	Market      string   `json:"market"`
	Slug        string   `json:"slug"`
	Description string   `json:"description,omitempty"`
	AssetsIDs   []string `json:"assets_ids"`
	Outcomes    []string `json:"outcomes"`
	Timestamp   string   `json:"timestamp"`
	Tags        []string `json:"tags,omitempty"`
}

type MarketResolvedEvent struct {
	EventType      string   `json:"event_type"`
	ID             string   `json:"id"`
	Market         string   `json:"market"`
	AssetsIDs      []string `json:"assets_ids"`
	WinningAssetID string   `json:"winning_asset_id"`
	WinningOutcome string   `json:"winning_outcome"`
	Timestamp      string   `json:"timestamp"`
	Tags           []string `json:"tags,omitempty"`
}

// MarketEvent is a lightweight envelope containing event type + raw JSON.
// Use Decode* helpers to parse the raw payload when needed.
type MarketEvent struct {
	EventType string          `json:"-"`
	Raw       json.RawMessage `json:"-"`
}

func (e MarketEvent) decode(out any) error {
	return json.Unmarshal(e.Raw, out)
}

func (e MarketEvent) DecodeBook() (*BookEvent, error) {
	var v BookEvent
	if err := e.decode(&v); err != nil {
		return nil, err
	}
	return &v, nil
}

func (e MarketEvent) DecodePriceChange() (*PriceChangeEvent, error) {
	var v PriceChangeEvent
	if err := e.decode(&v); err != nil {
		return nil, err
	}
	return &v, nil
}

func (e MarketEvent) DecodeLastTradePrice() (*LastTradePriceEvent, error) {
	var v LastTradePriceEvent
	if err := e.decode(&v); err != nil {
		return nil, err
	}
	return &v, nil
}

type MarketClient struct {
	base *baseClient
	conn *websocket.Conn

	events chan MarketEvent
	errCh  chan error
}

type DialMarketOptions struct {
	DialAttempts int
	Backoff      time.Duration
	MaxBackoff   time.Duration
}

func DialMarket(ctx context.Context, wsURL string) (*MarketClient, error) {
	return DialMarketWithOptions(ctx, wsURL, DialMarketOptions{
		DialAttempts: 1,
		Backoff:      250 * time.Millisecond,
		MaxBackoff:   2 * time.Second,
	})
}

func DialMarketWithOptions(ctx context.Context, wsURL string, opts DialMarketOptions) (*MarketClient, error) {
	if wsURL == "" {
		wsURL = defaultMarketWSURL()
	}
	// Validate URL early for nicer errors.
	if _, err := url.Parse(wsURL); err != nil {
		return nil, fmt.Errorf("invalid wsURL: %w", err)
	}

	if opts.DialAttempts <= 0 {
		opts.DialAttempts = 1
	}

	backoff := opts.Backoff
	if backoff <= 0 {
		backoff = 250 * time.Millisecond
	}
	maxBackoff := opts.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = 2 * time.Second
	}

	var lastErr error
	for i := 0; i < opts.DialAttempts; i++ {
		b := newBaseClient()
		conn, err := b.dial(ctx, wsURL)
		if err == nil {
			c := &MarketClient{
				base:   b,
				conn:   conn,
				events: make(chan MarketEvent, 100),
				errCh:  make(chan error, 1),
			}

			c.base.startPingLoop()
			go c.readLoop()

			return c, nil
		}
		lastErr = err
		if i == opts.DialAttempts-1 {
			break
		}
		delay := backoff * time.Duration(1<<i)
		if delay > maxBackoff {
			delay = maxBackoff
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}

	return nil, lastErr
}

func (c *MarketClient) readLoop() {
	defer func() {
		close(c.events)
		c.base.signalDone()
	}()

	// Use a reasonable read limit; adjust if needed.
	c.conn.SetReadLimit(1 << 20)
	_ = c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	// The WS server may send its own ping/pong; we don't rely on gorilla's ping handler
	// because Polymarket's docs describe explicit "PING"/"PONG" messages.

	for {
		mt, msg, err := c.conn.ReadMessage()
		if err != nil {
			select {
			case c.errCh <- err:
			default:
			}
			return
		}
		_ = c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))

		if mt == websocket.TextMessage {
			s := string(msg)
			switch s {
			case "PING":
				c.base.writeMu.Lock()
				_ = c.conn.WriteMessage(websocket.TextMessage, []byte("PONG"))
				c.base.writeMu.Unlock()
				continue
			case "PONG":
				continue
			}
		}

		eventType, ok := ensureEventTypeJSON(msg)
		if !ok {
			continue
		}
		rawCopy := make([]byte, len(msg))
		copy(rawCopy, msg)
		c.events <- MarketEvent{EventType: eventType, Raw: rawCopy}
	}
}

func (c *MarketClient) Close() error {
	return c.base.close()
}

func (c *MarketClient) Events() <-chan MarketEvent { return c.events }
func (c *MarketClient) Errors() <-chan error       { return c.errCh }

func (c *MarketClient) Subscribe(ctx context.Context, req MarketSubscribeRequest) error {
	if req.Type == "" {
		req.Type = "market"
	}
	if req.InitialDump == nil {
		t := true
		req.InitialDump = &t
	}
	if req.Level == nil {
		l := 2
		req.Level = &l
	}

	return c.writeJSON(ctx, req)
}

func (c *MarketClient) UpdateSubscription(ctx context.Context, req MarketSubscriptionUpdateRequest) error {
	if req.Operation != "subscribe" && req.Operation != "unsubscribe" {
		return fmt.Errorf("invalid operation: %q", req.Operation)
	}
	return c.writeJSON(ctx, req)
}

func (c *MarketClient) writeJSON(ctx context.Context, payload any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.base.writeMu.Lock()
	defer c.base.writeMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.conn.WriteJSON(payload)
}
