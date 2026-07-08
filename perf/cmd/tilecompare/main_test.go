package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	"github.com/postfix/GlassGate/perf/imgquality"
)

// TestLe256Fraction proves the text-dominance selector: a solid (1-colour) frame
// is 100% <=256-colour, and a per-pixel-distinct (>256-colour) frame is 0%.
func TestLe256Fraction(t *testing.T) {
	solid := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for i := range solid.Pix {
		solid.Pix[i] = 0xff // opaque white everywhere -> 1 colour
	}
	if got := le256Fraction(solid); got != 1.0 {
		t.Errorf("solid frame le256Fraction = %v, want 1.0", got)
	}

	// A tile where every pixel is a distinct colour (>256) must be classified >256.
	noisy := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := range 256 {
		for x := range 256 {
			noisy.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: uint8((x*7 + y*13) & 0xff), A: 0xff})
		}
	}
	if got := le256Fraction(noisy); got != 0.0 {
		t.Errorf("noisy frame le256Fraction = %v, want 0.0", got)
	}
}

// TestByteStats pins the byte-math: mean over all frames, p50, keyframe (frame 0)
// and the steady-state delta-mean (frames 1..N-1) are deterministic.
func TestByteStats(t *testing.T) {
	// keyframe 100, then deltas 0,0,10,30 -> mean=28, keyframe=100, deltaMean=10.
	mean, p50, kf, delta := byteStats([]float64{100, 0, 0, 10, 30})
	if kf != 100 {
		t.Errorf("keyframe = %v, want 100", kf)
	}
	if mean != 28 {
		t.Errorf("mean = %v, want 28", mean)
	}
	if delta != 10 {
		t.Errorf("deltaMean = %v, want 10 ((0+0+10+30)/4)", delta)
	}
	// sorted {0,0,10,30,100}; p50 is the middle element = 10.
	if p50 != 10 {
		t.Errorf("p50 = %v, want 10", p50)
	}

	// Single-frame series: keyframe == mean, delta falls back to keyframe.
	mean1, _, kf1, delta1 := byteStats([]float64{42})
	if kf1 != 42 || mean1 != 42 || delta1 != 42 {
		t.Errorf("single-frame stats = (mean %v, kf %v, delta %v), want all 42", mean1, kf1, delta1)
	}

	if m, p, k, d := byteStats(nil); m != 0 || p != 0 || k != 0 || d != 0 {
		t.Errorf("empty stats = (%v,%v,%v,%v), want all 0", m, p, k, d)
	}
}

// TestQuantile pins the numpy/R-7 interpolation shared across the perf harness.
func TestQuantile(t *testing.T) {
	xs := []float64{1, 2, 3, 4} // p50 = interp between 2 and 3 = 2.5
	if got := quantile(xs, 0.5); got != 2.5 {
		t.Errorf("quantile p50 = %v, want 2.5", got)
	}
	if got := quantile([]float64{5}, 0.95); got != 5 {
		t.Errorf("single-value quantile = %v, want 5", got)
	}
	if got := quantile(nil, 0.5); got != 0 {
		t.Errorf("empty quantile = %v, want 0", got)
	}
}

// TestCompositeEnvelope proves the client-composite reconstruction (used by the
// SSIM + client-decode paths): a two-tile manifest+payload composites each tile
// blob back at its device-pixel offset, byte-exact for lossless PNG tiles.
func TestCompositeEnvelope(t *testing.T) {
	const w, h = 512, 256
	red := color.RGBA{R: 200, G: 20, B: 20, A: 0xff}
	blue := color.RGBA{R: 20, G: 20, B: 200, A: 0xff}
	blob0 := solidTilePNG(t, 256, 256, red)
	blob1 := solidTilePNG(t, 256, 256, blue)

	meta, err := json.Marshal(tileManifest{
		Type: "tile_frame", Width: w, Height: h, Full: true,
		Tiles: []manifestTile{
			{X: 0, Y: 0, W: 256, H: 256, Format: "png", Off: 0, Len: len(blob0)},
			{X: 256, Y: 0, W: 256, H: 256, Format: "png", Off: len(blob0), Len: len(blob1)},
		},
	})
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	payload := append(append([]byte(nil), blob0...), blob1...)

	canvas, err := compositeEnvelope(meta, payload, w, h)
	if err != nil {
		t.Fatalf("compositeEnvelope: %v", err)
	}
	if got := canvas.RGBAAt(10, 10); got != red {
		t.Errorf("left tile pixel = %+v, want %+v", got, red)
	}
	if got := canvas.RGBAAt(300, 10); got != blue {
		t.Errorf("right tile pixel = %+v, want %+v", got, blue)
	}

	// Compositing a full-tile frame must be pixel-perfect vs the true image
	// (SSIM 1.0), the invariant the tile text-SSIM depends on.
	want := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(want, image.Rect(0, 0, 256, 256), red)
	fill(want, image.Rect(256, 0, 512, 256), blue)
	if s := imgquality.SSIM(want, canvas); s != 1.0 {
		t.Errorf("composite SSIM vs source = %v, want 1.0 (lossless PNG tiles)", s)
	}
}

// TestSSIMWiring is a wiring sanity check: SSIM of an image vs itself is 1.0, and
// a lossy JPEG round-trip of a detailed image scores strictly below 1.0 (so the
// text-clarity metric genuinely detects degradation, not a constant).
func TestSSIMWiring(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := range 128 {
		for x := range 128 {
			// A high-frequency checker: JPEG's DCT visibly degrades this.
			v := uint8(0)
			if (x/2+y/2)%2 == 0 {
				v = 255
			}
			img.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 0xff})
		}
	}
	if s := imgquality.SSIM(img, img); s != 1.0 {
		t.Errorf("SSIM(img,img) = %v, want 1.0", s)
	}
	degraded := jpegRoundTrip(img, 30)
	if s := imgquality.SSIM(img, degraded); !(s < 1.0) || math.IsNaN(s) {
		t.Errorf("SSIM(img, q30 round-trip) = %v, want a real value < 1.0 (degradation detected)", s)
	}
}

// solidTilePNG encodes a w×h solid-colour tile to PNG bytes (as the real tile
// path would for a <=256-colour tile).
func solidTilePNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, img.Bounds(), c)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

func fill(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}
