//go:build cgo

// Command codec is the CODEC-02 measured codec comparison: a 3-way JPEG / WebP /
// VP8 quality+size+CPU comparison over the committed CDP-JPEG corpus. Per JPEG/WebP
// quality level it records the encoded bytes/frame for JPEG (stdlib) and WebP (the
// internal/codec cgo encoder); it sweeps VP8 keyframe bitrate (internal/vp8, cgo
// libvpx); and for every codec it scores the SSIM/PSNR of the decoded output
// against the decoded corpus JPEG (the real pipeline source — double-lossy, noted),
// plus the encode/transcode CPU-ms/frame via the standalone perf/cpumsframe helper.
// The headline is the matched-bitrate 3-way point at the incumbent byte budget. It
// emits perf/codec-comparison.json (the reproducible data the authored
// perf/codec-comparison.md cites).
//
// It requires cgo (system libwebp + libvpx); a CGO_ENABLED=0 build gets the stub in
// main_nocgo.go so `go build ./...` still succeeds cgo-free.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"golang.org/x/image/webp"

	"github.com/postfix/GlassGate/internal/codec"
	"github.com/postfix/GlassGate/internal/vp8"
	"github.com/postfix/GlassGate/perf/cpumsframe"
	"github.com/postfix/GlassGate/perf/imgquality"
)

const (
	vp8Fps     = 15 // encoder timebase (matches perf/cmd/vp8bench + the runtime default)
	vp8CpuUsed = 8  // VP8E_SET_CPUUSED: realtime speed (matches perf/cmd/vp8bench)
)

// qualityPoint is one quality level's measured bytes + quality for both codecs.
type qualityPoint struct {
	Quality            int     `json:"quality"`
	JPEGBytesMean      float64 `json:"jpegBytesMean"`
	WebPBytesMean      float64 `json:"webpBytesMean"`
	WebPvsJPEGBytesPct float64 `json:"webpVsJpegBytesPct"` // negative = webp smaller
	JPEGSSIM           float64 `json:"jpegSSIM"`
	WebPSSIM           float64 `json:"webpSSIM"`
	JPEGPSNR           float64 `json:"jpegPSNRdB"`
	WebPPSNR           float64 `json:"webpPSNRdB"`
}

type encodeCPU struct {
	QualityUsed        int     `json:"qualityUsed"`
	JPEGPassthroughP50 float64 `json:"jpegPassthroughMsP50"`
	JPEGTranscodeP50   float64 `json:"jpegTranscodeMsP50"` // decode+re-encode (hypothetical)
	JPEGTranscodeP95   float64 `json:"jpegTranscodeMsP95"`
	WebPTranscodeP50   float64 `json:"webpTranscodeMsP50"` // decode+webp-encode (the real added cost)
	WebPTranscodeP95   float64 `json:"webpTranscodeMsP95"`
	VP8BitrateKbps     int     `json:"vp8BitrateKbps"`    // bitrate used for the vp8 transcode CPU point (the matched bitrate)
	VP8TranscodeP50    float64 `json:"vp8TranscodeMsP50"` // decode+I420+vp8 keyframe (the RTC transcode cost)
	VP8TranscodeP95    float64 `json:"vp8TranscodeMsP95"`
}

type matchedPoint struct {
	TargetBytes float64 `json:"targetBytes"` // incumbent jpeg passthrough mean
	JPEGQuality int     `json:"jpegQuality"`
	JPEGBytes   float64 `json:"jpegBytes"`
	JPEGSSIM    float64 `json:"jpegSSIM"`
	JPEGPSNR    float64 `json:"jpegPSNRdB"`
	WebPQuality int     `json:"webpQuality"`
	WebPBytes   float64 `json:"webpBytes"`
	WebPSSIM    float64 `json:"webpSSIM"`
	WebPPSNR    float64 `json:"webpPSNRdB"`
	VP8Bitrate  int     `json:"vp8BitrateKbps"`
	VP8Bytes    float64 `json:"vp8Bytes"`
	VP8SSIM     float64 `json:"vp8SSIM"`
	VP8PSNR     float64 `json:"vp8PSNRdB"`
}

