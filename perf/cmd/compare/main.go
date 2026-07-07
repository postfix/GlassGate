// Command compare captures the Phase-9 ws-binary (SPEC §11 Option B) render path
// with the Phase-8 hybrid harness and measures it against the FROZEN Phase-8
// base64 baseline (perf/baseline-08-base64.json), writing the XPORT-03 win as a
// committed comparison artifact:
//
//	perf/compare-09-binary-vs-base64.json  machine-diffable comparison
//	perf/compare-09-binary-vs-base64.md    human summary
//
// It measures, from REAL captures (never asserted):
//
//   - per-frame WIRE bytes: binary (frame_meta text + raw-JPEG binary) ≈ base64
//     × 0.75 — base64's 4:3 expansion (~33% overhead relative to the payload) is
//     removed;
//   - server JSON-marshal CPU: the binary path marshals only a tiny frame_meta,
//     so the base64-encode-into-JSON cost the Option-A path pays is gone;
//   - client decode CPU: reported FLOOR-ROBUSTLY per finding F8 — total client
//     decode wall-time over the run / frame count — because the per-frame
//     performance.now() proxy sits at the ~0.1ms browser timer floor.
//
// It also PROVES the caps handshake: an auto-mode run where the browser client
// negotiates ws-binary (window.__ggTransport == "ws-binary", binary frames
// decoded) and a forced ws-base64 run that still renders (fallback intact).
//
// It launches its own workload server, GlassGate server, sessions, and headless
// Chromiums; it binds only ephemeral ports (never :8080). Run:
//
//	go run ./perf/cmd/compare -runs 3 -duration 6s
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/perf"
)

func main() {
	runs := flag.Int("runs", 3, "capture runs per transport mode")
	duration := flag.Duration("duration", 6*time.Second, "steady-state capture window per probe")
	warmup := flag.Float64("warmup", perf.DefaultTrimFraction, "leading warm-up fraction dropped before percentiles")
	outDir := flag.String("out", "perf", "output directory for the comparison artifacts")
	baselinePath := flag.String("baseline", "perf/baseline-08-base64.json", "frozen Phase-8 base64 baseline to compare against")
	chromium := flag.String("chromium", "/usr/bin/chromium", "path to the Chromium binary")
	headed := flag.Bool("headed", false, "run Chromium headed (default headless)")
	verbose := flag.Bool("v", true, "verbose progress to stderr")
	flag.Parse()

	if info, err := os.Stat(*chromium); err != nil || info.IsDir() {
		fatalf("chromium not launchable at %q: %v — cannot capture a REAL comparison (do NOT fabricate)", *chromium, err)
	}

	frozen, err := loadBaseline(*baselinePath)
	if err != nil {
		fatalf("load frozen baseline %q: %v", *baselinePath, err)
	}

	logDest := io.Discard
	if *verbose {
		logDest = os.Stderr
	}
	logger := slog.New(slog.NewTextHandler(logDest, &slog.HandlerOptions{Level: slog.LevelWarn}))
	base := perf.RunConfig{
		ChromiumPath: *chromium,
		Headless:     !*headed,
		Duration:     *duration,
		WarmupTrim:   *warmup,
		Logger:       logger,
		Out:          os.Stderr,
	}

	// --- ws-binary (Option B) capture ---
	fmt.Fprintf(os.Stderr, "capturing ws-binary (Option B): runs=%d duration=%s\n", *runs, *duration)
	binCfg := base
	binCfg.Transport = "ws-binary"
	binRuns, err := perf.RunBaseline(*runs, binCfg)
	if err != nil {
		fatalf("ws-binary capture failed: %v", err)
	}

	// --- ws-base64 (Option A) live corroboration capture ---
	fmt.Fprintf(os.Stderr, "capturing ws-base64 (Option A) live corroboration: runs=%d duration=%s\n", *runs, *duration)
	b64Cfg := base
	b64Cfg.Transport = "ws-base64"
	b64Runs, err := perf.RunBaseline(*runs, b64Cfg)
	if err != nil {
		fatalf("ws-base64 capture failed: %v", err)
	}

	// --- auto-mode negotiation proof (browser drives the switch to binary) ---
	fmt.Fprintf(os.Stderr, "capturing auto-mode negotiation proof (1 run)\n")
	autoCfg := base
	autoCfg.Transport = "auto"
	autoRun, err := perf.RunOnce(autoCfg)
	if err != nil {
		fatalf("auto-mode negotiation capture failed: %v", err)
	}

	cmp := buildComparison(frozen, *baselinePath, binRuns, b64Runs, autoRun, *runs, duration.Seconds())

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fatalf("mkdir %s: %v", *outDir, err)
	}
	jsonPath := filepath.Join(*outDir, "compare-09-binary-vs-base64.json")
	writeJSON(jsonPath, cmp)
	mdPath := filepath.Join(*outDir, "compare-09-binary-vs-base64.md")
	writeFile(mdPath, renderMD(cmp))

	printSummary(cmp, jsonPath, mdPath)

	if !cmp.Assertions.ByteReductionOK || !cmp.Assertions.ServerMarshalDropOK || !cmp.Assertions.NegotiationOK {
		fatalf("assertion(s) FAILED — see %s (numbers are REAL; not overriding)", jsonPath)
	}
}

