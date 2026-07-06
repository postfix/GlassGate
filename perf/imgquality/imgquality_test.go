package imgquality

import (
	"image"
	"image/color"
	"math"
	"testing"
)

// texture builds a deterministic mid-range gradient (64..191) with headroom so a
// small additive perturbation does not clamp, keeping the degradation tests
// monotonic.
func texture(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := uint8(64 + (x+y)%128)
			img.Set(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	return img
}

// perturb adds delta to every channel (clamped) — a controlled quality loss.
func perturb(src *image.RGBA, delta int) *image.RGBA {
	b := src.Bounds()
	out := image.NewRGBA(b)
	clamp := func(v uint32) uint8 {
		n := int(v>>8) + delta
		if n < 0 {
			n = 0
		}
		if n > 255 {
			n = 255
		}
		return uint8(n)
	}
	for y := range b.Dy() {
		for x := range b.Dx() {
			r, g, bl, _ := src.At(x, y).RGBA()
			out.Set(x, y, color.RGBA{R: clamp(r), G: clamp(g), B: clamp(bl), A: 255})
		}
	}
	return out
}

func TestPSNRIdentityIsInf(t *testing.T) {
	img := texture(32, 32)
	if p := PSNR(img, img); !math.IsInf(p, 1) {
		t.Errorf("PSNR(identity) = %v, want +Inf", p)
	}
}

func TestSSIMIdentityIsOne(t *testing.T) {
	img := texture(32, 32)
	if s := SSIM(img, img); math.Abs(s-1) > 1e-9 {
		t.Errorf("SSIM(identity) = %v, want 1.0", s)
	}
}

func TestMetricsDegradeWithDifference(t *testing.T) {
	a := texture(64, 64)
	near := perturb(a, 5)
	far := perturb(a, 40)

	sNear, sFar := SSIM(a, near), SSIM(a, far)
	if !(sNear > sFar) {
		t.Errorf("SSIM must drop with larger difference: near=%v far=%v", sNear, sFar)
	}
	if sNear >= 1 || sFar >= 1 {
		t.Errorf("non-identical SSIM must be < 1: near=%v far=%v", sNear, sFar)
	}

	pNear, pFar := PSNR(a, near), PSNR(a, far)
	if !(pNear > pFar) {
		t.Errorf("PSNR must be higher for the closer image: near=%v far=%v", pNear, pFar)
	}
}

func TestDimensionMismatchIsNaN(t *testing.T) {
	if s := SSIM(texture(16, 16), texture(32, 32)); !math.IsNaN(s) {
		t.Errorf("SSIM(mismatch) = %v, want NaN", s)
	}
	if p := PSNR(texture(16, 16), texture(32, 32)); !math.IsNaN(p) {
		t.Errorf("PSNR(mismatch) = %v, want NaN", p)
	}
}
