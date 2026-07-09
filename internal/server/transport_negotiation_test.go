package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/internal/stream"
)

// frameB64 mirrors the SPEC §11 Option-A "frame" text message the WSBase64Sink
// marshals. Data is []byte so encoding/json decodes the inline base64 string
// back to the raw bytes — letting the wire-observation test assert the base64
// path carries image data inline (and the binary path does NOT).
type frameB64 struct {
	Type string `json:"type"`
	Seq  uint64 `json:"seq"`
	Data []byte `json:"data"`
}

// newTransportServer builds a fake-launcher (no Chromium) server whose streaming
// transport mode is pinned to `transport`, so the negotiation tests can drive
// each per-mode connect path. Metrics are enabled (harmless) and sess.Page is
// nil (fakeLaunch), so handleWS still runs the caps + connect-sink resolution
// (which precede the Page check) while the test owns the frame source.
func newTransportServer(t *testing.T, transport string) (*httptest.Server, *session.Manager) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Metrics.Enabled = true
	cfg.Streaming.Transport = transport
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(fakeLaunch)
	t.Cleanup(mgr.Shutdown)
	srv := New(cfg, mgr, logger)
	srv.pingInterval = time.Second
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr
}

// waitSinkKind polls the session's active Sink until its concrete type matches
// (WSBinarySink when wantBinary, else WSBase64Sink) or the 2s deadline elapses.
// The server applies a select_transport asynchronously in its read loop, so the
// swap is observed eventually-consistently rather than assumed instantaneous.
func waitSinkKind(t *testing.T, sess *session.Session, wantBinary bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		got := sess.Sink()
		_, isBin := got.(*stream.WSBinarySink)
		_, isB64 := got.(*stream.WSBase64Sink)
		if (wantBinary && isBin) || (!wantBinary && isB64) {
			return
		}
		if time.Now().After(deadline) {
			kind := "ws-base64"
			if wantBinary {
				kind = "ws-binary"
			}
			t.Fatalf("active sink did not become %s within 2s; got %T", kind, got)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// writeCtl sends a raw JSON control message from the client.
func writeCtl(t *testing.T, ctx context.Context, c *websocket.Conn, msg string) {
	t.Helper()
	if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("write control %s: %v", msg, err)
	}
}

// dialRaw dials the session /ws endpoint and raises the read limit, WITHOUT
// draining the connect preamble — so a caller can assert the preamble itself.
func dialRaw(t *testing.T, ctx context.Context, ts *httptest.Server, id string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/" + id
	c, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	c.SetReadLimit(1 << 20)
	return c
}

// TestCapsOnConnect defends acceptance #2: the FIRST message a Go WS client sees
// on connect is the caps handshake (binary:true, base64:true), advertised before
// the status message (XPORT-05 / T1). The webrtc field reflects the configured
// cfg.WebRTC.Enabled (OFF by default since the v4.1 ws-binary default flip); the
// enabled/disabled matrix is covered by TestCapsAdvertisesWebRTCWhenEnabled.
func TestCapsOnConnect(t *testing.T) {
	ts, mgr := newTransportServer(t, "auto")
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
	t.Logf("caps wire capture (message 1 of 2 on connect): %s", raw)
	if cm.Type != "caps" {
		t.Fatalf("first connect message type = %q, want caps (caps must precede status)", cm.Type)
	}
	if !cm.Binary || !cm.Base64 || cm.WebRTC {
		t.Errorf("caps = %+v, want {binary:true base64:true webrtc:false} (binary+base64 always advertised; webrtc OFF by the v4.1 default)", cm)
	}

	// The status message follows caps (SPEC §13.1).
	_, sraw, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read status: %v", err)
	}
	var sm statusMessage
	if err := json.Unmarshal(sraw, &sm); err != nil || sm.Type != "status" {
		t.Fatalf("second connect message = %s, want status (err=%v)", sraw, err)
	}
}