// --- Comparison artifact schema ---------------------------------------------

// Comparison is the committed, machine-diffable ws-binary-vs-base64 comparison.
type Comparison struct {
	Schema             string            `json:"schema"`
	ComparedAt         string            `json:"comparedAt"`
	Host               perf.HostInfo     `json:"host"`
	Workload           perf.WorkloadInfo `json:"workload"`
	BaselineRef        string            `json:"baselineRef"`
	BaselineCapturedAt string            `json:"baselineCapturedAt"`
	Runs               int               `json:"runsPerMode"`
	DurationSeconds    float64           `json:"durationSeconds"`

	WireBytesPerFrame MetricCompare `json:"wireBytesPerFrame"`
	RawJpegBytes      MetricCompare `json:"rawJpegBytes"`
	ServerMarshalMs   MetricCompare `json:"serverMarshalMs"`
	ServerSendMs      MetricCompare `json:"serverSendMs"`

	ByteReduction ByteReduction       `json:"byteReduction"`
	ClientDecode  ClientDecodeCompare `json:"clientDecode"`
	Negotiation   Negotiation         `json:"negotiation"`
	Assertions    Assertions          `json:"assertions"`
	Notes         []string            `json:"notes"`
}

// MetricCompare is one metric measured on the binary path and compared to the
// frozen + live base64 baselines. Binary/Base64Live are the mean of per-run p50s.
type MetricCompare struct {
	Unit           string    `json:"unit"`
	Binary         float64   `json:"binary"`
	Base64Frozen   float64   `json:"base64Frozen"`
	Base64Live     float64   `json:"base64Live"`
	BinaryRuns     []float64 `json:"binaryRuns"`
	Base64LiveRuns []float64 `json:"base64LiveRuns"`
}

// ByteReduction states the wire-byte win two equivalent ways so the two common
// framings (both derived from base64's fixed 4:3 expansion) are unambiguous.
type ByteReduction struct {
	// WireReductionPct = (base64Wire - binaryWire) / base64Wire * 100 — the
	// bytes saved as a fraction of the base64 wire ("binary ≈ base64 × 0.75",
	// ≈25%).
	WireReductionPctVsFrozen float64 `json:"wireReductionPctVsFrozen"`
	WireReductionPctVsLive   float64 `json:"wireReductionPctVsLive"`
	// Base64OverheadPct = (base64Wire - binaryWire) / binaryWire * 100 — base64's
	// overhead as a fraction of the binary wire (base64's 4:3 expansion ≈ +33%);
	// this is the "~33% base64 overhead removed" figure.
	Base64OverheadPctVsFrozen float64 `json:"base64OverheadPctVsFrozen"`
	Base64OverheadPctVsLive   float64 `json:"base64OverheadPctVsLive"`
	Explanation               string  `json:"explanation"`
}

