//go:build !cgo

// Cgo-free half of the libvpx build-tag split: VP8 encoding needs libvpx via cgo,
// so a CGO_ENABLED=0 build gets these stubs (the package still compiles; every
// operation reports the cgo requirement). Mirrors internal/codec's codec_nowebp.go.
package vp8

import (
	"errors"
	"image"
)

// ErrNoCGO reports that VP8 encoding is unavailable in this cgo-free build.
var ErrNoCGO = errors.New("vp8: VP8 encoding requires a cgo build (CGO_ENABLED=1 with libvpx)")

// Encoder is the cgo-free placeholder.
type Encoder struct{}

// NewEncoder always fails in a cgo-free build.
func NewEncoder(w, h, bitrateKbps, fps, cpuUsed int) (*Encoder, error) { return nil, ErrNoCGO }

// Encode always fails in a cgo-free build.
func (e *Encoder) Encode(src image.Image, forceKey bool) ([]byte, error) { return nil, ErrNoCGO }

// Decode always fails in a cgo-free build.
func Decode(frame []byte) (image.Image, error) { return nil, ErrNoCGO }

// Close is a no-op in a cgo-free build.
func (e *Encoder) Close() {}
