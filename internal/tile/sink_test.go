package tile

import (
	"image"
	"image/color"
	"testing"
)

// TestBuildFrameEmptyBaselineAllTiles: a fresh Sink (empty baseline) emits EVERY
// tile — a full-tile frame, never a partial first frame (TILE-01).
func TestBuildFrameEmptyBaselineAllTiles(t *testing.T) {
	s := newBuildSink(Options{})
	frame := solidFrame(2*TileSize, TileSize, color.RGBA{200, 100, 50, 255})
	updates, err := s.buildFrame("png", 2*TileSize, TileSize, pngBytes(t, frame))
	if err != nil {
		t.Fatalf("buildFrame: %v", err)
	}
	if len(updates) != 2 {
		t.Fatalf("empty baseline: got %d changed tiles, want 2 (all)", len(updates))
	}
	// Every update carries a rect, encoded bytes, format, and hash (the Phase-23
	// seam shape).
	for _, u := range updates {
		if u.Rect.Empty() || len(u.Data) == 0 || u.Format == "" || u.Hash == 0 {
			t.Fatalf("malformed tileUpdate: %+v", struct {
				Rect   image.Rectangle
				Format string
				Bytes  int
				Hash   uint64
			}{u.Rect, u.Format, len(u.Data), u.Hash})
		}
	}
}

// TestBuildFrameOnlyChangedTiles: two successive frames differing in exactly one
// tile emit exactly that one tile (TILE-01 dirty-tile diff).
func TestBuildFrameOnlyChangedTiles(t *testing.T) {
	s := newBuildSink(Options{})
	white := color.RGBA{255, 255, 255, 255}
	f1 := solidFrame(2*TileSize, TileSize, white)
	if _, err := s.buildFrame("png", 2*TileSize, TileSize, pngBytes(t, f1)); err != nil {
		t.Fatalf("frame 1: %v", err)
	}
	// Frame 2 = frame 1 with only the right tile changed.
	f2 := solidFrame(2*TileSize, TileSize, white)
	rightTile := image.Rect(TileSize, 0, 2*TileSize, TileSize)
	fillTile(f2, rightTile, color.RGBA{10, 20, 30, 255})

	updates, err := s.buildFrame("png", 2*TileSize, TileSize, pngBytes(t, f2))
	if err != nil {
		t.Fatalf("frame 2: %v", err)
	}
	if len(updates) != 1 {
		t.Fatalf("got %d changed tiles, want exactly 1", len(updates))
	}
	if updates[0].Rect != rightTile {
		t.Fatalf("changed tile rect = %v, want %v", updates[0].Rect, rightTile)
	}

	// Frame 3 identical to frame 2 -> zero changed tiles.
	updates, err = s.buildFrame("png", 2*TileSize, TileSize, pngBytes(t, f2))
	if err != nil {
		t.Fatalf("frame 3: %v", err)
	}
	if len(updates) != 0 {
		t.Fatalf("identical frame: got %d changed tiles, want 0", len(updates))
	}
}

// TestForceKeyframeResetsBaseline: after the baseline has converged (0 changed),
// ForceKeyframe makes the next identical frame emit ALL tiles again (TILE-01,
// the connect/reconnect/resize/navigation full-tile guarantee).
func TestForceKeyframeResetsBaseline(t *testing.T) {
	s := newBuildSink(Options{})
	frame := solidFrame(2*TileSize, TileSize, color.RGBA{123, 45, 67, 255})
	payload := pngBytes(t, frame)

	if _, err := s.buildFrame("png", 2*TileSize, TileSize, payload); err != nil {
		t.Fatalf("frame 1: %v", err)
	}
	u, err := s.buildFrame("png", 2*TileSize, TileSize, payload)
	if err != nil {
		t.Fatalf("frame 2: %v", err)
	}
	if len(u) != 0 {
		t.Fatalf("converged frame: got %d changed, want 0", len(u))
	}

	s.ForceKeyframe()
	u, err = s.buildFrame("png", 2*TileSize, TileSize, payload)
	if err != nil {
		t.Fatalf("post-keyframe frame: %v", err)
	}
	if len(u) != 2 {
		t.Fatalf("post-ForceKeyframe: got %d changed, want 2 (all tiles)", len(u))
	}
}