// ClientDecodeCompare reports client decode CPU floor-robustly (F8) plus the
// per-frame proxies retained for continuity with the frozen baseline.
type ClientDecodeCompare struct {
	// Floor-robust (F8): total client decode wall-time / frame count over the
	// whole ws-binary run — recovers a sub-floor mean the ~0.1ms per-frame
	// performance.now() cannot resolve.
	BinaryFloorRobustAggMs float64   `json:"binaryFloorRobustAggMs"`
	BinaryDecodeFrames     int       `json:"binaryDecodeFramesTotal"`
	BinaryTotalDecodeMs    float64   `json:"binaryTotalDecodeMs"`
	BinaryFloorRobustRuns  []float64 `json:"binaryFloorRobustAggMsRuns"`
	// Per-frame proxies (rendered - arrival), FLOOR-LIMITED (F8) — reported for
	// continuity with the frozen baseline's clientDecodeMs, NOT the primary number.
	BinaryPerFrameP50Ms float64 `json:"binaryPerFrameP50Ms"`
	Base64FrozenP50Ms   float64 `json:"base64FrozenPerFrameP50Ms"`
	Base64LiveP50Ms     float64 `json:"base64LivePerFrameP50Ms"`
	Note                string  `json:"note"`
}

// Negotiation is the caps-handshake proof from the auto + forced-base64 runs.
type Negotiation struct {
	AutoClientSelected   string             `json:"autoClientSelectedTransport"` // expect "ws-binary"
	AutoDecodeFrames     int                `json:"autoBinaryFramesDecoded"`     // >0 proves binary frames decoded
	Base64ClientSelected string             `json:"base64ForcedClientSelectedTransport"`
	Base64DecodeFrames   int                `json:"base64ForcedBinaryFramesDecoded"` // expect 0 (server ignores select)
	Base64DeliveredFPS   float64            `json:"base64ForcedDeliveredFps"`        // >0 proves base64 still renders
	BinaryClientSelected string             `json:"binaryForcedClientSelectedTransport"`
	Sample               []perf.FrameTiming `json:"binaryClientMetricsSample"`
	Note                 string             `json:"note"`
}

// Assertions are the pass/fail gates over the REAL numbers.
type Assertions struct {
	ByteReductionOK     bool   `json:"byteReductionOK"`
	ServerMarshalDropOK bool   `json:"serverMarshalDropOK"`
	NegotiationOK       bool   `json:"negotiationOK"`
	Detail              string `json:"detail"`
}

// --- Aggregation ------------------------------------------------------------

