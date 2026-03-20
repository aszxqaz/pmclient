package clob

import "time"

type Side string

const (
	SideBUY  Side = "BUY"
	SideSELL Side = "SELL"
)

type OrderLevel struct {
	Price string `json:"price"`
	Size  string `json:"size"`
}

type OrderBookSummary struct {
	Market       string       `json:"market"`
	AssetID      string       `json:"asset_id"`
	Timestamp    string       `json:"timestamp"`
	Hash         string       `json:"hash"`
	Bids         []OrderLevel `json:"bids"`
	Asks         []OrderLevel `json:"asks"`
	MinOrderSize string       `json:"min_order_size"`
	TickSize     string       `json:"tick_size"`
	NegRisk      bool         `json:"neg_risk"`
	// Some deployments may include additional fields; we keep the ones we use.
}

type PriceResponse struct {
	Price string `json:"price"`
}

type PricesResponse map[string]map[string]string

type MidpointResponse struct {
	Mid string `json:"mid"`
}

// --- Authenticated trading models ---

// L2Credentials are derived/created via /auth/api-key or /auth/derive-api-key.
type L2Credentials struct {
	APIKey     string
	Secret     string
	Passphrase string
}

type SendOrderRequest struct {
	Order     Order  `json:"order"`
	Owner     string `json:"owner"`
	OrderType string `json:"orderType,omitempty"` // e.g. GTC
	DeferExec bool   `json:"deferExec,omitempty"`
	PostOnly  *bool  `json:"postOnly,omitempty"`
}

type SendOrderResponse struct {
	Success            bool     `json:"success"`
	OrderID            string   `json:"orderID"`
	Status             string   `json:"status"`
	MakingAmount       string   `json:"makingAmount"`
	TakingAmount       string   `json:"takingAmount"`
	TransactionsHashes []string `json:"transactionsHashes,omitempty"`
	TradeIDs           []string `json:"tradeIDs,omitempty"`
	ErrorMsg           string   `json:"errorMsg"`
}

type CancelOrderPayload struct {
	OrderID string `json:"orderID"`
}

type CancelOrdersResponse struct {
	Canceled    []string          `json:"canceled"`
	NotCanceled map[string]string `json:"not_canceled"`
}

type Order struct {
	Maker         string `json:"maker"`
	Signer        string `json:"signer"`
	Taker         string `json:"taker"`
	TokenID       string `json:"tokenId"`
	MakerAmount   string `json:"makerAmount"`
	TakerAmount   string `json:"takerAmount"`
	Side          Side   `json:"side"`
	Expiration    string `json:"expiration"`
	Nonce         string `json:"nonce"`
	FeeRateBps    string `json:"feeRateBps"`
	Signature     string `json:"signature"`
	Salt          int64  `json:"salt"`          // schema says integer
	SignatureType int    `json:"signatureType"` // 0=EOA, 1=POLY_PROXY, 2=POLY_GNOSIS_SAFE
	// Order may include more fields in some variants.
}

type HeartbeatRequestV1 struct {
	HeartbeatID string `json:"heartbeat_id"`
}

type HeartbeatV1Response struct {
	HeartbeatID string `json:"heartbeat_id"`
}

// UserOrdersQuery is used for GET /orders.
type UserOrdersQuery struct {
	Limit  int
	Offset int
	// Optional filters
	OrderBy *string
}

// Utility type: RFC3339 is sometimes used in Gamma; we keep time parsing optional.
type GammaTime time.Time
