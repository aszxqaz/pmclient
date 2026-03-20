package clob

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// GetServerTime calls GET /time (public) to obtain the server's unix timestamp.
// Polymarket docs recommend using server time for the L1 signature.
func (c *Client) GetServerTime(ctx context.Context) (int64, error) {
	u := c.BaseURL + "/time"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, fmt.Errorf("build request: %w", err)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("request /time: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("request /time: unexpected status %s", resp.Status)
	}
	var out int64
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, fmt.Errorf("decode /time: %w", err)
	}
	return out, nil
}

type apiKeyResponse struct {
	APIKey     string `json:"apiKey"`
	Secret     string `json:"secret"`
	Passphrase string `json:"passphrase"`
}

func (c *Client) CreateAPIKey(ctx context.Context, nonce uint64) (*L2Credentials, error) {
	if c.privateKeyHex == "" || c.signerAddress == "" {
		return nil, fmt.Errorf("missing private key / signer address")
	}
	ts, err := c.GetServerTime(ctx)
	if err != nil {
		return nil, err
	}
	sig, err := buildClobEip712Signature(c.privateKeyHex, c.ChainID, c.signerAddress, ts, nonce)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/auth/api-key", nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("POLY_ADDRESS", c.signerAddress)
	req.Header.Set("POLY_SIGNATURE", sig)
	req.Header.Set("POLY_TIMESTAMP", strconv.FormatInt(ts, 10))
	req.Header.Set("POLY_NONCE", strconv.FormatUint(nonce, 10))

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request /auth/api-key: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("request /auth/api-key: unexpected status %s", resp.Status)
	}
	var out apiKeyResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode apiKey response: %w", err)
	}

	creds := &L2Credentials{
		APIKey:     out.APIKey,
		Secret:     out.Secret,
		Passphrase: out.Passphrase,
	}
	c.l2Creds = creds
	return creds, nil
}

func (c *Client) DeriveAPIKey(ctx context.Context, nonce uint64) (*L2Credentials, error) {
	if c.privateKeyHex == "" || c.signerAddress == "" {
		return nil, fmt.Errorf("missing private key / signer address")
	}
	ts, err := c.GetServerTime(ctx)
	if err != nil {
		return nil, err
	}
	sig, err := buildClobEip712Signature(c.privateKeyHex, c.ChainID, c.signerAddress, ts, nonce)
	if err != nil {
		return nil, err
	}

	u := c.BaseURL + "/auth/derive-api-key"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("POLY_ADDRESS", c.signerAddress)
	req.Header.Set("POLY_SIGNATURE", sig)
	req.Header.Set("POLY_TIMESTAMP", strconv.FormatInt(ts, 10))
	req.Header.Set("POLY_NONCE", strconv.FormatUint(nonce, 10))

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request /auth/derive-api-key: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("request /auth/derive-api-key: unexpected status %s", resp.Status)
	}
	var out apiKeyResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode apiKey response: %w", err)
	}

	creds := &L2Credentials{
		APIKey:     out.APIKey,
		Secret:     out.Secret,
		Passphrase: out.Passphrase,
	}
	c.l2Creds = creds
	return creds, nil
}

func (c *Client) addL2AuthHeaders(req *http.Request, method string, path string, q url.Values, bodyOpt *string) error {
	if c.l2Creds == nil {
		return fmt.Errorf("missing L2Credentials")
	}
	if c.signerAddress == "" {
		return fmt.Errorf("missing signerAddress")
	}

	// L2 signature uses current unix timestamp (seconds).
	// (clob-client uses client-side timestamp; we do the same).
	ts := c.now().Unix()

	requestPath := path
	if enc := q.Encode(); enc != "" {
		requestPath += "?" + enc
	}

	sig, err := buildPolyHmacSignature(c.l2Creds.Secret, ts, method, requestPath, bodyOpt)
	if err != nil {
		return fmt.Errorf("build POLY_SIGNATURE: %w", err)
	}

	req.Header.Set("POLY_ADDRESS", c.signerAddress)
	req.Header.Set("POLY_SIGNATURE", sig)
	req.Header.Set("POLY_TIMESTAMP", strconv.FormatInt(ts, 10))
	req.Header.Set("POLY_API_KEY", c.l2Creds.APIKey)
	req.Header.Set("POLY_PASSPHRASE", c.l2Creds.Passphrase)

	// Defensive: ensure Content-Type matches OpenAPI expectations.
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return nil
}
