package clob

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
)

// buildPolyHmacSignature matches Polymarket clob-client src/signing/hmac.ts
// It signs: timestamp + method + requestPath + body(optional)
// and returns url-safe base64 where '+'->'-' and '/'->'_' while preserving '=' padding.
func buildPolyHmacSignature(secretBase64 string, timestamp int64, method string, requestPath string, bodyOpt *string) (string, error) {
	secretBase64 = strings.TrimSpace(secretBase64)
	if secretBase64 == "" {
		return "", fmt.Errorf("empty secret")
	}

	// Convert base64url -> base64 (clob-client does the same).
	sanitized := strings.NewReplacer("-", "+", "_", "/").Replace(secretBase64)
	// Remove any non-base64 characters for backwards compatibility.
	sanitized = strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z':
			return r
		case r >= 'a' && r <= 'z':
			return r
		case r >= '0' && r <= '9':
			return r
		case r == '+', r == '/', r == '=':
			return r
		default:
			return -1
		}
	}, sanitized)

	secretBytes, err := base64.StdEncoding.DecodeString(sanitized)
	if err != nil {
		return "", fmt.Errorf("decode secret base64: %w", err)
	}

	msg := fmt.Sprintf("%d%s%s", timestamp, strings.ToUpper(method), requestPath)
	if bodyOpt != nil {
		msg += *bodyOpt
	}

	mac := hmac.New(sha256.New, secretBytes)
	_, _ = mac.Write([]byte(msg))
	sum := mac.Sum(nil)

	sigB64 := base64.StdEncoding.EncodeToString(sum)
	sigURLSafe := strings.NewReplacer("+", "-", "/", "_").Replace(sigB64)
	return sigURLSafe, nil
}
