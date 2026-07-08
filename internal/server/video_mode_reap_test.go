package server

import (
	"bytes"
	"context"
	"runtime"
	"testing"
	"time"
)

// TestVideoModeDetectorGoroutineReaped (INV-06, Phase 26) is the tile analog of
// Phase-12's Conn.Close reap proof. The per-session adaptive video-mode detector
// (startVideoModeDetector — started ONLY for a forced-tile session with WebRTC on:
// websocket.go "if tileSink != nil && s.cfg.WebRTC.Enabled") runs ONE goroutine
// (videoModeDriver.run) bound to the WS-connection context, which is a CHILD of
// sess.Context() (websocket.go: "ctx, cancel := context.WithCancel(sess.Context())").
// It MUST exit when that context is cancelled. This starts+cancels the detector many
// times and asserts NumGoroutine returns to baseline and NO videoModeDriver.run frame
// remains in a full stack dump — a leaked detector goroutine fails both checks.
//
// Six-trigger convergence (the INV-06 matrix). All six teardown triggers converge on
// Manager.Close, which cancels sess.Context() (internal/session leak_matrix_test.go:
// triggerCases + TestAllTriggersReleaseWebRTC — explicit-close, client-disconnect-
// immediate, disconnect-grace-expiry, idle-timeout, absolute-timeout, crash). Because
// the detector ctx is a CHILD of sess.Context(), that single cancel reaps the detector
// on EVERY trigger — the per-trigger reap follows from this focused proof + the
// convergence, exactly as v2.0 closed the WebRTC leak matrix (unit reap-proof +
// six-trigger convergence). The tile Sink's own bounded resources are proven by
// internal/tile: TestDedupCacheBoundedViaSink (dedup cache <= dedupCap) and
// TestForceKeyframeResetsBaseline / TestSinkPeriodicRefreshCadence (diff baseline nil
// on a fresh attach + reset on ForceKeyframe / periodic refresh). Chromium-process +
// DB-handle reclamation across the tile path: internal/session
// TestTileSessionChromiumReclamation (real browser) + the v2/v3 matrices.
//
// cgo-free: the reap goroutine only samples fps/area and selects on ctx (no WebRTC
// path is taken — fps/area stay 0, so onEnter never fires), so this runs in BOTH
// build legs. -race is applied in the cgo leg.
func TestVideoModeDetectorGoroutineReaped(t *testing.T) {
	srv, sess := newTileVideoServer(t)
	tileSink := srv.newTileSink(sess)
	sess.SetSink(tileSink)
	sig := newWebRTCSignaler(srv, sess)

	runtime.GC()
	base := runtime.NumGoroutine()

	const cycles = 25
	for range cycles {
		ctx, cancel := context.WithCancel(context.Background())
		srv.startVideoModeDetector(ctx, sess, sig, tileSink.RecentChangedAreaFraction)
		cancel()
	}

	// Poll (never a fixed sleep) until goroutines return to baseline: each detector
	// goroutine exits on its ctx cancel. A leak never settles and fails at the deadline.
	deadline := time.Now().Add(5 * time.Second)
	for {
		runtime.GC()
		if runtime.NumGoroutine() <= base {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("goroutines did not return to baseline after %d detector start/cancel cycles: base=%d now=%d",
				cycles, base, runtime.NumGoroutine())
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Stack-frame scan: no videoModeDriver.run goroutine remains alive after cancel.
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	if bytes.Contains(buf, []byte("videoModeDriver).run")) {
		t.Fatalf("a videoModeDriver.run goroutine is still alive after ctx cancel:\n%s", buf)
	}
}
