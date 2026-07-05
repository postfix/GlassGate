package cpumsframe

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"testing"
	"time"
)

// makeJPEGCorpus builds a small in-memory JPEG corpus with image/jpeg — no
// server, browser, or CDP anywhere. It proves the helper is standalone: the
// frames are synthesized here and fed straight to Measure.
func makeJPEGCorpus(t *testing.T, n int) [][]byte {
	t.Helper()
	frames := make([][]byte, 0, n)
	for i := range n {
		img := image.NewRGBA(image.Rect(0, 0, 96, 64))
		for y := range 64 {
			for x := range 96 {
				img.Set(x, y, color.RGBA{uint8((x + i*7) % 256), uint8((y + i*3) % 256), uint8((x*y + i) % 256), 255})
			}
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70}); err != nil {
			t.Fatalf("encode fixture jpeg %d: %v", i, err)
		}
		frames = append(frames, buf.Bytes())
	}
	return frames
}

// TestMeasureDeterministicPercentiles pins the warm-up trim + percentile math to
// exact values with a synthetic measure that returns a strictly-increasing
// duration per call (0ms,1ms,...,9ms), so the aggregation is verifiable by hand.
func TestMeasureDeterministicPercentiles(t *testing.T) {
	frames := make([][]byte, 10)
	for i := range frames {
		frames[i] = []byte{byte(i)}
	}
	var call int
	measure := func([]byte) (time.Duration, error) {
		d := time.Duration(call) * time.Millisecond
		call++
		return d, nil
	}

	res, err := Measure(frames, measure, Options{}) // default 10% warm-up trim
	if err != nil {
		t.Fatalf("Measure: %v", err)
	}
	if res.Total != 10 || res.Trimmed != 1 || res.Samples != 9 {
		t.Fatalf("counts: total=%d trimmed=%d samples=%d, want 10/1/9", res.Total, res.Trimmed, res.Samples)
	}
	// kept = [1..9]ms after dropping the cold 0ms head.
	wantP50, wantP95, wantMean, wantMin, wantMax := 5.0, 8.6, 5.0, 1.0, 9.0
	if !approx(res.MS.P50, wantP50) || !approx(res.MS.P95, wantP95) {
		t.Errorf("percentiles: p50=%v p95=%v, want %v/%v", res.MS.P50, res.MS.P95, wantP50, wantP95)
	}
	if !approx(res.MeanMS, wantMean) || !approx(res.MinMS, wantMin) || !approx(res.MaxMS, wantMax) {
		t.Errorf("mean/min/max: %v/%v/%v, want %v/%v/%v", res.MeanMS, res.MinMS, res.MaxMS, wantMean, wantMin, wantMax)
	}
}

// TestMeasureStandaloneRealEncode drives the helper over real JPEG bytes with a
// real per-frame encode (base64-JSON, the Phase-8 shape) and only in-process
// data — the standalone-operation proof (D-10b): no CDP, no browser, no server.
func TestMeasureStandaloneRealEncode(t *testing.T) {
	frames := makeJPEGCorpus(t, 24)

	type envelope struct {
		Type string `json:"type"`
		Seq  uint64 `json:"seq"`
		Data []byte `json:"data"` // []byte -> base64 in JSON, mirroring the live wire frame
	}
	measure := func(f []byte) (time.Duration, error) {
		start := time.Now()
		_, err := json.Marshal(envelope{Type: "frame", Seq: 1, Data: f})
		return time.Since(start), err
	}

	res, err := Measure(frames, measure, Options{Iterations: 5})
	if err != nil {
		t.Fatalf("Measure: %v", err)
	}
	if res.Frames != 24 || res.Total != 120 {
		t.Fatalf("frames=%d total=%d, want 24/120", res.Frames, res.Total)
	}
	if res.Samples <= 0 || res.MS.P50 < 0 || res.MS.P95 < res.MS.P50 {
		t.Fatalf("implausible result: %+v", res)
	}
}

// TestWarmupTrimDisable confirms a negative WarmupTrim keeps every sample.
func TestWarmupTrimDisable(t *testing.T) {
	frames := makeJPEGCorpus(t, 8)
	measure := func([]byte) (time.Duration, error) { return time.Millisecond, nil }
	res, err := Measure(frames, measure, Options{WarmupTrim: -1})
	if err != nil {
		t.Fatalf("Measure: %v", err)
	}
	if res.Trimmed != 0 || res.Samples != res.Total {
		t.Fatalf("trim disabled: trimmed=%d samples=%d total=%d", res.Trimmed, res.Samples, res.Total)
	}
}

// TestMeasureErrors covers the guarded failure modes.
func TestMeasureErrors(t *testing.T) {
	ok := func([]byte) (time.Duration, error) { return 0, nil }
	if _, err := Measure(nil, ok, Options{}); err == nil {
		t.Error("empty corpus: want error")
	}
	if _, err := Measure([][]byte{{1}}, nil, Options{}); err == nil {
		t.Error("nil measure: want error")
	}
	boom := func([]byte) (time.Duration, error) { return 0, jpeg.FormatError("boom") }
	if _, err := Measure([][]byte{{1}}, boom, Options{}); err == nil {
		t.Error("measure error: want propagation")
	}
}

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
