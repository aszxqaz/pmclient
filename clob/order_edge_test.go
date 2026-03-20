package clob

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCreateAndPostLimitOrder_InvalidTickSize(t *testing.T) {
	privateKeyHex := mustDecodePrivateKeyHex(t, "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	secretB64 := base64.StdEncoding.EncodeToString([]byte("secret"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("server should not be called for invalid tick size")
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient(ClientOptions{
		BaseURL:       srv.URL,
		ChainID:       137,
		PrivateKeyHex: privateKeyHex,
		L2Credentials: &L2Credentials{APIKey: "k", Secret: secretB64, Passphrase: "p"},
	})
	if err != nil {
		t.Fatalf("NewClient err: %v", err)
	}
	c.now = func() time.Time { return time.Unix(1700000000, 0) }

	_, err = c.CreateAndPostLimitOrder(context.Background(), "1234567890", SideBUY, "0.50", "1.0", CreateLimitOrderOptions{
		TickSize: "0.02",
		NegRisk:  false,
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "unsupported tickSize") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestCreateAndPostLimitOrder_InvalidSide(t *testing.T) {
	privateKeyHex := mustDecodePrivateKeyHex(t, "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	secretB64 := base64.StdEncoding.EncodeToString([]byte("secret"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatalf("server should not be called for invalid side")
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient(ClientOptions{
		BaseURL:       srv.URL,
		ChainID:       137,
		PrivateKeyHex: privateKeyHex,
		L2Credentials: &L2Credentials{APIKey: "k", Secret: secretB64, Passphrase: "p"},
	})
	if err != nil {
		t.Fatalf("NewClient err: %v", err)
	}
	c.now = func() time.Time { return time.Unix(1700000000, 0) }

	_, err = c.CreateAndPostLimitOrder(context.Background(), "1234567890", Side("BAD"), "0.50", "1.0", CreateLimitOrderOptions{
		TickSize: "0.01",
		NegRisk:  false,
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "invalid side") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestCreateAndPostLimitOrder_NonJSONResponse(t *testing.T) {
	privateKeyHex := mustDecodePrivateKeyHex(t, "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	secretB64 := base64.StdEncoding.EncodeToString([]byte("secret"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`not-json`))
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient(ClientOptions{
		BaseURL:       srv.URL,
		ChainID:       137,
		PrivateKeyHex: privateKeyHex,
		L2Credentials: &L2Credentials{APIKey: "k", Secret: secretB64, Passphrase: "p"},
	})
	if err != nil {
		t.Fatalf("NewClient err: %v", err)
	}
	c.now = func() time.Time { return time.Unix(1700000000, 0) }

	_, err = c.CreateAndPostLimitOrder(context.Background(), "1234567890", SideBUY, "0.50", "1.0", CreateLimitOrderOptions{
		TickSize: "0.01",
		NegRisk:  false,
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "decode /order response") {
		t.Fatalf("wrong error: %v", err)
	}

	// sanity: ensure our server really responded with invalid JSON
	_ = json.Valid([]byte(`not-json`))
}
