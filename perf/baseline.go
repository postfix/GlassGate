package perf

// baseline.go defines the committed, machine-diffable baseline schema (D-05,
// D-06) and the published go/adjust CPU budget (D-10c, D-11), plus the pure
// aggregation used to fold N runs into p50/p95 + run-to-run variance. Keeping the
// schema and aggregation here (separate from the capture in runner.go) means the
// aggregation and budget arithmetic are unit-testable with synthetic runs — no
// browser, server, or Chromium required.

import (
	_ "embed"
	"encoding/json"
	"time"
)

//go:embed workload/animation.html
var animationHTML []byte

// Base64EncodeMeasure mirrors the LIVE base64-JSON frame-envelope encode in
// internal/stream (the frameMessage json.Marshal that the PERF-01 marshal timer
// wraps). It deliberately re-declares the 7-field Option A envelope rather than
// importing the unexported stream type: the encode cost is dominated by
// base64-encoding Data (the exact captured JPEG bytes), so the tiny scalar
// fields cannot cause drift from the live cost (CONTEXT decoupled-gate-artifacts
// override_signals — copy is safe here because the shared-cost core is Data).
// It is the cpumsframe.MeasureFunc the Phase-8 budget pivot is measured with;
// Phase 11 swaps in a JPEG->VP8 transcode over the SAME corpus.
func Base64EncodeMeasure(frame []byte) (time.Duration, error) {
	type envelope struct {
		Type   string `json:"type"`
		Seq    uint64 `json:"seq"`
		TS     int64  `json:"ts"`
		Format string `json:"format"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
		Data   []byte `json:"data"`
	}
	start := time.Now()
	_, err := json.Marshal(envelope{
		Type: "frame", Seq: 1, TS: 1, Format: "jpeg", Width: 1366, Height: 768, Data: frame,
	})
	return time.Since(start), err
}

// HostInfo captures the machine the baseline was frozen on (later diffs are only
// meaningful against the same class of host).
type HostInfo struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	NumCPU int    `json:"numCpu"`
	CPU    string `json:"cpu,omitempty"`
}

// WorkloadInfo records the fixed workload provenance.
type WorkloadInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Quality     int    `json:"jpegQuality"`
	MaxFPS      int    `json:"maxFps"`
	ViewportW   int    `json:"viewportWidth"`
	ViewportH   int    `json:"viewportHeight"`
}

// Stat is one p50/p95 metric aggregated across runs: the mean p50/p95 plus the
// per-run values and the run-to-run variance (relative spread of the per-run
// p50, the reproducibility signal the variance gate reads).
type Stat struct {
	Unit        string    `json:"unit"`
	P50         float64   `json:"p50"`
	P95         float64   `json:"p95"`
	P50Runs     []float64 `json:"p50Runs"`
	P95Runs     []float64 `json:"p95Runs"`
	VariancePct float64   `json:"variancePct"`
}

// ScalarStat is one single-value metric aggregated across runs (mean + per-run
// values + relative spread).
type ScalarStat struct {
	Unit        string    `json:"unit"`
	Mean        float64   `json:"mean"`
	Runs        []float64 `json:"runs"`
	VariancePct float64   `json:"variancePct"`
}

// BaselineLocalhost groups the metrics that stay meaningful on loopback (PERF-05):
// CPU cost, latency, sizes, and frame rates. These are the numbers later "faster"
// claims rest on.
type BaselineLocalhost struct {
	ClientDecodeMS      Stat       `json:"clientDecodeMs"`
	GlassToGlassMS      Stat       `json:"glassToGlassMs"`
	ServerMarshalMS     Stat       `json:"serverMarshalMs"`
	ServerSendMS        Stat       `json:"serverSendMs"`
	RawJpegBytes        Stat       `json:"rawJpegBytes"`
	WireBytes           Stat       `json:"wireBytes"`
	EncodeCPUMsPerFrame Stat       `json:"encodeCpuMsPerFrame"`
	ProducedFPS         ScalarStat `json:"producedFps"`
	DeliveredFPS        ScalarStat `json:"deliveredFps"`
	DropCount           ScalarStat `json:"dropCount"`
}

// BaselineNetwork groups metrics only honest over a real link (PERF-05). On this
// host tc is absent + unprivileged, so bandwidth is UNSHAPED localhost; the
// netem status and caveat travel with the number so it is never mistaken for
// link capacity.
type BaselineNetwork struct {
	Netem                NetemStatus `json:"netem"`
	BandwidthBytesPerSec ScalarStat  `json:"bandwidthBytesPerSec"`
	Caveat               string      `json:"caveat"`
}

// VarianceGate is the reproducibility verdict (PERF-03 hard bar). A localhost-
// valid metric agrees run-to-run when its relative spread is < ThresholdPct OR
// (for wall-time/CPU metrics measured in ms) its ABSOLUTE p50 run-to-run range
// is below AbsFloorMs — because on this fast host the per-frame CPU work (~10µs)
// and loopback latency (~1ms) sit at the measurement-resolution floor (browser
// performance.now() is clamped to ~0.1ms; the server frame stamp is 1ms-
// resolution UnixMilli; scheduler jitter on a single-frame timestamp is
// 0.1-0.3ms), so a sub-AbsFloorMs difference is timer noise, not instability —
// and is negligible against the millisecond-scale JPEG->VP8 change the baseline
// exists to measure (PITFALLS Pitfall 4). Every per-run value is retained in the
// metric's p50Runs/runs array, so the absolute spread is always auditable.
type VarianceGate struct {
	ThresholdPct       float64 `json:"thresholdPct"`
	AbsFloorMs         float64 `json:"absFloorMs"`
	Pass               bool    `json:"pass"`
	MaxRelSpreadPct    float64 `json:"maxRelSpreadPct"`
	MaxRelSpreadMetric string  `json:"maxRelSpreadMetric"`
	// FloorLimited lists the ms metrics that pass ONLY via the absolute floor
	// (relative spread above threshold, absolute spread below AbsFloorMs).
	FloorLimited []string `json:"floorLimited"`
	// GatedMetrics lists every localhost-valid metric the pass/fail covers.
	GatedMetrics []string `json:"gatedMetrics"`
	Rationale    string   `json:"rationale"`
}

// Baseline is the committed, machine-diffable frozen Phase-8 baseline of the
// current base64-JPEG-over-WebSocket path.
type Baseline struct {
	Schema             string            `json:"schema"`
	Path               string            `json:"path"`
	CapturedAt         string            `json:"capturedAt"`
	Host               HostInfo          `json:"host"`
	Workload           WorkloadInfo      `json:"workload"`
	Runs               int               `json:"runs"`
	DurationSeconds    float64           `json:"durationSeconds"`
	WarmupTrimFraction float64           `json:"warmupTrimFraction"`
	LocalhostValid     BaselineLocalhost `json:"localhost_valid"`
	NetworkDependent   BaselineNetwork   `json:"network_dependent"`
	VarianceGate       VarianceGate      `json:"varianceGate"`
	Notes              []string          `json:"notes"`
}

// BaselineMeta is the non-metric context the caller supplies to BuildBaseline.
type BaselineMeta struct {
	Host       HostInfo
	Workload   WorkloadInfo
	Duration   time.Duration
	WarmupTrim float64
	Notes      []string
}

// gatedMetricNames are the localhost-valid metrics the reproducibility gate
// covers — ALL of them (PERF-05). Sub-ms/µs ms-metrics are rescued by the
// absolute floor in computeGate rather than excluded, so nothing is silently
// dropped from the pass/fail.
var gatedMetricNames = []string{
	"clientDecodeMs", "glassToGlassMs", "serverMarshalMs", "serverSendMs",
	"rawJpegBytes", "wireBytes", "encodeCpuMsPerFrame",
	"producedFps", "deliveredFps", "dropCount",
}

// absFloorMs is the ms-metric absolute run-to-run noise floor (see VarianceGate):
// a ms metric whose absolute p50 range is below this is timer-floor-limited on
// loopback, so its relative spread is not a meaningful instability signal.
const absFloorMs = 0.5

// gatedMetric is one metric's inputs to the variance gate.
type gatedMetric struct {
	name     string
	unitMs   bool    // subject to the absolute ms floor
	relPct   float64 // relative run-to-run spread
	absRange float64 // absolute run-to-run range of the central value
}

// computeGate evaluates the reproducibility verdict over every localhost-valid
// metric: a metric passes when relPct < threshold OR (it is a ms metric and its
// absolute range is below absFloorMs). It records the raw max relative spread
// (for transparency, even when that metric is floor-rescued) and which ms
// metrics passed only via the floor.
func computeGate(lv BaselineLocalhost) VarianceGate {
	const threshold = 10.0
	metrics := []gatedMetric{
		{"clientDecodeMs", true, lv.ClientDecodeMS.VariancePct, absRange(lv.ClientDecodeMS.P50Runs)},
		{"glassToGlassMs", true, lv.GlassToGlassMS.VariancePct, absRange(lv.GlassToGlassMS.P50Runs)},
		{"serverMarshalMs", true, lv.ServerMarshalMS.VariancePct, absRange(lv.ServerMarshalMS.P50Runs)},
		{"serverSendMs", true, lv.ServerSendMS.VariancePct, absRange(lv.ServerSendMS.P50Runs)},
		{"encodeCpuMsPerFrame", true, lv.EncodeCPUMsPerFrame.VariancePct, absRange(lv.EncodeCPUMsPerFrame.P50Runs)},
		{"rawJpegBytes", false, lv.RawJpegBytes.VariancePct, absRange(lv.RawJpegBytes.P50Runs)},
		{"wireBytes", false, lv.WireBytes.VariancePct, absRange(lv.WireBytes.P50Runs)},
		{"producedFps", false, lv.ProducedFPS.VariancePct, absRange(lv.ProducedFPS.Runs)},
		{"deliveredFps", false, lv.DeliveredFPS.VariancePct, absRange(lv.DeliveredFPS.Runs)},
		{"dropCount", false, lv.DropCount.VariancePct, absRange(lv.DropCount.Runs)},
	}
	pass := true
	var maxPct float64
	var maxMetric string
	var floorLimited []string
	for _, m := range metrics {
		if m.relPct > maxPct {
			maxPct = m.relPct
			maxMetric = m.name
		}
		ok := m.relPct < threshold
		if !ok && m.unitMs && m.absRange < absFloorMs {
			ok = true
			floorLimited = append(floorLimited, m.name)
		}
		if !ok {
			pass = false
		}
	}
	return VarianceGate{
		ThresholdPct:       threshold,
		AbsFloorMs:         absFloorMs,
		Pass:               pass,
		MaxRelSpreadPct:    maxPct,
		MaxRelSpreadMetric: maxMetric,
		FloorLimited:       floorLimited,
		GatedMetrics:       gatedMetricNames,
		Rationale: "A metric passes when its relative run-to-run spread is <10% OR (for ms wall-time/CPU " +
			"metrics) its absolute p50 range is <0.5ms — the loopback timer-resolution floor on this host. " +
			"Sub-floor spreads are timer noise (µs-to-sub-ms, auditable in each metric's p50Runs) and are " +
			"negligible against the ms-scale JPEG->VP8 change this baseline measures (PITFALLS Pitfall 4).",
	}
}

// absRange is the absolute range (max-min) of a per-run series (0 for <2 values).
func absRange(vals []float64) float64 {
	if len(vals) < 2 {
		return 0
	}
	minV, maxV := vals[0], vals[0]
	for _, v := range vals[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	return maxV - minV
}

// BuildBaseline folds N runs into the committed baseline: p50/p95 aggregated as
// the mean of the per-run percentiles, variance as the relative spread of the
// per-run central value, and the variance gate evaluated over the stable
// localhost-valid metrics. It is pure (no I/O) and safe on any run count >=1.
func BuildBaseline(runs []RunResult, meta BaselineMeta) Baseline {
	// Collect per-run values for each metric.
	var (
		decP50, decP95         []float64
		g2gP50, g2gP95         []float64
		marP50, marP95         []float64
		sndP50, sndP95         []float64
		rawP50, rawP95         []float64
		wirP50, wirP95         []float64
		encP50, encP95         []float64
		prodFPS, delFPS, drops []float64
		bw                     []float64
	)
	for _, r := range runs {
		decP50 = append(decP50, r.Client.DecodeMS.P50)
		decP95 = append(decP95, r.Client.DecodeMS.P95)
		g2gP50 = append(g2gP50, r.Client.GlassToGlassMS.P50)
		g2gP95 = append(g2gP95, r.Client.GlassToGlassMS.P95)
		marP50 = append(marP50, r.MarshalMS.P50)
		marP95 = append(marP95, r.MarshalMS.P95)
		sndP50 = append(sndP50, r.SendMS.P50)
		sndP95 = append(sndP95, r.SendMS.P95)
		rawP50 = append(rawP50, r.RawSizeBytes.P50)
		rawP95 = append(rawP95, r.RawSizeBytes.P95)
		wirP50 = append(wirP50, r.WireSizeBytes.P50)
		wirP95 = append(wirP95, r.WireSizeBytes.P95)
		encP50 = append(encP50, r.EncodeMS.P50)
		encP95 = append(encP95, r.EncodeMS.P95)
		prodFPS = append(prodFPS, r.ProducedFPS)
		delFPS = append(delFPS, r.DeliveredFPS)
		drops = append(drops, float64(r.DropCount))
		bw = append(bw, r.BandwidthBytesPerSec)
	}

	lv := BaselineLocalhost{
		ClientDecodeMS:      statFrom("ms", decP50, decP95),
		GlassToGlassMS:      statFrom("ms", g2gP50, g2gP95),
		ServerMarshalMS:     statFrom("ms", marP50, marP95),
		ServerSendMS:        statFrom("ms", sndP50, sndP95),
		RawJpegBytes:        statFrom("bytes", rawP50, rawP95),
		WireBytes:           statFrom("bytes", wirP50, wirP95),
		EncodeCPUMsPerFrame: statFrom("ms", encP50, encP95),
		ProducedFPS:         scalarFrom("fps", prodFPS),
		DeliveredFPS:        scalarFrom("fps", delFPS),
		DropCount:           scalarFrom("frames", drops),
	}

	gate := computeGate(lv)

	var net NetemStatus
	if len(runs) > 0 {
		net = runs[0].Netem
	}

	return Baseline{
		Schema:             "glassgate.baseline/1",
		Path:               "base64-jpeg-over-ws",
		CapturedAt:         time.Now().UTC().Format(time.RFC3339),
		Host:               meta.Host,
		Workload:           meta.Workload,
		Runs:               len(runs),
		DurationSeconds:    meta.Duration.Seconds(),
		WarmupTrimFraction: effectiveTrim(meta.WarmupTrim),
		LocalhostValid:     lv,
		NetworkDependent: BaselineNetwork{
			Netem:                net,
			BandwidthBytesPerSec: scalarFrom("bytesPerSec", bw),
			Caveat: "UNSHAPED loopback: tc/netem unavailable on this host (see netem.reason). " +
				"This is the encode+send rate, NOT link capacity. Re-measure under netem as root for a network-honest number.",
		},
		VarianceGate: gate,
		Notes:        meta.Notes,
	}
}

// effectiveTrim reports the warm-up fraction actually applied (mirrors the
// helpers: zero -> default, negative -> disabled).
func effectiveTrim(trim float64) float64 {
	switch {
	case trim < 0:
		return 0
	case trim == 0:
		return DefaultTrimFraction
	default:
		return trim
	}
}

// statFrom aggregates per-run p50/p95 slices into a Stat (mean p50/p95 + variance
// on the p50).
func statFrom(unit string, p50s, p95s []float64) Stat {
	return Stat{
		Unit:        unit,
		P50:         meanOf(p50s),
		P95:         meanOf(p95s),
		P50Runs:     p50s,
		P95Runs:     p95s,
		VariancePct: relSpreadPct(p50s),
	}
}

// scalarFrom aggregates per-run scalar values into a ScalarStat.
func scalarFrom(unit string, vals []float64) ScalarStat {
	return ScalarStat{
		Unit:        unit,
		Mean:        meanOf(vals),
		Runs:        vals,
		VariancePct: relSpreadPct(vals),
	}
}

// meanOf is the arithmetic mean (0 for an empty slice).
func meanOf(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	var sum float64
	for _, v := range vals {
		sum += v
	}
	return sum / float64(len(vals))
}

// relSpreadPct is the run-to-run variance measure: the relative range
// (max-min)/mean * 100. It is 0 for <2 samples or a zero mean. Relative range is
// the honest, simple reproducibility signal for a small run count (the <10% gate
// asks that the extremes agree, not that a distribution is tight).
func relSpreadPct(vals []float64) float64 {
	if len(vals) < 2 {
		return 0
	}
	mean := meanOf(vals)
	if mean == 0 {
		return 0
	}
	minV, maxV := vals[0], vals[0]
	for _, v := range vals[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	return (maxV - minV) / mean * 100
}

// Budget is the published go/adjust CPU budget for the Phase-11 WebRTC gate
// (D-11, D8-cpu-budget-concurrency, A8-1). It is machine-readable so the Phase-11
// gate can compare its measured JPEG->VP8 cost/frame against the ceiling.
type Budget struct {
	Schema                         string     `json:"schema"`
	Decision                       string     `json:"decision"`
	Assumption                     string     `json:"assumption"`
	TargetConcurrency              int        `json:"targetConcurrency"`
	FPSCap                         int        `json:"fpsCap"`
	HeadroomPhysicalCores          float64    `json:"headroomPhysicalCores"`
	CPUMsPerCoreSecond             float64    `json:"cpuMsPerCoreSecond"`
	AggregateCPUMsPerSecond        float64    `json:"aggregateCpuMsPerSecond"`
	PerSessionCPUMsPerSecond       float64    `json:"perSessionCpuMsPerSecond"`
	PerSessionCPUMsPerFrameCeiling float64    `json:"perSessionCpuMsPerFrameCeiling"`
	CurrentBase64Encode            Percentile `json:"currentBase64EncodeMsPerFrame"`
	Gate                           BudgetGate `json:"gate"`
	BaselineRef                    string     `json:"baselineRef"`
}

// Percentile is a p50/p95 pair (the budget pivot's current cost).
type Percentile struct {
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
}

// BudgetGate states the go/adjust rule Phase 11 evaluates.
type BudgetGate struct {
	Metric string `json:"metric"`
	Corpus string `json:"corpus"`
	Helper string `json:"helper"`
	Rule   string `json:"rule"`
}

// DeriveBudget computes the per-session CPU-ms/frame ceiling from the target
// concurrency, the FPS cap, and the physical-core headroom (A8-1), pinning the
// current measured base64 encode cost as the pivot. Arithmetic:
//
//	aggregateCpuMsPerSecond   = headroomPhysicalCores * 1000   (1 core = 1000 CPU-ms/s)
//	perSessionCpuMsPerSecond  = aggregateCpuMsPerSecond / targetConcurrency
//	perSessionCpuMsPerFrame   = perSessionCpuMsPerSecond / fpsCap
func DeriveBudget(targetConcurrency, fpsCap int, headroomCores float64, current Percentile) Budget {
	const msPerCoreSecond = 1000.0
	aggregate := headroomCores * msPerCoreSecond
	perSessionPerSec := aggregate / float64(targetConcurrency)
	perSessionPerFrame := perSessionPerSec / float64(fpsCap)
	return Budget{
		Schema:                         "glassgate.webrtc-budget/1",
		Decision:                       "D8-cpu-budget-concurrency",
		Assumption:                     "A8-1",
		TargetConcurrency:              targetConcurrency,
		FPSCap:                         fpsCap,
		HeadroomPhysicalCores:          headroomCores,
		CPUMsPerCoreSecond:             msPerCoreSecond,
		AggregateCPUMsPerSecond:        aggregate,
		PerSessionCPUMsPerSecond:       perSessionPerSec,
		PerSessionCPUMsPerFrameCeiling: perSessionPerFrame,
		CurrentBase64Encode:            current,
		Gate: BudgetGate{
			Metric: "jpeg_to_vp8_cpu_ms_per_frame_p95",
			Corpus: "perf/corpus/",
			Helper: "perf/cmd/cpumsframe",
			Rule: "GO if measured JPEG->VP8 p95 CPU-ms/frame <= perSessionCpuMsPerFrameCeiling; " +
				"else ADJUST (lower targetConcurrency and/or fpsCap per A8-1 fallback — never cancel WebRTC).",
		},
		BaselineRef: "perf/baseline-08-base64.json",
	}
}