// vp8Point is one VP8 keyframe bitrate's measured mean bytes + decoded quality.
type vp8Point struct {
	BitrateKbps int     `json:"bitrateKbps"`
	BytesMean   float64 `json:"bytesMean"`
	SSIM        float64 `json:"ssim"`
	PSNRdB      float64 `json:"psnrDB"`
}

type comparison struct {
	Corpus             string         `json:"corpus"`
	Frames             int            `json:"frames"`
	IncumbentBytesMean float64        `json:"incumbentJpegPassthroughBytesMean"`
	Qualities          []qualityPoint `json:"qualities"`
	EncodeCPU          encodeCPU      `json:"encodeCpuMsPerFrame"`
	MatchedBitrate     matchedPoint   `json:"matchedBitrateAtIncumbent"`
	VP8Sweep           []vp8Point     `json:"vp8Sweep"`
	Reference          string         `json:"reference"`
	Caveats            []string       `json:"caveats"`
	GeneratedAt        string         `json:"generatedAt"`
}

func main() {
	corpusDir := flag.String("corpus", "perf/corpus", "directory of *.jpg corpus frames")
	outDir := flag.String("out", "perf", "directory to write codec-comparison.json")
	iters := flag.Int("iters", 30, "corpus replays for the encode-CPU percentiles")
	cpuQ := flag.Int("cpuq", 70, "quality used for the encode-CPU measurement")
	flag.Parse()

	frames, err := loadCorpus(*corpusDir)
	if err != nil {
		fatalf("%v", err)
	}
	refs := make([]image.Image, len(frames))
	var incumbentBytes float64
	for i, f := range frames {
		img, err := jpeg.Decode(bytes.NewReader(f))
		if err != nil {
			fatalf("decode corpus frame %d: %v", i, err)
		}
		refs[i] = img
		incumbentBytes += float64(len(f))
	}
	incumbentBytes /= float64(len(frames))

	qualities := []int{40, 50, 60, 70, 80, 90}
	points := make([]qualityPoint, 0, len(qualities))
	for _, q := range qualities {
		points = append(points, measureQuality(q, refs))
	}

	w, h := refs[0].Bounds().Dx(), refs[0].Bounds().Dy()
	vp8Bitrates := []int{500, 1000, 1500, 2000, 2500, 3000, 4000, 6000}
	vp8Points := make([]vp8Point, 0, len(vp8Bitrates))
	for _, br := range vp8Bitrates {
		vp8Points = append(vp8Points, measureVP8(br, refs))
	}

	matched := matchAtBytes(incumbentBytes, points, vp8Points)
	cpu := measureEncodeCPU(frames, *cpuQ, matched.VP8Bitrate, w, h, *iters)

	cmp := comparison{
		Corpus:             *corpusDir,
		Frames:             len(frames),
		IncumbentBytesMean: incumbentBytes,
		Qualities:          points,
		EncodeCPU:          cpu,
		MatchedBitrate:     matched,
		VP8Sweep:           vp8Points,
		Reference:          "decoded CDP corpus JPEG (already-lossy pipeline source)",
		Caveats: []string{
			"Double-lossy: SSIM/PSNR reference is the corpus JPEG, itself lossy; absolute dB is not vs a pristine original.",
			"SSIM is an 8x8-window luma approximation, not full 11x11 Gaussian MSSIM.",
			"Encoded size is localhost-valid (size is size); no netem needed for the byte comparison.",
			"JPEG transcode CPU is hypothetical — the live jpeg path is a zero-recode passthrough (see jpegPassthroughMsP50).",
			"VP8 is scored as one keyframe per still (no inter-frame history); matched-bitrate VP8 bytes are keyframe bytes at the swept bitrate whose corpus-mean keyframe size is nearest the incumbent — live streaming P-frames are far smaller (see perf/vp8-transcode-gate.json).",
		},
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}

	data, err := json.MarshalIndent(cmp, "", "  ")
	if err != nil {
		fatalf("marshal: %v", err)
	}
	outPath := filepath.Join(*outDir, "codec-comparison.json")
	if err := os.WriteFile(outPath, append(data, '\n'), 0o644); err != nil {
		fatalf("write %s: %v", outPath, err)
	}

	printSummary(cmp, outPath)
}

