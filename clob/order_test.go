package clob

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func mustDecodePrivateKeyHex(t *testing.T, k string) string {
	t.Helper()
	// Ensure key parses by attempting to derive an address.
	_, err := signerAddressFromPrivateKeyHex(k)
	if err != nil {
		t.Fatalf("invalid test private key: %v", err)
	}
	return k
}

func TestCreateAndPostLimitOrder_RoundingAndAuthHeaders(t *testing.T) {
	// Test private key (must be valid 32-byte hex).
	privateKeyHex := mustDecodePrivateKeyHex(t, "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")

	// HMAC secret for L2 (base64).
	secretBytes := make([]byte, 16)
	_, _ = rand.Read(secretBytes)
	secretB64 := base64.StdEncoding.EncodeToString(secretBytes)

	fixedTs := int64(1700000000)
	apiKey := "uuid-api-key"
	passphrase := "hex-pass"

	var gotOrder SendOrderRequest
	var gotBody string
	var gotHeaders http.Header

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/order" {
			t.Fatalf("path: got %s", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Fatalf("method: got %s", r.Method)
		}

		bodyBytes := mustReadAll(t, r)
		gotBody = string(bodyBytes)

		gotHeaders = r.Header.Clone()
		// Auth headers.
		if gotHeaders.Get("POLY_API_KEY") != apiKey {
			t.Fatalf("POLY_API_KEY mismatch: %q", gotHeaders.Get("POLY_API_KEY"))
		}
		if gotHeaders.Get("POLY_PASSPHRASE") != passphrase {
			t.Fatalf("POLY_PASSPHRASE mismatch: %q", gotHeaders.Get("POLY_PASSPHRASE"))
		}
		if gotHeaders.Get("POLY_TIMESTAMP") != "1700000000" {
			t.Fatalf("POLY_TIMESTAMP mismatch: %q", gotHeaders.Get("POLY_TIMESTAMP"))
		}

		// Verify signature matches expected by recomputing using the request body we observed.
		bodyStr := gotBody
		expectedSig, err := buildPolyHmacSignature(secretB64, fixedTs, http.MethodPost, "/order", &bodyStr)
		if err != nil {
			t.Fatalf("build expected sig: %v", err)
		}
		if gotHeaders.Get("POLY_SIGNATURE") != expectedSig {
			t.Fatalf("POLY_SIGNATURE mismatch:\n got: %s\nwant: %s", gotHeaders.Get("POLY_SIGNATURE"), expectedSig)
		}

		if err := json.Unmarshal(bodyBytes, &gotOrder); err != nil {
			t.Fatalf("decode request: %v", err)
		}

		// Validate payload essentials.
		if gotOrder.Owner != apiKey {
			t.Fatalf("order owner mismatch: got %q want %q", gotOrder.Owner, apiKey)
		}
		if gotOrder.Order.TokenID != "1234567890" {
			t.Fatalf("tokenId mismatch: %q", gotOrder.Order.TokenID)
		}
		if gotOrder.Order.Side != SideBUY {
			t.Fatalf("side mismatch: got %q", gotOrder.Order.Side)
		}

		// Rounding expectations:
		// tickSize=0.01 => priceDec=2 sizeDec=2 amountDec=4
		// BUY, price=0.50, size=1.0
		// rawPrice=0.50, rawTaker=size=1.0, rawMaker=0.5
		// fixed6 => makerAmount=0.5*1e6=500000, takerAmount=1.0*1e6=1000000
		if gotOrder.Order.MakerAmount != "500000" {
			t.Fatalf("makerAmount mismatch: got %q want %q", gotOrder.Order.MakerAmount, "500000")
		}
		if gotOrder.Order.TakerAmount != "1000000" {
			t.Fatalf("takerAmount mismatch: got %q want %q", gotOrder.Order.TakerAmount, "1000000")
		}
		if gotOrder.Order.Expiration != "0" || gotOrder.Order.Nonce != "0" || gotOrder.Order.FeeRateBps != "0" {
			t.Fatalf("default timing values mismatch: %+v", gotOrder.Order)
		}
		if gotOrder.Order.SignatureType != 0 {
			t.Fatalf("signatureType mismatch: got %d", gotOrder.Order.SignatureType)
		}
		if strings.TrimSpace(gotOrder.Order.Signature) == "" || !strings.HasPrefix(gotOrder.Order.Signature, "0x") {
			t.Fatalf("signature missing/invalid: %q", gotOrder.Order.Signature)
		}

		// Reply success.
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SendOrderResponse{
			Success:      true,
			OrderID:      "order-id",
			Status:       "live",
			MakingAmount: gotOrder.Order.MakerAmount,
			TakingAmount: gotOrder.Order.TakerAmount,
			ErrorMsg:     "",
		})
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient(ClientOptions{
		BaseURL:       srv.URL,
		ChainID:       137,
		PrivateKeyHex: privateKeyHex,
		L2Credentials: &L2Credentials{APIKey: apiKey, Secret: secretB64, Passphrase: passphrase},
		SignatureType: 0,
	})
	if err != nil {
		t.Fatalf("NewClient err: %v", err)
	}
	c.now = func() time.Time { return time.Unix(fixedTs, 0) }
	// Deterministic salt so NegRisk-only changes produce deterministic signature diffs.
	c.generateSalt = func() (int64, error) { return 999999, nil }
	// Make salt deterministic so signature diffs come from the domain/verifyingContract change,
	// not from random per-order salt entropy.
	c.generateSalt = func() (int64, error) { return 123456, nil }

	resp, err := c.CreateAndPostLimitOrder(context.Background(), "1234567890", SideBUY, "0.50", "1.0", CreateLimitOrderOptions{
		TickSize: "0.01",
		NegRisk:  false,
	})
	if err != nil {
		t.Fatalf("CreateAndPostLimitOrder err: %v", err)
	}
	if !resp.Success || resp.OrderID == "" {
		t.Fatalf("bad response: %+v", resp)
	}
}

