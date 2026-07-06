//go:build cgo

package codec

import (
	"bytes"
	"image"
	"testing"

	"golang.org/x/image/webp"
)

// TestWebPCodecTransformProducesValidWebP proves webp.Transform decodes the CDP
// JPEG and re-encodes a valid WebP of matching dimensions, decode-verified by the
// pure-Go golang.org/x/image/webp decoder (CODEC acceptance #3).
func TestWebPCodecTransformProducesValidWebP(t *testing.T) {
	c, ok := Lookup("webp")
	if !ok {
		t.Fatal("webp codec must be registered in a cgo build")
	}
	const w, h = 48, 36
	payload, format, err := c.Transform(makeTestJPEG(t, w, h), 75)
	if err != nil {
		t.Fatalf("webp transform: %v", err)
	}
	if format != "webp" {
		t.Errorf("format = %q, want webp", format)
	}
	// RIFF....WEBP container magic.
	if len(payload) < 12 || !bytes.Equal(payload[0:4], []byte("RIFF")) || !bytes.Equal(payload[8:12], []byte("WEBP")) {
		t.Fatalf("payload is not a WebP container (len=%d)", len(payload))
	}
	cfg, err := webp.DecodeConfig(bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("decode webp config: %v", err)
	}
	if cfg.Width != w || cfg.Height != h {
		t.Errorf("decoded dims = %dx%d, want %dx%d", cfg.Width, cfg.Height, w, h)
	}
}

// TestEncodeWebPFromImage proves the exported EncodeWebP (used by the CODEC-02
// comparison harness) yields a decodable WebP from an image.Image.
func TestEncodeWebPFromImage(t *testing.T) {
	out, err := EncodeWebP(image.NewRGBA(image.Rect(0, 0, 16, 16)), 60)
	if err != nil {
		t.Fatalf("EncodeWebP: %v", err)
	}
	if _, err := webp.Decode(bytes.NewReader(out)); err != nil {
		t.Errorf("EncodeWebP output not decodable: %v", err)
	}
}
