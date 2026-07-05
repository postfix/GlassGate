package perf

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/metrics"
)

const eps = 1e-9

func approx(a, b float64) bool { return math.Abs(a-b) < eps }

// TestQuantileSorted pins the R-7 linear-interpolation quantile against
// hand-computed values so it can never silently drift from internal/metrics.
func TestQuantileSorted(t *testing.T) {
	sorted := []float64{1, 2, 3, 4}
	// pos(0.50) = 0.5*3 = 1.5 -> 2*0.5 + 3*0.5 = 2.5
	if got := quantileSorted(sorted, 0.50); !approx(got, 2.5) {
		t.Errorf("p50 = %v, want 2.5", got)
	}
	// pos(0.95) = 0.95*3 = 2.85 -> 3*0.15 + 4*0.85 = 3.85
	if got := quantileSorted(sorted, 0.95); !approx(got, 3.85) {
		t.Errorf("p95 = %v, want 3.85", got)
	}
	// Degenerate sizes.
	if got := quantileSorted([]float64{7}, 0.5); !approx(got, 7) {
		t.Errorf("single-element p50 = %v, want 7", got)
	}
	if got := quantileSorted(nil, 0.5); got != 0 {
		t.Errorf("empty p50 = %v, want 0", got)
	}
}

// TestPercentilesUnsorted proves percentiles sorts its input copy (order does
// not change the result, and the caller's slice is untouched).
func TestPercentilesUnsorted(t *testing.T) {
	in := []float64{4, 1, 3, 2}
	p := percentiles(in)
	if !approx(p.P50, 2.5) || !approx(p.P95, 3.85) {
		t.Errorf("percentiles = %+v, want {2.5, 3.85}", p)
	}
	if in[0] != 4 { // input must not be mutated
		t.Errorf("input mutated: %v", in)
	}
}

// synthTimings builds warm-up + steady-state frames. Warm-up frames have a large
// decode cost (cold JIT/first paint); steady frames a small constant one. Seqs
// are shuffled so the helper's internal sort is what makes the trim deterministic.
func synthTimings(warmup, steady int, warmDecode, steadyDecode float64, serverTS int64) []FrameTiming {
	total := warmup + steady
	out := make([]FrameTiming, 0, total)
	for i := range total {
		decode := steadyDecode
		if i < warmup {
			decode = warmDecode
		}
		arrival := float64(i * 10)
		out = append(out, FrameTiming{
			Seq:      uint64(i),
			ServerTS: serverTS,
			Arrival:  arrival,
			Rendered: arrival + decode,
		})
	}
	// Shuffle deterministically (swap halves interleaved) to defeat any reliance
	// on input order.
	for i := range len(out) / 2 {
		out[i], out[len(out)-1-i] = out[len(out)-1-i], out[i]
	}
	return out
}

// TestComputeClientLatencyTrim proves the warm-up trim drops the leading (by
// seq) samples and that the resulting percentiles reflect steady-state only.
func TestComputeClientLatencyTrim(t *testing.T) {
	// 10 warm-up (decode 1000ms) + 90 steady (decode 10ms), serverTS 50.
	entries := synthTimings(10, 90, 1000, 10, 50)

	res := ComputeClientLatency(entries, ExtractOptions{}) // default 10% trim
	if res.Total != 100 {
		t.Errorf("Total = %d, want 100", res.Total)
	}
	if res.Trimmed != 10 {
		t.Errorf("Trimmed = %d, want 10 (floor(0.10*100))", res.Trimmed)
	}
	if res.Samples != 90 {
		t.Errorf("Samples = %d, want 90", res.Samples)
	}
	// All kept decodes are 10ms; the 1000ms warm-up must not leak into p50/p95.
	if !approx(res.DecodeMS.P50, 10) || !approx(res.DecodeMS.P95, 10) {
		t.Errorf("DecodeMS = %+v, want {10, 10}", res.DecodeMS)
	}
	// g2g = rendered - serverTS = (arrival+10) - 50; arrival varies, so just
	// sanity-check it is finite and > 0 for the steady window.
	if res.GlassToGlassMS.P50 <= 0 {
		t.Errorf("GlassToGlassMS.P50 = %v, want > 0", res.GlassToGlassMS.P50)
	}
}