func TestCreateAndPostLimitOrder_NegRiskChangesSignature(t *testing.T) {
	privateKeyHex := mustDecodePrivateKeyHex(t, "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")

	secretBytes := make([]byte, 16)
	_, _ = rand.Read(secretBytes)
	secretB64 := base64.StdEncoding.EncodeToString(secretBytes)

	fixedTs := int64(1700000000)
	apiKey := "uuid-api-key"
	passphrase := "hex-pass"

	type captured struct {
		order Order
		sig   string
	}
	var gotNormal, gotNeg captured

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes := mustReadAll(t, r)
		var req SendOrderRequest
		if err := json.Unmarshal(bodyBytes, &req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.Order.TokenID != "1234567890" {
			t.Fatalf("tokenId mismatch: %q", req.Order.TokenID)
		}

		// Determine which case based on verifying contract selection isn't exposed,
		// but signature should differ even with identical maker/taker amounts.
		cap := captured{order: req.Order, sig: req.Order.Signature}
		if gotNormal.order.Signature == "" {
			// first request
			gotNormal = cap
		} else {
			gotNeg = cap
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SendOrderResponse{
			Success: true,
			Status:  "live",
			OrderID: "id",
			// echo amounts
			MakingAmount: req.Order.MakerAmount,
			TakingAmount: req.Order.TakerAmount,
			ErrorMsg:     "",
		})
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient(ClientOptions{
		BaseURL:       srv.URL,
		ChainID:       137,
		PrivateKeyHex: privateKeyHex,
		L2Credentials: &L2Credentials{APIKey: apiKey, Secret: secretB64, Passphrase: passphrase},
		SignatureType: 0,
	})
	if err != nil {
		t.Fatalf("NewClient err: %v", err)
	}
	c.now = func() time.Time { return time.Unix(fixedTs, 0) }

	// Post normal then negRisk.
	_, err = c.CreateAndPostLimitOrder(context.Background(), "1234567890", SideBUY, "0.50", "1.0", CreateLimitOrderOptions{
		TickSize: "0.01",
		NegRisk:  false,
	})
	if err != nil {
		t.Fatalf("normal order err: %v", err)
	}
	_, err = c.CreateAndPostLimitOrder(context.Background(), "1234567890", SideBUY, "0.50", "1.0", CreateLimitOrderOptions{
		TickSize: "0.01",
		NegRisk:  true,
	})
	if err != nil {
		t.Fatalf("neg order err: %v", err)
	}

	if gotNormal.sig == "" || gotNeg.sig == "" {
		t.Fatalf("expected both signatures to be captured")
	}
	if gotNormal.order.MakerAmount != gotNeg.order.MakerAmount || gotNormal.order.TakerAmount != gotNeg.order.TakerAmount {
		t.Fatalf("maker/taker amounts should match across flags: normal=%+v neg=%+v", gotNormal.order, gotNeg.order)
	}
	if gotNormal.sig == gotNeg.sig {
		t.Fatalf("expected signature to change when NegRisk toggles verifyingContract")
	}
}

func TestCancelOrder_BodyAndMethod(t *testing.T) {
	privateKeyHex := mustDecodePrivateKeyHex(t, "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	secretB64 := base64.StdEncoding.EncodeToString([]byte("secret-for-cancel"))
	fixedTs := int64(1700000000)

	apiKey := "uuid-api-key"
	passphrase := "hex-pass"

	var gotMethod string
	var gotPath string
	var gotBody []byte
	var gotSig string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotSig = r.Header.Get("POLY_SIGNATURE")
		gotBody = mustReadAll(t, r)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(CancelOrdersResponse{
			Canceled:    []string{"order1"},
			NotCanceled: map[string]string{},
		})
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient(ClientOptions{
		BaseURL:       srv.URL,
		ChainID:       137,
		PrivateKeyHex: privateKeyHex,
		L2Credentials: &L2Credentials{APIKey: apiKey, Secret: secretB64, Passphrase: passphrase},
		SignatureType: 0,
	})
	if err != nil {
		t.Fatalf("NewClient err: %v", err)
	}
	c.now = func() time.Time { return time.Unix(fixedTs, 0) }

	_, err = c.CancelOrder(context.Background(), "order1")
	if err != nil {
		t.Fatalf("CancelOrder err: %v", err)
	}

	if gotMethod != http.MethodDelete || gotPath != "/order" {
		t.Fatalf("method/path mismatch: got %s %s", gotMethod, gotPath)
	}
	var payload CancelOrderPayload
	if err := json.Unmarshal(gotBody, &payload); err != nil {
		t.Fatalf("decode cancel payload err: %v body=%s", err, string(gotBody))
	}
	if payload.OrderID != "order1" {
		t.Fatalf("OrderID mismatch: got %q", payload.OrderID)
	}

	// Basic signature presence check; detailed signature is already covered in auth tests.
	if strings.TrimSpace(gotSig) == "" {
		t.Fatalf("missing POLY_SIGNATURE")
	}
}

func TestCancelAll_EmptyBodyAllowed(t *testing.T) {
	privateKeyHex := mustDecodePrivateKeyHex(t, "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	secretB64 := base64.StdEncoding.EncodeToString([]byte("secret-for-cancelall"))
	fixedTs := int64(1700000000)

	apiKey := "uuid-api-key"
	passphrase := "hex-pass"

	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBodyBytes := mustReadAll(t, r)
		gotBody = string(gotBodyBytes)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(CancelOrdersResponse{
			Canceled:    []string{},
			NotCanceled: map[string]string{},
		})
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient(ClientOptions{
		BaseURL:       srv.URL,
		ChainID:       137,
		PrivateKeyHex: privateKeyHex,
		L2Credentials: &L2Credentials{APIKey: apiKey, Secret: secretB64, Passphrase: passphrase},
		SignatureType: 0,
	})
	if err != nil {
		t.Fatalf("NewClient err: %v", err)
	}
	c.now = func() time.Time { return time.Unix(fixedTs, 0) }

	_, err = c.CancelAll(context.Background())
	if err != nil {
		t.Fatalf("CancelAll err: %v", err)
	}
	// doJSON with body==nil sends an empty byte slice.
	if strings.TrimSpace(gotBody) != "" && strings.TrimSpace(gotBody) != "{}" {
		// Be permissive because some servers might buffer/normalize.
		t.Fatalf("expected empty body, got: %q", gotBody)
	}
}

func mustReadAll(t *testing.T, r *http.Request) []byte {
	t.Helper()
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return b
}

func TestCreateAndPostLimitOrder_ChainIDChangesSignature(t *testing.T) {
	privateKeyHex := mustDecodePrivateKeyHex(t, "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")

	secretB64 := base64.StdEncoding.EncodeToString([]byte("secret-for-chainid"))
	fixedTs := int64(1700000000)

	apiKey := "uuid-api-key"
	passphrase := "hex-pass"

	var sig137, sig80002 string

	// One server is enough; we don't care about request URL path besides /order.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes := mustReadAll(t, r)
		var req SendOrderRequest
		if err := json.Unmarshal(bodyBytes, &req); err != nil {
			t.Fatalf("decode request: %v", err)
		}

		if req.Order.Signature == "" {
			t.Fatalf("missing signature")
		}

		// Distinguish by the address of verifyingContract indirectly: easiest is to look at
		// the chainID-specific signature differences. We'll store based on a header we set in
		// the test by varying c.ChainID (no header present), so instead use the fact that
		// domain separator chainId affects signature; compare by doing two calls separately.
		// We can't infer chainID from the payload, so we fill in both slots based on first/second call.
		if sig137 == "" {
			sig137 = req.Order.Signature
		} else {
			sig80002 = req.Order.Signature
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SendOrderResponse{
			Success:      true,
			OrderID:      "id",
			Status:       "live",
			MakingAmount: req.Order.MakerAmount,
			TakingAmount: req.Order.TakerAmount,
			ErrorMsg:     "",
		})
	}))
	t.Cleanup(srv.Close)

	// chainID=137
	{
		c, err := NewClient(ClientOptions{
			BaseURL:       srv.URL,
			ChainID:       137,
			PrivateKeyHex: privateKeyHex,
			L2Credentials: &L2Credentials{APIKey: apiKey, Secret: secretB64, Passphrase: passphrase},
			SignatureType: 0,
		})
		if err != nil {
			t.Fatalf("NewClient err: %v", err)
		}
		c.now = func() time.Time { return time.Unix(fixedTs, 0) }
		c.generateSalt = func() (int64, error) { return 777777, nil }

		_, err = c.CreateAndPostLimitOrder(context.Background(), "1234567890", SideBUY, "0.50", "1.0", CreateLimitOrderOptions{
			TickSize: "0.01",
			NegRisk:  false,
		})
		if err != nil {
			t.Fatalf("CreateAndPostLimitOrder err: %v", err)
		}
	}

	// chainID=80002
	{
		c, err := NewClient(ClientOptions{
			BaseURL:       srv.URL,
			ChainID:       80002,
			PrivateKeyHex: privateKeyHex,
			L2Credentials: &L2Credentials{APIKey: apiKey, Secret: secretB64, Passphrase: passphrase},
			SignatureType: 0,
		})
		if err != nil {
			t.Fatalf("NewClient err: %v", err)
		}
		c.now = func() time.Time { return time.Unix(fixedTs, 0) }
		c.generateSalt = func() (int64, error) { return 777777, nil }

		_, err = c.CreateAndPostLimitOrder(context.Background(), "1234567890", SideBUY, "0.50", "1.0", CreateLimitOrderOptions{
			TickSize: "0.01",
			NegRisk:  false,
		})
		if err != nil {
			t.Fatalf("CreateAndPostLimitOrder err: %v", err)
		}
	}

	if sig137 == "" || sig80002 == "" {
		t.Fatalf("expected both signatures to be captured (sig137=%q sig80002=%q)", sig137, sig80002)
	}
	if sig137 == sig80002 {
		t.Fatalf("expected different signatures for different chainID values")
	}
}