// measureQuality encodes every reference frame as JPEG and WebP at q, averaging
// bytes and the SSIM/PSNR of each re-encode (decoded back) against the reference.
func measureQuality(q int, refs []image.Image) qualityPoint {
	var jb, wb, jssim, wssim, jpsnr, wpsnr float64
	for _, ref := range refs {
		je := encodeJPEG(ref, q)
		we, err := codec.EncodeWebP(ref, q)
		if err != nil {
			fatalf("webp encode q=%d: %v", q, err)
		}
		jb += float64(len(je))
		wb += float64(len(we))

		jdec, err := jpeg.Decode(bytes.NewReader(je))
		if err != nil {
			fatalf("decode jpeg q=%d: %v", q, err)
		}
		wdec, err := webp.Decode(bytes.NewReader(we))
		if err != nil {
			fatalf("decode webp q=%d: %v", q, err)
		}
		jssim += imgquality.SSIM(ref, jdec)
		wssim += imgquality.SSIM(ref, wdec)
		jpsnr += capPSNR(imgquality.PSNR(ref, jdec))
		wpsnr += capPSNR(imgquality.PSNR(ref, wdec))
	}
	n := float64(len(refs))
	jbMean, wbMean := jb/n, wb/n
	return qualityPoint{
		Quality:            q,
		JPEGBytesMean:      jbMean,
		WebPBytesMean:      wbMean,
		WebPvsJPEGBytesPct: (wbMean - jbMean) / jbMean * 100,
		JPEGSSIM:           jssim / n,
		WebPSSIM:           wssim / n,
		JPEGPSNR:           jpsnr / n,
		WebPPSNR:           wpsnr / n,
	}
}

// measureEncodeCPU times decode+encode per frame via the shared cpumsframe helper
// so JPEG-transcode and WebP-transcode numbers are directly comparable, plus the
// (near-zero) jpeg passthrough cost for reference.
func measureEncodeCPU(frames [][]byte, q, vp8Bitrate, w, h, iters int) encodeCPU {
	opts := cpumsframe.Options{Iterations: iters}

	passthrough := func(frame []byte) (time.Duration, error) {
		start := time.Now()
		_ = len(frame) // identity: the live jpeg path ships CDP bytes unchanged
		return time.Since(start), nil
	}
	jpegT := func(frame []byte) (time.Duration, error) {
		start := time.Now()
		img, err := jpeg.Decode(bytes.NewReader(frame))
		if err != nil {
			return 0, err
		}
		_ = encodeJPEG(img, q)
		return time.Since(start), nil
	}
	webpT := func(frame []byte) (time.Duration, error) {
		start := time.Now()
		img, err := jpeg.Decode(bytes.NewReader(frame))
		if err != nil {
			return 0, err
		}
		if _, err := codec.EncodeWebP(img, q); err != nil {
			return 0, err
		}
		return time.Since(start), nil
	}

	vp8Enc, err := vp8.NewEncoder(w, h, vp8Bitrate, vp8Fps, vp8CpuUsed)
	if err != nil {
		fatalf("cpu vp8 encoder: %v", err)
	}
	defer vp8Enc.Close()
	vp8T := func(frame []byte) (time.Duration, error) {
		start := time.Now()
		img, err := jpeg.Decode(bytes.NewReader(frame))
		if err != nil {
			return 0, err
		}
		if _, err := vp8Enc.Encode(img, true); err != nil {
			return 0, err
		}
		return time.Since(start), nil
	}

	pRes, err := cpumsframe.Measure(frames, passthrough, opts)
	if err != nil {
		fatalf("cpu passthrough: %v", err)
	}
	jRes, err := cpumsframe.Measure(frames, jpegT, opts)
	if err != nil {
		fatalf("cpu jpeg: %v", err)
	}
	wRes, err := cpumsframe.Measure(frames, webpT, opts)
	if err != nil {
		fatalf("cpu webp: %v", err)
	}
	vRes, err := cpumsframe.Measure(frames, vp8T, opts)
	if err != nil {
		fatalf("cpu vp8: %v", err)
	}
	return encodeCPU{
		QualityUsed:        q,
		JPEGPassthroughP50: pRes.MS.P50,
		JPEGTranscodeP50:   jRes.MS.P50,
		JPEGTranscodeP95:   jRes.MS.P95,
		WebPTranscodeP50:   wRes.MS.P50,
		WebPTranscodeP95:   wRes.MS.P95,
		VP8BitrateKbps:     vp8Bitrate,
		VP8TranscodeP50:    vRes.MS.P50,
		VP8TranscodeP95:    vRes.MS.P95,
	}
}