// TestComputeClientLatencyClockOffset proves ClockOffsetMS shifts glass-to-glass
// latency down by exactly the offset (the alignment the harness supplies).
func TestComputeClientLatencyClockOffset(t *testing.T) {
	// Constant everything so g2g is a single value: arrival 100, decode 10,
	// serverTS 50 -> rendered 110 -> g2g = 110 - (50 + offset) = 60 - offset.
	const n = 20
	entries := make([]FrameTiming, 0, n)
	for i := range n {
		entries = append(entries, FrameTiming{Seq: uint64(i), ServerTS: 50, Arrival: 100, Rendered: 110})
	}

	base := ComputeClientLatency(entries, ExtractOptions{TrimFraction: -1}) // no trim
	if base.Trimmed != 0 || base.Samples != n {
		t.Fatalf("no-trim: Trimmed=%d Samples=%d, want 0/%d", base.Trimmed, base.Samples, n)
	}
	if !approx(base.GlassToGlassMS.P50, 60) {
		t.Errorf("g2g P50 (offset 0) = %v, want 60", base.GlassToGlassMS.P50)
	}
	shifted := ComputeClientLatency(entries, ExtractOptions{TrimFraction: -1, ClockOffsetMS: 5})
	if !approx(shifted.GlassToGlassMS.P50, 55) {
		t.Errorf("g2g P50 (offset 5) = %v, want 55", shifted.GlassToGlassMS.P50)
	}
	if !approx(base.DecodeMS.P50, 10) {
		t.Errorf("decode P50 = %v, want 10", base.DecodeMS.P50)
	}
}

// TestComputeClientLatencyEdges covers empty input and the never-trim-everything
// clamp.
func TestComputeClientLatencyEdges(t *testing.T) {
	if res := ComputeClientLatency(nil, ExtractOptions{}); res.Total != 0 || res.Samples != 0 {
		t.Errorf("empty input = %+v, want zero", res)
	}
	// TrimFraction 1.0 would drop everything; the clamp keeps the last sample.
	entries := synthTimings(0, 3, 0, 10, 0)
	res := ComputeClientLatency(entries, ExtractOptions{TrimFraction: 1.0})
	if res.Samples != 1 {
		t.Errorf("full-trim Samples = %d, want 1 (clamped)", res.Samples)
	}
}

// TestParseGGMetrics covers the JSON shapes page.Eval can return.
func TestParseGGMetrics(t *testing.T) {
	raw := `[{"seq":1,"serverTS":1700000000000,"arrival":12.5,"rendered":25.0}]`
	entries, err := ParseGGMetrics([]byte(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(entries) != 1 || entries[0].Seq != 1 || !approx(entries[0].Arrival, 12.5) {
		t.Fatalf("parsed = %+v", entries)
	}
	// Absent ring -> nil, no error.
	if e, err := ParseGGMetrics(nil); e != nil || err != nil {
		t.Errorf("empty parse = (%v, %v), want (nil, nil)", e, err)
	}
	// Malformed -> error.
	if _, err := ParseGGMetrics([]byte("{not json")); err == nil {
		t.Error("malformed parse returned nil error")
	}
}

// TestHarnessReportSchema proves the network-honest grouping: localhost_valid vs
// network_dependent JSON keys (matching internal/metrics.Snapshot) and that
// bandwidth travels with the netem profile that produced it.
func TestHarnessReportSchema(t *testing.T) {
	profile := Profile{Delay: 20 * time.Millisecond, Rate: "8mbit"}
	status := NetemStatus{Applied: true, Device: "lo", Profile: profile}
	client := ClientLatency{Samples: 3, DecodeMS: metrics.Percentile{P50: 5, P95: 9}}
	report := NewHarnessReport(status, client, 1234.5)

	b, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	for _, key := range []string{"netemStatus", "localhost_valid", "network_dependent"} {
		if _, ok := m[key]; !ok {
			t.Errorf("report JSON missing key %q; got %s", key, b)
		}
	}

	var nd NetworkDependent
	if err := json.Unmarshal(m["network_dependent"], &nd); err != nil {
		t.Fatalf("unmarshal network_dependent: %v", err)
	}
	if nd.BandwidthBytesPerSec != 1234.5 {
		t.Errorf("bandwidth = %v, want 1234.5", nd.BandwidthBytesPerSec)
	}
	if nd.Netem != profile {
		t.Errorf("network_dependent.netem = %+v, want %+v (bandwidth must carry its link conditions)", nd.Netem, profile)
	}
}