func buildComparison(frozen perf.Baseline, baselinePath string, binRuns, b64Runs []perf.RunResult, autoRun perf.RunResult, runsPerMode int, durationSec float64) Comparison {
	lv := frozen.LocalhostValid

	binWire := meanP50(binRuns, func(r perf.RunResult) float64 { return r.WireSizeBytes.P50 })
	b64Wire := meanP50(b64Runs, func(r perf.RunResult) float64 { return r.WireSizeBytes.P50 })
	binRaw := meanP50(binRuns, func(r perf.RunResult) float64 { return r.RawSizeBytes.P50 })
	b64Raw := meanP50(b64Runs, func(r perf.RunResult) float64 { return r.RawSizeBytes.P50 })
	binMarshal := meanP50(binRuns, func(r perf.RunResult) float64 { return r.MarshalMS.P50 })
	b64Marshal := meanP50(b64Runs, func(r perf.RunResult) float64 { return r.MarshalMS.P50 })
	binSend := meanP50(binRuns, func(r perf.RunResult) float64 { return r.SendMS.P50 })
	b64Send := meanP50(b64Runs, func(r perf.RunResult) float64 { return r.SendMS.P50 })

	// Floor-robust client decode aggregate (F8), summed across the ws-binary runs.
	var totalDecodeMs float64
	var totalDecodeFrames int
	var aggRuns []float64
	for _, r := range binRuns {
		totalDecodeMs += r.DecodeTotalMs
		totalDecodeFrames += r.DecodeFrames
		aggRuns = append(aggRuns, r.DecodeAggMs)
	}
	var floorRobustAgg float64
	if totalDecodeFrames > 0 {
		floorRobustAgg = totalDecodeMs / float64(totalDecodeFrames)
	}

	frozenWire := lv.WireBytes.P50
	frozenRaw := lv.RawJpegBytes.P50

	cmp := Comparison{
		Schema:             "glassgate.compare/1",
		ComparedAt:         time.Now().UTC().Format(time.RFC3339),
		Host:               perf.Host(),
		Workload:           workloadInfo(),
		BaselineRef:        baselinePath,
		BaselineCapturedAt: frozen.CapturedAt,
		Runs:               runsPerMode,
		DurationSeconds:    durationSec,
		WireBytesPerFrame: MetricCompare{
			Unit: "bytes", Binary: binWire, Base64Frozen: frozenWire, Base64Live: b64Wire,
			BinaryRuns:     p50s(binRuns, func(r perf.RunResult) float64 { return r.WireSizeBytes.P50 }),
			Base64LiveRuns: p50s(b64Runs, func(r perf.RunResult) float64 { return r.WireSizeBytes.P50 }),
		},
		RawJpegBytes: MetricCompare{
			Unit: "bytes", Binary: binRaw, Base64Frozen: frozenRaw, Base64Live: b64Raw,
			BinaryRuns:     p50s(binRuns, func(r perf.RunResult) float64 { return r.RawSizeBytes.P50 }),
			Base64LiveRuns: p50s(b64Runs, func(r perf.RunResult) float64 { return r.RawSizeBytes.P50 }),
		},
		ServerMarshalMs: MetricCompare{
			Unit: "ms", Binary: binMarshal, Base64Frozen: lv.ServerMarshalMS.P50, Base64Live: b64Marshal,
			BinaryRuns:     p50s(binRuns, func(r perf.RunResult) float64 { return r.MarshalMS.P50 }),
			Base64LiveRuns: p50s(b64Runs, func(r perf.RunResult) float64 { return r.MarshalMS.P50 }),
		},
		ServerSendMs: MetricCompare{
			Unit: "ms", Binary: binSend, Base64Frozen: lv.ServerSendMS.P50, Base64Live: b64Send,
			BinaryRuns:     p50s(binRuns, func(r perf.RunResult) float64 { return r.SendMS.P50 }),
			Base64LiveRuns: p50s(b64Runs, func(r perf.RunResult) float64 { return r.SendMS.P50 }),
		},
		ByteReduction: ByteReduction{
			WireReductionPctVsFrozen:  pctReduction(frozenWire, binWire),
			WireReductionPctVsLive:    pctReduction(b64Wire, binWire),
			Base64OverheadPctVsFrozen: pctOverhead(frozenWire, binWire),
			Base64OverheadPctVsLive:   pctOverhead(b64Wire, binWire),
			Explanation: "base64 expands 3 payload bytes to 4 wire chars (~+33% over the payload). " +
				"Option B sends the raw JPEG as a MessageBinary body + a tiny frame_meta, so the wire " +
				"drops to ~0.75x the base64 wire (≈25% fewer bytes), i.e. the ~33% base64 overhead " +
				"(overhead measured as a fraction of the binary/payload wire) is removed.",
		},
		ClientDecode: ClientDecodeCompare{
			BinaryFloorRobustAggMs: floorRobustAgg,
			BinaryDecodeFrames:     totalDecodeFrames,
			BinaryTotalDecodeMs:    totalDecodeMs,
			BinaryFloorRobustRuns:  aggRuns,
			BinaryPerFrameP50Ms:    meanOf(p50s(binRuns, func(r perf.RunResult) float64 { return r.Client.DecodeMS.P50 })),
			Base64FrozenP50Ms:      lv.ClientDecodeMS.P50,
			Base64LiveP50Ms:        meanOf(p50s(b64Runs, func(r perf.RunResult) float64 { return r.Client.DecodeMS.P50 })),
			Note: "F8: per-frame decode (rendered-arrival) sits at the ~0.1ms performance.now() floor, " +
				"so binaryFloorRobustAggMs (total client decode wall-time / frame count over " +
				"the run) is the primary, floor-robust client-decode number. The ws-binary client " +
				"decodes via base64+Image/data-URI (2026-07-07 UAT finding, docs/benches.md: this " +
				"measured faster end-to-end than createImageBitmap(Blob), which routes through " +
				"Chromium's Blob-registry/URL-loader machinery) — this is on-main-thread decode " +
				"latency, not off-thread CPU.",
		},
		Negotiation: Negotiation{
			AutoClientSelected:   autoRun.ClientTransport,
			AutoDecodeFrames:     autoRun.DecodeFrames,
			Base64ClientSelected: lastClientTransport(b64Runs),
			Base64DecodeFrames:   sumDecodeFrames(b64Runs),
			Base64DeliveredFPS:   meanOf(scalars(b64Runs, func(r perf.RunResult) float64 { return r.DeliveredFPS })),
			BinaryClientSelected: lastClientTransport(binRuns),
			Sample:               firstNonEmptySample(binRuns),
			Note: "auto: the browser sends select_transport ws-binary on caps and decodes binary frames " +
				"(autoClientSelectedTransport=ws-binary, autoBinaryFramesDecoded>0). ws-base64 forced: the " +
				"client still REQUESTS ws-binary (base64ForcedClientSelectedTransport=ws-binary) but the " +
				"server IGNORES it (operator override), so 0 binary frames are decoded and base64 still " +
				"renders (base64ForcedDeliveredFps>0) — the Option-A fallback is intact.",
		},
		Notes: []string{
			"ws-binary (SPEC §11 Option B) vs the FROZEN Phase-8 base64 baseline (baselineRef), same hermetic workload.",
			"Binary/base64-live metrics are the mean of per-run p50s from REAL captures (Go WS server-side probe + headless-Chromium client probe); base64Frozen is cited from the frozen baseline.",
			"Client decode CPU is reported floor-robustly per finding F8 (aggregate decode ms / frame count).",
			"Bandwidth/link metrics are omitted: UNSHAPED loopback is not link capacity (see the frozen baseline caveat).",
		},
	}

	// Assertions over the REAL numbers.
	byteOK := cmp.ByteReduction.Base64OverheadPctVsFrozen >= 28 && cmp.ByteReduction.Base64OverheadPctVsFrozen <= 40 &&
		cmp.ByteReduction.WireReductionPctVsFrozen >= 20
	marshalOK := binMarshal < lv.ServerMarshalMS.P50
	negOK := autoRun.ClientTransport == "ws-binary" && autoRun.DecodeFrames > 0 &&
		sumDecodeFrames(binRuns) > 0 && meanOf(scalars(b64Runs, func(r perf.RunResult) float64 { return r.DeliveredFPS })) > 0
	cmp.Assertions = Assertions{
		ByteReductionOK:     byteOK,
		ServerMarshalDropOK: marshalOK,
		NegotiationOK:       negOK,
		Detail: fmt.Sprintf(
			"byteReduction: base64 overhead vs frozen = %.1f%% (want ~33%%, gate 28-40%%) and wire reduction = %.1f%% (want ~25%%, gate >=20%%); "+
				"serverMarshal: binary %.4fms < base64Frozen %.4fms = %v; "+
				"negotiation: auto selected %q + %d binary frames decoded; base64-forced delivered %.1f fps.",
			cmp.ByteReduction.Base64OverheadPctVsFrozen, cmp.ByteReduction.WireReductionPctVsFrozen,
			binMarshal, lv.ServerMarshalMS.P50, marshalOK,
			autoRun.ClientTransport, autoRun.DecodeFrames,
			cmp.Negotiation.Base64DeliveredFPS),
	}
	return cmp
}

