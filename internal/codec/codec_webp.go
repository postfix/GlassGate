//go:build cgo

// This file is the cgo half of the codec build-tag split (CODEC-03): it binds the
// system libwebp and registers the "webp" codec. It is compiled ONLY when cgo is
// enabled (the default build). Its companion codec_nowebp.go carries the //go:build
// !cgo side, which registers nothing — so a CGO_ENABLED=0 build has no libwebp
// dependency and streams JPEG. No cgo import may leak out of this file.
package codec

/*
#cgo pkg-config: libwebp
#include <stdlib.h>
#include <webp/encode.h>
*/
import "C"

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"unsafe"
)

// webpCodec decodes the CDP JPEG and re-encodes it as WebP. It is the only path
// that pays decode+encode CPU; that per-frame transcode cost versus the
// bandwidth/quality win is exactly what the CODEC-02 comparison measures.
type webpCodec struct{}

func (webpCodec) Transform(cdpJPEG []byte, quality int) ([]byte, string, error) {
	img, err := jpeg.Decode(bytes.NewReader(cdpJPEG))
	if err != nil {
		return nil, "", fmt.Errorf("codec/webp: decode cdp jpeg: %w", err)
	}
	out, err := EncodeWebP(img, quality)
	if err != nil {
		return nil, "", err
	}
	return out, "webp", nil
}

// EncodeWebP encodes img as lossy WebP at the given quality (0..100) using the
// system libwebp. It is exported so the CODEC-02 comparison harness encodes with
// the exact same code path the live pipeline uses (comparable numbers). The
// returned slice is a Go copy; the libwebp output buffer is freed before return.
func EncodeWebP(img image.Image, quality int) ([]byte, error) {
	rgba := toRGBA(img)
	w, h := rgba.Rect.Dx(), rgba.Rect.Dy()
	if w <= 0 || h <= 0 || len(rgba.Pix) == 0 {
		return nil, fmt.Errorf("codec/webp: empty image (w=%d h=%d)", w, h)
	}

	var out *C.uint8_t
	n := C.WebPEncodeRGBA(
		(*C.uint8_t)(unsafe.Pointer(&rgba.Pix[0])),
		C.int(w), C.int(h), C.int(rgba.Stride),
		C.float(quality), &out,
	)
	if n == 0 || out == nil {
		return nil, fmt.Errorf("codec/webp: WebPEncodeRGBA failed (w=%d h=%d q=%d)", w, h, quality)
	}
	defer C.WebPFree(unsafe.Pointer(out))
	return C.GoBytes(unsafe.Pointer(out), C.int(n)), nil
}

// toRGBA returns img as a tightly-packed *image.RGBA (Pix in R,G,B,A order,
// origin at (0,0)) as WebPEncodeRGBA expects. jpeg.Decode yields *image.YCbCr, so
// this normally copies once via draw.Draw; an already-conforming *image.RGBA is
// returned as-is.
func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok && r.Stride == 4*r.Rect.Dx() && r.Rect.Min == (image.Point{}) {
		return r
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

func init() { register("webp", webpCodec{}) }
