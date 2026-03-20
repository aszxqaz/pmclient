package httpx

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ClientOptions configures shared HTTP timeouts and retries.
//
// Important: retry behavior should be conservative for non-idempotent methods
// (POST/DELETE). Callers in this repo only apply retries to GET requests.
type ClientOptions struct {
	Timeout time.Duration

	// RetryGetAttempts retries for GET requests on network errors and retryable
	// HTTP status codes.
	RetryGetAttempts  int
	RetryGetBaseDelay time.Duration
	RetryGetMaxDelay  time.Duration
	RetryGetStatuses  []int
}

func DefaultClientOptions() ClientOptions {
	return ClientOptions{
		Timeout:           30 * time.Second,
		RetryGetAttempts:  1,
		RetryGetBaseDelay: 250 * time.Millisecond,
		RetryGetMaxDelay:  2 * time.Second,
		RetryGetStatuses:  []int{429, 500, 502, 503, 504},
	}
}

type RetryDecision func(statusCode int) bool

func retryDecisionFromClientOptions(opts ClientOptions) RetryDecision {
	statuses := opts.RetryGetStatuses
	if len(statuses) == 0 {
		statuses = DefaultClientOptions().RetryGetStatuses
	}
	set := make(map[int]struct{}, len(statuses))
	for _, s := range statuses {
		set[s] = struct{}{}
	}
	return func(code int) bool {
		_, ok := set[code]
		return ok
	}
}

// DoWithRetry executes the request and returns the full response body.
// It always closes the response body.
func DoWithRetry(
	ctx context.Context,
	client *http.Client,
	req *http.Request,
	opts ClientOptions,
) (*http.Response, []byte, error) {
	attempts := opts.RetryGetAttempts
	if attempts <= 0 {
		attempts = 1
	}
	baseDelay := opts.RetryGetBaseDelay
	if baseDelay <= 0 {
		baseDelay = DefaultClientOptions().RetryGetBaseDelay
	}
	maxDelay := opts.RetryGetMaxDelay
	if maxDelay <= 0 {
		maxDelay = DefaultClientOptions().RetryGetMaxDelay
	}
	shouldRetryStatus := retryDecisionFromClientOptions(opts)

	var lastErr error
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}

		// Clone request to avoid issues if a transport mutates fields.
		reqTry := req.Clone(ctx)
		resp, err := client.Do(reqTry)
		if err != nil {
			lastErr = err
			if i == attempts-1 {
				return nil, nil, fmt.Errorf("http request failed after %d attempts: %w", attempts, err)
			}
			delay := minDuration(maxDelay, baseDelay*time.Duration(1<<i))
			if err := sleepWithContext(ctx, delay); err != nil {
				return nil, nil, err
			}
			continue
		}

		body, readErr := readAndClose(resp)
		if readErr != nil {
			return resp, body, fmt.Errorf("read response body: %w", readErr)
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp, body, nil
		}

		// Non-2xx: retry only for configured statuses.
		if shouldRetryStatus(resp.StatusCode) && i < attempts-1 {
			lastErr = &HTTPError{
				Method:     req.Method,
				URL:        req.URL.String(),
				StatusCode: resp.StatusCode,
				Status:     resp.Status,
				Body:       string(body),
			}
			delay := minDuration(maxDelay, baseDelay*time.Duration(1<<i))
			if err := sleepWithContext(ctx, delay); err != nil {
				return resp, body, err
			}
			continue
		}

		return resp, body, &HTTPError{
			Method:     req.Method,
			URL:        req.URL.String(),
			StatusCode: resp.StatusCode,
			Status:     resp.Status,
			Body:       string(body),
		}
	}

	return nil, nil, lastErr
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func readAndClose(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}
