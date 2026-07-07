package main

import (
	"image"
	"image/color"
	"testing"
)

// stripImage builds a 0-origin RGBA of the given width×1 with each column a
// distinct colour, so a tile spanning it has exactly `n` unique colours.
func stripImage(n int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, n, 1))
	for x := 0; x < n; x++ {
		img.SetRGBA(x, 0, color.RGBA{R: uint8(x & 0xff), G: uint8((x >> 8) & 0xff), B: uint8((x >> 4) & 0xff), A: 255})
	}
	return img
}

func TestClassifierEarlyExitAtThreshold(t *testing.T) {
	// Exactly threshold colours → exact count, not exceeded.
	const threshold = 256
	img := stripImage(threshold)
	full := img.Bounds()
	if c, ex := tileColourCount(img, full, threshold); ex || c != threshold {
		t.Fatalf("exactly %d colours: got count=%d exceeded=%v, want %d/false", threshold, c, ex, threshold)
	}

	// One more than threshold → early-exit, exceeded, count == threshold+1.
	img2 := stripImage(threshold + 1)
	if c, ex := tileColourCount(img2, img2.Bounds(), threshold); !ex || c != threshold+1 {
		t.Fatalf(">%d colours: got count=%d exceeded=%v, want %d/true", threshold, c, ex, threshold+1)
	}

	// Small threshold proves it stops at the cap (does not report the true 5).
	small := stripImage(5)
	if c, ex := tileColourCount(small, small.Bounds(), 4); !ex || c != 5 {
		t.Fatalf("5 colours vs threshold 4: got count=%d exceeded=%v, want 5/true", c, ex)
	}

	// Few-colour text-like tile (2 colours) is comfortably lossless-eligible.
	two := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			if (x+y)%2 == 0 {
				two.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
			} else {
				two.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
			}
		}
	}
	if c, ex := tileColourCount(two, two.Bounds(), 256); ex || c != 2 {
		t.Fatalf("2-colour tile: got count=%d exceeded=%v, want 2/false", c, ex)
	}
}

func TestFNVDiffDetectsSameRegionChange(t *testing.T) {
	// A 512×256 image = two 256×256 tiles side by side, both white.
	const tile = 256
	mk := func() *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 2*tile, tile))
		for i := range img.Pix {
			img.Pix[i] = 255 // opaque white
		}
		return img
	}
	rects := tileRects(2*tile, tile, tile)
	if len(rects) != 2 {
		t.Fatalf("expected 2 tiles, got %d", len(rects))
	}

	prev := mk()
	cur := mk()
	// Change ONLY the right tile's content (same region across frames, different
	// content — the TILE-01 adversarial case).
	for y := 0; y < tile; y++ {
		for x := tile; x < 2*tile; x++ {
			cur.SetRGBA(x, y, color.RGBA{10, 20, 30, 255})
		}
	}

	ph := frameHashes(prev, rects)
	ch := frameHashes(cur, rects)
	if ph[0] != ch[0] {
		t.Errorf("left tile unchanged but hash differs: %d vs %d", ph[0], ch[0])
	}
	if ph[1] == ch[1] {
		t.Errorf("right tile changed but hash identical: %d", ph[1])
	}
	if got := changedCount(ph, ch); got != 1 {
		t.Errorf("changedCount = %d, want 1", got)
	}
}

func TestBandwidthFractionMath(t *testing.T) {
	cases := []struct {
		changed, full int
		want          float64
	}{
		{0, 1000, 0.0},
		{250, 1000, 0.25},
		{1000, 1000, 1.0},
		{1500, 1000, 1.5}, // navigate-style: per-tile overhead can exceed baseline
		{500, 0, 0.0},     // zero denominator guard
	}
	for _, c := range cases {
		if got := bandwidthFraction(c.changed, c.full); got != c.want {
			t.Errorf("bandwidthFraction(%d,%d) = %v, want %v", c.changed, c.full, got, c.want)
		}
	}
}

func TestChangedTileBytesKeyframeVsDelta(t *testing.T) {
	const tile = 256
	img := image.NewRGBA(image.Rect(0, 0, 2*tile, tile))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	rects := tileRects(2*tile, tile, tile)
	hashes := frameHashes(img, rects)

	// Keyframe (prev==nil) encodes every tile.
	kf, err := changedTileBytes(img, rects, nil, hashes, 256, 70)
	if err != nil {
		t.Fatal(err)
	}
	if kf <= 0 {
		t.Fatalf("keyframe bytes = %d, want > 0", kf)
	}
	// Identical next frame changes nothing → zero delta bytes.
	delta, err := changedTileBytes(img, rects, hashes, hashes, 256, 70)
	if err != nil {
		t.Fatal(err)
	}
	if delta != 0 {
		t.Fatalf("unchanged-frame delta bytes = %d, want 0", delta)
	}
}
