package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// hangSeedProbeHTML overrides navigator.clipboard.writeText with a promise that
// NEVER resolves, so the PASTE-02 seed (browser.SeedClipboard's awaited writeText)
// would hang forever without a bound. It is the controllable stand-in for a heavy/
// misbehaving page (e.g. a login form) that wedged the read loop in UAT. __ready is
// set FIRST so the readiness probe fires regardless of the override.
const hangSeedProbeHTML = `<!doctype html><html><head><meta charset="utf-8"><script>
window.__ready = true;
try {
  navigator.clipboard.writeText = function(){ return new Promise(function(){ /* never resolves */ }); };
  window.__hangInstalled = true;
} catch (e) { window.__hangErr = String(e); }
</script></head><body>hang-seed-probe</body></html>`

// TestClipboardPasteBoundedWhenSeedHangs is the paste-freeze regression (the UAT
// bug: pasting into a login field wedged all navigation). ClipboardPaste seeds the
// page via an AWAITED navigator.clipboard.writeText; if that promise never
// resolves, an unbounded seed hangs the caller — and (pre-fix) it ran inline in the
// read loop, so a hung seed froze ALL input/nav. The fix (1) dispatches the paste
// off the read loop and (2) bounds the whole grant→seed→dispatch with
// clipboardPasteTimeout (5s). This asserts (2): against a page whose writeText never
// resolves, ClipboardPaste RETURNS bounded (does not hang forever).
func TestClipboardPasteBoundedWhenSeedHangs(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	probeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, hangSeedProbeHTML)
	}))
	t.Cleanup(probeSrv.Close)

	cfg := config.Defaults()
	cfg.Browser.Headless = true
	cfg.Browser.Isolation = "process" // clipboard effective only under process isolation
	cfg.Clipboard.Enabled = true
	cfg.Security.AllowPrivateTargets = true // loopback probe = secure context
	cfg.Server.StartURL = probeSrv.URL
	cfg.Streaming.Transport = "ws-base64"
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Sessions.AbsoluteTimeout = config.Duration(5 * time.Minute)
	requireChromium(t, cfg)

	mgr := session.New(cfg, logger)
	t.Cleanup(func() {
		for _, s := range mgr.List() {
			mgr.Close(s.ID)
		}
		mgr.Shutdown()
	})
	srv := New(cfg, mgr, logger)
	srv.pingInterval = 2 * time.Second
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// A connected client drives the kiosk navigation to the probe + keeps the write
	// pump unblocked (drain in the background). We still invoke ClipboardPaste
	// DIRECTLY (below) so we can time it — the WS is only here to load the page.
	c := dialRaw(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()
	_ = readCapsMsg(t, ctx, c)
	go drainWS(ctx, c)

	// Wait for the kiosk navigation to reach the hang-seed probe.
	deadline := time.Now().Add(40 * time.Second)
	for {
		res, evalErr := sess.Page.Eval(`() => !!window.__ready`)
		if evalErr == nil && res.Value.Bool() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("hang-seed probe never loaded")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Confirm the never-resolving writeText override actually took (else the seed
	// would not hang and the bound below would pass vacuously).
	if res, evalErr := sess.Page.Eval(`() => !!window.__hangInstalled`); evalErr != nil || !res.Value.Bool() {
		t.Fatalf("hang writeText override did not install (evalErr=%v) — test would be vacuous", evalErr)
	}

	// ClipboardPaste must RETURN (bounded by clipboardPasteTimeout=5s), not hang on
	// the never-resolving writeText. Generous ceilings absorb a busy host.
	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- sess.ClipboardPaste("bound-me") }()

	select {
	case <-done:
		el := time.Since(start)
		if el > 9*time.Second {
			t.Fatalf("ClipboardPaste returned after %s — far past the ~5s seed bound; the timeout is not enforced", el)
		}
		if el < 3*time.Second {
			t.Fatalf("ClipboardPaste returned after only %s — the seed did not actually hang, so the bound is unverified (vacuous)", el)
		}
		// A timeout error is expected + fine; the contract is "returns bounded, does
		// not hang forever", so we do not assert a specific error value.
	case <-time.After(15 * time.Second):
		t.Fatalf("ClipboardPaste hung >15s on a never-resolving writeText — the paste-freeze bound did not fire (regression)")
	}
}
