package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/postfix/GlassGate/perf"
)

// renderBaselineMD renders the human-readable BASELINE.md summary.
func renderBaselineMD(b perf.Baseline, corpusCount, sampleW, sampleH, sampleSize int) string {
	var s strings.Builder
	lv := b.LocalhostValid
	nd := b.NetworkDependent
	g := b.VarianceGate

	fmt.Fprintf(&s, "# GlassGate Phase-8 baseline — %s\n\n", b.Path)
	fmt.Fprintf(&s, "Frozen baseline of the CURRENT base64-JPEG-over-WebSocket render path. Every\n")
	fmt.Fprintf(&s, "v2.0 change is measured against this. Machine-diffable source of truth:\n")
	fmt.Fprintf(&s, "`perf/baseline-08-base64.json`.\n\n")
	fmt.Fprintf(&s, "- **Captured:** %s\n", b.CapturedAt)
	fmt.Fprintf(&s, "- **Host:** %s, %s/%s, %d logical CPUs\n", b.Host.CPU, b.Host.OS, b.Host.Arch, b.Host.NumCPU)
	fmt.Fprintf(&s, "- **Workload:** `%s` — %s\n", b.Workload.Name, b.Workload.Description)
	fmt.Fprintf(&s, "- **Encode:** JPEG quality %d, cap %d fps, viewport %dx%d\n", b.Workload.Quality, b.Workload.MaxFPS, b.Workload.ViewportW, b.Workload.ViewportH)
	fmt.Fprintf(&s, "- **Runs:** %d × %.0fs steady-state window, warm-up trim %.0f%%\n\n", b.Runs, b.DurationSeconds, b.WarmupTrimFraction*100)

	fmt.Fprintf(&s, "## Reproducibility (variance gate)\n\n")
	verdict := "PASS"
	if !g.Pass {
		verdict = "FAIL"
	}
	fmt.Fprintf(&s, "**%s** — gate over all %d localhost-valid metrics (threshold %.0f%% relative, or\n", verdict, len(g.GatedMetrics), g.ThresholdPct)
	fmt.Fprintf(&s, "sub-%.1fms absolute for ms metrics). Largest raw relative spread: %.2f%% on `%s`.\n\n", g.AbsFloorMs, g.MaxRelSpreadPct, g.MaxRelSpreadMetric)
	if len(g.FloorLimited) > 0 {
		fmt.Fprintf(&s, "**Floor-limited** (pass via the absolute floor — high relative %% but µs/sub-ms\nabsolute spread, see each metric's `p50Runs`): %s.\n\n", strings.Join(g.FloorLimited, ", "))
	}
	fmt.Fprintf(&s, "> %s\n\n", g.Rationale)

	fmt.Fprintf(&s, "## localhost_valid (CPU / latency / size — meaningful on loopback)\n\n")
	fmt.Fprintf(&s, "| metric | p50 | p95 | run-to-run spread |\n|---|---|---|---|\n")
	statRow(&s, "client decode+draw", lv.ClientDecodeMS)
	statRow(&s, "glass-to-glass latency", lv.GlassToGlassMS)
	statRow(&s, "server json.Marshal (base64)", lv.ServerMarshalMS)
	statRow(&s, "server socket write", lv.ServerSendMS)
	statRow(&s, "raw JPEG size", lv.RawJpegBytes)
	statRow(&s, "wire size (base64+JSON)", lv.WireBytes)
	statRow(&s, "encode CPU-ms/frame (corpus)", lv.EncodeCPUMsPerFrame)
	fmt.Fprintf(&s, "\n")
	fmt.Fprintf(&s, "| rate/count | mean | run-to-run spread |\n|---|---|---|\n")
	scalarRow(&s, "produced fps (compositor)", lv.ProducedFPS)
	scalarRow(&s, "delivered fps", lv.DeliveredFPS)
	scalarRow(&s, "dropped frames (window)", lv.DropCount)
	fmt.Fprintf(&s, "\n")

	fmt.Fprintf(&s, "## network_dependent (only honest over a real link)\n\n")
	fmt.Fprintf(&s, "- **Bandwidth:** %.0f bytes/s mean (%.2f%% spread) — **UNSHAPED loopback**.\n", nd.BandwidthBytesPerSec.Mean, nd.BandwidthBytesPerSec.VariancePct)
	fmt.Fprintf(&s, "- **netem:** applied=%t", nd.Netem.Applied)
	if nd.Netem.Reason != "" {
		fmt.Fprintf(&s, " (reason: %s)", nd.Netem.Reason)
	}
	fmt.Fprintf(&s, "\n\n")
	fmt.Fprintf(&s, "> ⚠️ **tc-absent caveat:** `tc`/netem is unavailable on this host (unprivileged,\n")
	fmt.Fprintf(&s, "> no `tc` binary), so the bandwidth above is the encode+send rate on loopback,\n")
	fmt.Fprintf(&s, "> **NOT** link capacity. To capture a network-honest bandwidth number, re-run\n")
	fmt.Fprintf(&s, "> under netem as root, e.g.:\n>\n")
	for _, c := range nd.Netem.ManualCommands {
		fmt.Fprintf(&s, "> ```\n> %s\n> ```\n", c)
	}
	fmt.Fprintf(&s, "\n")

	fmt.Fprintf(&s, "## Corpus\n\n")
	fmt.Fprintf(&s, "%d representative JPEG frames under `perf/corpus/` (sample frame %dx%d, %d bytes).\n", corpusCount, sampleW, sampleH, sampleSize)
	fmt.Fprintf(&s, "See `perf/corpus/README.md` for provenance and `perf/webrtc-budget.md` for the\nPhase-11 go/adjust CPU budget derived from this baseline.\n")
	return s.String()
}

