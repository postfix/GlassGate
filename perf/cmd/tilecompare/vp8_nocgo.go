//go:build !cgo

// The cgo-free half of the WebRTC/VP8 column: VP8 encoding needs libvpx via cgo,
// so a CGO_ENABLED=0 build gets this stub and the column degrades to a reported
// "n/a (cgo-free build)" rather than failing the build. Mirrors internal/vp8's
// vp8_nocgo.go. All other columns (tile, ws-binary) are pure-Go and measure
// identically on both build legs.
package main

import "image"

// measureVP8 always reports VP8 unavailable in a cgo-free build.
func measureVP8(regs []regimeData, ref *image.RGBA, navImgs []*image.RGBA, opts vp8Opts) vp8Metrics {
	return vp8Metrics{
		Available: false,
		Note:      "n/a (cgo-free build): the WebRTC/VP8 column requires a cgo build (CGO_ENABLED=1 with libvpx)",
	}
}
