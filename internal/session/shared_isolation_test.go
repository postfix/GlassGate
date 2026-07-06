package session

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/proto"
)

// browserContextCount returns the number of incognito browser contexts live on
// the shared Chromium connection (Target.getBrowserContexts counts only
// explicitly-created contexts, never the default one). Any session's browser
// handle shares the one connection, so either works as the probe.
func browserContextCount(t *testing.T, s *Session) int {
	t.Helper()
	res, err := proto.TargetGetBrowserContexts{}.Call(s.Browser)
	if err != nil {
		t.Fatalf("getBrowserContexts: %v", err)
	}
	return len(res.BrowserContextIDs)
}

// TestSharedIsolationContextsAndTeardown exercises the shared-browser default
// (browser.isolation="shared", Plan 15-01) against a real Chromium: N sessions
// share ONE process but get DISTINCT incognito contexts; closing a session
// disposes only its context (the process and other sessions survive); Shutdown
// kills the shared process leaving no orphans.
func TestSharedIsolationContextsAndTeardown(t *testing.T) {
	cfg := integrationConfig(t) // config default isolation = shared
	if cfg.Browser.Isolation != "shared" {
		t.Fatalf("expected default isolation shared, got %q", cfg.Browser.Isolation)
	}
	requireChromium(t, cfg)

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	m := New(cfg, logger)
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	s1, err := m.Create()
	if err != nil {
		t.Fatalf("create s1: %v", err)
	}
	s2, err := m.Create()
	if err != nil {
		t.Fatalf("create s2: %v", err)
	}

	// One shared process: both sessions report the same pid.
	pid := s1.launched.PID
	if s2.launched.PID != pid {
		t.Errorf("shared mode: sessions should share one pid, got %d and %d", pid, s2.launched.PID)
	}
	if !pidAlive(pid) {
		t.Fatalf("shared chromium pid %d not alive", pid)
	}

	// Distinct incognito contexts (the isolation boundary in shared mode).
	if s1.Browser.BrowserContextID == "" || s2.Browser.BrowserContextID == "" {
		t.Error("shared mode: each session must have a non-empty incognito BrowserContextID")
	}
	if s1.Browser.BrowserContextID == s2.Browser.BrowserContextID {
		t.Errorf("sessions share a browser context %q", s1.Browser.BrowserContextID)
	}

	// No per-session on-disk profile dir in shared mode.
	if s1.ProfileDir != "" {
		t.Errorf("shared mode: expected empty per-session profile dir, got %q", s1.ProfileDir)
	}

	// Two incognito contexts live.
	if n := browserContextCount(t, s1); n != 2 {
		t.Errorf("expected 2 live incognito contexts, got %d", n)
	}

	// Close s1: its context is disposed; the shared process survives; s2 works.
	m.Close(s1.ID)
	if !pidAlive(pid) {
		t.Errorf("shared mode: closing one session must NOT kill the shared process (pid %d)", pid)
	}
	if n := browserContextCount(t, s2); n != 1 {
		t.Errorf("after closing s1, expected 1 live incognito context, got %d", n)
	}
	if _, err := s2.Page.Info(); err != nil {
		t.Errorf("s2 page should still be usable after closing s1: %v", err)
	}

	// Close s2 too: the shared process still survives (killed only at Shutdown).
	m.Close(s2.ID)
	if !pidAlive(pid) {
		t.Errorf("shared process should survive until Shutdown (pid %d)", pid)
	}

	// Shutdown kills the shared process; no orphans reference the session root.
	m.Shutdown()
	deadline := time.Now().Add(10 * time.Second)
	for pidAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if pidAlive(pid) {
		t.Errorf("shared chromium pid %d still alive after Shutdown", pid)
	}
	if got := countProcsUnder(t, cfg.Sessions.RootDir); got != 0 {
		t.Errorf("%d processes still reference the session root after Shutdown, want 0", got)
	}
}
