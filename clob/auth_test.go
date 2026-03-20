package clob

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAddL2AuthHeaders_SetsAllHeadersAndCorrectSignature(t *testing.T) {
	secretBytes := []byte("hmac-secret-bytes")
	secretB64 := base64.StdEncoding.EncodeToString(secretBytes)

	fixedTs := int64(1700000000)
	c := &Client{
		signerAddress: "0x1111111111111111111111111111111111111111",
		l2Creds: &L2Credentials{
			APIKey:     "uuid-api-key",
			Secret:     secretB64,
			Passphrase: "hex-pass",
		},
		now: func() time.Time { return time.Unix(fixedTs, 0) },
	}

	req, err := http.NewRequest(http.MethodPost, "https://example.test/order", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	q := url.Values{}
	q.Set("a", "1")
	q.Add("b", "2")

	bodyStr := `{"hello":"world"}`
	err = c.addL2AuthHeaders(req, http.MethodPost, "/order", q, &bodyStr)
	if err != nil {
		t.Fatalf("addL2AuthHeaders err: %v", err)
	}

	if got := req.Header.Get("POLY_ADDRESS"); got != c.signerAddress {
		t.Fatalf("POLY_ADDRESS: got %q want %q", got, c.signerAddress)
	}
	if req.Header.Get("POLY_API_KEY") != "uuid-api-key" {
		t.Fatalf("POLY_API_KEY mismatch: %q", req.Header.Get("POLY_API_KEY"))
	}
	if req.Header.Get("POLY_PASSPHRASE") != "hex-pass" {
		t.Fatalf("POLY_PASSPHRASE mismatch: %q", req.Header.Get("POLY_PASSPHRASE"))
	}
	if req.Header.Get("POLY_TIMESTAMP") != strings.TrimSpace("1700000000") {
		t.Fatalf("POLY_TIMESTAMP mismatch: %q", req.Header.Get("POLY_TIMESTAMP"))
	}

	// requestPath in addL2AuthHeaders: path + "?" + q.Encode()
	requestPath := "/order?" + q.Encode()
	expectedSig, err := buildPolyHmacSignature(c.l2Creds.Secret, fixedTs, http.MethodPost, requestPath, &bodyStr)
	if err != nil {
		t.Fatalf("expected signature err: %v", err)
	}

	if got := req.Header.Get("POLY_SIGNATURE"); got != expectedSig {
		t.Fatalf("POLY_SIGNATURE mismatch:\n got: %s\nwant: %s", got, expectedSig)
	}
}

func TestRequireTradingReady_ErrorsForMissingFields(t *testing.T) {
	c := &Client{l2Creds: &L2Credentials{APIKey: "k", Secret: "s", Passphrase: "p"}, signerAddress: ""}
	if err := c.requireTradingReady(); err == nil {
		t.Fatal("expected error")
	}

	c = &Client{privateKeyHex: "0xabc", signerAddress: "", l2Creds: &L2Credentials{APIKey: "k", Secret: "s", Passphrase: "p"}}
	if err := c.requireTradingReady(); err == nil {
		t.Fatal("expected error")
	}

	c = &Client{privateKeyHex: "0xabc", signerAddress: "0x111", l2Creds: nil}
	if err := c.requireTradingReady(); err == nil {
		t.Fatal("expected error")
	}

	c = &Client{privateKeyHex: "0xabc", signerAddress: "0x111", l2Creds: &L2Credentials{APIKey: "k", Secret: "s", Passphrase: "p"}, funderAddress: ""}
	if err := c.requireTradingReady(); err == nil {
		t.Fatal("expected error")
	}
}
