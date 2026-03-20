package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestUserClient_OrderAndTradeDecodeAndServerPingPong(t *testing.T) {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws/user" {
			http.NotFound(w, r)
			return
		}
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Fatalf("upgrade: %v", err)
		}
		defer c.Close()

		_, subMsg, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read subscription: %v", err)
		}

		var sub UserSubscribeRequest
		if err := json.Unmarshal(subMsg, &sub); err != nil {
			t.Fatalf("decode subscription: %v", err)
		}
		if sub.Type != "user" {
			t.Fatalf("sub.Type got %q want %q", sub.Type, "user")
		}
		if sub.Auth.APIKey != "api-uuid" || sub.Auth.Secret != "sec" || sub.Auth.Passphrase != "pp" {
			t.Fatalf("auth mismatch: %+v", sub.Auth)
		}

		// Send server-side PING and expect PONG.
		_ = c.WriteMessage(websocket.TextMessage, []byte("PING"))

		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		gotPong := false
		for !gotPong {
			_, msg, err := c.ReadMessage()
			if err != nil {
				t.Fatalf("waiting PONG: %v", err)
			}
			if string(msg) == "PONG" {
				gotPong = true
				break
			}
		}

		order := `{
			"event_type":"order",
			"id":"order-hash",
			"owner":"api-uuid",
			"market":"market1",
			"asset_id":"tokenA",
			"side":"SELL",
			"original_size":"10",
			"size_matched":"0",
			"price":"0.57",
			"associate_trades":null,
			"outcome":"YES",
			"type":"PLACEMENT",
			"created_at":"1672290687",
			"expiration":"1234567",
			"order_type":"GTD",
			"status":"LIVE",
			"maker_address":"0x1234",
			"timestamp":"1672290687"
		}`
		_ = c.WriteMessage(websocket.TextMessage, []byte(order))

		trade := `{
			"event_type":"trade",
			"type":"TRADE",
			"id":"trade-id",
			"taker_order_id":"taker-order",
			"market":"market1",
			"asset_id":"tokenA",
			"side":"BUY",
			"size":"10",
			"price":"0.57",
			"fee_rate_bps":"0",
			"status":"MATCHED",
			"matchtime":"1672290701",
			"last_update":"1672290701",
			"outcome":"YES",
			"owner":"api-uuid",
			"trade_owner":"api-uuid",
			"maker_address":"0x5678",
			"transaction_hash":"",
			"bucket_index":0,
			"maker_orders":[],
			"trader_side":"TAKER",
			"timestamp":"1672290701"
		}`
		_ = c.WriteMessage(websocket.TextMessage, []byte(trade))

		time.Sleep(50 * time.Millisecond)
	}))
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/user"

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cli, err := DialUser(ctx, wsURL)
	if err != nil {
		t.Fatalf("DialUser err: %v", err)
	}
	defer cli.Close()

	err = cli.Subscribe(ctx, UserSubscribeRequest{
		Auth: UserAuth{
			APIKey:     "api-uuid",
			Secret:     "sec",
			Passphrase: "pp",
		},
		Type: "user",
	})
	if err != nil {
		t.Fatalf("Subscribe err: %v", err)
	}

	// Expect order event.
	var gotOrder *OrderEvent
	select {
	case ev := <-cli.Events():
		o, err := ev.DecodeOrder()
		if err != nil {
			t.Fatalf("DecodeOrder err: %v", err)
		}
		gotOrder = o
	case <-ctx.Done():
		t.Fatal("timeout waiting for order event")
	}
	if gotOrder.ID == "" {
		t.Fatalf("order ID empty: %+v", gotOrder)
	}
	if gotOrder.AssetID != "tokenA" || gotOrder.Side != "SELL" {
		t.Fatalf("order fields mismatch: %+v", gotOrder)
	}

	// Expect trade event next.
	select {
	case ev := <-cli.Events():
		tr, err := ev.DecodeTrade()
		if err != nil {
			t.Fatalf("DecodeTrade err: %v", err)
		}
		if tr.ID != "trade-id" || tr.AssetID != "tokenA" || tr.Type != "TRADE" {
			t.Fatalf("trade fields mismatch: %+v", tr)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for trade event")
	}
}
