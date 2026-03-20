package clob

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPublic_GetOrderBook_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method: got %s want GET", r.Method)
		}
		if r.URL.Path != "/book" {
			t.Fatalf("path: got %s want /book", r.URL.Path)
		}
		if r.URL.Query().Get("token_id") != "token123" {
			t.Fatalf("token_id mismatch: %q", r.URL.Query().Get("token_id"))
		}
		_ = json.NewEncoder(w).Encode(OrderBookSummary{
			Market:       "m1",
			AssetID:      "token123",
			Timestamp:    "t",
			Hash:         "h",
			Bids:         []OrderLevel{{Price: "0.5", Size: "10"}},
			Asks:         []OrderLevel{{Price: "0.6", Size: "20"}},
			MinOrderSize: "0.001",
			TickSize:     "0.01",
			NegRisk:      false,
		})
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient(ClientOptions{ChainID: 137})
	if err != nil {
		t.Fatalf("NewClient err: %v", err)
	}
	c.BaseURL = srv.URL

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := c.GetOrderBook(ctx, "token123")
	if err != nil {
		t.Fatalf("GetOrderBook err: %v", err)
	}
	if out.AssetID != "token123" || len(out.Bids) != 1 || out.Bids[0].Price != "0.5" {
		t.Fatalf("unexpected: %+v", out)
	}
}

func TestPublic_GetOrderBook_BadStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`boom`))
	}))
	t.Cleanup(srv.Close)

	c, _ := NewClient(ClientOptions{ChainID: 137})
	c.BaseURL = srv.URL

	_, err := c.GetOrderBook(context.Background(), "token123")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestPublic_GetPrice_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("side") != "BUY" {
			t.Fatalf("side mismatch: %q", r.URL.Query().Get("side"))
		}
		_ = json.NewEncoder(w).Encode(PriceResponse{Price: "0.77"})
	}))
	t.Cleanup(srv.Close)

	c, _ := NewClient(ClientOptions{ChainID: 137})
	c.BaseURL = srv.URL

	out, err := c.GetPrice(context.Background(), "token123", SideBUY)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if out.Price != "0.77" {
		t.Fatalf("price mismatch: %q", out.Price)
	}
}

func TestPublic_GetMidpoint_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{bad`))
	}))
	t.Cleanup(srv.Close)

	c, _ := NewClient(ClientOptions{ChainID: 137})
	c.BaseURL = srv.URL

	_, err := c.GetMidpoint(context.Background(), "token123")
	if err == nil {
		t.Fatal("expected error")
	}
}
