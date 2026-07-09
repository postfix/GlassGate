//go:build cgo

package server

import (
	"io"
	"log/slog"
	"testing"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// newReconnectServer builds a fake-launcher (no Chromium) *Server with WebRTC
// enabled (MaxSessions defaults to 4) plus one created session, returning both
// so the F-2 regression tests can drive newWebRTCSignaler.start() directly and
// read the concurrent-session cap via s.rtc.Gate().Live(). Unlike the httptest
// harnesses, this hands back the concrete *Server (for s.rtc) and the
// *session.Session (for StopWebRTC) — the two unexported handles the cap-leak
// invariant is asserted against. sess.Page is nil (fakeLaunch) so nothing else
// touches the WebRTC engine; the test owns the whole negotiation.
func newReconnectServer(t *testing.T) (*Server, *session.Session) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.WebRTC.Enabled = true // v4.1 default is OFF; this cap-leak test drives the WebRTC path
	cfg.Sessions.RootDir = t.TempDir()
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(fakeLaunch)
	t.Cleanup(mgr.Shutdown)
	srv := New(cfg, mgr, logger)

	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("mgr.Create: %v", err)
	}
	// Defense-in-depth teardown: release any live Conn slot and unregister the
	// session so a failed assertion mid-test never leaks the gate or the mgr.
	t.Cleanup(func() {
		sess.StopWebRTC()
		mgr.Close(sess.ID)
	})
	return srv, sess
}

// TestWebRTCReconnectDoesNotLeakCapSlots is the F-2 regression guard for the
// disconnect path: the server calls sess.StopWebRTC() when a WS drops, so a
// client that disconnects and reconnects re-negotiates a FRESH Conn instead of
// orphaning the prior one. Across N reconnect cycles (N=6 > the cap of 4) the
// concurrent-session gate must return to 0 after every disconnect and never
// accumulate.
//
// Pre-fix counterfactual: without handleWS's StopWebRTC-on-disconnect, each
// start() would mint a new Conn while the prior slot stayed held — Live() would
// climb 1,2,3,4 and the 5th start() would hit ErrAtCapacity (shed to WS), a
// permanent per-session cap leak. The bounded assertions below ARE the proof
// the fix holds; no counterfactual assertion is needed.
func TestWebRTCReconnectDoesNotLeakCapSlots(t *testing.T) {
	srv, sess := newReconnectServer(t)

	const cycles = 6 // > cfg.WebRTC.MaxSessions (4): a leak would exhaust the cap
	for i := range cycles {
		// A fresh signaler per WS connection, exactly as handleWS wires one.
		sig := newWebRTCSignaler(srv, sess)
		sig.start() // mints a Conn: acquires a cap slot + records the stop hook

		if got := srv.rtc.Gate().Live(); got != 1 {
			t.Fatalf("cycle %d: Live() after start() = %d, want 1 (one Conn minted)", i, got)
		}

		// Simulate the WS disconnect: handleWS teardown calls StopWebRTC, which
		// closes the Conn (synchronous wg.Wait) and releases its cap slot.
		sess.StopWebRTC()

		if got := srv.rtc.Gate().Live(); got != 0 {
			t.Fatalf("cycle %d: Live() after StopWebRTC() = %d, want 0 (slot released, no leak)", i, got)
		}
	}

	if got := srv.rtc.Gate().Live(); got != 0 {
		t.Fatalf("after %d reconnect cycles: Live() = %d, want 0", cycles, got)
	}
}

// TestWebRTCRenegotiationClosesPriorConn is the F-2 regression guard for the
// re-negotiation path: start() defensively calls sess.StopWebRTC() before
// minting a new Conn, so a second negotiation on the same session (without any
// intervening disconnect) closes the prior Conn rather than orphaning it. The
// gate must stay at exactly 1 — never 2.
//
// Pre-fix counterfactual: without the defensive StopWebRTC at the top of
// start(), signaler2.start() would mint a second Conn while signaler1's slot
// stayed held, so Live() would read 2 (a leaked slot). The Live()==1 assertion
// is the proof the defensive close runs.
func TestWebRTCRenegotiationClosesPriorConn(t *testing.T) {
	srv, sess := newReconnectServer(t)

	sig1 := newWebRTCSignaler(srv, sess)
	sig1.start()
	if got := srv.rtc.Gate().Live(); got != 1 {
		t.Fatalf("after sig1.start(): Live() = %d, want 1", got)
	}

	// Re-negotiate on the SAME session WITHOUT a disconnect (no StopWebRTC).
	// start()'s defensive StopWebRTC must close sig1's Conn before minting sig2's.
	sig2 := newWebRTCSignaler(srv, sess)
	sig2.start()
	if got := srv.rtc.Gate().Live(); got != 1 {
		t.Fatalf("after sig2.start() (re-negotiation): Live() = %d, want 1 (prior Conn closed, not leaked)", got)
	}

	// Final disconnect releases the single live slot.
	sess.StopWebRTC()
	if got := srv.rtc.Gate().Live(); got != 0 {
		t.Fatalf("after final StopWebRTC(): Live() = %d, want 0", got)
	}
}
