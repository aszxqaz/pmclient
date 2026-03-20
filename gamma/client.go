package gamma

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/aszxqaz/pmclient/httpx"
)

const defaultBaseURL = "https://gamma-api.polymarket.com"

type Client struct {
	BaseURL string
	HTTP    *http.Client

	httpOpts httpx.ClientOptions
}

func NewClient(httpClient *http.Client) *Client {
	opts := httpx.DefaultClientOptions()
	if httpClient == nil {
		httpClient = &http.Client{Timeout: opts.Timeout}
	}
	return &Client{
		BaseURL:  defaultBaseURL,
		HTTP:     httpClient,
		httpOpts: opts,
	}
}

// NewClientWithOptions allows customizing HTTP timeouts and GET retries.
func NewClientWithOptions(httpClient *http.Client, opts httpx.ClientOptions) *Client {
	if opts.Timeout == 0 {
		opts.Timeout = httpx.DefaultClientOptions().Timeout
	}
	if opts.RetryGetAttempts == 0 {
		// Keep default behavior when not provided.
		def := httpx.DefaultClientOptions()
		opts.RetryGetAttempts = def.RetryGetAttempts
		if opts.RetryGetBaseDelay == 0 {
			opts.RetryGetBaseDelay = def.RetryGetBaseDelay
		}
		if opts.RetryGetMaxDelay == 0 {
			opts.RetryGetMaxDelay = def.RetryGetMaxDelay
		}
		if len(opts.RetryGetStatuses) == 0 {
			opts.RetryGetStatuses = def.RetryGetStatuses
		}
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: opts.Timeout}
	}
	return &Client{
		BaseURL:  defaultBaseURL,
		HTTP:     httpClient,
		httpOpts: opts,
	}
}

type ListMarketsParams struct {
	Limit  int
	Offset int
	Active *bool
	Closed *bool
	// Optional filters (pass through as raw query strings if you need more).
	RawQuery url.Values
}

func (p ListMarketsParams) query() (url.Values, error) {
	v := url.Values{}
	if p.Limit > 0 {
		v.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Offset > 0 {
		v.Set("offset", strconv.Itoa(p.Offset))
	}
	if p.Active != nil {
		v.Set("active", strconv.FormatBool(*p.Active))
	}
	if p.Closed != nil {
		v.Set("closed", strconv.FormatBool(*p.Closed))
	}
	for k, vals := range p.RawQuery {
		for _, val := range vals {
			v.Add(k, val)
		}
	}
	return v, nil
}

func (c *Client) ListMarkets(ctx context.Context, p ListMarketsParams) ([]Market, error) {
	v, _ := p.query()
	u := strings.TrimRight(c.BaseURL, "/") + "/markets"
	if enc := v.Encode(); enc != "" {
		u += "?" + enc
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	var out []Market
	_, body, err := httpx.DoWithRetry(ctx, c.HTTP, req, c.httpOpts)
	if err != nil {
		return nil, fmt.Errorf("gamma /markets: unexpected status: %w", err)
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return out, nil
}

type GetMarketParams struct {
	IncludeTag *bool
}

func (c *Client) GetMarketByID(ctx context.Context, id string, p GetMarketParams) (*Market, error) {
	u := strings.TrimRight(c.BaseURL, "/") + "/markets/" + url.PathEscape(id)
	q := url.Values{}
	if p.IncludeTag != nil {
		q.Set("include_tag", strconv.FormatBool(*p.IncludeTag))
	}
	if enc := q.Encode(); enc != "" {
		u += "?" + enc
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	var out Market
	_, body, err := httpx.DoWithRetry(ctx, c.HTTP, req, c.httpOpts)
	if err != nil {
		var he *httpx.HTTPError
		if errors.As(err, &he) && he.StatusCode == http.StatusNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("gamma /markets/{id}: unexpected status: %w", err)
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &out, nil
}

func (m Market) DecodeJSONEncodedStringArray(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("decode json-encoded array: %w", err)
	}
	return out, nil
}

func (m Market) OutcomesList() ([]string, error) {
	return m.DecodeJSONEncodedStringArray(m.Outcomes)
}

func (m Market) OutcomePricesList() ([]string, error) {
	return m.DecodeJSONEncodedStringArray(m.OutcomePrices)
}

func (m Market) ClobTokenIDsList() ([]string, error) {
	return m.DecodeJSONEncodedStringArray(m.ClobTokenIDs)
}
