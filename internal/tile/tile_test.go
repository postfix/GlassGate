package tile

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// TestTileRects covers the fixed 256x256 grid with edge clipping (TILE-01): a
// 1366x768 frame is 6x3 = 18 tiles with clipped right/bottom edges, and a
// 512x256 frame is exactly two full tiles.
func TestTileRects(t *testing.T) {
	rects := tileRects(1366, 768)
	if len(rects) != 18 {
		t.Fatalf("1366x768: got %d tiles, want 18", len(rects))
	}
	// The bottom-right tile is clipped to the frame bounds (1366-5*256=86 wide,
	// 768-2*256=256 tall).
	last := rects[len(rects)-1]
	if last != image.Rect(1280, 512, 1366, 768) {
		t.Fatalf("clipped edge tile = %v, want (1280,512)-(1366,768)", last)
	}

	two := tileRects(2*TileSize, TileSize)
	if len(two) != 2 {
		t.Fatalf("512x256: got %d tiles, want 2", len(two))
	}
	if two[0] != image.Rect(0, 0, 256, 256) || two[1] != image.Rect(256, 0, 512, 256) {
		t.Fatalf("512x256 tiles = %v", two)
	}
}

// stripImage builds a 1-row RGBA with n distinct colours so a tile spanning it
// has exactly n unique colours (mirrors the Phase-21 metrics_test primitive).
func stripImage(n int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, n, 1))
	for x := range n {
		img.SetRGBA(x, 0, color.RGBA{R: uint8(x & 0xff), G: uint8((x >> 8) & 0xff), B: uint8((x >> 4) & 0xff), A: 255})
	}
	return img
}

// TestClassifierBoundary is the exact 256-vs-257 early-exit boundary (TILE-02,
// D-06): 256 colours -> exact count, not exceeded (lossless-eligible); 257 ->
// early-exit, exceeded (routed lossy).
func TestClassifierBoundary(t *testing.T) {
	at := stripImage(ColourThreshold)
	if c, ex := tileColourCount(at, at.Bounds(), ColourThreshold); ex || c != ColourThreshold {
		t.Fatalf("exactly %d colours: got count=%d exceeded=%v, want %d/false", ColourThreshold, c, ex, ColourThreshold)
	}
	over := stripImage(ColourThreshold + 1)
	if c, ex := tileColourCount(over, over.Bounds(), ColourThreshold); !ex || c != ColourThreshold+1 {
		t.Fatalf(">%d colours: got count=%d exceeded=%v, want %d/true", ColourThreshold, c, ex, ColourThreshold+1)
	}
	// Text-like 2-colour tile is comfortably lossless-eligible.
	two := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			if (x+y)%2 == 0 {
				two.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
			} else {
				two.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			}
		}
	}
	if c, ex := tileColourCount(two, two.Bounds(), ColourThreshold); ex || c != 2 {
		t.Fatalf("2-colour tile: got count=%d exceeded=%v, want 2/false", c, ex)
	}
}

// TestPNGLosslessRoundTrip is the crisp-text guarantee (D-06): a <=256-colour
// tile PNG-encoded then decoded is byte-identical to the source pixels.
func TestPNGLosslessRoundTrip(t *testing.T) {
	// A 256x256 text-like tile: black glyph strokes on white (2 colours).
	src := image.NewRGBA(image.Rect(0, 0, TileSize, TileSize))
	for y := range TileSize {
		for x := range TileSize {
			if (x/4+y/4)%3 == 0 {
				src.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
			} else {
				src.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			}
		}
	}
	if _, ex := tileColourCount(src, src.Bounds(), ColourThreshold); ex {
		t.Fatal("precondition: text tile should be <=256 colours (lossless-eligible)")
	}
	enc, err := encodeTilePNG(src, src.Bounds())
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	dec, err := png.Decode(bytes.NewReader(enc))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	got := toRGBA(dec)
	if !bytes.Equal(got.Pix, src.Pix) {
		t.Fatal("PNG round-trip is NOT byte-identical (lossless guarantee broken)")
	}
}

// TestFNVDiffSameRegionDifferentContent is the adversarial collision guard
// (TILE-01, D-05): the SAME tile region across two frames with DIFFERENT content
// MUST produce different hashes (a collision would be a silently-stale tile).
// Non-tautological — it changes only one of two identical white tiles and proves
// the changed one's hash flips while the untouched one's does not.
func TestFNVDiffSameRegionDifferentContent(t *testing.T) {
	mk := func() *image.RGBA { return solidFrame(2*TileSize, TileSize, color.RGBA{255, 255, 255, 255}) }
	rects := tileRects(2*TileSize, TileSize)
	if len(rects) != 2 {
		t.Fatalf("want 2 tiles, got %d", len(rects))
	}
	prev, cur := mk(), mk()
	// Change ONLY the right tile's content (same region, different content).
	fillTile(cur, rects[1], color.RGBA{10, 20, 30, 255})

	if tileHash(prev, rects[0]) != tileHash(cur, rects[0]) {
		t.Error("left tile unchanged but hash differs")
	}
	if tileHash(prev, rects[1]) == tileHash(cur, rects[1]) {
		t.Error("right tile changed but hash identical (collision — silently-stale tile)")
	}
}

// TestEncodeTileClassifies proves encodeTile routes by colour count: a
// few-colour tile -> lossless "png"; a many-colour tile -> lossy "jpeg" (the
// default, non-WebP options).
func TestEncodeTileClassifies(t *testing.T) {
	// 2-colour tile -> png.
	text := solidFrame(TileSize, TileSize, color.RGBA{0, 0, 0, 255})
	fillTile(text, image.Rect(0, 0, TileSize, TileSize/2), color.RGBA{255, 255, 255, 255})
	if _, format, err := encodeTile(text, text.Bounds(), false); err != nil || format != "png" {
		t.Fatalf("2-colour tile: format=%q err=%v, want png/nil", format, err)
	}
	// A >256-colour gradient tile -> jpeg.
	photo := image.NewRGBA(image.Rect(0, 0, TileSize, TileSize))
	for y := range TileSize {
		for x := range TileSize {
			photo.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), uint8(x ^ y), 255})
		}
	}
	if _, ex := tileColourCount(photo, photo.Bounds(), ColourThreshold); !ex {
		t.Fatal("precondition: gradient tile should exceed 256 colours")
	}
	if _, format, err := encodeTile(photo, photo.Bounds(), false); err != nil || format != "jpeg" {
		t.Fatalf(">256-colour tile: format=%q err=%v, want jpeg/nil", format, err)
	}
}
