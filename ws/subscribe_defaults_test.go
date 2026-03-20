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

func TestMarketClient_Subscribe_DefaultsInitialDumpAndLevel(t *testing.T) {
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

		_, msg, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read subscribe: %v", err)
		}
		var raw map[string]any
		if err := json.Unmarshal(msg, &raw); err != nil {
			t.Fatalf("decode subscribe json: %v", err)
		}
		if raw["type"] != "market" {
			t.Fatalf("type: got %v", raw["type"])
		}

		// initial_dump and level should be present even when we pass nils.
		if raw["initial_dump"] != true {
			t.Fatalf("initial_dump: got %v", raw["initial_dump"])
		}
		// JSON numbers decode to float64 via map[string]any
		if raw["level"] != float64(2) {
			t.Fatalf("level: got %v want 2", raw["level"])
		}
	}))
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/market"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cli, err := DialMarket(ctx, wsURL)
	if err != nil {
		t.Fatalf("DialMarket: %v", err)
	}
	defer cli.Close()

	// Provide nil pointers so Subscribe() must set defaults.
	err = cli.Subscribe(ctx, MarketSubscribeRequest{
		AssetsIDs: []string{"tokenA"},
		Type:      "market",
		// InitialDump and Level left nil.
	})
	if err != nil {
		t.Fatalf("Subscribe err: %v", err)
	}
}

func TestUserClient_UpdateSubscription_InvalidOperation(t *testing.T) {
	cli := &UserClient{}
	err := cli.UpdateSubscription(context.Background(), UserSubscriptionUpdateRequest{
		Operation: "bad",
		Markets:   []string{"m1"},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "invalid operation") {
		t.Fatalf("wrong error: %v", err)
	}
}
