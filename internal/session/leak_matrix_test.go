package session

import (
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/config"
)

// Phase 14 — leak matrix. The v2.0 WebRTC rework must not leak resources across
// ANY session-teardown trigger. The architecture makes this tractable: ALL six
// triggers converge on Manager.Close, which calls s.stopWebRTC() between the
// context cancel and the browser kill (manager.go teardown order:
// cancel -> stopWebRTC -> stopStream -> stopDownloads -> launched.Stop). So the
// matrix reduces to one behavioral fact proven per trigger: a session with a
// WebRTC engine attached (via SetWebRTCStop, the exact seam Phase 13's server
// wires when a Conn negotiates) has that engine released EXACTLY ONCE when the
// trigger fires — the engine's PeerConnection/encoder/RTCP goroutines and the
// concurrent-session cap slot are freed on every path, so no trigger leaks.
//
// Phase 12's TestConnCloseNoGoroutineLeak (internal/webrtc, cgo) proves the
// real webrtc.Conn.Close (the stopWebRTC target) leaves NumGoroutine near
// baseline and Gate().Live()==0 across many create/negotiate/close cycles; this
// file proves the six triggers each reach that release. Together they close the
// leak matrix: trigger -> Close -> stopWebRTC -> real Conn.Close -> no leak.

// matrixManager builds a fake-launcher Manager with the given config applied
// BEFORE New, so the sweeper goroutine (which reads m.cfg every tick) never
// races a post-New config mutation. The sweep cadence is short so sweeper-driven
// triggers (idle/absolute/grace) fire within the test window. Mirrors the
// race-free pattern of TestAbsoluteTimeoutClosesSession.
func matrixManager(t *testing.T, configure func(cfg *config.Config)) *Manager {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	if configure != nil {
		configure(&cfg)
	}
	m := New(cfg, logger)
	m.SetLauncher(fakeLauncher)
	m.SetSweepInterval(20 * time.Millisecond)
	t.Cleanup(m.Shutdown)
	return m
}

// triggerCase is one row of the teardown matrix. configure adjusts the manager
// config before the session is created (short timeouts for the sweeper cases).
// fire drives the trigger. sweeperDriven marks a trigger that closes the session
// asynchronously via the sweeper goroutine (poll for the release), versus one
// that closes synchronously inside fire (assert immediately).
type triggerCase struct {
	name          string
	configure     func(cfg *config.Config)
	fire          func(t *testing.T, m *Manager, s *Session)
	sweeperDriven bool
}

// hour keeps a timeout from firing within the sub-second test window, so each
// sweeper case isolates the ONE trigger it is exercising.
const hour = config.Duration(time.Hour)

var triggerCases = []triggerCase{
	{
		// Explicit close: the operator kill route (server routes.go DELETE ->
		// s.mgr.Close(id)). Synchronous.
		name: "explicit-close",
		fire: func(_ *testing.T, m *Manager, s *Session) { m.Close(s.ID) },
	},
	{
		// Client disconnect, no grace configured: the WS teardown's legacy
		// branch (server websocket.go: DisconnectGrace == 0 -> s.mgr.Close(id))
		// closes immediately when the socket drops. Synchronous.
		name: "client-disconnect-immediate",
		configure: func(cfg *config.Config) {
			cfg.Sessions.DisconnectGrace = 0
		},
		fire: func(_ *testing.T, m *Manager, s *Session) {
			// Models the socket dropping with no grace window: Close is the
			// immediate convergence point (websocket.go's else branch).
			m.Close(s.ID)
		},
	},
	{
		// Disconnect-grace expiry: a client disconnected with a grace window
		// (websocket.go arms SetGraceDeadline = now + DisconnectGrace); the
		// sweeper reaps the session once the deadline passes. Idle/absolute are
		// pinned to an hour so grace is the sole trigger. Sweeper-driven.
		name: "disconnect-grace-expiry",
		configure: func(cfg *config.Config) {
			cfg.Sessions.IdleTimeout = hour
			cfg.Sessions.AbsoluteTimeout = hour
		},
		fire: func(_ *testing.T, _ *Manager, s *Session) {
			// Arm grace already in the past: the next sweep tick closes it.
			s.SetGraceDeadline(time.Now().Add(-time.Millisecond))
		},
		sweeperDriven: true,
	},
	{
		// Idle timeout: no client activity for IdleTimeout; the sweeper reaps.
		// Absolute pinned to an hour so idle is the sole trigger. Sweeper-driven.
		name: "idle-timeout",
		configure: func(cfg *config.Config) {
			cfg.Sessions.IdleTimeout = config.Duration(40 * time.Millisecond)
			cfg.Sessions.AbsoluteTimeout = hour
		},
		fire: func(_ *testing.T, _ *Manager, _ *Session) {
			// Nothing to do — leaving the session untouched lets idle elapse.
		},
		sweeperDriven: true,
	},
	{
		// Absolute timeout: session lifetime exceeds AbsoluteTimeout regardless
		// of activity; the sweeper reaps. Idle pinned to an hour so absolute is
		// the sole trigger. Sweeper-driven.
		name: "absolute-timeout",
		configure: func(cfg *config.Config) {
			cfg.Sessions.IdleTimeout = hour
			cfg.Sessions.AbsoluteTimeout = config.Duration(40 * time.Millisecond)
		},
		fire:          func(_ *testing.T, _ *Manager, _ *Session) {},
		sweeperDriven: true,
	},
	{
		// Chromium crash: the browser process dies out from under the session.
		// There is no dedicated crash watcher in the codebase — a crash surfaces
		// through the SAME Manager.Close teardown (manager.go documents Close as
		// the crash convergence point). We model the crashed process by making
		// the browser Stop return an error (as killing an already-dead process
		// tree would), and prove stopWebRTC STILL fires exactly once: it runs
		// BEFORE launched.Stop in the teardown order, so a dead/erroring browser
		// never blocks the WebRTC engine release. Synchronous.
		name: "crash",
		fire: func(_ *testing.T, m *Manager, s *Session) {
			s.launched.SetStop(func() error {
				return errors.New("chromium process already exited (crash)")
			})
			m.Close(s.ID)
		},
	},
}

