//go:build cgo

// Package vp8 is GlassGate's cgo binding to libvpx for VP8 encoding — the encoder
// half of the WebRTC transcode (CDP JPEG → I420 → VP8). It is the SECOND cgo in the
// repo (after internal/codec's libwebp) and is isolated the same way: all libvpx
// lives in this //go:build cgo file, with a //go:build !cgo companion so a
// CGO_ENABLED=0 build still compiles (VP8 is simply unavailable there).
//
// Phase 11 uses it to MEASURE transcode cost (the feasibility gate); Phase 12 wires
// it to a pion track. The encoder is single-threaded on purpose (g_threads=1) so a
// wall-clock encode time approximates CPU time — the budget is CPU-ms/frame.
package vp8

/*
#cgo pkg-config: vpx
#include <stdlib.h>
#include <string.h>
#include <vpx/vpx_encoder.h>
#include <vpx/vp8cx.h>

// cgo cannot call C macros or read C unions directly; these tiny wrappers bridge that.
static vpx_codec_iface_t* vp8_iface(void) { return vpx_codec_vp8_cx(); }
static vpx_codec_err_t vp8_enc_init(vpx_codec_ctx_t* c, vpx_codec_enc_cfg_t* cfg) {
    return vpx_codec_enc_init(c, vpx_codec_vp8_cx(), cfg, 0);
}
static vpx_codec_err_t vp8_set_cpuused(vpx_codec_ctx_t* c, int v) {
    return vpx_codec_control(c, VP8E_SET_CPUUSED, v);
}
static int   pkt_is_frame(const vpx_codec_cx_pkt_t* p) { return p->kind == VPX_CODEC_CX_FRAME_PKT; }
static const void* pkt_buf(const vpx_codec_cx_pkt_t* p) { return p->data.frame.buf; }
static size_t      pkt_sz(const vpx_codec_cx_pkt_t* p) { return p->data.frame.sz; }
static unsigned char* img_plane(vpx_image_t* im, int i) { return im->planes[i]; }
static int            img_stride(vpx_image_t* im, int i) { return im->stride[i]; }
*/
import "C"

import (
	"fmt"
	"image"
	"image/draw"
	"unsafe"
)

// Encoder is a single VP8 encode session (one libvpx context + I420 scratch image).
// Not safe for concurrent use; one per session. Close releases the C resources.
type Encoder struct {
	ctx *C.vpx_codec_ctx_t
	img *C.vpx_image_t
	w   int
	h   int
	pts C.vpx_codec_pts_t
}

// NewEncoder initialises a realtime CBR VP8 encoder at w×h. bitrateKbps is the
// target rate; fps sets the timebase; cpuUsed is libvpx VP8E_SET_CPUUSED (higher =
// faster/lower quality; 0 leaves the default). Single-threaded so wall≈CPU time.
func NewEncoder(w, h, bitrateKbps, fps, cpuUsed int) (*Encoder, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("vp8: bad dimensions %dx%d", w, h)
	}
	if fps <= 0 {
		fps = 15
	}
	ctx := (*C.vpx_codec_ctx_t)(C.calloc(1, C.size_t(unsafe.Sizeof(C.vpx_codec_ctx_t{}))))
	if ctx == nil {
		return nil, fmt.Errorf("vp8: calloc codec ctx")
	}

	var cfg C.vpx_codec_enc_cfg_t
	if r := C.vpx_codec_enc_config_default(C.vp8_iface(), &cfg, 0); r != C.VPX_CODEC_OK {
		C.free(unsafe.Pointer(ctx))
		return nil, fmt.Errorf("vp8: enc_config_default: %d", int(r))
	}
	cfg.g_w = C.uint(w)
	cfg.g_h = C.uint(h)
	cfg.g_timebase.num = 1
	cfg.g_timebase.den = C.int(fps)
	cfg.rc_target_bitrate = C.uint(bitrateKbps)
	cfg.rc_end_usage = C.VPX_CBR
	cfg.g_pass = C.VPX_RC_ONE_PASS
	cfg.g_lag_in_frames = 0
	cfg.g_threads = 1
	cfg.g_error_resilient = 0

	if r := C.vp8_enc_init(ctx, &cfg); r != C.VPX_CODEC_OK {
		detail := C.GoString(C.vpx_codec_error_detail(ctx))
		C.free(unsafe.Pointer(ctx))
		return nil, fmt.Errorf("vp8: enc_init: %d (%s)", int(r), detail)
	}

	img := C.vpx_img_alloc(nil, C.VPX_IMG_FMT_I420, C.uint(w), C.uint(h), 1)
	if img == nil {
		C.vpx_codec_destroy(ctx)
		C.free(unsafe.Pointer(ctx))
		return nil, fmt.Errorf("vp8: img_alloc failed")
	}
	if cpuUsed != 0 {
		C.vp8_set_cpuused(ctx, C.int(cpuUsed))
	}
	return &Encoder{ctx: ctx, img: img, w: w, h: h}, nil
}

