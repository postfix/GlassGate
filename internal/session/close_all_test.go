package session

import (
	"io"
	"log/slog"
	"testing"
)

// TestCloseAllClosesEverySession is the FIX-01 (D6.0-4) unit proof that CloseAll
// tears down EVERY live session (the method cmd/ssbp/main.go calls on exit so no
// per-session browser is orphaned). Fake launcher → deterministic, no Chromium,
// both build legs.
func TestCloseAllClosesEverySession(t *testing.T) {
	m := testManager(t)

	var sessions []*Session
	for range 3 {
		s, err := m.Create()
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		sessions = append(sessions, s)
	}
	if got := len(m.List()); got != 3 {
		t.Fatalf("want 3 live sessions before CloseAll, got %d", got)
	}

	if n := m.CloseAll(); n != 3 {
		t.Errorf("CloseAll() = %d, want 3 (closed every live session)", n)
	}
	if got := len(m.List()); got != 0 {
		t.Errorf("want 0 live sessions after CloseAll, got %d", got)
	}
	for _, s := range sessions {
		if !s.Closed.Load() {
			t.Errorf("session %s not marked Closed after CloseAll", s.ID)
		}
		if _, ok := m.Get(s.ID); ok {
			t.Errorf("session %s still registered after CloseAll", s.ID)
		}
	}

	// Idempotent: a second CloseAll finds nothing live and closes nothing.
	if n := m.CloseAll(); n != 0 {
		t.Errorf("second CloseAll() = %d, want 0 (idempotent — no sessions left)", n)
	}
}

// TestCloseAllReapsProcessSessionsBrowser is the FIX-01 literal "process-count
// check" (SC3): under --isolation process each session owns a DEDICATED Chromium
// process; CloseAll on exit must reap them ALL so none is orphaned. Real Chromium,
// serial (no t.Parallel), reuses pidAlive/countProcsUnder from the integration
// suite. requireChromium skips when the binary is absent.
func TestCloseAllReapsProcessSessionsBrowser(t *testing.T) {
	cfg := integrationConfig(t)
	cfg.Browser.Isolation = "process" // per-session dedicated process (the orphan-risk mode)
	requireChromium(t, cfg)

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	m := New(cfg, logger) // real browser.Launch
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
	p1, p2 := s1.launched.PID, s2.launched.PID
	if !pidAlive(p1) || !pidAlive(p2) {
		t.Fatalf("both Chromium processes should be alive before CloseAll: p1=%d(%v) p2=%d(%v)",
			p1, pidAlive(p1), p2, pidAlive(p2))
	}

	if n := m.CloseAll(); n != 2 {
		t.Errorf("CloseAll() = %d, want 2", n)
	}
	if pidAlive(p1) {
		t.Errorf("Chromium pid %d still alive after CloseAll (orphaned process)", p1)
	}
	if pidAlive(p2) {
		t.Errorf("Chromium pid %d still alive after CloseAll (orphaned process)", p2)
	}
	if got := countProcsUnder(t, cfg.Sessions.RootDir); got != 0 {
		t.Errorf("countProcsUnder = %d after CloseAll, want 0 (no orphaned Chromium under the session root)", got)
	}
	if got := len(m.List()); got != 0 {
		t.Errorf("want 0 live sessions after CloseAll, got %d", got)
	}
}