// --- helpers ----------------------------------------------------------------

func meanP50(runs []perf.RunResult, get func(perf.RunResult) float64) float64 {
	return meanOf(p50s(runs, get))
}

func p50s(runs []perf.RunResult, get func(perf.RunResult) float64) []float64 {
	out := make([]float64, 0, len(runs))
	for _, r := range runs {
		out = append(out, get(r))
	}
	return out
}

func scalars(runs []perf.RunResult, get func(perf.RunResult) float64) []float64 {
	return p50s(runs, get)
}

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

// pctReduction = (base - new) / base * 100 (bytes saved as a fraction of base).
func pctReduction(base, other float64) float64 {
	if base == 0 {
		return 0
	}
	return (base - other) / base * 100
}

// pctOverhead = (base - new) / new * 100 (base's excess as a fraction of new).
func pctOverhead(base, other float64) float64 {
	if other == 0 {
		return 0
	}
	return (base - other) / other * 100
}

func sumDecodeFrames(runs []perf.RunResult) int {
	var n int
	for _, r := range runs {
		n += r.DecodeFrames
	}
	return n
}

func lastClientTransport(runs []perf.RunResult) string {
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].ClientTransport != "" {
			return runs[i].ClientTransport
		}
	}
	return ""
}

func firstNonEmptySample(runs []perf.RunResult) []perf.FrameTiming {
	for _, r := range runs {
		if len(r.ClientSample) > 0 {
			return r.ClientSample
		}
	}
	return nil
}

