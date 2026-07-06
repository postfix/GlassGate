package session

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/config"
)

// integrationConfig builds a headless, display-independent config rooted at a
// temp dir. It keeps the sandbox at its production default (on) and a large
// absolute timeout so the auto-close timer never fires mid-test.
func integrationConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Browser.Headless = true
	cfg.Sessions.AbsoluteTimeout = config.Duration(5 * time.Minute)
	return cfg
}

// requireChromium skips the test when the configured Chromium binary is absent.
func requireChromium(t *testing.T, cfg config.Config) {
	t.Helper()
	info, err := os.Stat(cfg.Browser.ChromiumPath)
	if err != nil || info.IsDir() {
		t.Skipf("chromium not available at %q; skipping browser integration test", cfg.Browser.ChromiumPath)
	}
}

// pidAlive reports whether a process with the given pid currently exists. On
// Linux, signal 0 probes without delivering: nil means alive, EPERM means alive
// but not ours, ESRCH means gone.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// countProcsUnder counts running processes whose command line references root —
// i.e. Chromium instances (and their children) launched with a --user-data-dir
// under the session root. Used as the orphan check: it must return to 0 after
// every session is closed.
func countProcsUnder(t *testing.T, root string) int {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatalf("read /proc: %v", err)
	}
	n := 0
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue // not a pid dir
		}
		data, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue // process vanished / not readable
		}
		if strings.Contains(string(data), root) {
			n++
		}
	}
	return n
}

func TestBrowserLaunchIsolationAndCleanup(t *testing.T) {
	cfg := integrationConfig(t)
	// This test asserts the process-per-session guarantees (distinct pids +
	// profile dirs, process dead after Close). Those hold only in "process"
	// isolation; the shared-browser default is covered by the shared-mode
	// isolation/wipe suite (Plan 15-03). Pin the mode explicitly.
	cfg.Browser.Isolation = "process"
	requireChromium(t, cfg)

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	m := New(cfg, logger) // real browser.Launch

	// Guarantee we never leak a browser even if an assertion fails midway.
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	// Two sessions must have live browsers, distinct profile dirs, and distinct
	// Chromium processes (SESS-02 isolation).
	s1, err := m.Create()
	if err != nil {
		t.Fatalf("Create s1: %v", err)
	}
	s2, err := m.Create()
	if err != nil {
		t.Fatalf("Create s2: %v", err)
	}

	if s1.Browser == nil || s1.Page == nil || s2.Browser == nil || s2.Page == nil {
		t.Fatal("sessions must carry live Rod browser + page handles")
	}
	if s1.ProfileDir == s2.ProfileDir {
		t.Errorf("sessions share a profile dir %q", s1.ProfileDir)
	}
	for _, dir := range []string{s1.ProfileDir, s1.DownloadDir, s2.ProfileDir, s2.DownloadDir} {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			t.Errorf("expected dir %q to exist: err=%v", dir, err)
		}
	}
	p1, p2 := s1.launched.PID, s2.launched.PID
	if p1 == p2 {
		t.Errorf("sessions share a Chromium pid %d", p1)
	}
	if !pidAlive(p1) || !pidAlive(p2) {
		t.Errorf("both Chromium processes should be alive: p1=%d(%v) p2=%d(%v)", p1, pidAlive(p1), p2, pidAlive(p2))
	}

	// Close s1: its process must die and its dirs must be deleted; s2 untouched.
	s1Dir := filepath.Join(cfg.Sessions.RootDir, s1.ID)
	m.Close(s1.ID)
	if pidAlive(p1) {
		t.Errorf("Chromium pid %d still alive after Close", p1)
	}
	if _, err := os.Stat(s1Dir); !os.IsNotExist(err) {
		t.Errorf("session dir %q not deleted after Close: err=%v", s1Dir, err)
	}
	if !pidAlive(p2) {
		t.Errorf("closing s1 must not kill s2 (pid %d)", p2)
	}

	m.Close(s2.ID)
	if pidAlive(p2) {
		t.Errorf("Chromium pid %d still alive after Close", p2)
	}

	// No Chromium under the session root should remain (orphan check).
	if got := countProcsUnder(t, cfg.Sessions.RootDir); got != 0 {
		t.Errorf("%d processes still reference the session root after closing all sessions, want 0", got)
	}
}

func TestBrowserCreateCloseCyclesNoOrphans(t *testing.T) {
	cfg := integrationConfig(t)
	// Process-per-session orphan check (pid dead + no lingering procs after
	// Close). Shared-mode context-dispose leak coverage is Plan 15-03.
	cfg.Browser.Isolation = "process"
	requireChromium(t, cfg)

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	m := New(cfg, logger)
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	baseline := countProcsUnder(t, cfg.Sessions.RootDir)

	const cycles = 3
	start := time.Now()
	for i := range cycles {
		s, err := m.Create()
		if err != nil {
			t.Fatalf("cycle %d Create: %v", i, err)
		}
		pid := s.launched.PID
		if !pidAlive(pid) {
			t.Fatalf("cycle %d: Chromium pid %d not alive after Create", i, pid)
		}
		m.Close(s.ID)
		if pidAlive(pid) {
			t.Errorf("cycle %d: Chromium pid %d still alive after Close", i, pid)
		}
		if got := countProcsUnder(t, cfg.Sessions.RootDir); got != baseline {
			t.Errorf("cycle %d: proc count under root = %d, want baseline %d", i, got, baseline)
		}
	}

	// Sanity: the cycles finished well within a bounded window (Kill sleeps ~1s
	// per close). If this ever regresses into a hang, -timeout is the backstop.
	if elapsed := time.Since(start); elapsed > 90*time.Second {
		t.Errorf("%d create/close cycles took %v, unexpectedly long", cycles, elapsed)
	}
	if got := len(m.List()); got != 0 {
		t.Errorf("registry not empty after cycles: %d", got)
	}
}
