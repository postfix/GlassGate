package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// newWebRTCServer builds a fake-launcher (no Chromium) httptest server with
// cfg.WebRTC.Enabled set to enabled and the transport pinned to "auto" — so the
// Phase-13 signaling tests can drive the select_transport{mode:"webrtc"}
// handshake over a real WS. sess.Page is nil (fakeLaunch) so no screencast
// starts and the test owns the frame source, while handleWS still advertises
// caps and wires the per-connection webrtcSignaler.
func newWebRTCServer(t *testing.T, enabled bool) (*httptest.Server, *session.Manager) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	// Explicit auto: caps advertises WebRTC only when transport != "tile", and
	// these signaling tests exercise the WS/auto path — pin it rather than ride
	// the tile default (v4.0/PERF-07), which would suppress the WebRTC caps bit.
	cfg.Streaming.Transport = "auto"
	cfg.Sessions.RootDir = t.TempDir()
	cfg.WebRTC.Enabled = enabled
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(fakeLaunch)
	t.Cleanup(mgr.Shutdown)
	srv := New(cfg, mgr, logger)
	srv.pingInterval = time.Second
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr
}

// wireType decodes just the discriminant of a control message.
type wireType struct {
	Type string `json:"type"`
}

// expectNoType reads control messages for window and FAILS if any is of type
// unwanted. A read error (the window deadline elapsing with nothing arriving,
// or a normal close) is the pass path — it proves the server sent no such
// message. Non-text frames are skipped.
func expectNoType(t *testing.T, c *websocket.Conn, unwanted string, window time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), window)
	defer cancel()
	for {
		typ, raw, err := c.Read(ctx)
		if err != nil {
			return // deadline reached with no `unwanted` message: pass
		}
		if typ != websocket.MessageText {
			continue
		}
		var m wireType
		if json.Unmarshal(raw, &m) == nil && m.Type == unwanted {
			t.Fatalf("received unexpected %q within %s: %s", unwanted, window, raw)
		}
	}
}

// TestCapsAdvertisesWebRTCWhenEnabled proves the connect caps handshake reflects
// the operator's WebRTC toggle (RTC-04): caps.webrtc mirrors cfg.WebRTC.Enabled
// so the client knows whether to opt into the WebRTC transport, while binary and
// base64 stay advertised regardless (WebRTC coexists with the WS fallback).
func TestCapsAdvertisesWebRTCWhenEnabled(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		name := "disabled"
		if enabled {
			name = "enabled"
		}
		t.Run(name, func(t *testing.T) {
			ts, mgr := newWebRTCServer(t, enabled)
			sess, err := mgr.Create()
			if err != nil {
				t.Fatalf("create session: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			c := dialRaw(t, ctx, ts, sess.ID)
			defer func() { _ = c.CloseNow() }()

			typ, raw, err := c.Read(ctx)
			if err != nil {
				t.Fatalf("read caps: %v", err)
			}
			if typ != websocket.MessageText {
				t.Fatalf("caps type = %v, want text", typ)
			}
			var cm caps
			if err := json.Unmarshal(raw, &cm); err != nil {
				t.Fatalf("unmarshal caps: %v; raw=%s", err, raw)
			}
			if cm.Type != "caps" {
				t.Fatalf("first connect message type = %q, want caps", cm.Type)
			}
			if cm.WebRTC != enabled {
				t.Errorf("caps.webrtc = %v, want %v (cfg.WebRTC.Enabled=%v)", cm.WebRTC, enabled, enabled)
			}
			if !cm.Binary || !cm.Base64 {
				t.Errorf("caps = %+v, want binary+base64 always advertised", cm)
			}
		})
	}
}

// TestWebRTCDisabledProducesNoOffer proves the WebRTC opt-in is inert when the
// server has WebRTC disabled: a client that sends select_transport{webrtc}
// receives NO webrtc_offer (the signaler bails before minting a Conn) and stays
// on the always-available WS transport. cgo-free: the disabled path returns
// before the (cgo) VP8 encoder is ever constructed.
func TestWebRTCDisabledProducesNoOffer(t *testing.T) {
	ts, mgr := newWebRTCServer(t, false)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := dialAndDrainStatus(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	writeCtl(t, ctx, c, `{"type":"select_transport","mode":"webrtc"}`)

	// No webrtc_offer must arrive: the client is kept on WS.
	expectNoType(t, c, "webrtc_offer", 1500*time.Millisecond)
}
