package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestMarketClient_Subscribe_ContextCanceled(t *testing.T) {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		// Keep connection open briefly; Subscribe should fail fast due to ctx cancellation.
		_ = c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		_, _, _ = c.ReadMessage()
	}))
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/market"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cli, err := DialMarket(context.Background(), wsURL)
	if err != nil {
		t.Fatalf("DialMarket err: %v", err)
	}
	defer cli.Close()

	err = cli.Subscribe(ctx, MarketSubscribeRequest{
		AssetsIDs: []string{"tokenA"},
		Type:      "market",
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "context") {
		t.Fatalf("expected context error, got: %v", err)
	}
}

func TestUserClient_Subscribe_ContextCanceled(t *testing.T) {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		// Keep connection open briefly.
		_ = c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		_, _, _ = c.ReadMessage()
	}))
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/user"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cli, err := DialUser(context.Background(), wsURL)
	if err != nil {
		t.Fatalf("DialUser err: %v", err)
	}
	defer cli.Close()

	err = cli.Subscribe(ctx, UserSubscribeRequest{
		Type: "user",
		Auth: UserAuth{
			APIKey:     "api-uuid",
			Secret:     "sec",
			Passphrase: "pp",
		},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "context") {
		t.Fatalf("expected context error, got: %v", err)
	}
}
