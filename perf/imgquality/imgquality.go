// Package imgquality provides small, dependency-free PSNR and SSIM image-quality
// metrics for the CODEC-02 codec comparison (perf/cmd/codec). Both operate on
// BT.601 luma. SSIM uses non-overlapping 8x8 windows with the standard C1/C2
// constants — a compact, deterministic approximation of the Wang et al. MSSIM,
// NOT a full 11x11 Gaussian-windowed implementation (documented as such so the
// comparison's quality numbers are interpreted honestly).
package imgquality

import (
	"image"
	"math"
)

// luma extracts BT.601 luma (0..255) from img as a width*height row-major grid.
func luma(img image.Image) (px []float64, w, h int) {
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	px = make([]float64, w*h)
	switch im := img.(type) {
	case *image.YCbCr:
		// The Y plane IS BT.601 luma (JFIF full-range) at full resolution
		// regardless of chroma subsampling — copy it directly. jpeg.Decode and
		// lossy webp.Decode both yield *image.YCbCr, so this is the hot path.
		i := 0
		for y := range h {
			row := (y+b.Min.Y-im.Rect.Min.Y)*im.YStride + (b.Min.X - im.Rect.Min.X)
			for x := range w {
				px[i] = float64(im.Y[row+x])
				i++
			}
		}
	case *image.RGBA:
		i := 0
		for y := range h {
			row := (y+b.Min.Y-im.Rect.Min.Y)*im.Stride + (b.Min.X-im.Rect.Min.X)*4
			for x := range w {
				o := row + x*4
				px[i] = 0.299*float64(im.Pix[o]) + 0.587*float64(im.Pix[o+1]) + 0.114*float64(im.Pix[o+2])
				i++
			}
		}
	default:
		i := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, _ := img.At(x, y).RGBA() // 0..65535, alpha-premultiplied
				px[i] = 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(bl>>8)
				i++
			}
		}
	}
	return px, w, h
}

// PSNR returns the peak signal-to-noise ratio (dB) of b relative to reference a,
// computed on luma with peak 255. Identical inputs yield math.Inf(1); mismatched
// dimensions yield math.NaN.
func PSNR(a, b image.Image) float64 {
	la, wa, ha := luma(a)
	lb, wb, hb := luma(b)
	if wa != wb || ha != hb || len(la) == 0 {
		return math.NaN()
	}
	var mse float64
	for i := range la {
		d := la[i] - lb[i]
		mse += d * d
	}
	mse /= float64(len(la))
	if mse == 0 {
		return math.Inf(1)
	}
	return 10 * math.Log10(255*255/mse)
}

const (
	ssimC1  = (0.01 * 255) * (0.01 * 255)
	ssimC2  = (0.03 * 255) * (0.03 * 255)
	ssimWin = 8
)

// SSIM returns the mean structural similarity (0..1) of b vs reference a on luma,
// averaged over non-overlapping 8x8 windows. Identical inputs yield 1.0;
// mismatched dimensions or an image smaller than one window yield math.NaN.
func SSIM(a, b image.Image) float64 {
	la, wa, ha := luma(a)
	lb, wb, hb := luma(b)
	if wa != wb || ha != hb || len(la) == 0 {
		return math.NaN()
	}
	var sum float64
	var n int
	for wy := 0; wy+ssimWin <= ha; wy += ssimWin {
		for wx := 0; wx+ssimWin <= wa; wx += ssimWin {
			var sa, sb, saa, sbb, sab float64
			for y := wy; y < wy+ssimWin; y++ {
				for x := wx; x < wx+ssimWin; x++ {
					va := la[y*wa+x]
					vb := lb[y*wa+x]
					sa += va
					sb += vb
					saa += va * va
					sbb += vb * vb
					sab += va * vb
				}
			}
			cnt := float64(ssimWin * ssimWin)
			mua := sa / cnt
			mub := sb / cnt
			vara := saa/cnt - mua*mua
			varb := sbb/cnt - mub*mub
			cov := sab/cnt - mua*mub
			sum += ((2*mua*mub + ssimC1) * (2*cov + ssimC2)) /
				((mua*mua + mub*mub + ssimC1) * (vara + varb + ssimC2))
			n++
		}
	}
	if n == 0 {
		return math.NaN()
	}
	return sum / float64(n)
}
