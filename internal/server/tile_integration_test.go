package server

// Real-Chromium end-to-end test for the Phase-23 tile transport (D-08, the hard
// bar). It drives ONE real headless Chromium as the THIN CLIENT — the browser a
// user points at the server — pointed at the served /browser/{id} page running
// the real web/client.js, and:
//
//  1. injects a known frame over the tile transport (a real tile.Sink packing the
//     real FrameEnvelope through the real capacity-1 mailbox + write pump) and
//     asserts the client canvas renders it PIXEL-CORRECTLY (lossless PNG tiles),
//     equal-or-crisper than the same frame over ws-binary (JPEG-q70);
//  2. forces mailbox drops mid-session (a burst outrunning the pump) and asserts
//     the canvas reconciles to pixel-correct once the periodic full-tile refresh
//     fires — the falsifiable no-freeze gate;
//  3. feeds a crafted out-of-bounds tile_frame manifest and asserts the client
//     REJECTS the whole frame (canvas untouched) instead of compositing garbage;
//  4. with tile disabled (auto config) asserts the fallback chain still streams
//     (client selects ws-binary and renders a frame).
//
// The server-side per-session Chromium is faked (fakeLaunch => sess.Page == nil),
// so exactly one real browser runs (the client) and the test owns the frame
// source entirely — no nested Chromium, no server-side navigation. Skipped when
// no Chromium binary is present, mirroring the other requireChromium tests.
//
// netem caveat (D-07): tc/netem is unavailable on this host, so drop-convergence
// is proven with PROGRAMMATIC drops (a burst forcing the latest-wins mailbox to
// drain undelivered envelopes), exactly as perf/BASELINE.md documents.

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/internal/stream"
	"github.com/postfix/GlassGate/internal/tile"
)

// newTileBrowserServer builds a fake-launcher (no server-side Chromium) server
// with WebRTC disabled (this phase tests the tile/WS canvas path, not the video
// path) and the streaming transport pinned to `transport`. Metrics are enabled so
// the drop counter is live. Returns the httptest server + the manager so the test
// can create a session and inject frames into its mailbox.
func newTileBrowserServer(t *testing.T, transport string) (*httptest.Server, *session.Manager) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Metrics.Enabled = true
	cfg.Streaming.Transport = transport
	cfg.WebRTC.Enabled = false
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(fakeLaunch)
	t.Cleanup(mgr.Shutdown)
	srv := New(cfg, mgr, logger)
	srv.pingInterval = time.Second
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr
}

// discardLogger is a no-op logger for the test-owned sinks.
func discardLogger() *slog.Logger { return slog.New(slog.NewJSONHandler(io.Discard, nil)) }

