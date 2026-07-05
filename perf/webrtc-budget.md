# GlassGate WebRTC CPU budget — go/adjust gate for Phase 11

A published **decision artifact** (not just a number): the per-session
CPU-ms/frame ceiling the Phase-11 JPEG→VP8 transcode must fit under to keep
the target concurrency viable. Machine-readable: `perf/webrtc-budget.json`.

- **Decision:** `D8-cpu-budget-concurrency` — target concurrency = **4** concurrent WebRTC sessions.
- **Assumption:** `A8-1` — aggregate JPEG→VP8 transcode budgeted to ≈2 physical cores.

## Derivation

```
given:
  target concurrency        N = 4 sessions
  fps cap                   F = 15 fps        (Streaming.MaxFPS)
  transcode headroom        H = 2.0 physical cores   (A8-1)
  1 core delivers               1000 CPU-ms per wall-second

  aggregate CPU budget      = H × 1000          = 2000 CPU-ms/s
  per-session CPU budget    = aggregate / N     = 500.0 CPU-ms/s
  per-session ceiling       = per-session / F   = 33.33 CPU-ms/frame
```

**Per-session CPU-ms/frame ceiling = 33.33 ms/frame.**

## Pivot: current base64 encode cost

The current base64-JSON frame encode (this baseline) costs **0.017 ms/frame (p50)
/ 0.025 ms/frame (p95)** measured standalone on `perf/corpus/`. That is the cost
VP8 transcode REPLACES; the ceiling above is what it must stay under.

Headroom over the current p95 encode: **33.31 ms/frame**.

## Gate (Phase 11 reads this)

- **Metric:** `jpeg_to_vp8_cpu_ms_per_frame_p95`
- **Corpus:** `perf/corpus/`
- **Helper:** `perf/cmd/cpumsframe` (swap the measure fn for JPEG→VP8; reuse the corpus + trim + percentiles)
- **Rule:** GO if measured JPEG->VP8 p95 CPU-ms/frame <= perSessionCpuMsPerFrameCeiling; else ADJUST (lower targetConcurrency and/or fpsCap per A8-1 fallback — never cancel WebRTC).
- **Baseline:** `perf/baseline-08-base64.json`