// Encode converts src to I420 and encodes one VP8 frame, returning the compressed
// bytes. forceKey requests a keyframe. src must match the encoder dimensions.
func (e *Encoder) Encode(src image.Image, forceKey bool) ([]byte, error) {
	if e.ctx == nil {
		return nil, fmt.Errorf("vp8: encoder closed")
	}
	if err := e.fillI420(src); err != nil {
		return nil, err
	}
	var flags C.vpx_enc_frame_flags_t
	if forceKey {
		flags = C.vpx_enc_frame_flags_t(C.VPX_EFLAG_FORCE_KF)
	}
	if r := C.vpx_codec_encode(e.ctx, e.img, e.pts, 1, flags, C.ulong(C.VPX_DL_REALTIME)); r != C.VPX_CODEC_OK {
		return nil, fmt.Errorf("vp8: encode: %d (%s)", int(r), C.GoString(C.vpx_codec_error_detail(e.ctx)))
	}
	e.pts++

	var out []byte
	var iter C.vpx_codec_iter_t
	for {
		pkt := C.vpx_codec_get_cx_data(e.ctx, &iter)
		if pkt == nil {
			break
		}
		if C.pkt_is_frame(pkt) != 0 {
			out = append(out, C.GoBytes(C.pkt_buf(pkt), C.int(C.pkt_sz(pkt)))...)
		}
	}
	return out, nil
}

// Close releases the libvpx image + context. Idempotent.
func (e *Encoder) Close() {
	if e.img != nil {
		C.vpx_img_free(e.img)
		e.img = nil
	}
	if e.ctx != nil {
		C.vpx_codec_destroy(e.ctx)
		C.free(unsafe.Pointer(e.ctx))
		e.ctx = nil
	}
}

// fillI420 writes src into the encoder's I420 planes. It fast-paths a 4:2:0
// *image.YCbCr (jpeg/webp decode output) with a direct plane copy — the realistic
// pipeline conversion — and falls back to a per-pixel RGB→I420 (BT.601) otherwise.
func (e *Encoder) fillI420(src image.Image) error {
	b := src.Bounds()
	if b.Dx() != e.w || b.Dy() != e.h {
		return fmt.Errorf("vp8: frame %dx%d != encoder %dx%d", b.Dx(), b.Dy(), e.w, e.h)
	}
	ys, us, vs := int(C.img_stride(e.img, 0)), int(C.img_stride(e.img, 1)), int(C.img_stride(e.img, 2))
	cw, ch := (e.w+1)/2, (e.h+1)/2
	yPlane := unsafe.Slice((*byte)(unsafe.Pointer(C.img_plane(e.img, 0))), ys*e.h)
	uPlane := unsafe.Slice((*byte)(unsafe.Pointer(C.img_plane(e.img, 1))), us*ch)
	vPlane := unsafe.Slice((*byte)(unsafe.Pointer(C.img_plane(e.img, 2))), vs*ch)

	if yc, ok := src.(*image.YCbCr); ok && yc.SubsampleRatio == image.YCbCrSubsampleRatio420 {
		for y := range e.h {
			so := yc.YOffset(b.Min.X, b.Min.Y+y)
			copy(yPlane[y*ys:y*ys+e.w], yc.Y[so:so+e.w])
		}
		for cy := range ch {
			so := yc.COffset(b.Min.X, b.Min.Y+cy*2)
			copy(uPlane[cy*us:cy*us+cw], yc.Cb[so:so+cw])
			copy(vPlane[cy*vs:cy*vs+cw], yc.Cr[so:so+cw])
		}
		return nil
	}

	// Fallback: materialise RGBA, then BT.601 RGB→I420 with 2×2 chroma averaging.
	rgba, ok := src.(*image.RGBA)
	if !ok {
		dst := image.NewRGBA(image.Rect(0, 0, e.w, e.h))
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
		rgba = dst
		b = dst.Bounds()
	}
	at := func(x, y int) (r, g, bl float64) {
		o := (y-b.Min.Y)*rgba.Stride + (x-b.Min.X)*4
		return float64(rgba.Pix[o]), float64(rgba.Pix[o+1]), float64(rgba.Pix[o+2])
	}
	clamp := func(v float64) byte {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return byte(v + 0.5)
	}
	for y := range e.h {
		for x := range e.w {
			r, g, bl := at(b.Min.X+x, b.Min.Y+y)
			yPlane[y*ys+x] = clamp(0.299*r + 0.587*g + 0.114*bl)
		}
	}
	for cy := range ch {
		for cx := range cw {
			x0, y0 := b.Min.X+cx*2, b.Min.Y+cy*2
			var sr, sg, sb float64
			var n float64
			for dy := range 2 {
				for dx := range 2 {
					x, y := x0+dx, y0+dy
					if x >= b.Max.X || y >= b.Max.Y {
						continue
					}
					r, g, bl := at(x, y)
					sr += r
					sg += g
					sb += bl
					n++
				}
			}
			sr, sg, sb = sr/n, sg/n, sb/n
			uPlane[cy*us+cx] = clamp(-0.168736*sr - 0.331264*sg + 0.5*sb + 128)
			vPlane[cy*vs+cx] = clamp(0.5*sr - 0.418688*sg - 0.081312*sb + 128)
		}
	}
	return nil
}
