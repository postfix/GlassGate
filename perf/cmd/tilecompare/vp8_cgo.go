//go:build cgo

// The cgo half of the WebRTC/VP8 column: real JPEG/RGBA→I420→VP8 transcode
// measurement via internal/vp8 (libvpx). Mirrors internal/vp8's own vp8.go /
// vp8_nocgo.go build-tag split — a CGO_ENABLED=0 build takes vp8_nocgo.go's stub
// instead and the column degrades to "n/a (cgo-free build)", never a build error.
package main

import (
	"image"
	"time"

	"github.com/postfix/GlassGate/internal/vp8"
	"github.com/postfix/GlassGate/perf/cpumsframe"
	"github.com/postfix/GlassGate/perf/imgquality"
)

// measureVP8 computes the WebRTC/VP8 column: per-regime VP8 stream bytes + encode
// CPU, the navigate worst-case keyframe client-decode CPU, and the text SSIM. All
// three transports encode the identical near-lossless RGBA pixels; VP8 BYTES are
// unaffected by the I420 fill path, and the VP8 CPU includes the RGBA→I420
// per-pixel conversion (the near-lossless source is RGBA — see the caveat in main).
func measureVP8(regs []regimeData, ref *image.RGBA, navImgs []*image.RGBA, opts vp8Opts) vp8Metrics {
	cm := cpumsframe.Options{Iterations: opts.Iters, WarmupTrim: opts.Warm}
	per := make(map[string]vp8RegimeMetrics, len(regs))

	for _, rd := range regs {
		mean, kf, delta := vp8SizeProfile(rd.Imgs, opts)
		enc := mustEncoder(opts)
		res, err := cpumsframe.Measure(rd.Raw, vp8EncodeMeasure(enc), cm)
		enc.Close()
		if err != nil {
			fatalf("vp8 encode measure %s: %v", rd.Name, err)
		}
		per[rd.Name] = vp8RegimeMetrics{
			BytesPerFrameMean: mean, KeyframeBytes: kf, DeltaMeanBytes: delta,
			EncodeCPU: statFrom(res),
		}
	}

	// Worst-case client decode CPU (navigate): one VP8 keyframe decode per frame.
	// Forced keyframes so each frame is self-contained (internal/vp8.Decode is
	// stateless), the analog of ws-binary's one full-frame decode.
	kfEnc := mustEncoder(opts)
	kframes := make([][]byte, 0, len(navImgs))
	for i, img := range navImgs {
		out, err := kfEnc.Encode(img, true)
		if err != nil {
			kfEnc.Close()
			fatalf("vp8 keyframe encode navigate frame %d: %v", i, err)
		}
		kframes = append(kframes, append([]byte(nil), out...)) // copy: libvpx reuses the buffer
	}
	kfEnc.Close()
	decRes, err := cpumsframe.Measure(kframes, vp8DecodeMeasure(), cm)
	if err != nil {
		fatalf("vp8 client-decode measure: %v", err)
	}

	// Text SSIM: VP8 keyframe encode the near-lossless reference, decode, SSIM.
	ssimEnc := mustEncoder(opts)
	kfOut, err := ssimEnc.Encode(ref, true)
	ssimEnc.Close()
	if err != nil {
		fatalf("vp8 ssim keyframe encode: %v", err)
	}
	dec, err := vp8.Decode(kfOut)
	if err != nil {
		fatalf("vp8 ssim decode: %v", err)
	}

	return vp8Metrics{
		Available:       true,
		Note:            "VP8 transcode via internal/vp8 (cgo/libvpx)",
		PerRegime:       per,
		ClientDecodeCPU: statFrom(decRes),
		SSIM:            imgquality.SSIM(ref, dec),
	}
}

// vp8SizeProfile encodes a regime's frames as one natural VP8 stream (keyframe +
// P-frames) and returns the overall mean, the keyframe (frame 0) size, and the
// mean P-frame size. Byte sizes are independent of the I420 fill path.
func vp8SizeProfile(imgs []*image.RGBA, opts vp8Opts) (mean, keyframe, pMean float64) {
	enc := mustEncoder(opts)
	defer enc.Close()
	var total, pTotal float64
	var pCount int
	for i, img := range imgs {
		out, err := enc.Encode(img, false)
		if err != nil {
			fatalf("vp8 size encode frame %d: %v", i, err)
		}
		total += float64(len(out))
		if i == 0 {
			keyframe = float64(len(out))
		} else {
			pTotal += float64(len(out))
			pCount++
		}
	}
	if pCount > 0 {
		pMean = pTotal / float64(pCount)
	}
	if len(imgs) > 0 {
		mean = total / float64(len(imgs))
	}
	return mean, keyframe, pMean
}

// vp8EncodeMeasure times ONE JPEG/RGBA→I420→VP8 encode (natural frame type) on a
// persistent encoder; the per-frame duration is what cpumsframe records.
func vp8EncodeMeasure(enc *vp8.Encoder) cpumsframe.MeasureFunc {
	return func(b []byte) (time.Duration, error) {
		img, err := decodeImage(b)
		if err != nil {
			return 0, err
		}
		t0 := time.Now()
		if _, err := enc.Encode(img, false); err != nil {
			return 0, err
		}
		return time.Since(t0), nil
	}
}

// vp8DecodeMeasure times one VP8 (keyframe) decode.
func vp8DecodeMeasure() cpumsframe.MeasureFunc {
	return func(b []byte) (time.Duration, error) {
		t0 := time.Now()
		if _, err := vp8.Decode(b); err != nil {
			return 0, err
		}
		return time.Since(t0), nil
	}
}

func mustEncoder(opts vp8Opts) *vp8.Encoder {
	enc, err := vp8.NewEncoder(opts.W, opts.H, opts.Bitrate, opts.Fps, opts.CpuUsed)
	if err != nil {
		fatalf("vp8 encoder: %v", err)
	}
	return enc
}
