package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/internal/stream"
)

// frameMeta mirrors the SPEC §11 Option-B frame_meta control message the
// WSBinarySink marshals as WebSocket text ahead of its raw-JPEG MessageBinary
// payload. It intentionally has NO data field — image bytes travel as the
// binary body — so the tests below can also assert the wire form carries no
// inline image data.
type frameMeta struct {
	Type   string `json:"type"`
	Seq    uint64 `json:"seq"`
	TS     int64  `json:"ts"`
	Format string `json:"format"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// newBinaryTransportServer builds a fake-launcher (no Chromium) server inline so
// the test holds the manager and can create a session and drive frames itself.
// Metrics are enabled so RecordSent/Snapshot are live (acceptance #6). Because
// fakeLaunch leaves sess.Page == nil, handleWS never starts a screencast and
// never installs a default sink — the test owns the frame source entirely.
func newBinaryTransportServer(t *testing.T) (*httptest.Server, *session.Manager) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	// Explicit ws-binary: this suite drives the WSBinarySink directly, so pin the
	// transport rather than riding the tile default (v4.0/PERF-07) that connect
	// would otherwise force.
	cfg.Streaming.Transport = "ws-binary"
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Metrics.Enabled = true
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(fakeLaunch)
	t.Cleanup(mgr.Shutdown)
	srv := New(cfg, mgr, logger)
	// Keep server keepalive pings out of the way of the client's frame reads;
	// coder/websocket auto-pongs them, but a wide interval avoids any noise.
	srv.pingInterval = time.Second
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr
}

// dialAndDrainStatus dials the session's /ws endpoint, raises the client read
// limit to 1 MiB (REQUIRED to receive >32 KiB binary frames past
// coder/websocket's 32 KiB default — XPORT-04 / acceptance #5), and consumes the
// connect preamble — the caps message then the status message (XPORT-05 / SPEC
// §13.1), the only messages before the caller's frames.
func dialAndDrainStatus(t *testing.T, ctx context.Context, ts *httptest.Server, id string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/" + id
	c, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", wsURL, err)
	}
	c.SetReadLimit(1 << 20)
	// Connect preamble (XPORT-05 / SPEC §13.1): caps first, then status — both
	// WebSocket text. Drain both so the caller starts on its own frames.
	for _, want := range []string{"caps", "status"} {
		typ, _, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read connect %s: %v", want, err)
		}
		if typ != websocket.MessageText {
			t.Fatalf("connect %s type = %v, want text", want, typ)
		}
	}
	return c
}

// TestBinaryFrameRoundTripViaGoClient defends acceptance #3 + #5: the
// WSBinarySink emits a frame_meta text message (carrying NO inline image data)
// immediately followed by the raw JPEG as a MessageBinary body, and a payload
// larger than 32 KiB survives end-to-end past the client's 1 MiB read limit.
// The binary bytes must be byte-identical to the source JPEG and decode back to
// a 512x512 image.
func TestBinaryFrameRoundTripViaGoClient(t *testing.T) {
	// Build a real JPEG > 32 KiB: 512x512 of seeded pseudo-random noise so it
	// does not over-compress. A fixed PCG seed keeps the source bytes stable.
	const dim = 512
	img := image.NewNRGBA(image.Rect(0, 0, dim, dim))
	rng := rand.New(rand.NewPCG(0x9E3779B97F4A7C15, 0xBF58476D1CE4E5B9))
	pix := img.Pix
	for i := 0; i+8 <= len(pix); i += 8 {
		binary.LittleEndian.PutUint64(pix[i:], rng.Uint64())
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg encode: %v", err)
	}
	if buf.Len() <= 32*1024 {
		t.Fatalf("source JPEG = %d bytes, need > 32 KiB (bump dimension/quality)", buf.Len())
	}
	if buf.Len() >= 1<<20 {
		t.Fatalf("source JPEG = %d bytes, exceeds the 1 MiB client read limit", buf.Len())
	}
	src := buf.Bytes()

	ts, mgr := newBinaryTransportServer(t)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := dialAndDrainStatus(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	// Drive exactly one frame through the binary sink after the socket is up so
	// the latest-wins mailbox never drops it.
	sink := stream.NewWSBinarySink(sess)
	sink.SendFrame(1, time.Now().UnixMilli(), "jpeg", dim, dim, src, 0)

	// (1) frame_meta text message: correct fields and NO inline data field.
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
		t.Fatalf("frame_meta carries a data field; image bytes must travel as binary: %s", metaRaw)
	}
	var meta frameMeta
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		t.Fatalf("unmarshal frame_meta: %v; raw=%s", err, metaRaw)
	}
	if meta.Type != "frame_meta" {
		t.Errorf("meta.Type = %q, want frame_meta", meta.Type)
	}
	if meta.Seq != 1 {
		t.Errorf("meta.Seq = %d, want 1", meta.Seq)
	}
	if meta.Format != "jpeg" {
		t.Errorf("meta.Format = %q, want jpeg", meta.Format)
	}
	if meta.Width != dim || meta.Height != dim {
		t.Errorf("meta size = %dx%d, want %dx%d", meta.Width, meta.Height, dim, dim)
	}

	// (2) raw JPEG binary payload: byte-identical to src, decodes to 512x512,
	// and is the >32 KiB body that survived the 1 MiB read limit.
	typ, payload, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read binary payload: %v", err)
	}
	if typ != websocket.MessageBinary {
		t.Fatalf("payload type = %v, want binary (a lone meta or base64 text means the pair broke)", typ)
	}
	if !bytes.Equal(payload, src) {
		t.Fatalf("payload (%d bytes) not byte-identical to source (%d bytes)", len(payload), len(src))
	}
	decoded, format, err := image.Decode(bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("decode payload as image: %v", err)
	}
	if format != "jpeg" {
		t.Errorf("decoded format = %q, want jpeg", format)
	}
	if b := decoded.Bounds(); b.Dx() != dim || b.Dy() != dim {
		t.Errorf("decoded bounds = %dx%d, want %dx%d", b.Dx(), b.Dy(), dim, dim)
	}
	if len(payload) <= 32*1024 {
		t.Errorf("payload = %d bytes, want > 32 KiB (the large frame must survive E2E)", len(payload))
	}
}

// TestBinaryPairAtomicUnderSlowConsumer defends acceptance #4 (and, best-effort,
// #6): under latest-wins dropping every DELIVERED frame is a complete pair — a
// frame_meta text immediately followed by ITS OWN binary payload, never a lone
// meta and never a torn pair — and the delivered seqs strictly increase. Each
// payload encodes its own seq in its first 8 bytes so a torn pair (meta paired
// with the wrong payload) is detectable. Must be -race clean: the single writer
// pump is the only writer.
func TestBinaryPairAtomicUnderSlowConsumer(t *testing.T) {
	ts, mgr := newBinaryTransportServer(t)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := dialAndDrainStatus(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	// Producer: flood N frames whose payload's first 8 bytes encode the seq
	// (padded to a real 64-byte binary body). Faster than the slow consumer, so
	// the latest-wins mailbox drops whole envelopes rather than reorder or tear.
	const n = 2000
	done := make(chan struct{})
	go func() {
		defer close(done)
		sink := stream.NewWSBinarySink(sess)
		for seq := uint64(1); seq <= n; seq++ {
			payload := make([]byte, 64)
			binary.BigEndian.PutUint64(payload[:8], seq)
			sink.SendFrame(seq, time.Now().UnixMilli(), "jpeg", 100, 100, payload, 0)
			if seq%32 == 0 {
				time.Sleep(100 * time.Microsecond)
			}
		}
	}()

	// Consumer: read pairs with a small sleep between them (slow consumer). Every
	// delivered pair must be complete and monotonic.
	const minPairs = 5
	deadline := time.Now().Add(10 * time.Second)
	var prev uint64
	pairs := 0
	for time.Now().Before(deadline) {
		rctx, rcancel := context.WithTimeout(ctx, time.Second)

		typA, msgA, err := c.Read(rctx)
		if err != nil {
			rcancel()
			break // natural end: producer drained and no more frames within the read window
		}
		if typA != websocket.MessageText {
			rcancel()
			t.Fatalf("pair %d: meta message type = %v, want text (frame_meta)", pairs, typA)
		}
		var meta frameMeta
		if err := json.Unmarshal(msgA, &meta); err != nil {
			rcancel()
			t.Fatalf("pair %d: unmarshal frame_meta: %v; raw=%s", pairs, err, msgA)
		}
		if meta.Type != "frame_meta" {
			rcancel()
			t.Fatalf("pair %d: meta.Type = %q, want frame_meta", pairs, meta.Type)
		}

		typB, msgB, err := c.Read(rctx)
		rcancel()
		if err != nil {
			t.Fatalf("torn pair: meta seq %d had no binary payload: %v", meta.Seq, err)
		}
		if typB != websocket.MessageBinary {
			t.Fatalf("torn pair: after meta seq %d got type %v, want binary payload", meta.Seq, typB)
		}
		if len(msgB) < 8 {
			t.Fatalf("payload for seq %d = %d bytes, want >= 8 (seq header)", meta.Seq, len(msgB))
		}
		payloadSeq := binary.BigEndian.Uint64(msgB[:8])
		if meta.Seq != payloadSeq {
			t.Fatalf("torn pair: meta seq %d != payload seq %d", meta.Seq, payloadSeq)
		}
		if meta.Seq <= prev {
			t.Fatalf("non-monotonic seq: got %d after %d (latest-wins must never reorder or replay)", meta.Seq, prev)
		}
		prev = meta.Seq
		pairs++

		time.Sleep(500 * time.Microsecond) // slow consumer: force the producer to outpace us

		if pairs >= minPairs {
			select {
			case <-done:
				// Producer finished and we have proven the invariant on enough
				// complete pairs; stop promptly to keep the test fast.
				deadline = time.Now()
			default:
			}
		}
	}

	if pairs < minPairs {
		t.Fatalf("observed %d complete pairs, want >= %d", pairs, minPairs)
	}
	if pairs > n {
		t.Fatalf("observed %d pairs, want <= %d delivered", pairs, n)
	}

	// Acceptance #6 (best-effort): the pump records one delivered frame per
	// completed pair, counting meta+payload bytes. We stopped before draining
	// every frame, so assert the minimum: deliveries and bytes are non-zero.
	snap := sess.Metrics().Snapshot()
	if snap.Counts.FramesDelivered == 0 {
		t.Errorf("FramesDelivered = 0, want > 0 (RecordSent must fire per delivered pair)")
	}
	if snap.Counts.BytesSentTotal == 0 {
		t.Errorf("BytesSentTotal = 0, want > 0 (meta+payload bytes counted per pair)")
	}
}