// TestDedupReuseSkipsReEncode: a changed tile whose content hash is already
// cached reuses the exact cached encoded bytes (no re-encode) — the TILE-03
// content-addressed dedup. Proven by the returned Data sharing the same backing
// array as the earlier tile's Data.
func TestDedupReuseSkipsReEncode(t *testing.T) {
	s := newBuildSink(Options{})
	red := color.RGBA{220, 20, 20, 255}
	blue := color.RGBA{20, 20, 220, 255}

	// Frame 1: left=red, right=blue. Both encoded + cached.
	f1 := solidFrame(2*TileSize, TileSize, blue)
	leftTile := image.Rect(0, 0, TileSize, TileSize)
	rightTile := image.Rect(TileSize, 0, 2*TileSize, TileSize)
	fillTile(f1, leftTile, red)
	u1, err := s.buildFrame("png", 2*TileSize, TileSize, pngBytes(t, f1))
	if err != nil {
		t.Fatalf("frame 1: %v", err)
	}
	var redData []byte
	for _, u := range u1 {
		if u.Rect == leftTile {
			redData = u.Data
		}
	}
	if redData == nil {
		t.Fatal("frame 1 did not emit the left (red) tile")
	}

	// Frame 2: left stays red (unchanged, skipped); right becomes red (changed,
	// but its content hash == the cached left-red tile -> reuse).
	f2 := solidFrame(2*TileSize, TileSize, red) // both tiles red
	u2, err := s.buildFrame("png", 2*TileSize, TileSize, pngBytes(t, f2))
	if err != nil {
		t.Fatalf("frame 2: %v", err)
	}
	if len(u2) != 1 || u2[0].Rect != rightTile {
		t.Fatalf("frame 2: got %d updates (%v), want 1 for the right tile", len(u2), u2)
	}
	if &u2[0].Data[0] != &redData[0] {
		t.Fatal("dedup MISS: the recurring red tile was re-encoded instead of reusing cached bytes")
	}
}

// TestDedupCacheBoundedViaSink drives a long frame sequence whose tiles are ALL
// distinct (novel content every tile), overflowing the dedup cap, and asserts
// the per-Sink cache is memory-bounded at exactly dedupCap with LRU eviction
// (TILE-03, D-08). Each tile is a distinct solid colour (1 colour -> PNG, fast).
func TestDedupCacheBoundedViaSink(t *testing.T) {
	s := newBuildSink(Options{})
	const cols, rows = 6, 3 // 18 tiles per frame at 256x256
	w, h := cols*TileSize, rows*TileSize
	// frames * 18 must exceed dedupCap (512) -> 30*18 = 540 distinct tiles.
	const frames = 30
	counter := 0
	for f := range frames {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for _, r := range tileRects(w, h) {
			// A globally-unique solid colour per (frame,tile) => a unique hash.
			c := color.RGBA{uint8(counter & 0xff), uint8((counter >> 8) & 0xff), uint8((counter >> 16) & 0xff), 255}
			fillTile(img, r, c)
			counter++
		}
		s.ForceKeyframe() // force every tile to be treated as changed each frame
		if _, err := s.buildFrame("png", w, h, pngBytes(t, img)); err != nil {
			t.Fatalf("frame %d: %v", f, err)
		}
		if got := s.dedup.len(); got > dedupCap {
			t.Fatalf("frame %d: dedup cache len %d exceeds cap %d", f, got, dedupCap)
		}
	}
	if got := s.dedup.len(); got != dedupCap {
		t.Fatalf("after %d distinct tiles (>cap): dedup len = %d, want exactly %d", counter, got, dedupCap)
	}
}

