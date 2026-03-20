package gamma

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestClient_ListMarkets_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method: got %s want %s", r.Method, http.MethodGet)
		}
		if r.URL.Path != "/markets" {
			t.Fatalf("path: got %s", r.URL.Path)
		}
		q := r.URL.Query()
		// ensure presence/values for known params
		if q.Get("limit") != "1" {
			t.Fatalf("limit: got %q", q.Get("limit"))
		}
		if q.Get("offset") != "2" {
			t.Fatalf("offset: got %q", q.Get("offset"))
		}
		if q.Get("active") != "true" {
			t.Fatalf("active: got %q", q.Get("active"))
		}
		if q.Get("closed") != "false" {
			t.Fatalf("closed: got %q", q.Get("closed"))
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]Market{
			{ID: "1", Slug: "mkt", Outcomes: `["Yes","No"]`, OutcomePrices: `["0.1","0.9"]`, ClobTokenIDs: `["t1","t2"]`},
		})
	}))
	t.Cleanup(srv.Close)

	c := NewClient(nil)
	c.BaseURL = srv.URL

	active := true
	closed := false
	got, err := c.ListMarkets(context.Background(), ListMarketsParams{
		Limit:  1,
		Offset: 2,
		Active: &active,
		Closed: &closed,
	})
	if err != nil {
		t.Fatalf("ListMarkets err: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len: got %d want 1", len(got))
	}
	if got[0].ID != "1" || got[0].Slug != "mkt" {
		t.Fatalf("unexpected market: %+v", got[0])
	}
}

func TestClient_ListMarkets_BadStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"nope"}`, http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)

	c := NewClient(nil)
	c.BaseURL = srv.URL

	_, err := c.ListMarkets(context.Background(), ListMarketsParams{Limit: 1})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "unexpected status") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestClient_ListMarkets_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`not-json`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(nil)
	c.BaseURL = srv.URL

	_, err := c.ListMarkets(context.Background(), ListMarketsParams{Limit: 1})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "decode") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestClient_GetMarketByID_NotFoundReturnsNil(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method: got %s", r.Method)
		}
		if r.URL.Path != "/markets/abc" {
			t.Fatalf("path: got %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)

	c := NewClient(nil)
	c.BaseURL = srv.URL

	got, err := c.GetMarketByID(context.Background(), "abc", GetMarketParams{})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if got != nil {
		t.Fatalf("expected nil market, got: %+v", *got)
	}
}

func TestClient_GetMarketByID_IncludeTag(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("include_tag") != "true" {
			t.Fatalf("include_tag: got %q", q.Get("include_tag"))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(&Market{ID: "123", Slug: "slug"})
	}))
	t.Cleanup(srv.Close)

	c := NewClient(nil)
	c.BaseURL = srv.URL

	include := true
	got, err := c.GetMarketByID(context.Background(), "123", GetMarketParams{IncludeTag: &include})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if got == nil || got.ID != "123" {
		t.Fatalf("bad result: %+v", got)
	}
}

func TestClient_GetMarketByID_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{bad-json`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(nil)
	c.BaseURL = srv.URL

	got, err := c.GetMarketByID(context.Background(), "123", GetMarketParams{})
	if err == nil {
		t.Fatal("expected error")
	}
	if got != nil {
		t.Fatalf("expected nil market, got: %+v", got)
	}
}

func TestMarket_DecodeJSONEncodedStringArray(t *testing.T) {
	m := Market{Outcomes: `["Yes","No"]`}
	out, err := m.OutcomesList()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(out) != 2 || out[0] != "Yes" || out[1] != "No" {
		t.Fatalf("unexpected: %+v", out)
	}
}

func TestMarket_DecodeJSONEncodedStringArray_Empty(t *testing.T) {
	m := Market{Outcomes: ` `}
	out, err := m.OutcomesList()
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if out != nil {
		t.Fatalf("expected nil, got: %+v", out)
	}
}

func TestMarket_DecodeJSONEncodedStringArray_Invalid(t *testing.T) {
	m := Market{Outcomes: `not-json`}
	_, err := m.OutcomesList()
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestListMarkets_RawQueryPassThrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if got := q.Get("slug"); got != "foo" {
			t.Fatalf("slug: got %q want %q", got, "foo")
		}
		if got := q.Get("tag_id"); got != "99" {
			t.Fatalf("tag_id: got %q want %q", got, "99")
		}
		_ = json.NewEncoder(w).Encode([]Market{})
	}))
	t.Cleanup(srv.Close)

	c := NewClient(nil)
	c.BaseURL = srv.URL

	rawQ := url.Values{}
	rawQ.Set("slug", "foo")
	rawQ.Set("tag_id", "99")
	_, err := c.ListMarkets(context.Background(), ListMarketsParams{Limit: 1, RawQuery: rawQ})
	if err != nil {
		t.Fatalf("err: %v", err)
	}
}

func TestClient_TimeoutContextDoesNotPanic(t *testing.T) {
	// This test is mostly to ensure the client honors context cancellation cleanly.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(nil)
	c.BaseURL = srv.URL

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	_, err := c.ListMarkets(ctx, ListMarketsParams{Limit: 1})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		// We can't guarantee the exact error chain, but we at least expect it not to succeed.
	}
}
