---
phase: "11"
plan: "01"
author: engineer
responsible: architect
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/11-webrtc-feasibility-gate/11-01-PLAN.md
  - perf/webrtc-budget.md
subsystem: webrtc/feasibility
tags: [RTC-gate, vp8-transcode, cpu-budget]
completed: 2026-07-06
---

# Phase 11 Plan 01 — SUMMARY (WebRTC feasibility gate)

**Verdict:** EXECUTE COMPLETE. **Gate result: GO.** Deliverables committable:
`internal/vp8`, `perf/cmd/vp8bench`, `perf/vp8-transcode-gate.json`.

## Built (RTC-01)
- **`internal/vp8`** (new; second cgo in the repo, isolated `//go:build cgo` +
  `!cgo` stub): a real libvpx VP8 encoder — `NewEncoder(w,h,bitrateKbps,fps,cpuUsed)`
  / `Encode(img, forceKey) → []byte` / `Close()`. Realtime CBR, `g_threads=1`
  (wall ≈ CPU), `VPX_DL_REALTIME`. JPEG→I420: fast plane-copy for 4:2:0
  `*image.YCbCr` (the CDP-decode shape), RGB→I420 BT.601 fallback otherwise. C
  preamble helpers bridge cgo's macro/union limits (`vpx_codec_encode` flags, the
  cx-packet union, `VP8E_SET_CPUUSED`).
- **`perf/cmd/vp8bench`**: over `perf/corpus/` via the Phase-8 `cpumsframe` helper,
  measures **streaming** (persistent encoder, natural frame types — realistic
  per-session cost) and **keyframe** (forced-KF every frame — upper bound) CPU-ms/frame
  p50/p95, VP8 bytes/frame, reads `perf/webrtc-budget.json`, emits the go/adjust
  verdict → `perf/vp8-transcode-gate.json`. (No build tag: uses `internal/vp8`, which
  has a cgo-free stub, so it compiles both legs.)

## Measured (48 frames, 1366×768, cpu-used=8, 2000 kbps, 15 fps, 30 iters)
- **Streaming CPU-ms/frame: p50 18.03 / p95 26.20** (mean 18.70).
- Keyframe CPU-ms/frame: p50 18.28 / p95 29.22 (upper bound).
- VP8 bytes/frame: keyframe 15,612 · P-frame mean 14,759 · overall mean 14,777
  (conservative — the corpus is a busy *animated* page, so every P-frame carries a
  large residual; a static/typical page yields far smaller P-frames).

## Decision (go/adjust)
**GO.** Streaming p95 **26.20 ms/frame ≤ ceiling 33.33 ms/frame**. At 15 fps the
measured cost supports **~5** concurrent sessions (≥ the target 4). Recorded:
- **Per-session CPU ceiling = 33.33 ms/frame** (measured p95 26.20 sits under it).
- **Concurrent-session cap = 4** (the Phase-8 target; Phase 12 enforces it at runtime,
  shedding over-cap sessions to WS-binary).
- Typed `gate_result` in `ROADMAP.md` Records; machine-readable
  `perf/vp8-transcode-gate.json`.

Phases 12–13 build to these values. (Per lock: "adjust" would only tune the
ceiling/cap; it never cancels WebRTC — not needed here, the gate is GO.)

## Evidence
- gofmt/build/vet clean (cgo + `CGO_ENABLED=0`); `go test ./... -race` green incl.
  `internal/vp8` validity tests (real VP8 keyframe start code `9d 01 2a`; identical-
  content P-frame smaller than the keyframe; dim-mismatch rejected; Close idempotent).
- Gate reproducible: `go run ./perf/cmd/vp8bench -corpus perf/corpus -out perf -iters 30`.

## Notes / caveats
- CPU includes the full transcode (jpeg.Decode + I420 + VP8 encode), single-thread.
- cpu-used=8 realtime setting is recorded in the artifact and tunable; the gate
  passes with headroom, so quality could be raised (lower cpu-used) within budget.
- Second cgo dep: libvpx (`pkg-config vpx`, 1.15.0). `CGO_ENABLED=0` build stays
  green via the stub (VP8 simply unavailable there — consistent with CODEC-03).

*Phase: 11-webrtc-feasibility-gate*
