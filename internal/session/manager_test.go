package session

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/config"
)

// fakeLauncher stands in for browser.Launch so the registry lifecycle can be
// exercised without spawning a real Chromium. It reports the dirs it was asked
// for but touches neither disk nor process. The real launcher is exercised by
// the Chromium integration test.
func fakeLauncher(_ config.Config, profileDir, downloadDir string, _ *slog.Logger) (*browser.Launched, error) {
	return &browser.Launched{ProfileDir: profileDir, DownloadDir: downloadDir}, nil
}

func testManager(t *testing.T) *Manager {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	m := New(cfg, logger)
	m.SetLauncher(fakeLauncher)
	t.Cleanup(m.Shutdown)
	return m
}

// mustCreate creates a session, failing the test on a launch error.
func mustCreate(t *testing.T, m *Manager) *Session {
	t.Helper()
	s, err := m.Create()
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	return s
}

func TestCreateIDFormat(t *testing.T) {
	m := testManager(t)
	s := mustCreate(t, m)

	if !strings.HasPrefix(s.ID, "s_") {
		t.Fatalf("session ID %q missing s_ prefix", s.ID)
	}
	body := strings.TrimPrefix(s.ID, "s_")
	if len(body) != 26 {
		t.Errorf("ULID body %q length = %d, want 26", body, len(body))
	}
	if _, err := ulid.Parse(body); err != nil {
		t.Errorf("ULID body %q not a valid ULID: %v", body, err)
	}
	if s.Width != config.Defaults().Browser.DefaultWidth {
		t.Errorf("Width = %d, want default %d", s.Width, config.Defaults().Browser.DefaultWidth)
	}
	if s.CreatedAt.IsZero() || s.ExpiresAt.IsZero() {
		t.Error("timestamps not initialized")
	}
	if !s.ExpiresAt.After(s.CreatedAt) {
		t.Error("ExpiresAt should be after CreatedAt")
	}
}

func TestCreatePopulatesDirs(t *testing.T) {
	m := testManager(t)
	s := mustCreate(t, m)

	wantProfile := filepath.Join(m.cfg.Sessions.RootDir, s.ID, "profile")
	wantDownload := filepath.Join(m.cfg.Sessions.RootDir, s.ID, "downloads")
	if s.ProfileDir != wantProfile {
		t.Errorf("ProfileDir = %q, want %q", s.ProfileDir, wantProfile)
	}
	if s.DownloadDir != wantDownload {
		t.Errorf("DownloadDir = %q, want %q", s.DownloadDir, wantDownload)
	}
}

func TestCreateLaunchFailureDoesNotRegister(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	m := New(cfg, logger)
	t.Cleanup(m.Shutdown)
	// A launcher that "half-builds" (creates the dir) then fails, mimicking a
	// Chromium that dies during connect.
	m.SetLauncher(func(_ config.Config, profileDir, _ string, _ *slog.Logger) (*browser.Launched, error) {
		if err := os.MkdirAll(profileDir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		return nil, errors.New("boom")
	})

	s, err := m.Create()
	if err == nil {
		t.Fatal("Create should return an error when launch fails")
	}
	if s != nil {
		t.Errorf("Create returned a session %v on launch failure, want nil", s)
	}
	if got := len(m.List()); got != 0 {
		t.Errorf("List() = %d, want 0 (no half-session registered)", got)
	}
	// The partial session dir must be gone.
	if entries, _ := os.ReadDir(cfg.Sessions.RootDir); len(entries) != 0 {
		t.Errorf("session root has %d leftover entries, want 0", len(entries))
	}
}

func TestCreateUniqueness(t *testing.T) {
	m := testManager(t)
	const n = 2000
	seen := make(map[string]struct{}, n)
	for range n {
		id := mustCreate(t, m).ID
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate session ID minted: %q", id)
		}
		seen[id] = struct{}{}
	}
}

func TestGetAndClose(t *testing.T) {
	m := testManager(t)
	s := mustCreate(t, m)

	got, ok := m.Get(s.ID)
	if !ok || got != s {
		t.Fatalf("Get(%q) = (%v, %v), want the created session", s.ID, got, ok)
	}

	m.Close(s.ID)
	if !s.Closed.Load() {
		t.Error("session not marked Closed after Close")
	}
	if _, ok := m.Get(s.ID); ok {
		t.Error("session still present after Close")
	}

	// Idempotent: closing again (and closing unknown ids) must be safe no-ops.
	m.Close(s.ID)
	m.Close("s_unknown")
}

