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

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// fakeLaunched stands in for a real Chromium so transport tests never spawn a
// browser. It reports the dirs it was asked for and nothing else.
func fakeLaunch(_ config.Config, profileDir, downloadDir string, _ *slog.Logger) (*browser.Launched, error) {
	return &browser.Launched{ProfileDir: profileDir, DownloadDir: downloadDir}, nil
}

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return newTestServerWithConfig(t, config.Defaults())
}

// newTestServerWithConfig builds a test server from an explicit config so tests
// can exercise config-driven behavior (e.g. the UI connection-indicator toggle).
func newTestServerWithConfig(t *testing.T, cfg config.Config) *httptest.Server {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg.Sessions.RootDir = t.TempDir()
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(fakeLaunch)
	t.Cleanup(mgr.Shutdown)
	srv := New(cfg, mgr, logger)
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

	// The connect preamble is caps then status (XPORT-05 / SPEC §13.1): the caps
	// message is advertised first, the status message second.
	// Drain the caps message (advertised before status; asserted in detail by
	// TestCapsOnConnect).
	typ0, capsRaw, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read caps: %v", err)
	}
	if typ0 != websocket.MessageText {
		t.Errorf("caps message type = %v, want text", typ0)
	}
	var cm caps
	if err := json.Unmarshal(capsRaw, &cm); err != nil || cm.Type != "caps" {
		t.Fatalf("first connect message = %s, want a caps message (err=%v)", capsRaw, err)
	}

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

func TestDebugSessionsLists(t *testing.T) {
	ts := newTestServer(t)
	id := mintSession(t, ts)

	resp, err := http.Get(ts.URL + "/debug/sessions")
	if err != nil {
		t.Fatalf("GET /debug/sessions: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var list []struct {
		ID         string `json:"id"`
		ProfileDir string `json:"profile_dir"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(list) != 1 || list[0].ID != id {
		t.Fatalf("debug sessions = %+v, want one entry with id %q", list, id)
	}
	if !strings.HasSuffix(list[0].ProfileDir, id+"/profile") {
		t.Errorf("profile_dir = %q, want a path ending in %q/profile", list[0].ProfileDir, id)
	}
}

func TestDebugKillKnownThen404(t *testing.T) {
	ts := newTestServer(t)
	id := mintSession(t, ts)

	resp, err := http.Post(ts.URL+"/debug/kill/"+id, "", nil)
	if err != nil {
		t.Fatalf("POST /debug/kill: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["status"] != "killed" {
		t.Errorf("status = %q, want killed", body["status"])
	}

	// The session is gone: listing is empty and a second kill is 404.
	if list, err := http.Get(ts.URL + "/debug/sessions"); err == nil {
		defer list.Body.Close()
		var got []struct{}
		_ = json.NewDecoder(list.Body).Decode(&got)
		if len(got) != 0 {
			t.Errorf("debug sessions = %d entries after kill, want 0", len(got))
		}
	}
	resp2, err := http.Post(ts.URL+"/debug/kill/"+id, "", nil)
	if err != nil {
		t.Fatalf("second POST /debug/kill: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusNotFound {
		t.Errorf("second kill status = %d, want 404", resp2.StatusCode)
	}
}

func TestDebugKillUnknownIs404(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Post(ts.URL+"/debug/kill/s_does_not_exist", "", nil)
	if err != nil {
		t.Fatalf("POST /debug/kill: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestBrowserPageInjectsUIConfig(t *testing.T) {
	ts := newTestServer(t)
	id := mintSession(t, ts)
	body := browserBody(t, ts, id)
	if !strings.Contains(body, "window.__ggConfig") {
		t.Errorf("browser page missing window.__ggConfig; body:\n%s", body)
	}
	if !strings.Contains(body, `"showConnectionIndicator":true`) {
		t.Errorf("default page should inject showConnectionIndicator:true; body:\n%s", body)
	}
}

func TestBrowserPageHidesConnectionIndicatorWhenDisabled(t *testing.T) {
	cfg := config.Defaults()
	cfg.UI.ShowConnectionIndicator = false
	ts := newTestServerWithConfig(t, cfg)
	id := mintSession(t, ts)
	body := browserBody(t, ts, id)
	if !strings.Contains(body, `"showConnectionIndicator":false`) {
		t.Errorf("disabled config should inject showConnectionIndicator:false; body:\n%s", body)
	}
}

// browserBody fetches the rendered thin-client page for a session.
func browserBody(t *testing.T, ts *httptest.Server, id string) string {
	t.Helper()
	resp, err := http.Get(ts.URL + "/browser/" + id)
	if err != nil {
		t.Fatalf("GET /browser/%s: %v", id, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(data)
}
