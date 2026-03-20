package clob

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aszxqaz/pmclient/httpx"
)

const defaultBaseURL = "https://clob.polymarket.com"

type Client struct {
	BaseURL string
	ChainID int64

	HTTP *http.Client

	now func() time.Time

	httpOpts httpx.ClientOptions

	// --- Trading fields (optional unless you call authenticated methods) ---
	privateKeyHex string
	signerAddress string
	l2Creds       *L2Credentials

	// maker/funder for proxy wallets; for EOA trading, this usually equals signerAddress.
	funderAddress string
	// SignatureType as used in order payload (0=EOA).
	signatureType int

	// generateSalt generates a per-order salt used in the EIP-712 order signature.
	// It is injectable for deterministic tests.
	generateSalt func() (int64, error)
}

type ClientOptions struct {
	BaseURL       string
	ChainID       int64
	PrivateKeyHex string // 0x-prefixed
	L2Credentials *L2Credentials
	FunderAddress string // optional; default signer address
	SignatureType int    // 0=EOA, 1=POLY_PROXY, 2=POLY_GNOSIS_SAFE
	HTTP          *http.Client

	// HTTPOptions configures shared HTTP timeouts and conservative GET retries.
	HTTPOptions httpx.ClientOptions
}

func NewClient(opts ClientOptions) (*Client, error) {
	base := opts.BaseURL
	if base == "" {
		base = defaultBaseURL
	}
	httpOpts := opts.HTTPOptions
	if httpOpts.Timeout == 0 {
		httpOpts = httpx.DefaultClientOptions()
	}
	httpClient := opts.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: httpOpts.Timeout}
	}

	c := &Client{
		BaseURL:       strings.TrimRight(base, "/"),
		ChainID:       opts.ChainID,
		HTTP:          httpClient,
		now:           time.Now,
		httpOpts:      httpOpts,
		privateKeyHex: opts.PrivateKeyHex,
		l2Creds:       opts.L2Credentials,
		signatureType: opts.SignatureType,
	}

	c.generateSalt = generateOrderSalt

	if c.signatureType == 0 {
		// Default signatureType to EOA.
		c.signatureType = 0
	}
	if opts.PrivateKeyHex != "" {
		signer, err := signerAddressFromPrivateKeyHex(opts.PrivateKeyHex)
		if err != nil {
			return nil, fmt.Errorf("derive signer address: %w", err)
		}
		c.signerAddress = signer
		if c.funderAddress == "" {
			c.funderAddress = signer
		}
	}

	if opts.FunderAddress != "" {
		c.funderAddress = opts.FunderAddress
	}

	if c.funderAddress == "" {
		c.funderAddress = c.signerAddress
	}

	return c, nil
}

// --- Public market-data endpoints (no auth) ---

func (c *Client) GetOrderBook(ctx context.Context, tokenID string) (*OrderBookSummary, error) {
	u := c.BaseURL + "/book?token_id=" + url.QueryEscape(tokenID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	var out OrderBookSummary
	_, body, err := httpx.DoWithRetry(ctx, c.HTTP, req, c.httpOpts)
	if err != nil {
		return nil, fmt.Errorf("request /book: %w", err)
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode /book response: %w", err)
	}
	return &out, nil
}

func (c *Client) GetPrice(ctx context.Context, tokenID string, side Side) (PriceResponse, error) {
	u := c.BaseURL + "/price?token_id=" + url.QueryEscape(tokenID) + "&side=" + url.QueryEscape(string(side))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return PriceResponse{}, fmt.Errorf("build request: %w", err)
	}

	var out PriceResponse
	_, body, err := httpx.DoWithRetry(ctx, c.HTTP, req, c.httpOpts)
	if err != nil {
		return PriceResponse{}, fmt.Errorf("request /price: %w", err)
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return PriceResponse{}, fmt.Errorf("decode /price response: %w", err)
	}
	return out, nil
}

func (c *Client) GetMidpoint(ctx context.Context, tokenID string) (MidpointResponse, error) {
	u := c.BaseURL + "/midpoint?token_id=" + url.QueryEscape(tokenID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return MidpointResponse{}, fmt.Errorf("build request: %w", err)
	}

	var out MidpointResponse
	_, body, err := httpx.DoWithRetry(ctx, c.HTTP, req, c.httpOpts)
	if err != nil {
		return MidpointResponse{}, fmt.Errorf("request /midpoint: %w", err)
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return MidpointResponse{}, fmt.Errorf("decode /midpoint response: %w", err)
	}
	return out, nil
}

// --- Authenticated helpers ---

func (c *Client) requireTradingReady() error {
	if c.privateKeyHex == "" {
		return fmt.Errorf("missing PrivateKeyHex; cannot sign orders")
	}
	if c.signerAddress == "" {
		return fmt.Errorf("missing signerAddress")
	}
	if c.l2Creds == nil {
		return fmt.Errorf("missing L2Credentials; cannot call authenticated trading endpoints")
	}
	if c.funderAddress == "" {
		return fmt.Errorf("missing funderAddress")
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method string, path string, q url.Values, body any, auth bool) (*http.Response, []byte, error) {
	if q == nil {
		q = url.Values{}
	}
	var bodyBytes []byte
	var bodyStr *string
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, nil, fmt.Errorf("json marshal: %w", err)
		}
		s := string(bodyBytes)
		bodyStr = &s
	}

	endpoint := c.BaseURL + path
	if enc := q.Encode(); enc != "" {
		endpoint += "?" + enc
	}

	var bodyReader io.Reader
	if bodyBytes != nil {
		bodyReader = bytes.NewReader(bodyBytes)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return nil, nil, fmt.Errorf("build request: %w", err)
	}
	if bodyBytes != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	if auth {
		if err := c.addL2AuthHeaders(req, method, path, q, bodyStr); err != nil {
			return nil, nil, err
		}
	}

	// Apply conservative retries only for GET.
	if method == http.MethodGet && c.httpOpts.RetryGetAttempts > 1 {
		resp, respBody, err := httpx.DoWithRetry(ctx, c.HTTP, req, c.httpOpts)
		if err != nil {
			return resp, respBody, err
		}
		return resp, respBody, nil
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("http request %s %s: %w", method, endpoint, err)
	}
	defer resp.Body.Close()

	respBody, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return resp, nil, fmt.Errorf("read response body: %w", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Provide a typed error for easier debugging upstream.
		var he *httpx.HTTPError
		he = &httpx.HTTPError{
			Method:     method,
			URL:        endpoint,
			StatusCode: resp.StatusCode,
			Status:     resp.Status,
			Body:       strings.TrimSpace(string(respBody)),
		}
		// Preserve previous error message pattern for older callers/tests.
		return resp, respBody, fmt.Errorf("http status %s: %w", resp.Status, he)
	}
	return resp, respBody, nil
}
