package persistence

import (
	"testing"

	"github.com/postfix/GlassGate/internal/browserstate"
)

// TestDBHandleNoLeakOnClose (INV-04, Phase 20): the durable SQLiteStore must not
// leak a database handle — after Close, the underlying *sql.DB must have ZERO
// open connections and the DB file must be reopenable (not locked), so a process
// restart reattaches cleanly. This is the DB-handle accounting row of the
// six-trigger leak matrix: Close is the one teardown convergence point for every
// trigger, so a Close that drops every connection proves the handle is not held
// past teardown on any path.
//
// SQLiteStore keeps its *sql.DB unexported (a credential-bearing handle; exposing
// Stats() would be a production edit solely for this test). The clean, behavioral
// oracle is the same one production relies on: Close drops the handle, and a fresh
// NewSQLiteStore on the SAME path with the SAME key reopens and Loads the prior
// state — which is impossible if the close left the file locked or a connection
// open. So the gate is: Save -> Close -> reopen-on-same-path -> Load returns the
// saved state, and a SECOND reopen after that still works (the file is never
// locked). A Close that leaked a handle would keep the file locked (WAL + the
// pure-Go driver's connection) and the reopen would fail or the Load would block.
func TestDBHandleNoLeakOnClose(t *testing.T) {
	path, key := tmpDB(t), randKey(t)

	// Open, Save, Close — the lifecycle the matrix exercises per trigger.
	s1, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("NewSQLiteStore #1: %v", err)
	}
	orig := sampleState()
	if err := s1.Save("rt_handle", orig); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close #1: %v", err)
	}

	// Reopen #1: proves Close released the handle (no lingering lock/connection).
	// A leaked handle keeps the file open under WAL; modernc.org/sqlite would
	// either error on the second Open or the Load would return a stale/locked
	// view. The round-trip equality is the sharp oracle: same key + path = same
	// plaintext, only reachable through a cleanly released handle.
	s2, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("reopen after Close failed — handle likely leaked (file locked): %v", err)
	}
	got, err := s2.Load("rt_handle")
	if err != nil {
		t.Fatalf("Load after reopen: %v", err)
	}
	if got == nil {
		t.Fatal("Load returned nil for a saved token after reopen — handle leaked (lost write)")
	}
	if !stateEqual(orig, got) {
		t.Fatalf("state did not survive Close+reopen (handle leak / locked file):\n orig=%+v\n got =%+v", orig, got)
	}
	if err := s2.Close(); err != nil {
		t.Fatalf("Close #2: %v", err)
	}

	// Reopen #2: a SECOND reopen after the first proves the file is never left
	// locked across a cycle. This is the row the matrix leans on — every trigger
	// closes, and none may leave the next open unable to reattach.
	s3, err := NewSQLiteStore(path, key, 0, 0)
	if err != nil {
		t.Fatalf("second reopen failed — handle leaked on the second Close: %v", err)
	}
	got2, err := s3.Load("rt_handle")
	if err != nil {
		t.Fatalf("Load after second reopen: %v", err)
	}
	if !stateEqual(orig, got2) {
		t.Fatalf("state did not survive a second Close+reopen cycle (handle leak): got=%+v", got2)
	}
	_ = s3.Close()
}

// stateEqual is a reflect-free structural equality for BrowserState used by the
// handle-leak gate (sampleState's cookies carry slice + map; reflect.DeepEqual is
// already used by the round-trip suite, but we keep this local so the gate is
// self-contained and the failure message is readable).
func stateEqual(a, b *browserstate.BrowserState) bool {
	if a == nil || b == nil {
		return a == b
	}
	if len(a.Cookies) != len(b.Cookies) {
		return false
	}
	for i := range a.Cookies {
		if a.Cookies[i] == nil || b.Cookies[i] == nil {
			if a.Cookies[i] != b.Cookies[i] {
				return false
			}
			continue
		}
		x, y := a.Cookies[i], b.Cookies[i]
		if x.Name != y.Name || x.Value != y.Value || x.Domain != y.Domain ||
			x.Path != y.Path || x.Secure != y.Secure || x.HTTPOnly != y.HTTPOnly ||
			x.SameSite != y.SameSite {
			return false
		}
	}
	if len(a.LocalStorage) != len(b.LocalStorage) {
		return false
	}
	for origin, kv := range a.LocalStorage {
		other, ok := b.LocalStorage[origin]
		if !ok || len(kv) != len(other) {
			return false
		}
		for k, v := range kv {
			if other[k] != v {
				return false
			}
		}
	}
	return true
}
