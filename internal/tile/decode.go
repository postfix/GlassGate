package tile

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
)

// maxFrameDim is the per-axis hard cap on a decoded frame's dimensions
// (security_relevant). The tile Sink decodes the remote page's rendered frame
// bytes — attacker-influenced content — so a crafted image header claiming an
// enormous width/height must not drive an unbounded pixel allocation in the
// stdlib decoder. A real CDP screencast frame is at device resolution (a 1366x768
// viewport at device-scale 1..~4 is well under this); 16384 leaves generous
// headroom for high-DPI while rejecting the DoS vector. The check runs on the
// header (image.DecodeConfig) BEFORE any pixel buffer is allocated.
const maxFrameDim = 16384

// decodeFrame decodes one near-lossless CDP frame's bytes into a 0-origin
// *image.RGBA, bounding the decode against untrusted input (D-04, security_
// relevant). It first reads only the header (DecodeConfig, no pixel alloc) and:
//
//   - rejects non-positive or over-cap dimensions (the crafted-oversize-header
//     DoS: a huge declared size can't allocate before this returns);
//   - when the caller supplies the CDP-reported pinned dims (w>0 && h>0),
//     requires the header dims to match them exactly — the frame's real size is
//     the CDP metadata / pinned frame size, never an attacker-declared header
//     field, so a mismatch (a spoofed frame) is dropped rather than decoded.
//
// format selects the decoder ("png" -> image/png, else image/jpeg), matching the
// CAP-01 capture format; both are pure-Go stdlib, identical in both build legs.
func decodeFrame(format string, w, h int, payload []byte) (*image.RGBA, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("tile: decode config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxFrameDim || cfg.Height > maxFrameDim {
		return nil, fmt.Errorf("tile: frame dimensions %dx%d out of bounds (1..%d)", cfg.Width, cfg.Height, maxFrameDim)
	}
	if w > 0 && h > 0 && (cfg.Width != w || cfg.Height != h) {
		return nil, fmt.Errorf("tile: frame dimensions %dx%d do not match pinned %dx%d", cfg.Width, cfg.Height, w, h)
	}

	var img image.Image
	r := bytes.NewReader(payload)
	if format == "png" {
		img, err = png.Decode(r)
	} else {
		img, err = jpeg.Decode(r)
	}
	if err != nil {
		return nil, fmt.Errorf("tile: decode %s frame: %w", format, err)
	}
	return toRGBA(img), nil
}

// toRGBA normalizes a decoded image to a 0-origin *image.RGBA for uniform, fast
// pixel access (the tiling/hash/classify primitives index Pix directly). png can
// yield *image.RGBA/NRGBA/Paletted/Gray and jpeg yields *image.YCbCr, so this
// copies once via draw.Draw unless the input is already a conforming RGBA.
func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok && r.Rect.Min == (image.Point{}) {
		return r
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}