// matchAtBytes picks, at the incumbent byte budget, the JPEG and WebP quality
// points and the VP8 bitrate point whose mean bytes come closest — the
// matched-bitrate 3-way quality comparison.
func matchAtBytes(target float64, points []qualityPoint, vp8s []vp8Point) matchedPoint {
	nearest := func(get func(qualityPoint) float64) qualityPoint {
		best := points[0]
		for _, p := range points[1:] {
			if math.Abs(get(p)-target) < math.Abs(get(best)-target) {
				best = p
			}
		}
		return best
	}
	j := nearest(func(p qualityPoint) float64 { return p.JPEGBytesMean })
	w := nearest(func(p qualityPoint) float64 { return p.WebPBytesMean })
	v := vp8s[0]
	for _, p := range vp8s[1:] {
		if math.Abs(p.BytesMean-target) < math.Abs(v.BytesMean-target) {
			v = p
		}
	}
	return matchedPoint{
		TargetBytes: target,
		JPEGQuality: j.Quality, JPEGBytes: j.JPEGBytesMean, JPEGSSIM: j.JPEGSSIM, JPEGPSNR: j.JPEGPSNR,
		WebPQuality: w.Quality, WebPBytes: w.WebPBytesMean, WebPSSIM: w.WebPSSIM, WebPPSNR: w.WebPPSNR,
		VP8Bitrate: v.BitrateKbps, VP8Bytes: v.BytesMean, VP8SSIM: v.SSIM, VP8PSNR: v.PSNRdB,
	}
}

// measureVP8 encodes every reference frame as a single VP8 keyframe at bitrateKbps
// (a still has no inter-frame history), decodes it, and averages bytes + the
// SSIM/PSNR of the decode against the reference — the VP8 arm of the 3-way
// comparison. A fresh encoder per frame keeps each keyframe free of rate-control
// carryover, mirroring perf/cmd/vp8bench's per-still intent.
func measureVP8(bitrate int, refs []image.Image) vp8Point {
	var vb, ssim, psnr float64
	for _, ref := range refs {
		b := ref.Bounds()
		enc, err := vp8.NewEncoder(b.Dx(), b.Dy(), bitrate, vp8Fps, vp8CpuUsed)
		if err != nil {
			fatalf("vp8 encoder br=%d: %v", bitrate, err)
		}
		frame, err := enc.Encode(ref, true)
		enc.Close()
		if err != nil {
			fatalf("vp8 encode br=%d: %v", bitrate, err)
		}
		dec, err := vp8.Decode(frame)
		if err != nil {
			fatalf("vp8 decode br=%d: %v", bitrate, err)
		}
		vb += float64(len(frame))
		ssim += imgquality.SSIM(ref, dec)
		psnr += capPSNR(imgquality.PSNR(ref, dec))
	}
	n := float64(len(refs))
	return vp8Point{
		BitrateKbps: bitrate,
		BytesMean:   vb / n,
		SSIM:        ssim / n,
		PSNRdB:      psnr / n,
	}
}

