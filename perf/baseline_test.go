package perf

import (
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/metrics"
	"github.com/postfix/GlassGate/perf/cpumsframe"
)

func TestRelSpreadPct(t *testing.T) {
	cases := []struct {
		name string
		in   []float64
		want float64
	}{
		{"empty", nil, 0},
		{"single", []float64{5}, 0},
		{"zero-mean", []float64{0, 0}, 0},
		{"pair", []float64{10, 11}, (11.0 - 10.0) / 10.5 * 100},
		{"triple", []float64{9, 10, 11}, (11.0 - 9.0) / 10.0 * 100},
	}
	for _, c := range cases {
		if got := relSpreadPct(c.in); !approx(got, c.want) {
			t.Errorf("%s: relSpreadPct=%v, want %v", c.name, got, c.want)
		}
	}
}

func TestStatFrom(t *testing.T) {
	st := statFrom("ms", []float64{4, 6}, []float64{8, 12})
	if !approx(st.P50, 5) || !approx(st.P95, 10) {
		t.Errorf("mean p50/p95 = %v/%v, want 5/10", st.P50, st.P95)
	}
	if !approx(st.VariancePct, (6.0-4.0)/5.0*100) {
		t.Errorf("variancePct = %v, want 40", st.VariancePct)
	}
	if st.Unit != "ms" {
		t.Errorf("unit = %q, want ms", st.Unit)
	}
}

func TestDeriveBudgetArithmetic(t *testing.T) {
	b := DeriveBudget(4, 15, 2.0, Percentile{P50: 0.5, P95: 0.8})
	if !approx(b.AggregateCPUMsPerSecond, 2000) {
		t.Errorf("aggregate = %v, want 2000", b.AggregateCPUMsPerSecond)
	}
	if !approx(b.PerSessionCPUMsPerSecond, 500) {
		t.Errorf("perSessionPerSec = %v, want 500", b.PerSessionCPUMsPerSecond)
	}
	if !approx(b.PerSessionCPUMsPerFrameCeiling, 500.0/15.0) {
		t.Errorf("ceiling = %v, want %v", b.PerSessionCPUMsPerFrameCeiling, 500.0/15.0)
	}
	if b.TargetConcurrency != 4 || b.FPSCap != 15 {
		t.Errorf("target/fps = %d/%d, want 4/15", b.TargetConcurrency, b.FPSCap)
	}
	if b.CurrentBase64Encode.P95 != 0.8 {
		t.Errorf("pivot p95 = %v, want 0.8", b.CurrentBase64Encode.P95)
	}
}

// mkRun builds a synthetic RunResult with the given central metric values so the
// aggregation + variance gate can be tested without any browser or server.
func mkRun(decode, g2g, marshal, encode, produced, delivered float64) RunResult {
	p := func(v float64) metrics.Percentile { return metrics.Percentile{P50: v, P95: v * 2} }
	return RunResult{
		Client: ClientLatency{
			DecodeMS:       metrics.Percentile{P50: decode, P95: decode * 2},
			GlassToGlassMS: metrics.Percentile{P50: g2g, P95: g2g * 2},
		},
		MarshalMS:            p(marshal),
		SendMS:               p(marshal / 2),
		RawSizeBytes:         p(20000),
		WireSizeBytes:        p(27000),
		EncodeMS:             cpumsframe.Percentile{P50: encode, P95: encode * 2},
		ProducedFPS:          produced,
		DeliveredFPS:         delivered,
		DropCount:            10,
		BandwidthBytesPerSec: 400000,
		Netem:                NetemStatus{Applied: false, Reason: "not root"},
	}
}

func TestBuildBaselineFloorRescueGatePass(t *testing.T) {
	// ms metrics swing large in RELATIVE terms but tiny in ABSOLUTE terms
	// (sub-0.5ms) -> rescued by the absolute floor. Non-ms metrics (fps/sizes)
	// agree tightly. The gate must PASS with the ms metrics marked floor-limited.
	runs := []RunResult{
		mkRun(0.50, 1.30, 0.020, 0.015, 60.0, 15.0),
		mkRun(0.60, 1.50, 0.030, 0.020, 60.1, 15.1),
	}
	b := BuildBaseline(runs, BaselineMeta{Duration: 8 * time.Second, WarmupTrim: 0})
	g := b.VarianceGate

	if !g.Pass {
		t.Errorf("gate should PASS via the abs floor: max=%.2f%% at %s, floorLimited=%v", g.MaxRelSpreadPct, g.MaxRelSpreadMetric, g.FloorLimited)
	}
	// serverMarshalMs swings 0.02->0.03 = 40% relative but only 0.01ms absolute.
	if !contains(g.FloorLimited, "serverMarshalMs") {
		t.Errorf("serverMarshalMs should be floor-limited; floorLimited=%v", g.FloorLimited)
	}
	if g.MaxRelSpreadPct < 30 {
		t.Errorf("raw max relative spread should be reported (~40%%), got %.2f%%", g.MaxRelSpreadPct)
	}
	if g.AbsFloorMs != 0.5 {
		t.Errorf("absFloorMs = %v, want 0.5", g.AbsFloorMs)
	}
	if !approx(b.WarmupTrimFraction, DefaultTrimFraction) {
		t.Errorf("warmupTrimFraction = %v, want %v", b.WarmupTrimFraction, DefaultTrimFraction)
	}
	if b.NetworkDependent.Netem.Applied || b.NetworkDependent.Caveat == "" {
		t.Error("netem must be recorded not-applied with a bandwidth caveat")
	}
}

func TestBuildBaselineGateFailsOnMsAbsoluteBlowout(t *testing.T) {
	// glass-to-glass swings 40->60ms: 40% relative AND 20ms absolute (> 0.5ms
	// floor) => a real instability the floor must NOT rescue => gate FAILS.
	runs := []RunResult{
		mkRun(0.5, 40.0, 0.02, 0.015, 60, 15.0),
		mkRun(0.5, 60.0, 0.02, 0.015, 60, 15.0),
	}
	b := BuildBaseline(runs, BaselineMeta{})
	g := b.VarianceGate
	if g.Pass {
		t.Errorf("gate should FAIL on 20ms glassToGlass blowout; max=%.2f%% at %s", g.MaxRelSpreadPct, g.MaxRelSpreadMetric)
	}
	if g.MaxRelSpreadMetric != "glassToGlassMs" {
		t.Errorf("worst metric = %q, want glassToGlassMs", g.MaxRelSpreadMetric)
	}
	if contains(g.FloorLimited, "glassToGlassMs") {
		t.Errorf("glassToGlassMs must NOT be floor-rescued at 20ms abs range")
	}
}

func TestBuildBaselineGateFailsOnNonMsSpread(t *testing.T) {
	// deliveredFps swings 15->18 = 18% relative; fps has no absolute floor, so
	// the gate must FAIL (a real throughput instability).
	runs := []RunResult{
		mkRun(0.5, 1.3, 0.02, 0.015, 60, 15.0),
		mkRun(0.5, 1.3, 0.02, 0.015, 60, 18.0),
	}
	b := BuildBaseline(runs, BaselineMeta{})
	if b.VarianceGate.Pass {
		t.Errorf("gate should FAIL on deliveredFps 18%% spread")
	}
	if b.VarianceGate.MaxRelSpreadMetric != "deliveredFps" {
		t.Errorf("worst metric = %q, want deliveredFps", b.VarianceGate.MaxRelSpreadMetric)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
