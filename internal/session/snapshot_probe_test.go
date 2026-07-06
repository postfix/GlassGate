package session

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/postfix/GlassGate/internal/browser"
)

// TestSnapshotLiveMultiOriginProbe empirically verifies whether
// browser.SnapshotLive (DOMStorage.getDOMStorageItems, no navigation) reads a
// NON-current origin's localStorage in an incognito context — the load-bearing
// assumption of the periodic snapshot (STATE-02). It navigates to origin A (sets
// localStorage a=1), then origin B (sets b=2), then snapshots [A,B] while on B.
func TestSnapshotLiveMultiOriginProbe(t *testing.T) {
	cfg := integrationConfig(t) // shared default
	cfg.Security.AllowPrivateTargets = true
	_, s := newSessionForNav(t, cfg)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	origin := func(key, val string) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "<html><head><title>x</title></head><body><script>localStorage.setItem('"+key+"','"+val+"');</script></body></html>")
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	a := origin("a", "1")
	b := origin("b", "2")

	s.Navigate(a.URL)
	s.Navigate(b.URL) // now on B; A is a non-current origin

	state, err := browser.SnapshotLive(s.Browser, s.Page, []string{a.URL, b.URL}, logger)
	if err != nil {
		t.Fatalf("SnapshotLive: %v", err)
	}
	// Always expect the current origin (B).
	if got := state.LocalStorage[b.URL]["b"]; got != "2" {
		t.Errorf("current-origin B localStorage b = %q, want 2 (full: %v)", got, state.LocalStorage)
	}
	// The probe question: is the NON-current origin (A) captured too?
	gotA := state.LocalStorage[a.URL]["a"]
	t.Logf("PROBE: non-current origin A localStorage a = %q (want 1 if DOMStorage reads non-current origins); full=%v", gotA, state.LocalStorage)
	if gotA != "1" {
		t.Logf("PROBE RESULT: DOMStorage did NOT return the non-current origin's localStorage — periodic snapshot covers cookies + current-origin localStorage only; teardown Capture (navigate-per-origin) covers all origins.")
	} else {
		t.Logf("PROBE RESULT: DOMStorage DID return the non-current origin's localStorage — periodic snapshot is full per-origin.")
	}
}
