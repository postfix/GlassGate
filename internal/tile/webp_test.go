//go:build cgo

package tile

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

// TestEncodeTileWebPCgo verifies the optional cgo libwebp tile encoder (TILE-04)
// produces a valid WebP blob for a >256-colour tile in a cgo build: the classify
// path with LossyWebP set routes the lossy branch to WebP, and the bytes carry
// the RIFF....WEBP container magic. (Decoding is not asserted — libwebp here is
// encode-only and no WebP decoder dependency is added; the container magic +
// non-empty length is sufficient smoke evidence.)
func TestEncodeTileWebPCgo(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, TileSize, TileSize))
	for y := range TileSize {
		for x := range TileSize {
			photo.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), uint8(x*3 + y), 255})
		}
	}
	if _, ex := tileColourCount(photo, photo.Bounds(), ColourThreshold); !ex {
		t.Fatal("precondition: tile must exceed 256 colours to hit the lossy branch")
	}

	data, format, err := encodeTile(photo, photo.Bounds(), true)
	if err != nil {
		t.Fatalf("encodeTile(webp): %v", err)
	}
	if format != "webp" {
		t.Fatalf("cgo build: lossy format = %q, want webp", format)
	}
	if len(data) < 12 || !bytes.Equal(data[0:4], []byte("RIFF")) || !bytes.Equal(data[8:12], []byte("WEBP")) {
		t.Fatalf("output is not a WebP container (len=%d, head=%x)", len(data), data[:min(16, len(data))])
	}
}
