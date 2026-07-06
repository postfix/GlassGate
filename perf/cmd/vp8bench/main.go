// Command vp8bench is the Phase-11 WebRTC feasibility gate (RTC-01): it measures
// the real per-session JPEG→I420→VP8 transcode CPU-ms/frame over the committed
// corpus and records a go/adjust verdict against the published Phase-8 budget
// (perf/webrtc-budget.json). It uses internal/vp8 (cgo libvpx) via the standalone
// perf/cpumsframe helper — NO browser, NO server, NO pion.
//
// It compiles cgo-free (internal/vp8's stub) but then reports the cgo requirement
// at run time; the real measurement needs a cgo build with libvpx.
//
//	go run ./perf/cmd/vp8bench -corpus perf/corpus -out perf -iters 30
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/postfix/GlassGate/internal/vp8"
	"github.com/postfix/GlassGate/perf/cpumsframe"
)

type cpuStat struct {
	P50  float64 `json:"p50"`
	P95  float64 `json:"p95"`
	Mean float64 `json:"mean"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
}

func stat(r cpumsframe.Result) cpuStat {
	return cpuStat{P50: r.MS.P50, P95: r.MS.P95, Mean: r.MeanMS, Min: r.MinMS, Max: r.MaxMS}
}

type budget struct {
	PerSessionCpuMsPerFrameCeiling float64 `json:"perSessionCpuMsPerFrameCeiling"`
	AggregateCpuMsPerSecond        float64 `json:"aggregateCpuMsPerSecond"`
	TargetConcurrency              int     `json:"targetConcurrency"`
	FpsCap                         int     `json:"fpsCap"`
}

type gateResult struct {
	Corpus  string `json:"corpus"`
	Frames  int    `json:"frames"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Iters   int    `json:"iterations"`
	Encoder struct {
		CpuUsed     int `json:"cpuUsed"`
		BitrateKbps int `json:"bitrateKbps"`
		Fps         int `json:"fps"`
	} `json:"encoder"`
	Bytes struct {
		KeyframeBytes   int     `json:"keyframeBytes"`
		PFrameMeanBytes float64 `json:"pFrameMeanBytes"`
		MeanBytes       float64 `json:"meanBytes"`
	} `json:"vp8Bytes"`
	StreamingCpuMsPerFrame cpuStat `json:"streamingCpuMsPerFrame"`
	KeyframeCpuMsPerFrame  cpuStat `json:"keyframeCpuMsPerFrame"`
	Budget                 budget  `json:"budget"`
	Metric                 string  `json:"metric"`
	MetricValue            float64 `json:"metricValue"`
	AchievableConcurrency  int     `json:"achievableConcurrencyAtFps"`
	Verdict                string  `json:"verdict"`
	RecommendedCeilingMs   float64 `json:"recommendedPerSessionCeilingMsPerFrame"`
	RecommendedSessionCap  int     `json:"recommendedConcurrentSessionCap"`
	Reasoning              string  `json:"reasoning"`
	GeneratedAt            string  `json:"generatedAt"`
}

