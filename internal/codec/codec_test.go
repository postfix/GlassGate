package codec

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"slices"
	"testing"
)

// makeTestJPEG builds a small deterministic JPEG the codec tests share (a CDP
// frame stand-in). Shared with the cgo webp test in the same package.
func makeTestJPEG(t *testing.T, w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y * 4), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode test jpeg: %v", err)
	}
	return buf.Bytes()
}

// TestJPEGCodecIsIdentityPassthrough proves the jpeg codec does NO decode/
// re-encode: it returns the exact CDP bytes (same backing array), so the render
// hot path is untouched (CODEC-01).
func TestJPEGCodecIsIdentityPassthrough(t *testing.T) {
	c, ok := Lookup("jpeg")
	if !ok {
		t.Fatal("jpeg codec must always be registered")
	}
	src := makeTestJPEG(t, 32, 24)
	payload, format, err := c.Transform(src, 70)
	if err != nil {
		t.Fatalf("jpeg transform: %v", err)
	}
	if format != "jpeg" {
		t.Errorf("format = %q, want jpeg", format)
	}
	if !bytes.Equal(payload, src) {
		t.Error("jpeg passthrough must return the CDP bytes unchanged")
	}
	// Identity, not a copy: the same backing array proves no re-encode happened.
	if len(payload) > 0 && len(src) > 0 && &payload[0] != &src[0] {
		t.Error("jpeg passthrough must not copy/re-encode (same backing array expected)")
	}
}

// TestLookupUnknownCodec proves an unregistered codec reports unavailable — the
// signal config validation turns into a fail-loud error.
func TestLookupUnknownCodec(t *testing.T) {
	if _, ok := Lookup("bogus"); ok {
		t.Error("Lookup(bogus) must report unavailable")
	}
}

// TestAvailableAlwaysHasJPEG proves jpeg is registered in every build (pure Go).
func TestAvailableAlwaysHasJPEG(t *testing.T) {
	if got := Available(); !slices.Contains(got, "jpeg") {
		t.Errorf("Available() = %v, must contain jpeg", got)
	}
}