// TestAllTriggersReleaseWebRTC proves every session-teardown trigger releases
// the attached WebRTC engine exactly once via Manager.Close -> stopWebRTC. This
// is the Phase-14 leak matrix: a leak on ANY trigger (a path that skipped
// stopWebRTC, or invoked it twice) fails here.
func TestAllTriggersReleaseWebRTC(t *testing.T) {
	for _, tc := range triggerCases {
		t.Run(tc.name, func(t *testing.T) {
			m := matrixManager(t, tc.configure)
			s := mustCreate(t, m)

			// Attach a fake WebRTC stop — the seam Phase 13's server wires when a
			// Conn negotiates. Every Close -> stopWebRTC invocation increments it.
			var stops atomic.Int32
			s.SetWebRTCStop(func() { stops.Add(1) })

			tc.fire(t, m, s)

			if tc.sweeperDriven {
				// Deadline-poll (never a fixed sleep for correctness): wait for
				// the sweeper's Close to reach stopWebRTC, up to a generous 5s.
				deadline := time.Now().Add(5 * time.Second)
				for stops.Load() == 0 {
					if time.Now().After(deadline) {
						t.Fatalf("stopWebRTC not invoked within 5s (session closed=%v, live=%v)",
							s.Closed.Load(), func() bool { _, ok := m.Get(s.ID); return ok }())
					}
					time.Sleep(5 * time.Millisecond)
				}
			}

			// Behavior under test: the WebRTC engine was released exactly once.
			if got := stops.Load(); got != 1 {
				t.Fatalf("stopWebRTC fired %d times, want exactly 1", got)
			}

			// Exactly-once holds even if another teardown path races in: a second
			// Close is a no-op (Closed CAS already flipped, stop hook cleared).
			m.Close(s.ID)
			if got := stops.Load(); got != 1 {
				t.Fatalf("stopWebRTC fired %d times after a racing/second Close, want still 1", got)
			}

			// Close ran to completion: the session is deregistered on every
			// trigger. Poll briefly to absorb the sweeper case's async tail.
			deadline := time.Now().Add(time.Second)
			for {
				if _, ok := m.Get(s.ID); !ok {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("session %q still registered after %s teardown", s.ID, tc.name)
				}
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
}

// TestConcurrentTriggerReleasesWebRTCOnce proves the exactly-once release holds
// under a genuine race: many triggers (the explicit-close, sweeper, and crash
// paths all converge here in production) hammer Manager.Close on one session at
// once, and the attached WebRTC stop still fires exactly once. This is the
// -race defense for the convergence point behind the matrix above.
func TestConcurrentTriggerReleasesWebRTCOnce(t *testing.T) {
	m := matrixManager(t, nil)
	s := mustCreate(t, m)

	var stops atomic.Int32
	s.SetWebRTCStop(func() { stops.Add(1) })

	const racers = 16
	var wg sync.WaitGroup
	wg.Add(racers)
	for range racers {
		go func() {
			defer wg.Done()
			m.Close(s.ID) // only the CAS winner runs teardown; the rest no-op
		}()
	}
	wg.Wait()

	if got := stops.Load(); got != 1 {
		t.Fatalf("stopWebRTC fired %d times under %d concurrent triggers, want exactly 1", got, racers)
	}
	if _, ok := m.Get(s.ID); ok {
		t.Fatal("session still registered after concurrent teardown")
	}
}