func workloadInfo() perf.WorkloadInfo {
	d := config.Defaults()
	return perf.WorkloadInfo{
		Name:        "perf/workload/animation.html",
		Description: "hermetic deterministic rAF animation (scrolling gradient + sweeping block + advancing frame counter); content is a pure function of the frame counter, no external network",
		Quality:     d.Streaming.Quality,
		MaxFPS:      d.Streaming.MaxFPS,
		ViewportW:   d.Browser.DefaultWidth,
		ViewportH:   d.Browser.DefaultHeight,
	}
}

func loadBaseline(path string) (perf.Baseline, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return perf.Baseline{}, err
	}
	var b perf.Baseline
	if err := json.Unmarshal(raw, &b); err != nil {
		return perf.Baseline{}, err
	}
	return b, nil
}

func renderMD(c Comparison) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Phase 9 — ws-binary vs base64 comparison (XPORT-03)\n\n")
	fmt.Fprintf(&b, "Compared %s on %s (%d CPU). ws-binary (SPEC §11 Option B) vs the FROZEN Phase-8 base64 baseline `%s` (captured %s), same hermetic workload. %d runs/mode, %.0fs window.\n\n",
		c.ComparedAt, c.Host.CPU, c.Host.NumCPU, c.BaselineRef, c.BaselineCapturedAt, c.Runs, c.DurationSeconds)

	fmt.Fprintf(&b, "## Per-frame wire bytes\n\n")
	fmt.Fprintf(&b, "| metric | ws-binary | base64 (frozen) | base64 (live) |\n|---|---|---|---|\n")
	fmt.Fprintf(&b, "| wire bytes/frame | %.0f | %.0f | %.0f |\n", c.WireBytesPerFrame.Binary, c.WireBytesPerFrame.Base64Frozen, c.WireBytesPerFrame.Base64Live)
	fmt.Fprintf(&b, "| raw JPEG bytes/frame | %.0f | %.0f | %.0f |\n\n", c.RawJpegBytes.Binary, c.RawJpegBytes.Base64Frozen, c.RawJpegBytes.Base64Live)
	fmt.Fprintf(&b, "- **Wire reduction vs frozen base64: %.1f%%** (binary ≈ base64 × %.3f).\n", c.ByteReduction.WireReductionPctVsFrozen, 1-c.ByteReduction.WireReductionPctVsFrozen/100)
	fmt.Fprintf(&b, "- **base64 overhead removed vs frozen: %.1f%%** (base64 is that much larger than the binary wire — base64's 4:3 expansion).\n", c.ByteReduction.Base64OverheadPctVsFrozen)
	fmt.Fprintf(&b, "- %s\n\n", c.ByteReduction.Explanation)

	fmt.Fprintf(&b, "## Server CPU (per frame)\n\n")
	fmt.Fprintf(&b, "| metric | ws-binary | base64 (frozen) | base64 (live) |\n|---|---|---|---|\n")
	fmt.Fprintf(&b, "| JSON-marshal p50 (ms) | %.5f | %.5f | %.5f |\n", c.ServerMarshalMs.Binary, c.ServerMarshalMs.Base64Frozen, c.ServerMarshalMs.Base64Live)
	fmt.Fprintf(&b, "| send p50 (ms) | %.5f | %.5f | %.5f |\n\n", c.ServerSendMs.Binary, c.ServerSendMs.Base64Frozen, c.ServerSendMs.Base64Live)
	fmt.Fprintf(&b, "- Binary marshals only a tiny `frame_meta` (no base64-encode-into-JSON), so server marshal CPU drops from %.5f ms → %.5f ms/frame.\n\n", c.ServerMarshalMs.Base64Frozen, c.ServerMarshalMs.Binary)

	fmt.Fprintf(&b, "## Client decode CPU (finding F8: floor-robust)\n\n")
	fmt.Fprintf(&b, "- **ws-binary floor-robust aggregate: %.4f ms/frame** (total client decode %.1f ms over %d frames).\n", c.ClientDecode.BinaryFloorRobustAggMs, c.ClientDecode.BinaryTotalDecodeMs, c.ClientDecode.BinaryDecodeFrames)
	fmt.Fprintf(&b, "- Per-frame proxies (FLOOR-LIMITED at ~0.1ms, not primary): ws-binary %.4f ms, base64 frozen %.4f ms, base64 live %.4f ms.\n", c.ClientDecode.BinaryPerFrameP50Ms, c.ClientDecode.Base64FrozenP50Ms, c.ClientDecode.Base64LiveP50Ms)
	fmt.Fprintf(&b, "- %s\n\n", c.ClientDecode.Note)

	fmt.Fprintf(&b, "## Capability handshake proof\n\n")
	fmt.Fprintf(&b, "- **auto:** client selected `%s`, decoded %d binary frames.\n", c.Negotiation.AutoClientSelected, c.Negotiation.AutoDecodeFrames)
	fmt.Fprintf(&b, "- **ws-base64 forced (fallback):** client requested `%s` but server ignored it → %d binary frames, base64 delivered %.1f fps.\n", c.Negotiation.Base64ClientSelected, c.Negotiation.Base64DecodeFrames, c.Negotiation.Base64DeliveredFPS)
	fmt.Fprintf(&b, "- %s\n\n", c.Negotiation.Note)

	fmt.Fprintf(&b, "## Assertions (over REAL numbers)\n\n")
	fmt.Fprintf(&b, "- byteReductionOK: **%v**\n- serverMarshalDropOK: **%v**\n- negotiationOK: **%v**\n\n%s\n",
		c.Assertions.ByteReductionOK, c.Assertions.ServerMarshalDropOK, c.Assertions.NegotiationOK, c.Assertions.Detail)
	return b.String()
}

