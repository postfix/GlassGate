package server

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/dom"
	"github.com/postfix/GlassGate/internal/session"
)

// newDomDeflateServer builds a fake-launcher (no Chromium) server pinned to the
// given transport + Streaming.DomDeflate toggle, so the LOAD-01 caps-advertise +
// negotiation-flag wiring is exercised without a browser. sess.Page is nil
// (fakeLaunch), but the caps advertise + the readLoop's select_transport handling
// both precede/are independent of the Page check.
func newDomDeflateServer(t *testing.T, transport string, deflate bool) (*httptest.Server, *session.Manager) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Metrics.Enabled = true
	cfg.Streaming.Transport = transport
	cfg.Streaming.DomDeflate = deflate
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(fakeLaunch)
	t.Cleanup(mgr.Shutdown)
	srv := New(cfg, mgr, logger)
	srv.pingInterval = time.Second
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr
}

// TestCapsAdvertisesDomDeflate proves the LOAD-01 advertise rule: caps.domDeflate
// is true ONLY for the dom transport with cfg.Streaming.DomDeflate on; a disabled
// knob (the A/B baseline / operator escape hatch) or a non-dom transport advertises
// false. binary+base64 stay advertised regardless (domDeflate is additive).
func TestCapsAdvertisesDomDeflate(t *testing.T) {
	cases := []struct {
		name      string
		transport string
		deflate   bool
		want      bool
	}{
		{"dom+on", "dom", true, true},
		{"dom+off", "dom", false, false},
		{"non-dom(auto)+on", "auto", true, false},
		{"non-dom(ws-binary)+on", "ws-binary", true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ts, mgr := newDomDeflateServer(t, c.transport, c.deflate)
			sess, err := mgr.Create()
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			conn := dialRaw(t, ctx, ts, sess.ID)
			defer conn.Close(1000, "done")
			cm := readCapsMsg(t, ctx, conn)
			if cm.DomDeflate != c.want {
				t.Errorf("caps.domDeflate = %v, want %v (transport=%q deflate=%v)",
					cm.DomDeflate, c.want, c.transport, c.deflate)
			}
			if !cm.Binary || !cm.Base64 {
				t.Errorf("caps = %+v, want binary+base64 always advertised", cm)
			}
		})
	}
}

// waitDeflate polls the per-session negotiated-deflate flag until it matches want
// or the deadline elapses (the readLoop applies select_transport asynchronously).
func waitDeflate(t *testing.T, sid string, want bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if dom.DeflateNegotiatedFor(sid) == want {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("negotiated-deflate flag did not become %v within 2s (got %v)", want, dom.DeflateNegotiatedFor(sid))
}

// TestDomDeflateNegotiationFlag proves the server-side gate wiring: a dom session
// starts with the flag reset to false on connect (so an un-acked client — and an
// old client that never sends the ack — gets uncompressed), then the client's
// select_transport{mode:"dom",domDeflate:...} sets it, honoring both true and a
// later downgrade to false. No sink swap happens (dom is a forced transport).
func TestDomDeflateNegotiationFlag(t *testing.T) {
	ts, mgr := newDomDeflateServer(t, "dom", true)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { dom.SetDeflateNegotiated(sess.ID, false) })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn := dialRaw(t, ctx, ts, sess.ID)
	defer conn.Close(1000, "done")
	_ = readCapsMsg(t, ctx, conn) // drain caps (status follows; not needed here)

	// Reset-on-connect: the flag is false until THIS client acks.
	waitDeflate(t, sess.ID, false)

	// Client acks deflate support → flag true.
	writeCtl(t, ctx, conn, `{"type":"select_transport","mode":"dom","domDeflate":true}`)
	waitDeflate(t, sess.ID, true)

	// Client downgrades (e.g. a capability it cannot honor) → flag false.
	writeCtl(t, ctx, conn, `{"type":"select_transport","mode":"dom","domDeflate":false}`)
	waitDeflate(t, sess.ID, false)
}