// TestSinkResolutionPerMode defends acceptance #3 (connect state): the active
// Sink installed at connect reflects the configured transport — ws-binary forces
// WSBinarySink, ws-base64 and auto both start on WSBase64Sink (auto upgrades only
// on a later select).
func TestSinkResolutionPerMode(t *testing.T) {
	cases := []struct {
		transport  string
		wantBinary bool
	}{
		{"ws-base64", false},
		{"ws-binary", true},
		{"auto", false},
	}
	for _, tc := range cases {
		t.Run(tc.transport, func(t *testing.T) {
			ts, mgr := newTransportServer(t, tc.transport)
			sess, err := mgr.Create()
			if err != nil {
				t.Fatalf("create session: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			c := dialAndDrainStatus(t, ctx, ts, sess.ID)
			defer func() { _ = c.CloseNow() }()
			waitSinkKind(t, sess, tc.wantBinary)
		})
	}
}

// TestSelectTransportSwapAuto defends acceptance #3 (auto switch): auto starts on
// base64, upgrades to binary on select_transport:ws-binary, and honors a
// downgrade back to base64. The swap goes through the atomic SetSink.
func TestSelectTransportSwapAuto(t *testing.T) {
	ts, mgr := newTransportServer(t, "auto")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := dialAndDrainStatus(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	waitSinkKind(t, sess, false) // auto default: base64
	writeCtl(t, ctx, c, `{"type":"select_transport","mode":"ws-binary"}`)
	waitSinkKind(t, sess, true) // upgraded to binary
	writeCtl(t, ctx, c, `{"type":"select_transport","mode":"ws-base64"}`)
	waitSinkKind(t, sess, false) // downgraded back to base64
}

// TestForcedModeIgnoresSelect defends acceptance #3 (forced modes): a config-
// pinned transport ignores any select_transport — the operator's choice wins.
func TestForcedModeIgnoresSelect(t *testing.T) {
	t.Run("ws-base64 ignores binary select", func(t *testing.T) {
		ts, mgr := newTransportServer(t, "ws-base64")
		sess, err := mgr.Create()
		if err != nil {
			t.Fatalf("create session: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c := dialAndDrainStatus(t, ctx, ts, sess.ID)
		defer func() { _ = c.CloseNow() }()

		waitSinkKind(t, sess, false)
		writeCtl(t, ctx, c, `{"type":"select_transport","mode":"ws-binary"}`)
		time.Sleep(100 * time.Millisecond) // ample time for readLoop to (not) act
		if _, ok := sess.Sink().(*stream.WSBinarySink); ok {
			t.Fatal("ws-base64 forced mode switched to binary on a select; must ignore")
		}
		waitSinkKind(t, sess, false)
	})
	t.Run("ws-binary ignores base64 select", func(t *testing.T) {
		ts, mgr := newTransportServer(t, "ws-binary")
		sess, err := mgr.Create()
		if err != nil {
			t.Fatalf("create session: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c := dialAndDrainStatus(t, ctx, ts, sess.ID)
		defer func() { _ = c.CloseNow() }()

		waitSinkKind(t, sess, true)
		writeCtl(t, ctx, c, `{"type":"select_transport","mode":"ws-base64"}`)
		time.Sleep(100 * time.Millisecond)
		if _, ok := sess.Sink().(*stream.WSBase64Sink); ok {
			t.Fatal("ws-binary forced mode switched to base64 on a select; must ignore")
		}
		waitSinkKind(t, sess, true)
	})
}

// TestUnknownModeAndFieldTolerated defends acceptance #5 (forward-compat): a
// select_transport with an unknown mode plus an extra unknown field does not
// crash and leaves the session on base64; a wholly unknown message type is
// ignored; and the connection stays healthy — a subsequent valid binary select
// still switches. This is exactly the seam Phase 13 flips to webrtc.
func TestUnknownModeAndFieldTolerated(t *testing.T) {
	ts, mgr := newTransportServer(t, "auto")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := dialAndDrainStatus(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	waitSinkKind(t, sess, false)
	// Unknown mode ("webrtc") + extra unknown fields ("codec"/"extra"): tolerated.
	writeCtl(t, ctx, c, `{"type":"select_transport","mode":"webrtc","codec":"av1","extra":123}`)
	// A wholly unknown message type is logged + ignored.
	writeCtl(t, ctx, c, `{"type":"totally_unknown","foo":"bar"}`)
	time.Sleep(100 * time.Millisecond)
	waitSinkKind(t, sess, false) // still base64 (unknown mode did not switch)

	// The connection survived: a valid binary select still works.
	writeCtl(t, ctx, c, `{"type":"select_transport","mode":"ws-binary"}`)
	waitSinkKind(t, sess, true)
}

// TestAutoSwitchObservedOnWire defends acceptance #3 at the WIRE level: a Go
// client observes the transport switch by the messages themselves — auto emits a
// base64 "frame" text with inline data, and after select_transport:ws-binary the
// same driver emits a frame_meta text (NO inline data) followed by the raw bytes
// as a MessageBinary payload.
func TestAutoSwitchObservedOnWire(t *testing.T) {
	body := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06}

	ts, mgr := newTransportServer(t, "auto")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := dialAndDrainStatus(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	// (1) auto default = base64: driving a frame via the ACTIVE sink yields a
	//     single "frame" text carrying inline base64 data (Option A).
	waitSinkKind(t, sess, false)
	sess.Sink().SendFrame(1, time.Now().UnixMilli(), "jpeg", 4, 4, body, 0)
	typ, raw, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read base64 frame: %v", err)
	}
	if typ != websocket.MessageText {
		t.Fatalf("base64 frame type = %v, want text", typ)
	}
	var fb frameB64
	if err := json.Unmarshal(raw, &fb); err != nil {
		t.Fatalf("unmarshal frame: %v; raw=%s", err, raw)
	}
	if fb.Type != "frame" {
		t.Errorf("frame.Type = %q, want frame (Option A)", fb.Type)
	}
	if !bytes.Equal(fb.Data, body) {
		t.Errorf("base64 frame data did not round-trip: got %x, want %x", fb.Data, body)
	}
	t.Logf("auto BEFORE select — base64 wire: %s", raw)

	// (2) Client selects binary and the switch is observed by the sink kind.
	writeCtl(t, ctx, c, `{"type":"select_transport","mode":"ws-binary"}`)
	waitSinkKind(t, sess, true)

	// (3) Now the SAME driver emits frame_meta (no data) + a MessageBinary body.
	sess.Sink().SendFrame(2, time.Now().UnixMilli(), "jpeg", 4, 4, body, 0)
	typ, metaRaw, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read frame_meta: %v", err)
	}
	if typ != websocket.MessageText {
		t.Fatalf("frame_meta type = %v, want text", typ)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(metaRaw, &fields); err != nil {
		t.Fatalf("unmarshal frame_meta object: %v; raw=%s", err, metaRaw)
	}
	if _, ok := fields["data"]; ok {
		t.Fatalf("frame_meta carries inline data; binary path must send bytes as binary: %s", metaRaw)
	}
	var fm frameMeta
	if err := json.Unmarshal(metaRaw, &fm); err != nil {
		t.Fatalf("unmarshal frame_meta: %v; raw=%s", err, metaRaw)
	}
	if fm.Type != "frame_meta" {
		t.Errorf("meta.Type = %q, want frame_meta (Option B after switch)", fm.Type)
	}
	typ, payload, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read binary payload: %v", err)
	}
	if typ != websocket.MessageBinary {
		t.Fatalf("payload type = %v, want binary (the switch must produce a binary body)", typ)
	}
	if !bytes.Equal(payload, body) {
		t.Errorf("binary payload = %x, want %x", payload, body)
	}
	t.Logf("auto AFTER select_transport:ws-binary — frame_meta wire: %s + %d-byte MessageBinary payload", metaRaw, len(payload))
}

// TestSinkSwapRaceSafe defends acceptance #4: concurrent frame production that
// reads the active Sink per frame (mimicking stream.Start's producer) racing a
// stream of mid-flight select_transport swaps (each an atomic SetSink in the
// read loop) is data-race clean under `go test -race`.
func TestSinkSwapRaceSafe(t *testing.T) {
	ts, mgr := newTransportServer(t, "auto")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := dialAndDrainStatus(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	// Single reader goroutine drains whatever the pump writes (text frame /
	// frame_meta / binary), so the socket never stalls; it exits when the
	// connection closes.
	readErr := make(chan error, 1)
	go func() {
		for {
			if _, _, err := c.Read(ctx); err != nil {
				readErr <- err
				return
			}
		}
	}()

	// Producer: load the ACTIVE sink per frame and send — the exact atomic load
	// that races the read loop's SetSink. Runs until stopped so it fully overlaps
	// the swap storm.
	body := make([]byte, 64)
	stop := make(chan struct{})
	prodDone := make(chan struct{})
	go func() {
		defer close(prodDone)
		for i := uint64(1); ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if sk := sess.Sink(); sk != nil {
				sk.SendFrame(i, time.Now().UnixMilli(), "jpeg", 8, 8, body, 0)
			}
			time.Sleep(50 * time.Microsecond)
		}
	}()

	// Swap storm: mid-stream selects flipping ws-binary/ws-base64, each triggering
	// selectTransport -> SetSink concurrently with the producer's Sink() loads.
	modes := []string{"ws-binary", "ws-base64"}
	for k := range 200 {
		msg := `{"type":"select_transport","mode":"` + modes[k%2] + `"}`
		if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatalf("write select %d: %v", k, err)
		}
		time.Sleep(500 * time.Microsecond)
	}

	close(stop)
	<-prodDone
	_ = c.Close(websocket.StatusNormalClosure, "done")
	<-readErr

	// Sanity: the pump delivered frames across the swaps (best-effort, non-flaky
	// floor).
	if snap := sess.Metrics().Snapshot(); snap.Counts.FramesDelivered == 0 {
		t.Error("FramesDelivered = 0, want > 0 across the swap storm")
	}
}

// TestForcedModeWireFormat defends acceptance #3 (forced-mode wire form observed
// by a Go client FROM CONNECT, no select needed): --transport ws-base64 emits
// only a "frame" text (Option A); --transport ws-binary emits frame_meta text +
// a MessageBinary payload from the first frame.
func TestForcedModeWireFormat(t *testing.T) {
	body := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0xAA, 0xBB, 0xCC, 0xDD}

	t.Run("ws-base64 emits only a frame text", func(t *testing.T) {
		ts, mgr := newTransportServer(t, "ws-base64")
		sess, err := mgr.Create()
		if err != nil {
			t.Fatalf("create session: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c := dialAndDrainStatus(t, ctx, ts, sess.ID)
		defer func() { _ = c.CloseNow() }()

		waitSinkKind(t, sess, false)
		sess.Sink().SendFrame(1, time.Now().UnixMilli(), "jpeg", 4, 4, body, 0)
		typ, raw, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read frame: %v", err)
		}
		if typ != websocket.MessageText {
			t.Fatalf("frame type = %v, want text (Option A)", typ)
		}
		var fb frameB64
		if err := json.Unmarshal(raw, &fb); err != nil {
			t.Fatalf("unmarshal frame: %v; raw=%s", err, raw)
		}
		if fb.Type != "frame" || !bytes.Equal(fb.Data, body) {
			t.Errorf("frame = type %q data %x, want type frame with inline data %x", fb.Type, fb.Data, body)
		}
		t.Logf("ws-base64 forced wire: %s", raw)
	})

	t.Run("ws-binary emits frame_meta + binary from connect", func(t *testing.T) {
		ts, mgr := newTransportServer(t, "ws-binary")
		sess, err := mgr.Create()
		if err != nil {
			t.Fatalf("create session: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c := dialAndDrainStatus(t, ctx, ts, sess.ID)
		defer func() { _ = c.CloseNow() }()

		waitSinkKind(t, sess, true)
		sess.Sink().SendFrame(1, time.Now().UnixMilli(), "jpeg", 4, 4, body, 0)
		typ, metaRaw, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read frame_meta: %v", err)
		}
		if typ != websocket.MessageText {
			t.Fatalf("frame_meta type = %v, want text", typ)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(metaRaw, &fields); err != nil {
			t.Fatalf("unmarshal frame_meta: %v; raw=%s", err, metaRaw)
		}
		if _, ok := fields["data"]; ok {
			t.Fatalf("frame_meta carries inline data: %s", metaRaw)
		}
		if string(fields["type"]) != `"frame_meta"` {
			t.Errorf("meta type = %s, want frame_meta", fields["type"])
		}
		typ, payload, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read binary payload: %v", err)
		}
		if typ != websocket.MessageBinary {
			t.Fatalf("payload type = %v, want binary from connect (no select needed)", typ)
		}
		if !bytes.Equal(payload, body) {
			t.Errorf("binary payload = %x, want %x", payload, body)
		}
		t.Logf("ws-binary forced wire: %s + %d-byte MessageBinary", metaRaw, len(payload))
	})
}
