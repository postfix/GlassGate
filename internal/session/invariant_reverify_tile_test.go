package session_test

// invariant_reverify_tile_test.go is the Phase-26 INV-05 re-verification under the
// TILE DEFAULT path (v4.0 ratified default D-v4.0-transport-default: config.Defaults
// ships Streaming.Transport="tile"). It re-asserts the transport-TOUCHING invariants
// with a real tile.Sink installed as the active Sink (sess.SetSink(tile.NewSink(...)),
// exactly as internal/server's handleWS does at connect for a forced-tile session):
//
//   - single-writer WS: the tile Sink is a passive, synchronous producer into the
//     session's single-writer mailbox (sess.Frames()); it spawns no writer goroutine
//     of its own, so the "only the write pump writes the socket" invariant holds with
//     the tile Sink as the active writer (TestInvariantReverifyTileSingleWriterMailbox);
//   - a worst-case full-tile frame survives the client SetReadLimit(1<<20) at the
//     default viewport (TestInvariantReverifyTileFullFrameReadLimit); the large-
//     viewport ceiling + INV-05 finding O26-B is measured in internal/tile's
//     TestFullFrameEnvelopeWithinReadLimitLargeViewports;
//   - the tile<->WebRTC hand-off (SetSink swap) preserves the WS fallback: reverting
//     the Sink on WebRTC close (webrtc_signal.go onClosed: SetSink(prev)+ForceKeyframe)
//     restores tile streaming into the single-writer mailbox
//     (TestInvariantReverifyTileWebRTCHandoffPreservesWSFallback).
//
// The TRANSPORT-AGNOSTIC invariants are NOT re-implemented here — they are unchanged
// by the tile default and already covered: SSRF guard SEC-01 (internal/security +
// internal/browser hijack_integration + invariant_reverify_test.go's
// TestInvariantReverifySSRFFUnderSaveRestore), download quarantine DL
// (internal/browser downloads_integration + invariant_reverify_test.go's
// TestInvariantReverifyDownloadDirIsolation), UI-01 no-remote-HTML (the web/client.js
// textContent-only grep test), session isolation + encrypted persistence
// (spec20_regression_test.go, both isolation modes, persistence off AND on). This
// file proves those still pass UNDER the tile default (the suite is re-run both legs),
// it does not duplicate them.
//
// It is package session_test (external) on purpose: internal/tile imports
// internal/session, so a `package session` file cannot import tile (import cycle).
// The whole file is pure-Go (stdlib PNG/JPEG encode) with no cgo dependency, so it is
// ALSO the cgo-free tile-stream smoke — it runs in the CGO_ENABLED=0 leg (the tile
// encode path's encode_nowebp.go fallback), proving the tile transport streams with
// zero C dependencies.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"runtime"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/internal/tile"
)

func discardReverifyLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

// tileReverifySession builds a fake-launcher (no Chromium) session with the tile
// default in force and a real tile.Sink installed as the active Sink — the connect-
// time posture of a forced-tile session (websocket.go handleWS). Metrics are enabled
// so the tile SendFrame path records honestly. Returns the session + its tile Sink.
func tileReverifySession(t *testing.T) (*session.Session, *tile.Sink) {
	t.Helper()
	cfg := config.Defaults()
	if cfg.Streaming.Transport != "tile" {
		t.Fatalf("precondition: config.Defaults transport = %q, want tile (v4.0 ratified default)", cfg.Streaming.Transport)
	}
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Metrics.Enabled = true
	logger := discardReverifyLogger()
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(func(_ config.Config, profileDir, downloadDir string, _ *slog.Logger) (*browser.Launched, error) {
		return &browser.Launched{ProfileDir: profileDir, DownloadDir: downloadDir}, nil
	})
	t.Cleanup(mgr.Shutdown)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create fake session: %v", err)
	}
	ts := tile.NewSink(sess, logger, tile.Options{})
	sess.SetSink(ts)
	return sess, ts
}