func main() {
	corpusDir := flag.String("corpus", "perf/corpus", "directory of *.jpg corpus frames")
	outDir := flag.String("out", "perf", "directory to write vp8-transcode-gate.json")
	budgetPath := flag.String("budget", "perf/webrtc-budget.json", "published budget JSON")
	iters := flag.Int("iters", 30, "corpus replays for the CPU percentiles")
	cpuUsed := flag.Int("cpuused", 8, "libvpx VP8E_SET_CPUUSED (higher = faster/lower quality)")
	bitrate := flag.Int("bitrate", 2000, "target bitrate (kbps)")
	fps := flag.Int("fps", 15, "encoder timebase fps")
	flag.Parse()

	frames, err := loadCorpus(*corpusDir)
	if err != nil {
		fatalf("%v", err)
	}
	first, err := jpeg.Decode(bytes.NewReader(frames[0]))
	if err != nil {
		fatalf("decode first frame: %v", err)
	}
	w, h := first.Bounds().Dx(), first.Bounds().Dy()

	bud := readBudget(*budgetPath)

	// Size profile: one natural stream over the corpus (keyframe + P-frames).
	kBytes, pMean, mean := sizeProfile(frames, w, h, *bitrate, *fps, *cpuUsed)

	// Streaming CPU: persistent encoder, natural frame types (realistic per-session cost).
	streamEnc := mustEncoder(w, h, *bitrate, *fps, *cpuUsed)
	streamRes, err := cpumsframe.Measure(frames, transcodeFn(streamEnc, false), cpumsframe.Options{Iterations: *iters})
	streamEnc.Close()
	if err != nil {
		fatalf("streaming measure: %v", err)
	}

	// Keyframe CPU: persistent encoder, forced keyframe every frame (upper bound).
	kfEnc := mustEncoder(w, h, *bitrate, *fps, *cpuUsed)
	kfRes, err := cpumsframe.Measure(frames, transcodeFn(kfEnc, true), cpumsframe.Options{Iterations: *iters})
	kfEnc.Close()
	if err != nil {
		fatalf("keyframe measure: %v", err)
	}

	g := gateResult{
		Corpus: *corpusDir, Frames: len(frames), Width: w, Height: h, Iters: *iters,
		StreamingCpuMsPerFrame: stat(streamRes),
		KeyframeCpuMsPerFrame:  stat(kfRes),
		Budget:                 bud,
		Metric:                 "jpeg_to_vp8_cpu_ms_per_frame_p95 (streaming)",
		MetricValue:            streamRes.MS.P95,
		GeneratedAt:            time.Now().UTC().Format(time.RFC3339),
	}
	g.Encoder.CpuUsed, g.Encoder.BitrateKbps, g.Encoder.Fps = *cpuUsed, *bitrate, *fps
	g.Bytes.KeyframeBytes, g.Bytes.PFrameMeanBytes, g.Bytes.MeanBytes = kBytes, pMean, mean

	// Achievable concurrency at the budget fps, given the measured streaming p95.
	perSessionMsPerSec := streamRes.MS.P95 * float64(bud.FpsCap)
	if perSessionMsPerSec > 0 {
		g.AchievableConcurrency = int(math.Floor(bud.AggregateCpuMsPerSecond / perSessionMsPerSec))
	}
	if streamRes.MS.P95 <= bud.PerSessionCpuMsPerFrameCeiling {
		g.Verdict = "GO"
		g.RecommendedCeilingMs = bud.PerSessionCpuMsPerFrameCeiling
		g.RecommendedSessionCap = bud.TargetConcurrency
		g.Reasoning = fmt.Sprintf(
			"streaming p95 %.3f ms/frame <= ceiling %.3f; target concurrency %d at %d fps is viable (headroom: achievable ~%d sessions).",
			streamRes.MS.P95, bud.PerSessionCpuMsPerFrameCeiling, bud.TargetConcurrency, bud.FpsCap, g.AchievableConcurrency)
	} else {
		g.Verdict = "ADJUST"
		g.RecommendedCeilingMs = streamRes.MS.P95
		if g.AchievableConcurrency < 1 {
			g.AchievableConcurrency = 1
		}
		g.RecommendedSessionCap = g.AchievableConcurrency
		g.Reasoning = fmt.Sprintf(
			"streaming p95 %.3f ms/frame > ceiling %.3f; ADJUST — lower concurrency to ~%d at %d fps (or reduce fps). WebRTC delivery is NOT cancelled (locked).",
			streamRes.MS.P95, bud.PerSessionCpuMsPerFrameCeiling, g.AchievableConcurrency, bud.FpsCap)
	}

	data, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		fatalf("marshal: %v", err)
	}
	outPath := filepath.Join(*outDir, "vp8-transcode-gate.json")
	if err := os.WriteFile(outPath, append(data, '\n'), 0o644); err != nil {
		fatalf("write %s: %v", outPath, err)
	}
	printGate(g, outPath)
}

