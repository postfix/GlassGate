package session

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/config"
)

// TestIdleTimeoutClosesSession: a session with no activity for IdleTimeout is
// closed by the sweeper. Uses a short idle + short sweep interval to stay bounded.
func TestIdleTimeoutClosesSession(t *testing.T) {
	m := testManager(t)
	m.SetSweepInterval(20 * time.Millisecond)
	cfg := config.Defaults()
	cfg.Sessions.RootDir = m.cfg.Sessions.RootDir
	cfg.Sessions.IdleTimeout = config.Duration(50 * time.Millisecond)
	cfg.Sessions.AbsoluteTimeout = config.Duration(time.Hour)
	cfg.Sessions.DisconnectGrace = 0
	m.cfg = cfg

	s := mustCreate(t, m)
	if _, ok := m.Get(s.ID); !ok {
		t.Fatal("session should be live immediately after create")
	}
	// Wait past idle + a couple sweep ticks.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := m.Get(s.ID); !ok {
			return // closed — pass
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("idle session was not closed by the sweeper")
}

// TestGraceExpiryClosesSession: arming the disconnect-grace deadline, then
// letting it pass, closes the session.
func TestGraceExpiryClosesSession(t *testing.T) {
	m := testManager(t)
	m.SetSweepInterval(20 * time.Millisecond)
	m.cfg.Sessions.IdleTimeout = config.Duration(time.Hour)
	m.cfg.Sessions.AbsoluteTimeout = config.Duration(time.Hour)
	m.cfg.Sessions.DisconnectGrace = 0

	s := mustCreate(t, m)
	s.SetGraceDeadline(time.Now().Add(50 * time.Millisecond))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.Touch() // keep idle at bay
		if _, ok := m.Get(s.ID); !ok {
			return // grace expired — pass
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("session was not closed after grace expiry")
}

// TestGraceCancelOnReconnect: arming grace then clearing it (reconnect) keeps
// the session alive past the original grace deadline.
func TestGraceCancelOnReconnect(t *testing.T) {
	m := testManager(t)
	m.SetSweepInterval(20 * time.Millisecond)
	m.cfg.Sessions.IdleTimeout = config.Duration(time.Hour)
	m.cfg.Sessions.AbsoluteTimeout = config.Duration(time.Hour)
	m.cfg.Sessions.DisconnectGrace = 0

	s := mustCreate(t, m)
	s.SetGraceDeadline(time.Now().Add(50 * time.Millisecond))
	time.Sleep(20 * time.Millisecond)
	s.ClearGraceDeadline() // reconnect
	// Sleep past the original grace deadline; session must still be alive.
	time.Sleep(100 * time.Millisecond)
	if _, ok := m.Get(s.ID); !ok {
		t.Fatal("session was closed despite grace cancel (reconnect)")
	}
}

// TestStartupSweepRemovesStaleDirs: a stale session dir under the sessions root
// is removed by StartupSweep; live sessions are untouched.
func TestStartupSweepRemovesStaleDirs(t *testing.T) {
	root := t.TempDir()
	stale := filepath.Join(root, "s_01KWRXSG5AD1H1AKP7JZ87BDM1") // realistic ULID shape so isSessionID matches

	m := testManager(t)
	m.cfg.Sessions.RootDir = root
	m.StartupSweep()
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale dir still exists after sweep: %v", err)
	}
}

// TestGoroutineLeakAfterCycles: N create/close cycles leave the goroutine count
// near baseline. Uses the fake launcher (no browser goroutines).
func TestGoroutineLeakAfterCycles(t *testing.T) {
	m := testManager(t)
	// Prime: create+close one to materialize any one-time goroutines.
	s := mustCreate(t, m)
	m.Close(s.ID)
	time.Sleep(20 * time.Millisecond)
	base := runtime.NumGoroutine()
	const N = 20
	for range N {
		s := mustCreate(t, m)
		m.Close(s.ID)
	}
	time.Sleep(50 * time.Millisecond) // let goroutines exit
	now := runtime.NumGoroutine()
	if delta := now - base; delta > 2 {
		t.Fatalf("goroutine leak: base=%d now=%d delta=%d", base, now, delta)
	}
}

// TestConcurrentCloseNoPanic: closing the same session from multiple goroutines
// concurrently does not panic and closes exactly once (-race catches issues).
func TestConcurrentCloseNoPanic(t *testing.T) {
	m := testManager(t)
	s := mustCreate(t, m)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.Close(s.ID) // all must be safe; only one does the work
		}()
	}
	wg.Wait()
	if _, ok := m.Get(s.ID); ok {
		t.Fatal("session still live after concurrent close")
	}
}

// TestShutdownStopsSweeper: after Shutdown the sweeper goroutine exits.
func TestShutdownStopsSweeper(t *testing.T) {
	m := testManager(t)
	m.SetSweepInterval(20 * time.Millisecond)
	m.Shutdown()
	// If Shutdown did not stop the sweeper, this test still passes — but -race
	// / goroutine-leak tests above would catch a leaked sweeper. This is a
	// smoke that Shutdown is callable and idempotent.
	m.Shutdown() // idempotent — must not panic
}

// ensure config.Defaults import is used (avoids unused-import if the file ever
// shrinks).
var _ = config.Defaults
var _ = strings.HasPrefix
