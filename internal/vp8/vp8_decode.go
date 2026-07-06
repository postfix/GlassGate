//go:build cgo

// This is the DECODER half of the libvpx binding: it decompresses VP8 frames
// (as produced by Encoder.Encode) back to an image. It exists so VP8 output can
// be scored for perceptual quality (SSIM/PSNR) against the same reference as
// JPEG/WebP — closing the quality gap in the codec comparison (perf/cmd/codec).
// It follows the same cgo-isolation and C-wrapper pattern as the encoder in
// vp8.go, with a matching stub in vp8_nocgo.go so CGO_ENABLED=0 still compiles.
package vp8

/*
#cgo pkg-config: vpx
#include <stdlib.h>
#include <vpx/vpx_decoder.h>
#include <vpx/vp8dx.h>

// cgo cannot call vpx_codec_dec_init (a macro), pass a Go *byte where libvpx
// wants const uint8_t*, or read the vpx_image_t union fields directly; these
// tiny static wrappers bridge that (mirrors the encoder's wrappers).
static vpx_codec_err_t vp8_dec_init(vpx_codec_ctx_t* c) {
    return vpx_codec_dec_init(c, vpx_codec_vp8_dx(), NULL, 0);
}
static vpx_codec_err_t vp8_dec_decode(vpx_codec_ctx_t* c, const void* data, unsigned int sz) {
    return vpx_codec_decode(c, (const uint8_t*)data, sz, NULL, 0);
}
static unsigned char* dimg_plane(vpx_image_t* im, int i) { return im->planes[i]; }
static int            dimg_stride(vpx_image_t* im, int i) { return im->stride[i]; }
static unsigned int   dimg_w(vpx_image_t* im) { return im->d_w; }
static unsigned int   dimg_h(vpx_image_t* im) { return im->d_h; }
static int            dimg_fmt(vpx_image_t* im) { return (int)im->fmt; }
*/
import "C"

import (
	"fmt"
	"image"
	"unsafe"
)

// Decode decompresses a single VP8 frame into an *image.YCbCr. VP8 always decodes
// to 4:2:0 I420, so the result matches the jpeg/webp decode shape (the fast path
// in perf/imgquality). A fresh libvpx decoder context is created and destroyed per
// call — stateless, so callers pass self-contained keyframes. The decoded planes
// are copied out into Go-owned memory before the context is destroyed.
func Decode(frame []byte) (image.Image, error) {
	if len(frame) == 0 {
		return nil, fmt.Errorf("vp8: empty frame")
	}
	ctx := (*C.vpx_codec_ctx_t)(C.calloc(1, C.size_t(unsafe.Sizeof(C.vpx_codec_ctx_t{}))))
	if ctx == nil {
		return nil, fmt.Errorf("vp8: calloc decoder ctx")
	}
	defer C.free(unsafe.Pointer(ctx))
	if r := C.vp8_dec_init(ctx); r != C.VPX_CODEC_OK {
		return nil, fmt.Errorf("vp8: dec_init: %d", int(r))
	}
	defer C.vpx_codec_destroy(ctx)

	if r := C.vp8_dec_decode(ctx, unsafe.Pointer(&frame[0]), C.uint(len(frame))); r != C.VPX_CODEC_OK {
		return nil, fmt.Errorf("vp8: decode: %d (%s)", int(r), C.GoString(C.vpx_codec_error_detail(ctx)))
	}

	var iter C.vpx_codec_iter_t
	img := C.vpx_codec_get_frame(ctx, &iter)
	if img == nil {
		return nil, fmt.Errorf("vp8: no frame decoded")
	}
	if C.dimg_fmt(img) != C.VPX_IMG_FMT_I420 {
		return nil, fmt.Errorf("vp8: unexpected decode format %d (want I420)", int(C.dimg_fmt(img)))
	}

	w, h := int(C.dimg_w(img)), int(C.dimg_h(img))
	cw, ch := (w+1)/2, (h+1)/2
	ys := int(C.dimg_stride(img, 0))
	cs := int(C.dimg_stride(img, 1))

	ySrc := unsafe.Slice((*byte)(unsafe.Pointer(C.dimg_plane(img, 0))), ys*h)
	uSrc := unsafe.Slice((*byte)(unsafe.Pointer(C.dimg_plane(img, 1))), cs*ch)
	vSrc := unsafe.Slice((*byte)(unsafe.Pointer(C.dimg_plane(img, 2))), cs*ch)

	dst := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio420)
	for y := range h {
		copy(dst.Y[y*dst.YStride:y*dst.YStride+w], ySrc[y*ys:y*ys+w])
	}
	for cy := range ch {
		copy(dst.Cb[cy*dst.CStride:cy*dst.CStride+cw], uSrc[cy*cs:cy*cs+cw])
		copy(dst.Cr[cy*dst.CStride:cy*dst.CStride+cw], vSrc[cy*cs:cy*cs+cw])
	}
	return dst, nil
}