func printSummary(c Comparison, jsonPath, mdPath string) {
	fmt.Fprintf(os.Stderr, "\n=== ws-binary vs base64 ===\n")
	fmt.Fprintf(os.Stderr, "wire bytes/frame: binary %.0f  vs base64 frozen %.0f  (reduction %.1f%%, base64 overhead removed %.1f%%)\n",
		c.WireBytesPerFrame.Binary, c.WireBytesPerFrame.Base64Frozen, c.ByteReduction.WireReductionPctVsFrozen, c.ByteReduction.Base64OverheadPctVsFrozen)
	fmt.Fprintf(os.Stderr, "server marshal ms: binary %.5f  vs base64 frozen %.5f\n", c.ServerMarshalMs.Binary, c.ServerMarshalMs.Base64Frozen)
	fmt.Fprintf(os.Stderr, "client decode (F8 floor-robust): %.4f ms/frame over %d frames\n", c.ClientDecode.BinaryFloorRobustAggMs, c.ClientDecode.BinaryDecodeFrames)
	fmt.Fprintf(os.Stderr, "negotiation: auto=%q(%d frames) base64forced=%q(%d frames)\n",
		c.Negotiation.AutoClientSelected, c.Negotiation.AutoDecodeFrames, c.Negotiation.Base64ClientSelected, c.Negotiation.Base64DecodeFrames)
	fmt.Fprintf(os.Stderr, "assertions: byteReduction=%v marshalDrop=%v negotiation=%v\n", c.Assertions.ByteReductionOK, c.Assertions.ServerMarshalDropOK, c.Assertions.NegotiationOK)
	fmt.Fprintf(os.Stderr, "wrote %s and %s\n", jsonPath, mdPath)
}

func writeJSON(path string, v any) {
	f, err := os.Create(path)
	if err != nil {
		fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fatalf("encode %s: %v", path, err)
	}
}

func writeFile(path, content string) {
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		fatalf("write %s: %v", path, err)
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "compare: "+format+"\n", args...)
	os.Exit(1)
}
