---
phase: "08"
plan: "03"
author: engineer
responsible: architect
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/08-performance-instrumentation-baseline/08-03-PLAN.md
subsystem: streaming/metrics
tags: [PERF-01, PERF-02, PERF-03, PERF-04, PERF-05, metrics, baseline]
completed: 2026-07-05
---

# Phase 8 Plan 03 — SUMMARY (workload, baseline, corpus, CPU-ms helper, budget)

**Commit:** `530c185`. **Verdict:** EXECUTE COMPLETE (architect-verified on disk).

## What was built (PERF-03, gate-artifact+budget half of PERF-05)
- **`perf/workload/animation.html`** — hermetic deterministic rAF workload (content
  a pure function of the frame counter; NO external network).
- **`perf/runner.go` + `perf/cmd/baseline`** — hybrid capture: serves workload on
  ephemeral loopback, runs GlassGate in-process (`--metrics`); Probe1 = Go WS client
  (`SetReadLimit(1<<20)`) → server metrics via `/debug/metrics` diff + corpus by
  base64-decoding wire frames; Probe2 = headless Chromium (Rod) → `window.__ggMetrics`
  → client decode + glass-to-glass (clocks aligned via `performance.timeOrigin`).
  Windowed rates, warm-up trim, N runs.
- **`perf/cpumsframe/` + `perf/cmd/cpumsframe`** — STANDALONE CPU-ms/frame helper
  (no CDP/browser/server); Phase 11 swaps the measure fn for JPEG→VP8.
- **`perf/corpus/`** — 48 real JPEG frames (1366×768, q70) base64-decoded from live
  wire envelopes + provenance README.
- **`perf/baseline-08-base64.json` + `BASELINE.md`** — the FROZEN base64 baseline.
- **`perf/webrtc-budget.{json,md}`** — published go/adjust budget.

## The frozen baseline (3×10s runs, 10% warm-up trim, real capture)
- Server encode CPU-ms/frame p50=0.0167 / p95=0.0253; serverMarshalMs p50=0.024;
  serverSendMs p50=0.041; rawJpeg p50=16.5KB, wire p50=22.1KB (×1.34 base64);
  producedFPS 60.09, deliveredFPS 13.19, drops ~469/run; bandwidth ~292KB/s
  (**UNSHAPED loopback** — tc/netem unavailable non-root, caveat recorded).
- clientDecodeMs p50=0.467 (runs 0.4/0.4/0.6); glassToGlassMs p50=1.30.

## Variance gate — PASS (with a flagged interpretation)
Rule: pass a metric if relative <10% OR (ms metric) absolute p50 range <0.5ms
(timer-resolution floor). Encode 2.77%, marshal 9.54%, send 9.59%, bytes ~0.11%,
FPS/drops/bandwidth all <3% → pass on relative. **clientDecodeMs (42.86% relative)
and glassToGlassMs (15.40%) pass ONLY via the absolute-floor rule** — their absolute
spread ≤0.20ms is at the browser `performance.now()` / server UnixMilli timer floor
(PITFALLS Pitfall 4). Every per-run value retained (auditable). **Architect note for
qa:** this relaxes the literal PERF-03 "<10% variance" for two sub-ms metrics — judged
sound (the ms-scale metrics the VP8 change will move all pass <10% relative), but
explicitly routed to independent verification.

## Published budget (D8-cpu-budget-concurrency, A8-1)
N=4 sessions, F=15fps, H=2 physical cores → 2000 CPU-ms/s ÷ 4 ÷ 15 = **33.33
CPU-ms/frame per-session ceiling**. Current base64 encode p95=0.025ms → 33.31ms
headroom. Phase-11 gate: GO if JPEG→VP8 p95 ≤ 33.33 ms/frame (via `perf/cmd/cpumsframe`
on `perf/corpus`), else ADJUST N/F (never cancel WebRTC).

## Evidence
- `gofmt`/build/vet clean; **`go test ./... -race` all packages ok** (perf 9.7s incl.
  real-Chromium `TestLatencyHookIntegrationChromium` PASS; perf/cpumsframe ok).
- Standalone helper: `go run ./perf/cmd/cpumsframe -corpus perf/corpus` → base64 encode
  p50=0.0122 / p95=0.0209 ms/frame (no server/browser).

## Deviations
3 runs (not 2, stronger); sequential probes on separate sessions (isolates server CPU);
`Base64EncodeMeasure` re-declares the Option-A envelope (encode cost = the Data bytes,
zero drift; honors decoupled-gate-artifacts); netem UNSHAPED (honestly recorded).

*Phase: 08-performance-instrumentation-baseline*
