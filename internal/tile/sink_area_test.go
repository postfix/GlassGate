package tile

import (
	"image/color"
	"testing"
	"time"
)

// TestChangedAreaSignalRiseAndDecay proves the Phase-24 changed-tile-area signal
// (ADAPT-01, D-04): sustained large-area delta frames drive RecentChangedAreaFraction
// high, and no-change delta frames decay it back toward zero (the settle signal).
func TestChangedAreaSignalRiseAndDecay(t *testing.T) {
	s, _ := newMetricsSink(t, Options{})
	const W, H = 2 * TileSize, 2 * TileSize // 4 tiles
	ts := time.Now().UnixMilli()
	colA := color.RGBA{20, 40, 60, 255}
	colB := color.RGBA{200, 120, 40, 255}

	// First frame: empty baseline → a FULL frame → excluded from the area signal.
	s.SendFrame(1, ts, "png", W, H, pngBytes(t, solidFrame(W, H, colA)), 0)
	if got := s.RecentChangedAreaFraction(); got != 0 {
		t.Fatalf("after first (full) frame area = %v, want 0 (full frames excluded)", got)
	}

	// Sustained all-changed delta frames (alternating colour each frame so every
	// tile differs): the EWMA climbs toward 1.0.
	for i := range 10 {
		col := colA
		if i%2 == 0 {
			col = colB
		}
		s.SendFrame(uint64(i+2), ts, "png", W, H, pngBytes(t, solidFrame(W, H, col)), 0)
	}
	if got := s.RecentChangedAreaFraction(); got < 0.9 {
		t.Fatalf("after sustained all-changed frames area = %v, want >= 0.9", got)
	}

	// Now feed identical (no-change) delta frames: the EWMA decays toward 0.
	still := solidFrame(W, H, colA)
	for i := range 20 {
		s.SendFrame(uint64(i+100), ts, "png", W, H, pngBytes(t, still), 0)
	}
	if got := s.RecentChangedAreaFraction(); got > 0.15 {
		t.Fatalf("after sustained no-change frames area = %v, want <= 0.15 (settled)", got)
	}
}

// TestChangedAreaExcludesForcedRefresh proves a forced periodic full-tile refresh
// (WIRE-05) does NOT spike the area signal: a refresh retransmits every tile but
// is not content motion, so on an idle page the area stays ~0 despite the refresh.
func TestChangedAreaExcludesForcedRefresh(t *testing.T) {
	// RefreshFrames:2 → every 2nd frame is a forced full-tile refresh.
	s, _ := newMetricsSink(t, Options{RefreshFrames: 2})
	const W, H = 2 * TileSize, 2 * TileSize
	ts := time.Now().UnixMilli()
	still := solidFrame(W, H, color.RGBA{80, 80, 80, 255})

	// Feed many identical frames. Frame 1 is full (empty baseline); every even
	// frame is a forced refresh (full → all tiles, excluded); the odd frames are
	// no-change deltas (0 tiles → area 0). The signal must stay ~0 throughout.
	for i := range 12 {
		s.SendFrame(uint64(i+1), ts, "png", W, H, pngBytes(t, still), 0)
	}
	if got := s.RecentChangedAreaFraction(); got > 0.05 {
		t.Fatalf("idle page with periodic refresh: area = %v, want ~0 (refresh spikes excluded)", got)
	}
}

// TestChangedAreaPartialDelta proves a partial-repaint delta frame moves the
// signal toward the changed FRACTION (one of four tiles ⇒ 0.25), not to 1.0 — so
// a browsing partial repaint reads as low area, distinct from full-viewport video.
func TestChangedAreaPartialDelta(t *testing.T) {
	s, _ := newMetricsSink(t, Options{})
	const W, H = 2 * TileSize, 2 * TileSize
	ts := time.Now().UnixMilli()
	base := color.RGBA{15, 15, 15, 255}

	// Frame 1 full (excluded); establish the baseline.
	f := solidFrame(W, H, base)
	s.SendFrame(1, ts, "png", W, H, pngBytes(t, f), 0)

	// Repeatedly change exactly ONE of the four tiles (alternating colour so it
	// keeps registering as changed): the EWMA converges toward 0.25.
	for i := range 25 {
		g := solidFrame(W, H, base)
		c := color.RGBA{uint8(10 + i*7), 90, 30, 255}
		fillTile(g, tileRects(W, H)[0], c) // top-left tile only
		s.SendFrame(uint64(i+2), ts, "png", W, H, pngBytes(t, g), 0)
	}
	got := s.RecentChangedAreaFraction()
	if got < 0.15 || got > 0.35 {
		t.Fatalf("sustained single-tile (of 4) change: area = %v, want ~0.25", got)
	}
}