func encodeJPEG(img image.Image, q int) []byte {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
		fatalf("jpeg encode q=%d: %v", q, err)
	}
	return buf.Bytes()
}

// capPSNR bounds +Inf (identical) to a finite dB so means/JSON stay well-defined.
func capPSNR(v float64) float64 {
	if math.IsInf(v, 1) {
		return 99.0
	}
	return v
}

func printSummary(c comparison, outPath string) {
	fmt.Printf("corpus=%s frames=%d incumbent(jpeg passthrough) mean=%.0f bytes/frame\n",
		c.Corpus, c.Frames, c.IncumbentBytesMean)
	fmt.Println("q    jpegBytes  webpBytes  webpVsJpeg   jpegSSIM  webpSSIM  jpegPSNR  webpPSNR")
	for _, p := range c.Qualities {
		fmt.Printf("%-4d %9.0f %10.0f %9.1f%%   %8.4f %9.4f %8.2f %9.2f\n",
			p.Quality, p.JPEGBytesMean, p.WebPBytesMean, p.WebPvsJPEGBytesPct,
			p.JPEGSSIM, p.WebPSSIM, p.JPEGPSNR, p.WebPPSNR)
	}
	fmt.Println("VP8 keyframe bitrate sweep:")
	fmt.Println("kbps   vp8Bytes   vp8SSIM   vp8PSNR")
	for _, v := range c.VP8Sweep {
		fmt.Printf("%-6d %9.0f  %8.4f %8.2f\n", v.BitrateKbps, v.BytesMean, v.SSIM, v.PSNRdB)
	}
	fmt.Printf("encode CPU-ms/frame @q%d (vp8 @%dk): passthrough p50=%.4f | jpeg-transcode p50=%.3f p95=%.3f | webp-transcode p50=%.3f p95=%.3f | vp8-transcode p50=%.3f p95=%.3f\n",
		c.EncodeCPU.QualityUsed, c.EncodeCPU.VP8BitrateKbps, c.EncodeCPU.JPEGPassthroughP50,
		c.EncodeCPU.JPEGTranscodeP50, c.EncodeCPU.JPEGTranscodeP95,
		c.EncodeCPU.WebPTranscodeP50, c.EncodeCPU.WebPTranscodeP95,
		c.EncodeCPU.VP8TranscodeP50, c.EncodeCPU.VP8TranscodeP95)
	m := c.MatchedBitrate
	fmt.Printf("matched @%.0f bytes (3-way):\n", m.TargetBytes)
	fmt.Printf("  jpeg q%-3d = %8.0f B  SSIM %.4f  PSNR %.2f dB\n", m.JPEGQuality, m.JPEGBytes, m.JPEGSSIM, m.JPEGPSNR)
	fmt.Printf("  webp q%-3d = %8.0f B  SSIM %.4f  PSNR %.2f dB\n", m.WebPQuality, m.WebPBytes, m.WebPSSIM, m.WebPPSNR)
	fmt.Printf("  vp8  %-4dk = %8.0f B  SSIM %.4f  PSNR %.2f dB\n", m.VP8Bitrate, m.VP8Bytes, m.VP8SSIM, m.VP8PSNR)
	fmt.Printf("wrote %s\n", outPath)
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "codec: "+format+"\n", a...)
	os.Exit(1)
}

// loadCorpus reads every *.jpg in dir (sorted by name) into memory.
func loadCorpus(dir string) ([][]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read corpus dir: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".jpg" {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no *.jpg frames in %s", dir)
	}
	sort.Strings(names)
	out := make([][]byte, 0, len(names))
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", n, err)
		}
		out = append(out, data)
	}
	return out, nil
}
