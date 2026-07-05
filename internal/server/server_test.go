package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	mgr := session.New(config.Defaults(), logger)
	srv := New(config.Defaults(), mgr, logger)
	// Shorten WS timing so the ping path is exercised within the test window.
	srv.pingInterval = 20 * time.Millisecond
	srv.pingTimeout = time.Second
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

// mintSession creates a session via the JSON API and returns its id.
func mintSession(t *testing.T, ts *httptest.Server) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/session/new", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /session/new: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var body sessionNewResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return body.SessionID
}

func TestSessionNewJSON(t *testing.T) {
	ts := newTestServer(t)
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/session/new", nil)
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body sessionNewResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.HasPrefix(body.SessionID, "s_") {
		t.Errorf("session_id %q missing s_ prefix", body.SessionID)
	}
	if want := "/browser/" + body.SessionID; body.BrowserURL != want {
		t.Errorf("browser_url = %q, want %q", body.BrowserURL, want)
	}
}

func TestSessionNewRedirect(t *testing.T) {
	ts := newTestServer(t)
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get(ts.URL + "/session/new")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, "/browser/s_") {
		t.Errorf("Location = %q, want /browser/s_...", loc)
	}
}

func TestBrowserUnknownIs404(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Get(ts.URL + "/browser/s_does_not_exist")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestBrowserKnownServesClient(t *testing.T) {
	ts := newTestServer(t)
	id := mintSession(t, ts)
	resp, err := http.Get(ts.URL + "/browser/" + id)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	data, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(data), `id="viewport"`) {
		t.Errorf("browser page missing canvas viewport; body:\n%s", data)
	}
}

func TestWebSocketStatus(t *testing.T) {
	ts := newTestServer(t)
	id := mintSession(t, ts)

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/" + id
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	c, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()

	// The first frame on connect must be the status message (SPEC §13.1).
	typ, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	if typ != websocket.MessageText {
		t.Errorf("message type = %v, want text", typ)
	}
	var msg statusMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("unmarshal status: %v; raw=%s", err, data)
	}
	if msg.Type != "status" || msg.State != "connected" {
		t.Errorf("status = %+v, want {status connected}", msg)
	}

	// Exercise the pump's ping write concurrently with the server's read loop
	// under -race: keep reading (auto-pongs the server pings) while sending
	// client messages, then let a few ping intervals (20ms) elapse.
	readErr := make(chan error, 1)
	go func() {
		for {
			if _, _, err := c.Read(ctx); err != nil {
				readErr <- err
				return
			}
		}
	}()
	for range 5 {
		if err := c.Write(ctx, websocket.MessageText, []byte(`{"type":"noop"}`)); err != nil {
			t.Fatalf("client write: %v", err)
		}
	}
	time.Sleep(150 * time.Millisecond)

	_ = c.Close(websocket.StatusNormalClosure, "done")
	<-readErr
}
