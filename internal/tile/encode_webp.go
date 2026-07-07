//go:build cgo

// This file is the cgo half of the optional WebP tile-encoder split (TILE-04):
// it binds the system libwebp and encodes a single decoded tile as lossy WebP.
// It is compiled ONLY when cgo is enabled (the default build), mirroring
// internal/codec/codec_webp.go. Its companion encode_nowebp.go carries the
// //go:build !cgo side, which falls back to the stdlib JPEG encoder — so a
// CGO_ENABLED=0 build has no libwebp dependency and the tile transport still
// streams (JPEG for the lossy branch). No cgo import may leak out of this file.
package tile

/*
#cgo pkg-config: libwebp
#include <stdlib.h>
#include <webp/encode.h>
*/
import "C"

import (
	"fmt"
	"image"
	"unsafe"
)

// encodeTileWebP encodes the tile r of img as lossy WebP at quality q using the
// system libwebp (TILE-04 optional cgo path). It packs the sub-image's pixels
// into a tight RGBA buffer (the tile is a clipped view into the full frame's
// Pix, so its rows are not contiguous) and hands them to WebPEncodeRGBA. The
// returned slice is a Go copy; the libwebp output buffer is freed before return.
func encodeTileWebP(img *image.RGBA, r image.Rectangle, q int) ([]byte, string, error) {
	w, h := r.Dx(), r.Dy()
	if w <= 0 || h <= 0 {
		return nil, "", fmt.Errorf("tile/webp: empty tile (w=%d h=%d)", w, h)
	}
	// Copy the clipped tile into a tightly-packed RGBA buffer (stride = 4*w).
	buf := make([]byte, w*h*4)
	for y := range h {
		src := img.Pix[img.PixOffset(r.Min.X, r.Min.Y+y):img.PixOffset(r.Max.X, r.Min.Y+y)]
		copy(buf[y*w*4:(y+1)*w*4], src)
	}

	var out *C.uint8_t
	n := C.WebPEncodeRGBA(
		(*C.uint8_t)(unsafe.Pointer(&buf[0])),
		C.int(w), C.int(h), C.int(w*4),
		C.float(q), &out,
	)
	if n == 0 || out == nil {
		return nil, "", fmt.Errorf("tile/webp: WebPEncodeRGBA failed (w=%d h=%d q=%d)", w, h, q)
	}
	defer C.WebPFree(unsafe.Pointer(out))
	return C.GoBytes(unsafe.Pointer(out), C.int(n)), "webp", nil
}
