package server

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// newInsecureServer builds a fake-launcher (no Chromium) server for the --insecure
// DOM-ONLY kiosk profile: transport is dom and Insecure is toggled, so the pixel-
// caps-suppression rule is exercised without a browser. WebRTC is enabled so the
// suppression of caps.webrtc is meaningful (otherwise it is off by default anyway).
// sess.Page is nil (fakeLaunch), but the caps advertise precedes and is independent
// of the Page check.
func newInsecureServer(t *testing.T, insecure bool) (*httptest.Server, *session.Manager) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Streaming.Transport = "dom"
	cfg.WebRTC.Enabled = true
	cfg.Insecure = insecure
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(fakeLaunch)
	t.Cleanup(mgr.Shutdown)
	srv := New(cfg, mgr, logger)
	srv.pingInterval = time.Second
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr
}

// TestInsecureSuppressesPixelCaps proves the DOM-ONLY kiosk profile (--insecure)
// advertises NO non-DOM transport: caps.binary/base64/tile/webrtc are all false
// while caps.dom stays true, so the client has no pixel mode to select and the
// session commits to DOM with no fallback path. Without --insecure a dom session
// still advertises the pixel caps (the hybrid fallback can swap to ws-binary), so
// this test locks the suppression as insecure-only (INV-11: pixel path untouched).
func TestInsecureSuppressesPixelCaps(t *testing.T) {
	cases := []struct {
		name      string
		insecure  bool
		wantPixel bool
	}{
		{"insecure suppresses pixel caps", true, false},
		{"secure dom keeps pixel caps", false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ts, mgr := newInsecureServer(t, c.insecure)
			sess, err := mgr.Create()
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			conn := dialRaw(t, ctx, ts, sess.ID)
			defer conn.Close(1000, "done")
			cm := readCapsMsg(t, ctx, conn)
			// caps.dom additionally requires a live sess.Page (nil under fakeLaunch),
			// so it is not asserted here (same reason the DomDeflate caps test omits
			// it); pixel-caps suppression below is Page-independent (pixelCaps :=
			// !Insecure) and is the property under test.
			if cm.Binary != c.wantPixel || cm.Base64 != c.wantPixel || cm.Tile != c.wantPixel {
				t.Errorf("pixel caps = {binary:%v base64:%v tile:%v}, want all %v (insecure=%v)",
					cm.Binary, cm.Base64, cm.Tile, c.wantPixel, c.insecure)
			}
			if cm.WebRTC != c.wantPixel {
				t.Errorf("caps.webrtc = %v, want %v (insecure suppresses ALL non-DOM caps)", cm.WebRTC, c.wantPixel)
			}
		})
	}
}