func TestAbsoluteTimeoutClosesSession(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Sessions.AbsoluteTimeout = config.Duration(30 * time.Millisecond)
	m := New(cfg, logger)
	m.SetLauncher(fakeLauncher)
	// Shorten the sweeper cadence so the absolute timeout is observed within
	// the test window (Phase 7: the sweeper, not a per-session AfterFunc, reaps).
	m.SetSweepInterval(20 * time.Millisecond)
	t.Cleanup(m.Shutdown)

	s := mustCreate(t, m)
	// Close flips Closed at its start but deregisters at its end; poll on removal
	// from the registry, the definitive "auto-closed" observable.
	deadline := time.After(2 * time.Second)
	for {
		if _, ok := m.Get(s.ID); !ok {
			break
		}
		select {
		case <-deadline:
			t.Fatal("absolute timeout did not auto-close the session")
		case <-time.After(5 * time.Millisecond):
		}
	}
	if !s.Closed.Load() {
		t.Error("auto-closed session not marked Closed")
	}
}

func TestConcurrentCreateClose(t *testing.T) {
	m := testManager(t)
	const workers = 32
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for range 50 {
				s, err := m.Create()
				if err != nil {
					t.Errorf("Create: %v", err)
					return
				}
				if _, ok := m.Get(s.ID); !ok {
					t.Errorf("session %q not found immediately after Create", s.ID)
				}
				m.Close(s.ID)
			}
		}()
	}
	wg.Wait()
	if got := len(m.List()); got != 0 {
		t.Errorf("List() = %d sessions, want 0 after all closed", got)
	}
}

// TestCloseInvokesWebRTCStopOnce proves Manager.Close invokes the recorded
// WebRTC stop exactly once, before the browser Stop (Phase 12 teardown order:
// cancel -> stopWebRTC -> stopStream -> stopDownloads -> launched.Stop), and that
// a second Close does not invoke it again (idempotent — stopWebRTC clears the
// hook and the session is deregistered).
func TestCloseInvokesWebRTCStopOnce(t *testing.T) {
	m := testManager(t)
	s := mustCreate(t, m)

	var (
		mu       sync.Mutex
		order    []string
		webrtcN  int
		browserN int
	)
	s.SetWebRTCStop(func() {
		mu.Lock()
		webrtcN++
		order = append(order, "webrtc")
		mu.Unlock()
	})
	// The Launched.SetStop test seam lets us observe the browser-teardown order
	// without a real Chromium (the fake launcher leaves stop unset -> no-op).
	s.launched.SetStop(func() error {
		mu.Lock()
		browserN++
		order = append(order, "browser")
		mu.Unlock()
		return nil
	})

	m.Close(s.ID)

	if webrtcN != 1 {
		t.Fatalf("webrtc stop invoked %d times, want 1", webrtcN)
	}
	if browserN != 1 {
		t.Fatalf("browser stop invoked %d times, want 1", browserN)
	}
	if len(order) < 2 || order[0] != "webrtc" || order[1] != "browser" {
		t.Errorf("teardown order = %v, want webrtc before browser", order)
	}

	// Idempotent: a second Close must not re-invoke the (cleared) stop.
	m.Close(s.ID)
	if webrtcN != 1 {
		t.Fatalf("webrtc stop invoked %d times after second Close, want still 1", webrtcN)
	}
}

// TestCloseNoWebRTCStopIsNoop proves a session that never negotiated WebRTC
// closes cleanly: stopWebRTC is a nil-safe no-op.
func TestCloseNoWebRTCStopIsNoop(t *testing.T) {
	m := testManager(t)
	s := mustCreate(t, m)
	// No SetWebRTCStop call: Close must not panic.
	m.Close(s.ID)
	if !s.Closed.Load() {
		t.Error("session not marked Closed after Close")
	}
	if _, ok := m.Get(s.ID); ok {
		t.Error("session still registered after Close")
	}
}
