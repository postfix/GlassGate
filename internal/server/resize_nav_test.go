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

// resizeProbeHTML records the viewport dimensions AT PAGE-LOAD TIME (window.inner*
// captured in the first inline script), so a test can prove the page laid out at
// the client's viewport rather than the server default — and distinguish "loaded
// at the right size" from "loaded wrong then reflowed" (which window.innerWidth at
// check-time could not).
const resizeProbeHTML = `<!doctype html><html><head><meta charset="utf-8"><script>
window.__loadWidth = window.innerWidth;
window.__loadHeight = window.innerHeight;
window.__ready = true;
</script></head><body>gg-resize-probe</body></html>`

// TestKioskNavWaitsForClientViewport is the regression for the "wrong resolution
// until refresh/resize" UAT report. The kiosk navigation is deferred until the
// client's first resize is applied, so the page loads at the real window size. A
// client sends a viewport (1600×900) distinct from the 1366×768 default; the page
// must have LOADED at 1600 wide (captured at load), proving nav waited for the
// viewport instead of racing it at the default size.
func TestKioskNavWaitsForClientViewport(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	probeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, resizeProbeHTML)
	}))
	t.Cleanup(probeSrv.Close)

	cfg := config.Defaults() // default viewport 1366×768
	cfg.Browser.Headless = true
	cfg.Browser.Isolation = "process"
	cfg.Security.AllowPrivateTargets = true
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
		t.Fatalf("create: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := dialRaw(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()
	_ = readCapsMsg(t, ctx, c)
	go drainWS(ctx, c)

	// Send the client viewport (as web/client.js does on ws.open) — the kiosk nav
	// must wait for this before loading the page.
	const wantW, wantH = 1600, 900
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "resize", "width": wantW, "height": wantH, "device_scale_factor": 1}))

	// Wait for the probe to load.
	deadline := time.Now().Add(40 * time.Second)
	for {
		if r, e := sess.Page.Eval(`() => !!window.__ready`); e == nil && r.Value.Bool() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("resize probe never loaded")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// The page must have LOADED at the client viewport (1600), not the 1366 default.
	r, err := sess.Page.Eval(`() => window.__loadWidth|0`)
	if err != nil {
		t.Fatalf("read __loadWidth: %v", err)
	}
	if got := r.Value.Int(); got != wantW {
		t.Errorf("page loaded at innerWidth=%d, want %d — kiosk nav did not wait for the client viewport (wrong-resolution regression)", got, wantW)
	}
}
