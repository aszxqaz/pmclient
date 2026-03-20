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
	defaultUserHost = "ws-subscriptions-clob.polymarket.com"
	defaultUserPath = "/ws/user"
)

func defaultUserWSURL() string {
	return "wss://" + defaultUserHost + defaultUserPath
}

type UserAuth struct {
	APIKey     string `json:"apiKey"`
	Secret     string `json:"secret"`
	Passphrase string `json:"passphrase"`
}

type UserSubscribeRequest struct {
	Auth    UserAuth `json:"auth"`
	Type    string   `json:"type"` // must be "user"
	Markets []string `json:"markets,omitempty"`
}

type UserSubscriptionUpdateRequest struct {
	Operation string   `json:"operation"` // subscribe or unsubscribe
	Markets   []string `json:"markets"`
}

type OrderEvent struct {
	EventType       string   `json:"event_type"`
	ID              string   `json:"id"`
	Owner           string   `json:"owner"`
	Market          string   `json:"market"`
	AssetID         string   `json:"asset_id"`
	Side            string   `json:"side"`
	OrderOwner      string   `json:"order_owner,omitempty"`
	OriginalSize    string   `json:"original_size"`
	SizeMatched     string   `json:"size_matched"`
	Price           string   `json:"price"`
	AssociateTrades []string `json:"associate_trades,omitempty"`
	Outcome         string   `json:"outcome,omitempty"`
	Type            string   `json:"type,omitempty"` // PLACEMENT/UPDATE/CANCELLATION
	Expiration      string   `json:"expiration,omitempty"`
	OrderType       string   `json:"order_type,omitempty"`
	Status          string   `json:"status,omitempty"`
	MakerAddress    string   `json:"maker_address,omitempty"`
	Timestamp       string   `json:"timestamp"`
}

type TradeMakerOrder struct {
	OrderID       string `json:"order_id"`
	Owner         string `json:"owner"`
	MakerAddress  string `json:"maker_address,omitempty"`
	MatchedAmount string `json:"matched_amount,omitempty"`
	Price         string `json:"price,omitempty"`
	AssetID       string `json:"asset_id,omitempty"`
	Outcome       string `json:"outcome,omitempty"`
	Side          string `json:"side,omitempty"`
	FeeRateBps    string `json:"fee_rate_bps,omitempty"`
}

type TradeEvent struct {
	EventType       string            `json:"event_type"`
	Type            string            `json:"type"` // TRADE
	ID              string            `json:"id"`
	TakerOrderID    string            `json:"taker_order_id"`
	Market          string            `json:"market"`
	AssetID         string            `json:"asset_id"`
	Side            string            `json:"side"`
	Size            string            `json:"size"`
	Price           string            `json:"price"`
	FeeRateBps      string            `json:"fee_rate_bps,omitempty"`
	Status          string            `json:"status"`
	Matchtime       string            `json:"matchtime,omitempty"`
	LastUpdate      string            `json:"last_update,omitempty"`
	Outcome         string            `json:"outcome,omitempty"`
	Owner           string            `json:"owner"`
	TradeOwner      string            `json:"trade_owner,omitempty"`
	MakerAddress    string            `json:"maker_address,omitempty"`
	TransactionHash string            `json:"transaction_hash,omitempty"`
	BucketIndex     *int              `json:"bucket_index,omitempty"`
	MakerOrders     []TradeMakerOrder `json:"maker_orders,omitempty"`
	TraderSide      string            `json:"trader_side,omitempty"`
	Timestamp       string            `json:"timestamp"`
}

type UserEvent struct {
	EventType string
	Raw       json.RawMessage
}

func (e UserEvent) decode(out any) error { return json.Unmarshal(e.Raw, out) }

func (e UserEvent) DecodeOrder() (*OrderEvent, error) {
	var v OrderEvent
	if err := e.decode(&v); err != nil {
		return nil, err
	}
	return &v, nil
}

func (e UserEvent) DecodeTrade() (*TradeEvent, error) {
	var v TradeEvent
	if err := e.decode(&v); err != nil {
		return nil, err
	}
	return &v, nil
}

type UserClient struct {
	base *baseClient
	conn *websocket.Conn

	events chan UserEvent
	errCh  chan error
}

type DialUserOptions struct {
	DialAttempts int
	Backoff      time.Duration
	MaxBackoff   time.Duration
}

func DialUser(ctx context.Context, wsURL string) (*UserClient, error) {
	return DialUserWithOptions(ctx, wsURL, DialUserOptions{
		DialAttempts: 1,
		Backoff:      250 * time.Millisecond,
		MaxBackoff:   2 * time.Second,
	})
}

func DialUserWithOptions(ctx context.Context, wsURL string, opts DialUserOptions) (*UserClient, error) {
	if wsURL == "" {
		wsURL = defaultUserWSURL()
	}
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
			c := &UserClient{
				base:   b,
				conn:   conn,
				events: make(chan UserEvent, 100),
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

func (c *UserClient) readLoop() {
	defer func() {
		close(c.events)
		c.base.signalDone()
	}()

	c.conn.SetReadLimit(1 << 20)
	_ = c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))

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
		c.events <- UserEvent{EventType: eventType, Raw: rawCopy}
	}
}

func (c *UserClient) Close() error             { return c.base.close() }
func (c *UserClient) Events() <-chan UserEvent { return c.events }
func (c *UserClient) Errors() <-chan error     { return c.errCh }

func (c *UserClient) Subscribe(ctx context.Context, req UserSubscribeRequest) error {
	if req.Type == "" {
		req.Type = "user"
	}
	return c.writeJSON(ctx, req)
}

func (c *UserClient) UpdateSubscription(ctx context.Context, req UserSubscriptionUpdateRequest) error {
	if req.Operation != "subscribe" && req.Operation != "unsubscribe" {
		return fmt.Errorf("invalid operation: %q", req.Operation)
	}
	return c.writeJSON(ctx, req)
}

func (c *UserClient) writeJSON(ctx context.Context, payload any) error {
	// Fast-fail if the caller's context was canceled. gorilla/websocket
	// doesn't provide ctx-aware writes, so cancellation cannot stop an
	// already-blocking write.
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
