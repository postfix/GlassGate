//go:build cgo

package vp8

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// makeYCbCr builds a 4:2:0 *image.YCbCr (the jpeg/CDP decode shape) by encoding a
// gradient to JPEG and decoding it back — exercising the fast plane-copy path.
func makeYCbCr(t *testing.T, w, h int) *image.YCbCr {
	t.Helper()
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			rgba.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, rgba, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	img, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatalf("decode jpeg: %v", err)
	}
	yc, ok := img.(*image.YCbCr)
	if !ok {
		t.Fatalf("jpeg decoded to %T, want *image.YCbCr", img)
	}
	return yc
}

// TestEncodeProducesValidVP8 proves the encoder emits real VP8: a forced keyframe
// carries the VP8 keyframe start code 9d 01 2a with the keyframe bit clear, and a
// following identical frame encodes as a much smaller inter-frame (P-frame) — proof
// of genuine inter-frame encoding, not a stub.
func TestEncodeProducesValidVP8(t *testing.T) {
	const w, h = 64, 48
	enc, err := NewEncoder(w, h, 1000, 15, 8)
	if err != nil {
		t.Fatalf("NewEncoder: %v", err)
	}
	defer enc.Close()

	src := makeYCbCr(t, w, h)

	kf, err := enc.Encode(src, true)
	if err != nil {
		t.Fatalf("encode keyframe: %v", err)
	}
	if len(kf) < 10 {
		t.Fatalf("keyframe too small (%d bytes)", len(kf))
	}
	if kf[0]&1 != 0 {
		t.Errorf("frame tag bit0=%d, want 0 (keyframe)", kf[0]&1)
	}
	if kf[3] != 0x9d || kf[4] != 0x01 || kf[5] != 0x2a {
		t.Errorf("missing VP8 keyframe start code: got %02x %02x %02x", kf[3], kf[4], kf[5])
	}

	p, err := enc.Encode(src, false)
	if err != nil {
		t.Fatalf("encode p-frame: %v", err)
	}
	if len(p) == 0 {
		t.Fatal("empty p-frame")
	}
	if p[0]&1 != 1 {
		t.Errorf("second frame tag bit0=%d, want 1 (inter-frame)", p[0]&1)
	}
	if len(p) >= len(kf) {
		t.Errorf("identical-content P-frame (%d B) should be smaller than the keyframe (%d B)", len(p), len(kf))
	}
	t.Logf("VP8: keyframe %d B, identical P-frame %d B", len(kf), len(p))
}

// TestEncodeDecodeRoundTrip proves the cgo VP8 decoder inverts the encoder: a
// forced keyframe decodes back to a non-nil *image.YCbCr of the original
// dimensions (4:2:0, the jpeg/webp decode shape) — the round-trip that lets VP8
// output be scored for perceptual quality alongside JPEG/WebP.
func TestEncodeDecodeRoundTrip(t *testing.T) {
	const w, h = 64, 48
	enc, err := NewEncoder(w, h, 1000, 15, 8)
	if err != nil {
		t.Fatalf("NewEncoder: %v", err)
	}
	defer enc.Close()

	src := makeYCbCr(t, w, h)
	kf, err := enc.Encode(src, true)
	if err != nil {
		t.Fatalf("encode keyframe: %v", err)
	}

	img, err := Decode(kf)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if img == nil {
		t.Fatal("Decode returned nil image")
	}
	if got := img.Bounds(); got.Dx() != w || got.Dy() != h {
		t.Fatalf("decoded dims %dx%d, want %dx%d", got.Dx(), got.Dy(), w, h)
	}
	yc, ok := img.(*image.YCbCr)
	if !ok {
		t.Fatalf("Decode returned %T, want *image.YCbCr", img)
	}
	if yc.SubsampleRatio != image.YCbCrSubsampleRatio420 {
		t.Errorf("subsample ratio %v, want 4:2:0 (I420)", yc.SubsampleRatio)
	}
}

// TestDecodeRejectsEmpty proves the decoder errors on empty input rather than
// panicking or returning a bogus image.
func TestDecodeRejectsEmpty(t *testing.T) {
	if _, err := Decode(nil); err == nil {
		t.Error("Decode(nil) should error")
	}
}

// TestEncoderRejectsWrongDims proves a frame not matching the encoder size errors
// rather than corrupting the I420 buffer.
func TestEncoderRejectsWrongDims(t *testing.T) {
	enc, err := NewEncoder(64, 48, 1000, 15, 8)
	if err != nil {
		t.Fatalf("NewEncoder: %v", err)
	}
	defer enc.Close()
	if _, err := enc.Encode(makeYCbCr(t, 32, 32), true); err == nil {
		t.Error("encode with mismatched dims: want error, got nil")
	}
}

// TestCloseIdempotent proves Close is safe to call more than once.
func TestCloseIdempotent(t *testing.T) {
	enc, err := NewEncoder(32, 32, 500, 15, 8)
	if err != nil {
		t.Fatalf("NewEncoder: %v", err)
	}
	enc.Close()
	enc.Close()
}
