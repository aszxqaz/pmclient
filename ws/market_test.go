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

func TestMarketClient_BookDecodeAndServerPingPong(t *testing.T) {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws/market" {
			http.NotFound(w, r)
			return
		}
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Fatalf("upgrade: %v", err)
		}
		defer c.Close()

		// Read subscription request.
		_, subMsg, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read subscription: %v", err)
		}
		var sub MarketSubscribeRequest
		if err := json.Unmarshal(subMsg, &sub); err != nil {
			t.Fatalf("decode subscription: %v", err)
		}
		if sub.Type != "market" {
			t.Fatalf("sub.Type: got %q want %q", sub.Type, "market")
		}
		if len(sub.AssetsIDs) != 1 || sub.AssetsIDs[0] != "tokenA" {
			t.Fatalf("sub.AssetsIDs mismatch: %+v", sub.AssetsIDs)
		}

		// Send server-side PING and expect PONG.
		if err := c.WriteMessage(websocket.TextMessage, []byte("PING")); err != nil {
			t.Fatalf("write PING: %v", err)
		}

		// There may be other client pings; keep reading until we see PONG.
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

		// Now send a book event.
		book := `{
			"event_type": "book",
			"asset_id": "tokenA",
			"market": "market1",
			"bids": [{"price":"0.48","size":"30"}],
			"asks": [{"price":"0.52","size":"25"}],
			"timestamp": "1750000000000",
			"hash": "hash1"
		}`
		if err := c.WriteMessage(websocket.TextMessage, []byte(book)); err != nil {
			t.Fatalf("write book: %v", err)
		}

		// Give the client time to read the event before closing.
		time.Sleep(50 * time.Millisecond)
	}))
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/market"

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, err := DialMarket(ctx, wsURL)
	if err != nil {
		t.Fatalf("DialMarket err: %v", err)
	}
	defer c.Close()

	initialDump := true
	level := 2
	err = c.Subscribe(ctx, MarketSubscribeRequest{
		AssetsIDs:   []string{"tokenA"},
		Type:        "market",
		InitialDump: &initialDump,
		Level:       &level,
	})
	if err != nil {
		t.Fatalf("Subscribe err: %v", err)
	}

	select {
	case ev := <-c.Events():
		if ev.EventType != "book" {
			t.Fatalf("event type mismatch: %q", ev.EventType)
		}
		bookEv, err := ev.DecodeBook()
		if err != nil {
			t.Fatalf("DecodeBook err: %v", err)
		}
		if bookEv.AssetID != "tokenA" || len(bookEv.Bids) != 1 || bookEv.Bids[0].Price != "0.48" {
			t.Fatalf("unexpected book: %+v", bookEv)
		}
	case <-ctx.Done():
		t.Fatal("timeout waiting for market event")
	}
}