// transcodeFn is a cpumsframe measure fn: decode the corpus JPEG then VP8-encode it
// on the shared persistent encoder, timing the whole transcode. forceKey makes
// every frame a keyframe (the upper-bound run).
func transcodeFn(enc *vp8.Encoder, forceKey bool) cpumsframe.MeasureFunc {
	return func(frame []byte) (time.Duration, error) {
		start := time.Now()
		img, err := jpeg.Decode(bytes.NewReader(frame))
		if err != nil {
			return 0, err
		}
		if _, err := enc.Encode(img, forceKey); err != nil {
			return 0, err
		}
		return time.Since(start), nil
	}
}

// sizeProfile encodes the corpus once as a natural stream and returns the keyframe
// size, the mean P-frame size, and the mean frame size.
func sizeProfile(frames [][]byte, w, h, bitrate, fps, cpuUsed int) (keyframe int, pMean, mean float64) {
	enc := mustEncoder(w, h, bitrate, fps, cpuUsed)
	defer enc.Close()
	var total, pTotal float64
	var pCount int
	for i, f := range frames {
		img, err := jpeg.Decode(bytes.NewReader(f))
		if err != nil {
			fatalf("size decode frame %d: %v", i, err)
		}
		out, err := enc.Encode(img, false)
		if err != nil {
			fatalf("size encode frame %d: %v", i, err)
		}
		total += float64(len(out))
		if i == 0 {
			keyframe = len(out)
		} else {
			pTotal += float64(len(out))
			pCount++
		}
	}
	if pCount > 0 {
		pMean = pTotal / float64(pCount)
	}
	return keyframe, pMean, total / float64(len(frames))
}

func mustEncoder(w, h, bitrate, fps, cpuUsed int) *vp8.Encoder {
	enc, err := vp8.NewEncoder(w, h, bitrate, fps, cpuUsed)
	if err != nil {
		fatalf("vp8 encoder: %v", err)
	}
	return enc
}

func readBudget(path string) budget {
	data, err := os.ReadFile(path)
	if err != nil {
		fatalf("read budget %s: %v", path, err)
	}
	var b budget
	if err := json.Unmarshal(data, &b); err != nil {
		fatalf("parse budget %s: %v", path, err)
	}
	return b
}

func printGate(g gateResult, outPath string) {
	fmt.Printf("corpus=%s frames=%d %dx%d iters=%d (cpu-used=%d bitrate=%dk fps=%d)\n",
		g.Corpus, g.Frames, g.Width, g.Height, g.Iters, g.Encoder.CpuUsed, g.Encoder.BitrateKbps, g.Encoder.Fps)
	fmt.Printf("VP8 bytes/frame: keyframe=%d p-frame mean=%.0f overall mean=%.0f\n",
		g.Bytes.KeyframeBytes, g.Bytes.PFrameMeanBytes, g.Bytes.MeanBytes)
	fmt.Printf("streaming CPU-ms/frame: p50=%.3f p95=%.3f mean=%.3f\n",
		g.StreamingCpuMsPerFrame.P50, g.StreamingCpuMsPerFrame.P95, g.StreamingCpuMsPerFrame.Mean)
	fmt.Printf("keyframe  CPU-ms/frame: p50=%.3f p95=%.3f mean=%.3f\n",
		g.KeyframeCpuMsPerFrame.P50, g.KeyframeCpuMsPerFrame.P95, g.KeyframeCpuMsPerFrame.Mean)
	fmt.Printf("ceiling=%.3f ms/frame | metric(%s)=%.3f -> %s\n",
		g.Budget.PerSessionCpuMsPerFrameCeiling, g.Metric, g.MetricValue, g.Verdict)
	fmt.Printf("recommended: ceiling=%.3f ms/frame, concurrent-session cap=%d\n",
		g.RecommendedCeilingMs, g.RecommendedSessionCap)
	fmt.Println(g.Reasoning)
	fmt.Printf("wrote %s\n", outPath)
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "vp8bench: "+format+"\n", a...)
	os.Exit(1)
}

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
