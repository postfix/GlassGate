package session

import (
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/persistence"
)

// TestLeakMatrixPersistenceReapsSnapshotLoop is the INV-04 gate for the v3.0
// persistence surface: across ALL SIX teardown triggers, a session with a Store
// configured + a periodic-snapshot goroutine running is torn down with the
// named `snapshotLoop` goroutine REAPED (count returns to 0) and the total
// goroutine count returning to baseline. Uses the fake launcher (no Chromium)
// for reliability; the matrix runs fast + deterministically.
//
// The snapshotLoop is s.ctx-bound; Manager.Close cancels s.ctx as its FIRST
// teardown step, so the goroutine must exit across every trigger — including
// the crash path (where the browser is dead but Close still runs). A leak
// here would accumulate one goroutine per persisted session for the process
// lifetime. The settleGoroutines/waitNumGoroutines/countSnapshotLoops/
// waitSnapshotLoops helpers are shared with persistence_lifecycle_test.go.
func TestLeakMatrixPersistenceReapsSnapshotLoop(t *testing.T) {
	for _, tc := range triggerCases {
		t.Run(tc.name, func(t *testing.T) {
			m := matrixManager(t, tc.configure)
			m.SetStore(persistence.NewMemStore())
			m.SetSnapshotInterval(10 * time.Millisecond) // fast enough to tick during life

			// Baseline: warm up the shared/sweeper machinery, then settle.
			warmup, _ := m.Create()
			m.Close(warmup.ID)
			waitSnapshotLoops(0, 2*time.Second)
			baseline := settleGoroutines()

			s, err := m.Create()
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			waitSnapshotLoops(1, 2*time.Second) // at least one snapshot tick fired
			if n := countSnapshotLoops(); n != 1 {
				t.Fatalf("expected 1 snapshotLoop while alive, got %d", n)
			}

			tc.fire(t, m, s)

			if tc.sweeperDriven {
				waitSnapshotLoops(0, 2*time.Second)
			} else {
				waitSnapshotLoops(0, time.Second)
			}
			if n := countSnapshotLoops(); n != 0 {
				t.Errorf("%s: snapshotLoop NOT reaped (%d alive) — persistence goroutine leak", tc.name, n)
			}
			if got := waitNumGoroutines(baseline+4, 2*time.Second); got > baseline+4 {
				t.Errorf("%s: goroutine count %d > baseline+%d (%d) — leak", tc.name, got, 4, baseline)
			}
			if n := len(m.List()); n != 0 {
				t.Errorf("%s: registry not empty after close: %d", tc.name, n)
			}
		})
	}
}

// TestSQLiteStoreCloseReleasesDBHandle proves the durable store's *sql.DB is
// closed (no open-connection leak) — a deterministic INV-04 check that does
// not need a live session. A leaked DB handle would block reuse / accumulate
// across server restarts. Asserted by reopening the same path after Close
// (a leaked/locked handle would fail).
func TestSQLiteStoreCloseReleasesDBHandle(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	path := t.TempDir() + "/persist.db"

	st, err := persistence.NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	// Reopen (a leaked handle would block this).
	st2, err := persistence.NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("reopen after close (handle leaked?): %v", err)
	}
	_ = st2.Close()
	// A third open confirms no lingering lock.
	st3, err := persistence.NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("third open (handle leaked?): %v", err)
	}
	_ = st3.Close()
}
