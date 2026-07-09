package session

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// leak_matrix_clipboard_test.go is the Phase-30 INV-07 / folded MINOR-1 leak-matrix
// EXTENSION for the v5.0 clipboard channel: it proves the COPY-01 copy-hook
// goroutine — go-rod's page.Expose "Runtime.bindingCalled" pump + the injected
// new-document script — is REAPED across every session-teardown trigger.
//
// The copy hook is installed in Manager.Create (only when clipboard is effective)
// and its teardown is recorded via SetCopyHookStop; Manager.Close invokes it
// between the context cancel and the browser kill (the same teardown the WebRTC
// leak matrix exercises). This file names that goroutine in the matrix by mirroring
// TestAllTriggersReleaseWebRTC exactly, with a counter injected via SetCopyHookStop:
// every trigger -> Close -> copyHookStop fires exactly once. Together with the
// real-browser copy E2E (which installs the actual hook), this closes the v5.0 leak
// matrix: trigger -> Close -> copyHookStop -> binding + script + pump goroutine gone.

// TestAllTriggersReleaseCopyHook proves every session-teardown trigger releases the
// COPY-01 copy hook exactly once via Manager.Close -> copyHookStop. This is the
// Phase-30 leak-matrix row for the clipboard channel: a leak on ANY trigger (a path
// that skipped copyHookStop, or invoked it twice) fails here.
func TestAllTriggersReleaseCopyHook(t *testing.T) {
	for _, tc := range triggerCases {
		t.Run(tc.name, func(t *testing.T) {
			m := matrixManager(t, tc.configure)
			s := mustCreate(t, m)

			// Inject a fake copy-hook stop — the seam Manager.Create records when it
			// installs the COPY-01 hook (only under process isolation in production).
			// Every Close -> copyHookStop invocation increments it.
			var stops atomic.Int32
			s.SetCopyHookStop(func() error { stops.Add(1); return nil })

			tc.fire(t, m, s)

			if tc.sweeperDriven {
				deadline := time.Now().Add(5 * time.Second)
				for stops.Load() == 0 {
					if time.Now().After(deadline) {
						t.Fatalf("copyHookStop not invoked within 5s (session closed=%v, live=%v)",
							s.Closed.Load(), func() bool { _, ok := m.Get(s.ID); return ok }())
					}
					time.Sleep(5 * time.Millisecond)
				}
			}

			// Behavior under test: the copy hook was released exactly once.
			if got := stops.Load(); got != 1 {
				t.Fatalf("copyHookStop fired %d times, want exactly 1", got)
			}

			// Exactly-once holds under a racing second Close (the Closed CAS already
			// flipped + the stop hook is cleared after the first invocation).
			m.Close(s.ID)
			if got := stops.Load(); got != 1 {
				t.Fatalf("copyHookStop fired %d times after a racing/second Close, want still 1", got)
			}

			// Close ran to completion: the session is deregistered on every trigger.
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

// TestConcurrentTriggerReleasesCopyHookOnce proves the exactly-once copy-hook
// release holds under a genuine race: many triggers hammer Manager.Close on one
// session at once, and copyHookStop still fires exactly once. The -race defense for
// the convergence point behind the matrix above.
func TestConcurrentTriggerReleasesCopyHookOnce(t *testing.T) {
	m := matrixManager(t, nil)
	s := mustCreate(t, m)

	var stops atomic.Int32
	s.SetCopyHookStop(func() error { stops.Add(1); return nil })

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
		t.Fatalf("copyHookStop fired %d times under %d concurrent triggers, want exactly 1", got, racers)
	}
	if _, ok := m.Get(s.ID); ok {
		t.Fatal("session still registered after concurrent teardown")
	}
}