func statRow(s *strings.Builder, name string, st perf.Stat) {
	fmt.Fprintf(s, "| %s | %.3f %s | %.3f %s | %.2f%% |\n", name, st.P50, st.Unit, st.P95, st.Unit, st.VariancePct)
}

func scalarRow(s *strings.Builder, name string, st perf.ScalarStat) {
	fmt.Fprintf(s, "| %s | %.2f %s | %.2f%% |\n", name, st.Mean, st.Unit, st.VariancePct)
}

// renderCorpusREADME documents corpus provenance (D-10a).
func renderCorpusREADME(b perf.Baseline, count, sampleW, sampleH, sampleSize int) string {
	var s strings.Builder
	fmt.Fprintf(&s, "# GlassGate Phase-8 JPEG corpus\n\n")
	fmt.Fprintf(&s, "%d representative JPEG frames captured from the fixed workload, for the\n", count)
	fmt.Fprintf(&s, "Phase-11 WebRTC feasibility gate: the standalone CPU-ms/frame helper\n")
	fmt.Fprintf(&s, "(`perf/cmd/cpumsframe`) replays these frames to microbench encode/transcode\n")
	fmt.Fprintf(&s, "cost against `perf/webrtc-budget.json` — no browser or server needed.\n\n")
	fmt.Fprintf(&s, "## Provenance\n\n")
	fmt.Fprintf(&s, "- **Source workload:** `%s`\n", b.Workload.Name)
	fmt.Fprintf(&s, "  (%s)\n", b.Workload.Description)
	fmt.Fprintf(&s, "- **Capture path:** frames were base64-decoded from the live wire envelopes a\n")
	fmt.Fprintf(&s, "  Go WebSocket client received on `/ws/{id}` — i.e. the EXACT JPEG bytes the\n")
	fmt.Fprintf(&s, "  server encoded via CDP `startScreencast`.\n")
	fmt.Fprintf(&s, "- **JPEG quality:** %d (Streaming.Quality default)\n", b.Workload.Quality)
	fmt.Fprintf(&s, "- **Frame dimensions:** %dx%d (device pixels; server viewport %dx%d)\n", sampleW, sampleH, b.Workload.ViewportW, b.Workload.ViewportH)
	fmt.Fprintf(&s, "- **Frame count:** %d (`frame-000.jpg` … `frame-%03d.jpg`), evenly sampled\n", count, count-1)
	fmt.Fprintf(&s, "  across one capture window.\n")
	fmt.Fprintf(&s, "- **Sample size:** first frame is %d bytes.\n", sampleSize)
	fmt.Fprintf(&s, "- **Captured:** %s on %s.\n", b.CapturedAt, b.Host.CPU)
	return s.String()
}