// openClient opens the thin-client page in the client browser, waits for load,
// and blocks until client.js has received caps and selected wantTransport
// (window.__ggTransport) — so the WS is connected and the compositor is ready.
func openClient(t *testing.T, br *rod.Browser, pageURL, wantTransport string) *rod.Page {
	t.Helper()
	page, err := br.Page(proto.TargetCreateTarget{URL: pageURL})
	if err != nil {
		t.Fatalf("open client page %s: %v", pageURL, err)
	}
	t.Cleanup(func() { _ = page.Close() })
	if err := page.Timeout(20 * time.Second).WaitLoad(); err != nil {
		t.Fatalf("wait page load: %v", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		res, err := page.Eval(`() => window.__ggTransport || ""`)
		if err == nil && res.Value.Str() == wantTransport {
			return page
		}
		if time.Now().After(deadline) {
			got := ""
			if res != nil {
				got = res.Value.Str()
			}
			t.Fatalf("client did not select %q transport within 15s; got %q", wantTransport, got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitPaintedSeq blocks until the client has PAINTED a frame with seq >= want
// (the __ggMetrics latency hook records seq inside the post-draw rAF, for both the
// tile and ws-binary paths), or the deadline elapses.
func waitPaintedSeq(t *testing.T, page *rod.Page, want uint64) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		res, err := page.Eval(`() => { const m = window.__ggMetrics; return (m && m.length) ? m[m.length-1].seq : -1; }`)
		if err == nil && res.Value.Int() >= int(want) {
			return
		}
		if time.Now().After(deadline) {
			last := -1
			if res != nil {
				last = res.Value.Int()
			}
			t.Fatalf("frame seq %d never painted (last painted seq = %d)", want, last)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// probePixels reads the client canvas backing-store size and the RGBA at each
// probe point via getImageData — the exact pixels the compositor drew.
func probePixels(t *testing.T, page *rod.Page, probes [][2]int) (int, int, [][4]int) {
	t.Helper()
	res, err := page.Eval(`(pts) => {
		const cv = document.getElementById('viewport');
		const cx = cv.getContext('2d');
		const px = [];
		for (const p of pts) {
			const d = cx.getImageData(p[0], p[1], 1, 1).data;
			px.push([d[0], d[1], d[2], d[3]]);
		}
		return { w: cv.width, h: cv.height, px: px };
	}`, probes)
	if err != nil {
		t.Fatalf("read canvas probes: %v", err)
	}
	w := int(res.Value.Get("w").Int())
	h := int(res.Value.Get("h").Int())
	arr := res.Value.Get("px").Arr()
	out := make([][4]int, len(arr))
	for i, e := range arr {
		c := e.Arr()
		out[i] = [4]int{int(c[0].Int()), int(c[1].Int()), int(c[2].Int()), int(c[3].Int())}
	}
	return w, h, out
}

// checkerSource builds a w x h two-colour checkerboard (crimson/blue) with `cell`-
// pixel squares. Two colours => the tile classifier routes every tile to LOSSLESS
// PNG (byte-exact round-trip). A fine (1px) colour checkerboard is the worst case
// for JPEG: 4:2:0 chroma subsampling bleeds the colours into purple mush, so
// ws-binary degrades on EVERY pixel where the tile path stays byte-exact — the
// crispness discriminator (measured: png_miss=0/4096, jpeg_q70_miss=4096/4096).
func checkerSource(w, h, cell int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	a := color.RGBA{220, 20, 60, 255}
	b := color.RGBA{20, 60, 220, 255}
	for y := range h {
		for x := range w {
			c := a
			if ((x/cell)+(y/cell))%2 == 1 {
				c = b
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// blockSource builds a w x h frame whose 4 quadrant-tiles are distinct solid
// colours keyed by variant v — a cheap way to make each burst frame a non-empty
// delta (different tiles change) so the mailbox actually has frames to drop.
func blockSource(w, h, v int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	cols := []color.RGBA{
		{uint8(v * 37), 40, 40, 255},
		{40, uint8(v * 53), 40, 255},
		{40, 40, uint8(v * 71), 255},
		{uint8(v * 29), 40, uint8(v * 17), 255},
	}
	half := w / 2
	halfH := h / 2
	quads := []image.Rectangle{
		image.Rect(0, 0, half, halfH),
		image.Rect(half, 0, w, halfH),
		image.Rect(0, halfH, half, h),
		image.Rect(half, halfH, w, h),
	}
	for i, q := range quads {
		draw := cols[i]
		for y := q.Min.Y; y < q.Max.Y; y++ {
			for x := q.Min.X; x < q.Max.X; x++ {
				img.SetRGBA(x, y, draw)
			}
		}
	}
	return img
}

func pngBytesOf(t *testing.T, img *image.RGBA) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return b.Bytes()
}

func jpegBytesOf(t *testing.T, img *image.RGBA, q int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: q}); err != nil {
		t.Fatalf("jpeg encode: %v", err)
	}
	return b.Bytes()
}

func gridProbes(w, h, step int) [][2]int {
	var out [][2]int
	for y := step / 2; y < h; y += step {
		for x := step / 2; x < w; x += step {
			out = append(out, [2]int{x, y})
		}
	}
	return out
}

func absInt(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// mismatches counts probe points whose rendered pixel differs from the source by
// more than tol on any channel.
func mismatches(src *image.RGBA, probes [][2]int, px [][4]int, tol int) int {
	n := 0
	for i, p := range probes {
		w := src.RGBAAt(p[0], p[1])
		g := px[i]
		if absInt(int(w.R)-g[0]) > tol || absInt(int(w.G)-g[1]) > tol || absInt(int(w.B)-g[2]) > tol {
			n++
		}
	}
	return n
}

// brightSource builds a w x h frame of four saturated primary quadrants — clearly
// distinct from the client's #1e1e1e (30,30,30) init fill, so "a frame painted"
// is unambiguous even after JPEG and canvas scaling.
func brightSource(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	cols := []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}, {255, 255, 0, 255}}
	half, halfH := w/2, h/2
	quads := []image.Rectangle{
		image.Rect(0, 0, half, halfH),
		image.Rect(half, 0, w, halfH),
		image.Rect(0, halfH, half, h),
		image.Rect(half, halfH, w, h),
	}
	for i, q := range quads {
		c := cols[i]
		for y := q.Min.Y; y < q.Max.Y; y++ {
			for x := q.Min.X; x < q.Max.X; x++ {
				img.SetRGBA(x, y, c)
			}
		}
	}
	return img
}

// nonBlankFraction returns the fraction of canvas pixels that differ from the
// #1e1e1e (30,30,30) init fill — i.e. pixels a real frame painted. ~0 for a blank
// canvas, ~1 once a frame covers it.
func nonBlankFraction(t *testing.T, page *rod.Page) float64 {
	t.Helper()
	res, err := page.Eval(`() => {
		const cv = document.getElementById('viewport');
		const cx = cv.getContext('2d');
		const d = cx.getImageData(0, 0, cv.width, cv.height).data;
		let painted = 0, total = 0;
		for (let i = 0; i < d.length; i += 4) {
			const r = d[i], g = d[i+1], b = d[i+2];
			if (Math.abs(r-30) > 16 || Math.abs(g-30) > 16 || Math.abs(b-30) > 16) painted++;
			total++;
		}
		return total ? painted / total : 0;
	}`)
	if err != nil {
		t.Fatalf("measure non-blank fraction: %v", err)
	}
	return res.Value.Num()
}

// TestTileBrowserPixelCorrectVsWSBinary (D-08a): the tile canvas renders the same
// content PIXEL-CORRECTLY vs the ws-binary path (equal-or-crisper on hard edges).
func TestTileBrowserPixelCorrectVsWSBinary(t *testing.T) {
	cfg := config.Defaults()
	requireChromium(t, cfg)
	ts, mgr := newTileBrowserServer(t, "tile")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "tile")

	const w, h = 512, 512
	// A 1px two-colour checkerboard: lossless (2 colours => PNG) through the tile
	// path, but the worst case for JPEG 4:2:0 chroma subsampling (colour bleed on
	// every pixel) through ws-binary — so it discriminates crisp from blurred.
	src := checkerSource(w, h, 1)
	probes := gridProbes(w, h, 8)
	const tol = 24

	// Tile transport: a real tile.Sink packs the FrameEnvelope through the real
	// mailbox + pump; the client composites the decoded tiles.
	tsink := tile.NewSink(sess, discardLogger(), tile.Options{})
	tsink.SendFrame(1, 0, "png", w, h, pngBytesOf(t, src), 0)
	waitPaintedSeq(t, page, 1)

	cw, ch, tilePx := probePixels(t, page, probes)
	if cw != w || ch != h {
		t.Fatalf("canvas backing store %dx%d not pinned to server dims %dx%d", cw, ch, w, h)
	}
	tileMiss := mismatches(src, probes, tilePx, tol)

	// ws-binary transport: same source, whole-frame JPEG-q70, same client.
	wssink := stream.NewWSBinarySink(sess)
	wssink.SendFrame(2, 0, "jpeg", w, h, jpegBytesOf(t, src, 70), 0)
	waitPaintedSeq(t, page, 2)
	_, _, wsPx := probePixels(t, page, probes)
	wsMiss := mismatches(src, probes, wsPx, tol)

	// Correctness: the tile canvas is byte-exact vs the source at every probe
	// (lossless PNG tiles composited 1:1 onto the pinned canvas).
	if tileMiss != 0 {
		t.Errorf("tile canvas not pixel-correct: %d/%d probes differ from source (want 0 — tile is lossless PNG)", tileMiss, len(probes))
	}
	// Equal-or-crisper: ws-binary q70 is strictly worse on the same content
	// (chroma bleed), degrading a large fraction of probes the tile path keeps exact.
	if wsMiss <= tileMiss {
		t.Errorf("tile not crisper than ws-binary: tileMiss=%d wsMiss=%d (want ws-binary strictly worse)", tileMiss, wsMiss)
	}
	if wsMiss < len(probes)/4 {
		t.Errorf("ws-binary degradation weaker than expected: wsMiss=%d/%d (want a large fraction)", wsMiss, len(probes))
	}
	t.Logf("pixel-correct + crisper: tile mismatches=%d/%d (byte-exact); ws-binary q70 mismatches=%d/%d (JPEG chroma bleed)",
		tileMiss, len(probes), wsMiss, len(probes))
}

// TestTileBrowserDropConvergence (D-08b / D-07): after forced mailbox drops the
// canvas reconciles to pixel-correct once the periodic full-tile refresh fires —
// the falsifiable no-freeze gate, proven end-to-end in a real browser.
func TestTileBrowserDropConvergence(t *testing.T) {
	cfg := config.Defaults()
	requireChromium(t, cfg)
	ts, mgr := newTileBrowserServer(t, "tile")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "tile")

	const w, h = 512, 512
	probes := gridProbes(w, h, 24)
	const tol = 16
	// RefreshFrames small so the periodic full-tile refresh fires quickly while
	// content is static after the burst.
	tsink := tile.NewSink(sess, discardLogger(), tile.Options{RefreshFrames: 6})

	// Frame 1 (C0): full frame, delivered. Canvas = C0.
	c0 := blockSource(w, h, 1)
	tsink.SendFrame(1, 0, "png", w, h, pngBytesOf(t, c0), 0)
	waitPaintedSeq(t, page, 1)

	// Force mailbox drops: flood the capacity-1 latest-wins mailbox with valid
	// filler full-frame envelopes far faster than the single-writer pump can drain
	// them to the client, so the mailbox drains (drops) the undelivered ones. Each
	// is a real tile_frame (one whole-frame PNG tile) the client would composite
	// if delivered — most are dropped, exactly the WIRE-04 latest-wins behavior.
	fillerPNG := pngBytesOf(t, blockSource(w, h, 9))
	for i := range 300 {
		meta := fmt.Sprintf(`{"type":"tile_frame","seq":%d,"ts":0,"w":%d,"h":%d,"full":true,"tiles":[{"x":0,"y":0,"w":%d,"h":%d,"format":"png","off":0,"len":%d}]}`,
			100+i, w, h, w, h, len(fillerPNG))
		sess.SendFrameEnvelope(session.FrameEnvelope{Meta: []byte(meta), Payload: fillerPNG})
	}
	if snap := sess.Metrics().Snapshot(); snap.Counts.FramesDropped == 0 {
		t.Fatalf("flood did not force any mailbox drops (FramesDropped=0); cannot prove convergence-after-drop")
	}

	// The true current content is now `final`. A periodic full-tile refresh (a full
	// frame; RefreshFrames small so a boundary is crossed quickly) reconciles the
	// stale, drop-corrupted canvas. Drive `final` frames and poll the real client
	// canvas until it is pixel-correct within the refresh window (tsink pins the
	// canvas to server dims, so probes read 1:1).
	final := checkerSource(w, h, 1)
	finalPNG := pngBytesOf(t, final)
	deadline := time.Now().Add(15 * time.Second)
	seq := uint64(1000)
	converged := false
	for time.Now().Before(deadline) {
		tsink.SendFrame(seq, 0, "png", w, h, finalPNG, 0)
		seq++
		time.Sleep(60 * time.Millisecond)
		_, _, px := probePixels(t, page, probes)
		if mismatches(final, probes, px, tol) == 0 {
			converged = true
			break
		}
	}
	if !converged {
		t.Fatal("canvas did NOT reconcile to pixel-correct after drops + periodic refresh (no-freeze gate FAILED)")
	}
	t.Logf("no-freeze: flooded the mailbox to force drops mid-session, canvas reconciled to pixel-correct within the refresh interval")
}

// TestTileBrowserManifestRejection (security / trust boundary): a crafted tile_
// frame manifest whose off/len are out of the Payload bounds is REJECTED whole by
// the client (no OOB read, no partial composite) — the canvas is left untouched.
func TestTileBrowserManifestRejection(t *testing.T) {
	cfg := config.Defaults()
	requireChromium(t, cfg)
	ts, mgr := newTileBrowserServer(t, "tile")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "tile")

	const w, h = 512, 512
	src := checkerSource(w, h, 1)
	probes := gridProbes(w, h, 24)
	const tol = 16

	// Paint a known-good full frame first, then snapshot the canvas.
	tsink := tile.NewSink(sess, discardLogger(), tile.Options{})
	tsink.SendFrame(1, 0, "png", w, h, pngBytesOf(t, src), 0)
	waitPaintedSeq(t, page, 1)
	_, _, before := probePixels(t, page, probes)
	if mismatches(src, probes, before, tol) != 0 {
		t.Fatal("baseline good frame did not render pixel-correct")
	}

	// Inject crafted manifests directly (bypassing the Sink) whose off/len exceed
	// / underflow the tiny payload. Each MUST be rejected whole: the compositor
	// never slices out of bounds. Send them ONE AT A TIME, waiting for each to be
	// rejected before the next — the capacity-1 latest-wins mailbox would otherwise
	// drop an undelivered crafted frame, and the client cannot reject what it never
	// received. Serializing isolates the CLIENT bounds-check from the mailbox race,
	// so a shortfall here would be a genuine client-side gap, not a delivery drop.
	tiny := []byte("not-an-image")
	crafted := []string{
		fmt.Sprintf(`{"type":"tile_frame","seq":900001,"ts":0,"w":%d,"h":%d,"full":false,"tiles":[{"x":0,"y":0,"w":256,"h":256,"format":"png","off":0,"len":9999999}]}`, w, h), // off+len > payload
		fmt.Sprintf(`{"type":"tile_frame","seq":900002,"ts":0,"w":%d,"h":%d,"full":false,"tiles":[{"x":0,"y":0,"w":256,"h":256,"format":"png","off":-4,"len":8}]}`, w, h),      // negative off
		fmt.Sprintf(`{"type":"tile_frame","seq":900003,"ts":0,"w":%d,"h":%d,"full":false,"tiles":[{"x":0,"y":0,"w":256,"h":256,"format":"png","off":100000,"len":1}]}`, w, h),  // off past end
	}
	for i, meta := range crafted {
		sess.SendFrameEnvelope(session.FrameEnvelope{Meta: []byte(meta), Payload: tiny})
		want := i + 1
		deadline := time.Now().Add(10 * time.Second)
		for {
			res, err := page.Eval(`() => (window.__ggTileStats ? window.__ggTileStats.rejected : 0)`)
			if err == nil && res.Value.Int() >= want {
				break
			}
			if time.Now().After(deadline) {
				got := -1
				if res != nil {
					got = res.Value.Int()
				}
				t.Fatalf("crafted manifest #%d not rejected (client composited it or delivery stalled); rejected=%d want>=%d", want, got, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	// The canvas MUST be exactly what the last good frame drew — no crash, no OOB,
	// no garbage composited.
	_, _, after := probePixels(t, page, probes)
	if mismatches(src, probes, after, tol) != 0 {
		t.Error("canvas was corrupted by a crafted tile_frame manifest (should have been rejected untouched)")
	}
	// And the page is still alive + streaming: a fresh full-tile frame still
	// renders (ForceKeyframe so the identical content is re-sent as a full frame
	// rather than skipped as a 0-change delta).
	tsink.ForceKeyframe()
	tsink.SendFrame(900100, 0, "png", w, h, pngBytesOf(t, src), 0)
	waitPaintedSeq(t, page, 900100)
	t.Logf("manifest robustness: 3 crafted OOB/negative/overflow manifests rejected whole; canvas intact; stream alive")
}

// TestTileBrowserFallbackStreams (WIRE-03): with tile NOT configured (auto), the
// fallback chain resolves to ws-binary and still streams a frame to the canvas.
func TestTileBrowserFallbackStreams(t *testing.T) {
	cfg := config.Defaults()
	requireChromium(t, cfg)
	ts, mgr := newTileBrowserServer(t, "auto")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	// auto config => client pref "auto" => selects ws-binary (tile only when
	// explicitly configured), proving the tile→ws-binary fallback.
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "ws-binary")

	// A bright 4-quadrant frame so "painted" is unambiguous vs the #1e1e1e init
	// fill. ws-binary is grow-only (it may stretch a sub-window frame), so assert
	// the canvas is non-blank rather than pixel-exact — the point is that the
	// fallback STREAMS a frame, not that ws-binary is crisp.
	const w, h = 640, 480
	src := brightSource(w, h)
	wssink := stream.NewWSBinarySink(sess)
	wssink.SendFrame(1, 0, "jpeg", w, h, jpegBytesOf(t, src, 70), 0)
	waitPaintedSeq(t, page, 1)

	nonBlank := nonBlankFraction(t, page)
	if nonBlank < 0.9 {
		t.Errorf("fallback (ws-binary) frame did not render: only %.0f%% of the canvas is non-blank (want a frame painted over the init fill)", nonBlank*100)
	}
	t.Logf("fallback: tile disabled → client selected ws-binary → frame streamed and rendered (%.0f%% of canvas painted)", nonBlank*100)
}