// TestDecodeSafetyDimsMismatch: when the caller pins the CDP-reported dims, a
// frame whose real (header) size differs is dropped rather than decoded — the
// frame's size is the pinned CDP metadata, never an attacker-declared header
// field (security_relevant, D-04).
func TestDecodeSafetyDimsMismatch(t *testing.T) {
	s := newBuildSink(Options{})
	frame := solidFrame(2*TileSize, TileSize, color.RGBA{1, 2, 3, 255})
	payload := pngBytes(t, frame) // real size 512x256

	// Pin a DIFFERENT size -> mismatch -> error (frame dropped upstream).
	if _, err := s.buildFrame("png", 640, 480, payload); err == nil {
		t.Fatal("dims mismatch: buildFrame accepted a frame whose header size != pinned dims")
	}
	// Pinned dims matching the real size -> accepted.
	if _, err := s.buildFrame("png", 2*TileSize, TileSize, payload); err != nil {
		t.Fatalf("matching dims should decode: %v", err)
	}
	// Garbage payload -> decode error, never a panic/alloc.
	if _, err := s.buildFrame("png", 0, 0, []byte("not an image")); err == nil {
		t.Fatal("garbage payload should error")
	}
}

// TestSendFrameRecordsMetric drives the full FrameSink path (not just buildFrame)
// through a real session with metrics enabled, proving SendFrame runs the
// pipeline and records the honest encode metric (PERF-01) without a wire
// envelope (Phase 22 boundary).
func TestSendFrameRecordsMetric(t *testing.T) {
	s, sess := newMetricsSink(t, Options{})
	frame := solidFrame(2*TileSize, TileSize, color.RGBA{200, 50, 50, 255})
	s.SendFrame(1, 123, "png", 2*TileSize, TileSize, pngBytes(t, frame), 0)

	snap := sess.Metrics().Snapshot()
	if snap.LocalhostValid.RawSizeBytes.P50 <= 0 {
		t.Fatalf("SendFrame recorded changed-tile bytes p50 = %v, want > 0", snap.LocalhostValid.RawSizeBytes.P50)
	}
}

// TestSendFrameBadFrameDropped: a decode failure in SendFrame drops the frame
// and keeps the stream alive (no panic, no metric), like the WS/codec paths.
func TestSendFrameBadFrameDropped(t *testing.T) {
	s, sess := newMetricsSink(t, Options{})
	s.SendFrame(1, 123, "png", 100, 100, []byte("garbage"), 0)
	if snap := sess.Metrics().Snapshot(); snap.LocalhostValid.RawSizeBytes.P50 != 0 {
		t.Fatal("a bad frame should not record an encode sample")
	}
}

// TestLossyOptionEncodes proves the lossy-WebP option is wired and both build
// legs produce valid lossy bytes for a >256-colour tile: "webp" under cgo, the
// "jpeg" fallback under CGO_ENABLED=0. Either way the tile is emitted non-empty.
func TestLossyOptionEncodes(t *testing.T) {
	s := newBuildSink(Options{LossyWebP: true})
	photo := image.NewRGBA(image.Rect(0, 0, TileSize, TileSize))
	for y := range TileSize {
		for x := range TileSize {
			photo.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), uint8(x * y), 255})
		}
	}
	updates, err := s.buildFrame("png", TileSize, TileSize, pngBytes(t, photo))
	if err != nil {
		t.Fatalf("buildFrame: %v", err)
	}
	if len(updates) != 1 {
		t.Fatalf("got %d tiles, want 1", len(updates))
	}
	if len(updates[0].Data) == 0 {
		t.Fatal("lossy tile encoded to zero bytes")
	}
	if f := updates[0].Format; f != "webp" && f != "jpeg" {
		t.Fatalf("lossy tile format = %q, want webp (cgo) or jpeg (cgo-free)", f)
	}
}
