package clob

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestBuildPolyHmacSignature_URLSafeAndBodyIncluded(t *testing.T) {
	secretBytes := []byte("secret-bytes-for-test")
	// use base64url secret to ensure normalization of '-' and '_' works.
	secretBase64 := base64.StdEncoding.EncodeToString(secretBytes)
	// Keep '=' padding so it stays valid base64 after decoding.
	secretBase64URL := strings.NewReplacer("+", "-", "/", "_").Replace(secretBase64)

	timestamp := int64(1700000000)
	method := "POST"
	requestPath := "/order"
	body := `{"foo":"bar","n":1}`
	bodyStr := body

	got, err := buildPolyHmacSignature(secretBase64URL, timestamp, method, requestPath, &bodyStr)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	// Compute expected signature independently.
	msg := fmt.Sprintf("%d%s%s%s", timestamp, strings.ToUpper(method), requestPath, bodyStr)
	mac := hmac.New(sha256.New, secretBytes)
	_, _ = mac.Write([]byte(msg))
	sum := mac.Sum(nil)
	sigB64 := base64.StdEncoding.EncodeToString(sum)
	expected := strings.NewReplacer("+", "-", "/", "_").Replace(sigB64)

	if got != expected {
		t.Fatalf("signature mismatch:\n got:      %s\nexpected: %s", got, expected)
	}
}

func TestBuildPolyHmacSignature_WithoutBody(t *testing.T) {
	secretBytes := []byte("another-secret")
	secretB64 := base64.StdEncoding.EncodeToString(secretBytes)

	timestamp := int64(time.Now().Unix())
	method := "GET"
	requestPath := "/time"

	got, err := buildPolyHmacSignature(secretB64, timestamp, method, requestPath, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}

	decoded, err := base64.StdEncoding.DecodeString(secretB64)
	if err != nil {
		t.Fatalf("decode err: %v", err)
	}
	msg := fmt.Sprintf("%d%s%s", timestamp, strings.ToUpper(method), requestPath)
	mac := hmac.New(sha256.New, decoded)
	_, _ = mac.Write([]byte(msg))
	sum := mac.Sum(nil)
	sigB64 := base64.StdEncoding.EncodeToString(sum)
	expected := strings.NewReplacer("+", "-", "/", "_").Replace(sigB64)

	if got != expected {
		t.Fatalf("signature mismatch: got=%s expected=%s", got, expected)
	}
}
