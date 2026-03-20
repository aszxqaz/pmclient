package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type ClientState string

const (
	StateDisconnected ClientState = "disconnected"
	StateConnecting   ClientState = "connecting"
	StateConnected    ClientState = "connected"
	StateClosing      ClientState = "closing"
)

type baseClient struct {
	mu      sync.Mutex
	writeMu sync.Mutex
	conn    *websocket.Conn
	state   ClientState

	pingInterval time.Duration
	pingTicker   *time.Ticker
	stopCh       chan struct{}
	doneCh       chan struct{}
	doneOnce     sync.Once
}

func newBaseClient() *baseClient {
	return &baseClient{
		state:        StateDisconnected,
		pingInterval: 10 * time.Second, // per Polymarket docs
		stopCh:       make(chan struct{}),
		doneCh:       make(chan struct{}),
	}
}

func (b *baseClient) signalDone() {
	b.doneOnce.Do(func() {
		close(b.doneCh)
	})
}

func (b *baseClient) dial(ctx context.Context, wsURL string, protocols ...string) (*websocket.Conn, error) {
	u, err := url.Parse(wsURL)
	if err != nil {
		return nil, fmt.Errorf("parse ws url: %w", err)
	}
	if u.Scheme != "wss" && u.Scheme != "ws" {
		return nil, fmt.Errorf("unsupported scheme %q (expected ws/wss)", u.Scheme)
	}

	dialer := websocket.Dialer{
		Proxy:            http.ProxyFromEnvironment,
		HandshakeTimeout: 20 * time.Second,
		// Timeouts for reads/writes are managed via SetReadDeadline/PingHandler in gorilla.
	}

	b.mu.Lock()
	b.state = StateConnecting
	b.mu.Unlock()

	conn, resp, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		if resp != nil {
			return nil, fmt.Errorf("dial %s: %w", wsURL, err)
		}
		return nil, fmt.Errorf("dial %s: %w", wsURL, err)
	}
	_ = protocols // currently unused; gorilla requires header/protocol management

	b.mu.Lock()
	b.conn = conn
	b.state = StateConnected
	b.mu.Unlock()
	return conn, nil
}

func (b *baseClient) close() error {
	b.mu.Lock()
	if b.state == StateClosing || b.state == StateDisconnected {
		b.mu.Unlock()
		return nil
	}
	b.state = StateClosing
	close(b.stopCh)
	conn := b.conn
	b.mu.Unlock()

	if conn != nil {
		b.writeMu.Lock()
		_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
		b.writeMu.Unlock()
		_ = conn.Close()
	}
	<-b.doneCh // wait for read/ping loops
	return nil
}

func (b *baseClient) startPingLoop() {
	b.mu.Lock()
	if b.pingTicker != nil {
		b.mu.Unlock()
		return
	}
	b.pingTicker = time.NewTicker(b.pingInterval)
	ticker := b.pingTicker
	b.mu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				// ignore panics during shutdown
			}
		}()

		for {
			select {
			case <-b.stopCh:
				ticker.Stop()
				return
			case <-ticker.C:
				// Polymarket expects a simple text payload: "PING"
				b.mu.Lock()
				conn := b.conn
				b.mu.Unlock()
				if conn == nil {
					continue
				}
				b.writeMu.Lock()
				_ = conn.WriteMessage(websocket.TextMessage, []byte("PING"))
				b.writeMu.Unlock()
			}
		}
	}()
}

func ensureEventTypeJSON(msg []byte) (string, bool) {
	// Fast path: only attempt JSON parse if it looks like JSON.
	if len(msg) < 2 || msg[0] != '{' {
		return "", false
	}
	type envelope struct {
		EventType string `json:"event_type"`
	}
	var env envelope
	if err := json.Unmarshal(msg, &env); err != nil {
		return "", false
	}
	if env.EventType == "" {
		return "", false
	}
	return env.EventType, true
}