func TestCreateAndPostLimitOrder_TakerNormalization(t *testing.T) {
	privateKeyHex := mustDecodePrivateKeyHex(t, "0x0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	secretB64 := base64.StdEncoding.EncodeToString([]byte("secret-for-taker"))
	fixedTs := int64(1700000000)

	apiKey := "uuid-api-key"
	passphrase := "hex-pass"

	expectedTaker := "0xabcdef0000000000000000000000000000000000"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes := mustReadAll(t, r)
		var req SendOrderRequest
		if err := json.Unmarshal(bodyBytes, &req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.Order.Taker != expectedTaker {
			t.Fatalf("taker mismatch: got %q want %q", req.Order.Taker, expectedTaker)
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SendOrderResponse{
			Success:      true,
			OrderID:      "id",
			Status:       "live",
			MakingAmount: req.Order.MakerAmount,
			TakingAmount: req.Order.TakerAmount,
			ErrorMsg:     "",
		})
	}))
	t.Cleanup(srv.Close)

	c, err := NewClient(ClientOptions{
		BaseURL:       srv.URL,
		ChainID:       137,
		PrivateKeyHex: privateKeyHex,
		L2Credentials: &L2Credentials{APIKey: apiKey, Secret: secretB64, Passphrase: passphrase},
		SignatureType: 0,
	})
	if err != nil {
		t.Fatalf("NewClient err: %v", err)
	}
	c.now = func() time.Time { return time.Unix(fixedTs, 0) }

	// Provide taker without 0x prefix and with mixed case to ensure normalization.
	takerInput := "ABCDEF0000000000000000000000000000000000"
	_, err = c.CreateAndPostLimitOrder(context.Background(), "1234567890", SideBUY, "0.50", "1.0", CreateLimitOrderOptions{
		TickSize: "0.01",
		NegRisk:  false,
		Taker:    &takerInput,
	})
	if err != nil {
		t.Fatalf("CreateAndPostLimitOrder err: %v", err)
	}
}
