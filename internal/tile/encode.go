package tile

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
)

// encodeTilePNG encodes a single tile losslessly via stdlib image/png (TILE-04
// lossless path). img.SubImage(r) is a zero-copy *image.RGBA view sharing the
// frame's Pix, so png hits its fast path. Lossless is the crisp-text guarantee:
// a <=256-colour tile PNG-encoded then decoded is byte-identical to the source
// pixels (proven by the round-trip test).
func encodeTilePNG(img *image.RGBA, r image.Rectangle) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img.SubImage(r)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// encodeTileJPEG encodes a single tile lossily via stdlib image/jpeg at quality
// q (TILE-04 lossy path). Pure-Go, identical in both build legs.
func encodeTileJPEG(img *image.RGBA, r image.Rectangle, q int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img.SubImage(r), &jpeg.Options{Quality: q}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// encodeTile classifies a changed tile by unique-colour count and encodes it
// with the matching codec (TILE-02 + TILE-04). It is the new decoded-image ->
// bytes path (NOT codec.Transform, which is whole-frame-[]byte-in and cannot
// encode a decoded sub-image): <=ColourThreshold colours -> lossless PNG (crisp
// text/UI), else lossy. The lossy branch is JPEG-q70 by default; when lossyWebP
// is set and this is a cgo build, it is libwebp WebP (encodeTileWebP), falling
// back to JPEG in a cgo-free build. It returns the encoded bytes and the format
// label ("png", "jpeg", or "webp") the Phase-23 envelope will carry.
func encodeTile(img *image.RGBA, r image.Rectangle, lossyWebP bool) ([]byte, string, error) {
	if _, exceeded := tileColourCount(img, r, ColourThreshold); !exceeded {
		b, err := encodeTilePNG(img, r)
		return b, "png", err
	}
	if lossyWebP {
		return encodeTileWebP(img, r, jpegQuality)
	}
	b, err := encodeTileJPEG(img, r, jpegQuality)
	return b, "jpeg", err
}
