//go:build !cgo

// This file is the cgo-free half of the optional WebP tile-encoder split
// (TILE-04), mirroring internal/codec/codec_nowebp.go. It is compiled ONLY when
// cgo is disabled (CGO_ENABLED=0): with no libwebp binding available, a request
// for the WebP lossy path silently falls back to the stdlib JPEG encoder — so
// the tile transport still streams in a cgo-free build (the lossy branch is
// JPEG), and both build legs compile + test green with zero C dependencies. The
// fallback returns the "jpeg" format label so downstream (Phase 23) tags the
// tile with the codec that actually produced its bytes.
package tile

import "image"

func encodeTileWebP(img *image.RGBA, r image.Rectangle, q int) ([]byte, string, error) {
	b, err := encodeTileJPEG(img, r, q)
	return b, "jpeg", err
}
