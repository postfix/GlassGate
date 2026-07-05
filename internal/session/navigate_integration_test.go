package session

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/postfix/GlassGate/internal/config"
)

// drainAll non-blockingly drains every message currently queued in the session
// mailbox. Session.Navigate is synchronous, so by the time it returns all of its
// events are already enqueued (mailbox capacity 16 > the ~4 it emits, no drops).
func drainAll(s *Session) []map[string]any {
	out := s.Outbound()
	var got []map[string]any
	for {
		select {
		case data := <-out:
			var m map[string]any
			_ = json.Unmarshal(data, &m)
			got = append(got, m)
		default:
			return got
		}
	}
}

func newSessionForNav(t *testing.T, cfg config.Config) (*Manager, *Session) {
	t.Helper()
	requireChromium(t, cfg)
	m := New(cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})
	s, err := m.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	return m, s
}

// With allow_private_targets=true a navigation to a loopback test server
// succeeds and the session emits status(navigating) -> url -> title -> status(ready).
func TestSessionNavigateEmitsEvents(t *testing.T) {
	cfg := integrationConfig(t)
	cfg.Security.AllowPrivateTargets = true
	_, s := newSessionForNav(t, cfg)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<html><head><title>HELLO</title></head><body>hi</body></html>")
	}))
	defer srv.Close()

	s.Navigate(srv.URL)
	msgs := drainAll(s)

	var sawNavigating, sawReady, sawTitle, sawURL bool
	for _, m := range msgs {
		switch m["type"] {
		case "status":
			switch m["state"] {
			case "navigating":
				sawNavigating = true
			case "ready":
				sawReady = true
			case "error":
				t.Errorf("unexpected status:error: %v", m)
			}
		case "title":
			if strings.Contains(toString(m["title"]), "HELLO") {
				sawTitle = true
			}
		case "url":
			if strings.Contains(toString(m["url"]), mustHost(t, srv.URL)) {
				sawURL = true
			}
		case "navigation_error":
			t.Errorf("unexpected navigation_error: %v", m)
		}
	}
	if !sawNavigating || !sawURL || !sawTitle || !sawReady {
		t.Errorf("missing expected events (navigating=%v url=%v title=%v ready=%v): %v",
			sawNavigating, sawURL, sawTitle, sawReady, msgs)
	}
}

// With allow_private_targets=false a navigation to a loopback target is rejected
// by the session pre-check: it emits navigation_error + status:error, no title,
// and the target server is never contacted.
func TestSessionNavigateBlockedEmitsError(t *testing.T) {
	cfg := integrationConfig(t) // allow_private_targets defaults false
	_, s := newSessionForNav(t, cfg)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "<html><head><title>SECRET</title></head><body>x</body></html>")
	}))
	defer srv.Close()

	s.Navigate(srv.URL)
	msgs := drainAll(s)

	var sawNavError, sawStatusError, sawTitle bool
	for _, m := range msgs {
		switch m["type"] {
		case "navigation_error":
			if strings.Contains(toString(m["error"]), "blocked") {
				sawNavError = true
			}
		case "status":
			if m["state"] == "error" {
				sawStatusError = true
			}
		case "title":
			sawTitle = true
		}
	}
	if !sawNavError {
		t.Errorf("expected a navigation_error mentioning 'blocked': %v", msgs)
	}
	if !sawStatusError {
		t.Errorf("expected status:error: %v", msgs)
	}
	if sawTitle {
		t.Errorf("must not emit a title for a blocked navigation: %v", msgs)
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("blocked loopback target was contacted %d times; pre-check failed", got)
	}
}

func toString(v any) string {
	s, _ := v.(string)
	return s
}

func mustHost(t *testing.T, rawURL string) string {
	t.Helper()
	// srv.URL is http://127.0.0.1:PORT — return "127.0.0.1:PORT".
	return strings.TrimPrefix(rawURL, "http://")
}
