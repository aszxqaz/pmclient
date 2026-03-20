package httpx

import (
	"fmt"
	"strings"
)

const DefaultMaxBodySnippet = 4096

// HTTPError includes HTTP status + a snippet of the response body.
// This is useful for debugging third-party APIs without losing structure.
type HTTPError struct {
	Method     string
	URL        string
	StatusCode int
	Status     string
	Body       string
}

func (e *HTTPError) Error() string {
	body := strings.TrimSpace(e.Body)
	if body != "" {
		if len(body) > DefaultMaxBodySnippet {
			body = body[:DefaultMaxBodySnippet] + "…"
		}
		return fmt.Sprintf("%s %s: http %s: %s", e.Method, e.URL, e.Status, body)
	}
	return fmt.Sprintf("%s %s: http %s", e.Method, e.URL, e.Status)
}