// renderBudgetMD renders the published go/adjust CPU budget (D-11).
func renderBudgetMD(b perf.Budget) string {
	var s strings.Builder
	fmt.Fprintf(&s, "# GlassGate WebRTC CPU budget — go/adjust gate for Phase 11\n\n")
	fmt.Fprintf(&s, "A published **decision artifact** (not just a number): the per-session\n")
	fmt.Fprintf(&s, "CPU-ms/frame ceiling the Phase-11 JPEG→VP8 transcode must fit under to keep\n")
	fmt.Fprintf(&s, "the target concurrency viable. Machine-readable: `perf/webrtc-budget.json`.\n\n")
	fmt.Fprintf(&s, "- **Decision:** `%s` — target concurrency = **%d** concurrent WebRTC sessions.\n", b.Decision, b.TargetConcurrency)
	fmt.Fprintf(&s, "- **Assumption:** `%s` — aggregate JPEG→VP8 transcode budgeted to ≈%.0f physical cores.\n\n", b.Assumption, b.HeadroomPhysicalCores)

	fmt.Fprintf(&s, "## Derivation\n\n")
	fmt.Fprintf(&s, "```\n")
	fmt.Fprintf(&s, "given:\n")
	fmt.Fprintf(&s, "  target concurrency        N = %d sessions\n", b.TargetConcurrency)
	fmt.Fprintf(&s, "  fps cap                   F = %d fps        (Streaming.MaxFPS)\n", b.FPSCap)
	fmt.Fprintf(&s, "  transcode headroom        H = %.1f physical cores   (A8-1)\n", b.HeadroomPhysicalCores)
	fmt.Fprintf(&s, "  1 core delivers               %.0f CPU-ms per wall-second\n\n", b.CPUMsPerCoreSecond)
	fmt.Fprintf(&s, "  aggregate CPU budget      = H × 1000          = %.0f CPU-ms/s\n", b.AggregateCPUMsPerSecond)
	fmt.Fprintf(&s, "  per-session CPU budget    = aggregate / N     = %.1f CPU-ms/s\n", b.PerSessionCPUMsPerSecond)
	fmt.Fprintf(&s, "  per-session ceiling       = per-session / F   = %.2f CPU-ms/frame\n", b.PerSessionCPUMsPerFrameCeiling)
	fmt.Fprintf(&s, "```\n\n")
	fmt.Fprintf(&s, "**Per-session CPU-ms/frame ceiling = %.2f ms/frame.**\n\n", b.PerSessionCPUMsPerFrameCeiling)

	fmt.Fprintf(&s, "## Pivot: current base64 encode cost\n\n")
	fmt.Fprintf(&s, "The current base64-JSON frame encode (this baseline) costs **%.3f ms/frame (p50)\n", b.CurrentBase64Encode.P50)
	fmt.Fprintf(&s, "/ %.3f ms/frame (p95)** measured standalone on `perf/corpus/`. That is the cost\n", b.CurrentBase64Encode.P95)
	fmt.Fprintf(&s, "VP8 transcode REPLACES; the ceiling above is what it must stay under.\n\n")
	headroom := b.PerSessionCPUMsPerFrameCeiling - b.CurrentBase64Encode.P95
	fmt.Fprintf(&s, "Headroom over the current p95 encode: **%.2f ms/frame**.\n\n", headroom)

	fmt.Fprintf(&s, "## Gate (Phase 11 reads this)\n\n")
	fmt.Fprintf(&s, "- **Metric:** `%s`\n", b.Gate.Metric)
	fmt.Fprintf(&s, "- **Corpus:** `%s`\n", b.Gate.Corpus)
	fmt.Fprintf(&s, "- **Helper:** `%s` (swap the measure fn for JPEG→VP8; reuse the corpus + trim + percentiles)\n", b.Gate.Helper)
	fmt.Fprintf(&s, "- **Rule:** %s\n", b.Gate.Rule)
	fmt.Fprintf(&s, "- **Baseline:** `%s`\n", b.BaselineRef)
	return s.String()
}

// printSummary prints a short capture summary to stdout.
func printSummary(b perf.Baseline, budget perf.Budget, baselinePath, corpusDir string, corpusCount int) {
	g := b.VarianceGate
	fmt.Printf("\n=== baseline captured ===\n")
	fmt.Printf("variance gate: pass=%t maxRelSpread=%.2f%% on %s (threshold %.0f%% or <%.1fms abs); floorLimited=%v\n", g.Pass, g.MaxRelSpreadPct, g.MaxRelSpreadMetric, g.ThresholdPct, g.AbsFloorMs, g.FloorLimited)
	fmt.Printf("client decode p50/p95   : %.3f / %.3f ms (spread %.2f%%)\n", b.LocalhostValid.ClientDecodeMS.P50, b.LocalhostValid.ClientDecodeMS.P95, b.LocalhostValid.ClientDecodeMS.VariancePct)
	fmt.Printf("glass-to-glass p50/p95  : %.1f / %.1f ms (spread %.2f%%)\n", b.LocalhostValid.GlassToGlassMS.P50, b.LocalhostValid.GlassToGlassMS.P95, b.LocalhostValid.GlassToGlassMS.VariancePct)
	fmt.Printf("server marshal p50/p95  : %.3f / %.3f ms (spread %.2f%%)\n", b.LocalhostValid.ServerMarshalMS.P50, b.LocalhostValid.ServerMarshalMS.P95, b.LocalhostValid.ServerMarshalMS.VariancePct)
	fmt.Printf("encode cpu-ms/frame     : %.3f / %.3f ms (spread %.2f%%)\n", b.LocalhostValid.EncodeCPUMsPerFrame.P50, b.LocalhostValid.EncodeCPUMsPerFrame.P95, b.LocalhostValid.EncodeCPUMsPerFrame.VariancePct)
	fmt.Printf("delivered fps           : %.2f (spread %.2f%%)\n", b.LocalhostValid.DeliveredFPS.Mean, b.LocalhostValid.DeliveredFPS.VariancePct)
	fmt.Printf("budget ceiling          : %.2f ms/frame (target concurrency %d @ %d fps)\n", budget.PerSessionCPUMsPerFrameCeiling, budget.TargetConcurrency, budget.FPSCap)
	fmt.Printf("wrote: %s, %s, %s (%d frames), webrtc-budget.{json,md}, BASELINE.md\n", baselinePath, corpusDir, corpusDir, corpusCount)
	_ = os.Stdout.Sync()
}