// highEntropyReverifyFrame paints a w x h high-entropy frame (every tile >256
// colours -> the JPEG-q70 lossy branch), the worst case for full-frame size.
func highEntropyReverifyFrame(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(x*7 + y*13),
				G: uint8(x*3 + y*5),
				B: uint8(x ^ (y * 3)),
				A: 255,
			})
		}
	}
	return img
}

func pngReverifyBytes(t *testing.T, img *image.RGBA) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

// drainReverify blocks for the next envelope in the session's single-writer mailbox.
func drainReverify(t *testing.T, sess *session.Session) session.FrameEnvelope {
	t.Helper()
	select {
	case env := <-sess.Frames():
		return env
	case <-time.After(2 * time.Second):
		t.Fatal("no frame envelope delivered to the single-writer mailbox (sess.Frames())")
		return session.FrameEnvelope{}
	}
}

// TestInvariantReverifyTileSingleWriterMailbox (INV-05, single-writer WS): with the
// tile Sink as the active writer, the single-writer invariant holds — the tile Sink
// is a passive, synchronous producer into the session mailbox (sess.Frames(), drained
// by exactly one goroutine per its contract) and spawns NO writer goroutine of its
// own. A second writer (the invariant's negation) would show up as goroutine growth
// across many SendFrame calls; the tile Sink adds none.
func TestInvariantReverifyTileSingleWriterMailbox(t *testing.T) {
	sess, ts := tileReverifySession(t)
	if got := sess.Sink(); got != session.FrameSink(ts) {
		t.Fatalf("active sink = %v, want the installed tile.Sink (forced-tile connect posture)", got)
	}

	const w, h = 512, 256
	payload := pngReverifyBytes(t, highEntropyReverifyFrame(w, h))

	runtime.GC()
	base := runtime.NumGoroutine()

	// Drive many full-tile frames (ForceKeyframe each -> every frame is a full frame
	// that enqueues). Each SendFrame runs on the calling goroutine (the CDP event
	// loop in production) — no writer goroutine is minted.
	const frames = 40
	for i := range frames {
		ts.ForceKeyframe()
		ts.SendFrame(uint64(i+1), 0, "png", w, h, payload, 0)
		select { // keep the capacity-1 mailbox flowing (every frame is a real enqueue)
		case <-sess.Frames():
		default:
		}
	}

	// Single-writer preserved: no goroutine was spawned by the tile Sink. Poll (never
	// a fixed sleep) so scheduler/GC transients settle; a persistent second writer
	// never settles below baseline and fails.
	deadline := time.Now().Add(3 * time.Second)
	for {
		runtime.GC()
		if runtime.NumGoroutine() <= base {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("goroutines grew from %d to %d after %d tile SendFrame calls — the tile Sink spawned a second writer (single-writer WS violated)",
				base, runtime.NumGoroutine(), frames)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// The tile Sink routes to the SAME single-writer mailbox (sess.Frames()), not a
	// separate socket writer: a fresh full frame is enqueued and drained as a tile_frame.
	ts.ForceKeyframe()
	ts.SendFrame(uint64(frames+1), 0, "png", w, h, payload, 0)
	env := drainReverify(t, sess)
	if len(env.Meta) == 0 || len(env.Payload) == 0 {
		t.Fatalf("tile frame reached the mailbox but is malformed: meta=%d payload=%d", len(env.Meta), len(env.Payload))
	}
}

// TestInvariantReverifyTileFullFrameReadLimit (INV-05, SetReadLimit): with the tile
// Sink active, a worst-case high-entropy full frame at the DEFAULT 1366x768 viewport
// packs its FrameEnvelope Payload and Meta each under the client SetReadLimit(1<<20)
// — the tile default streams within the mailbox shape with no pump change. The large-
// viewport ceiling (finding O26-B, breach >=2560x1440) is measured in internal/tile's
// TestFullFrameEnvelopeWithinReadLimitLargeViewports.
func TestInvariantReverifyTileFullFrameReadLimit(t *testing.T) {
	sess, ts := tileReverifySession(t)
	const w, h = 1366, 768
	ts.SendFrame(1, 0, "png", w, h, pngReverifyBytes(t, highEntropyReverifyFrame(w, h)), 0)
	env := drainReverify(t, sess)

	const limit = 1 << 20
	if len(env.Payload) >= limit {
		t.Errorf("tile full-frame payload = %d bytes >= SetReadLimit %d (client Read would fail at the default viewport)", len(env.Payload), limit)
	}
	if len(env.Meta) >= limit {
		t.Errorf("tile full-frame meta = %d bytes >= SetReadLimit %d", len(env.Meta), limit)
	}
	t.Logf("tile default full frame at %dx%d: payload=%d KiB, meta=%d bytes (SetReadLimit=%d KiB); larger-viewport ceiling = internal/tile finding O26-B",
		w, h, len(env.Payload)/1024, len(env.Meta), limit/1024)
}

// reverifyStubSink models the webrtc.Sink taking over the display during a video-mode
// hand-off: frames route to it (not the tile mailbox) while it is the active Sink.
type reverifyStubSink struct{ frames int }

func (s *reverifyStubSink) SendFrame(_ uint64, _ int64, _ string, _, _ int, _ []byte, _ int64) {
	s.frames++
}

// TestInvariantReverifyTileWebRTCHandoffPreservesWSFallback (INV-05, WebRTC
// coexistence + WS fallback): the tile<->WebRTC hand-off is a SetSink swap, and a
// WebRTC close reverts the Sink to the tile Sink and forces a keyframe (the real seam
// is webrtc_signal.go onClosed: SetSink(prev)+ForceKeyframe). This asserts the swap is
// atomic (sess.Sink() reflects each install) and, crucially, that the WS/tile fallback
// is RESTORED on revert — a fresh full-tile frame reaches the single-writer mailbox
// again after WebRTC tears down. The full real-negotiation server-side hand-off is
// proven by internal/server TestVideoModeHandoffAndRevert; this is the session-level
// invariant that the revert re-arms the WS canvas path.
func TestInvariantReverifyTileWebRTCHandoffPreservesWSFallback(t *testing.T) {
	sess, tile1 := tileReverifySession(t)
	const w, h = 512, 256
	payload := pngReverifyBytes(t, highEntropyReverifyFrame(w, h))

	// Tile is the active WS/canvas transport before the hand-off: a full frame flows
	// to the single-writer mailbox.
	if sess.Sink() != session.FrameSink(tile1) {
		t.Fatal("precondition: tile Sink not the active sink")
	}
	tile1.SendFrame(1, 0, "png", w, h, payload, 0)
	_ = drainReverify(t, sess)

	// Hand off to WebRTC: the server swaps in the webrtc.Sink (modelled by the stub).
	stub := &reverifyStubSink{}
	sess.SetSink(stub)
	if sess.Sink() != session.FrameSink(stub) {
		t.Fatal("hand-off: WebRTC sink not active after the SetSink swap")
	}

	// WebRTC closes (EXIT decision / ICE failure): revert the Sink to a tile Sink and
	// force a keyframe (webrtc_signal.go onClosed). Assert the WS fallback is RESTORED.
	tile2 := tile.NewSink(sess, discardReverifyLogger(), tile.Options{})
	sess.SetSink(tile2)
	sess.ForceKeyframe() // resets the tile baseline -> next frame is a full-tile frame
	if sess.Sink() != session.FrameSink(tile2) {
		t.Fatal("revert: tile Sink not restored as the active sink after WebRTC close")
	}
	tile2.SendFrame(2, 0, "png", w, h, payload, 0)
	env := drainReverify(t, sess)
	if len(env.Meta) == 0 || len(env.Payload) == 0 {
		t.Fatalf("WS fallback not restored after WebRTC close: tile frame malformed meta=%d payload=%d", len(env.Meta), len(env.Payload))
	}
	// The WebRTC stub received frames ONLY while it was the active sink — the revert
	// hands the display cleanly back to tile (no CacheFrame seeded it, so frames=0).
	t.Logf("tile->webrtc(stub)->tile hand-off: WS fallback restored, tile frame re-delivered to the single-writer mailbox (webrtc stub frames=%d)", stub.frames)
}
