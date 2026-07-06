---
author: architect
responsible: architect
emitted_at: 2026-07-06T02:20:00.000Z
phase: 11
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - perf/webrtc-budget.md
  - .planning/research/SUMMARY.md
phase_type: implementation
hard_bar: true
security_relevant: false
design_fork: false
---

# Phase 11: WebRTC Feasibility Gate — Context

**Gathered:** 2026-07-06 (in-band). Environment blocker CLEARED: `libvpx-dev`
installed by the co-driver (libvpx 1.15.0, `pkg-config vpx` OK, headers present).

<domain>
## Phase Boundary

Prove (or bound) the **per-session JPEG→I420→VP8 transcode CPU cost** against the
**published Phase-8 budget** *before* committing to the full WebRTC build (Phases
12–13). This is a **decision gate**, not the WebRTC feature: it produces measured
numbers + a recorded **go/adjust** verdict + the CPU-ceiling and concurrent-session
cap that parameterize Phases 12–13. Requirement RTC-01.

**The yardstick (from `perf/webrtc-budget.md`):** per-session ceiling =
**33.33 CPU-ms/frame (p95)** (derived: 2 cores ÷ 4 sessions ÷ 15 fps). Metric =
`jpeg_to_vp8_cpu_ms_per_frame_p95` over `perf/corpus/`.

**Rule:** GO if measured JPEG→VP8 p95 ≤ 33.33 ms/frame; else ADJUST (lower
targetConcurrency and/or fpsCap per A8-1 fallback — **never cancel WebRTC**, locked).

**Hard fact:** CDP emits JPEG; pion ships no encoder. So the transcode is
`jpeg.Decode → I420 → libvpx VP8 encode`. This phase measures that real transcode
(no stub) on the committed corpus via the Phase-8 `cpumsframe` helper.

Not in scope: pion PeerConnection, WS signaling, session lifecycle, the enforced
runtime cap (those are Phases 12–13). This phase only measures + decides.
</domain>

<decisions>
## Implementation Decisions

- **D-01:** A real cgo libvpx VP8 encoder in **`internal/vp8`** (build-tag isolated,
  `//go:build cgo` + a `!cgo` stub so `CGO_ENABLED=0 go build ./...` stays green) —
  `NewEncoder`/`Encode`/`Close`. Reusable by Phase 12 (pion wiring builds on it);
  this phase uses it only to measure. First libvpx in the repo; same isolation
  discipline as the Phase-10 libwebp introduction.
- **D-02:** Measure BOTH (honesty): **streaming** cost (persistent encoder over the
  corpus replayed as a continuous stream — realistic P-frame-dominated per-session
  cost) AND **keyframe-only** cost (fresh encoder + forced keyframe per frame — a
  conservative upper bound). The gate verdict reads the **streaming p95** (the real
  per-session cost) but reports the keyframe bound too.
- **D-03:** Reuse the Phase-8 `perf/cpumsframe` helper (warm-up trim + p50/p95, same
  algorithm as every other perf number) — the budget doc names it explicitly.
- **D-04:** Single-thread encode (`g_threads=1`) so wall-time ≈ CPU-time — the budget
  is CPU-ms/frame, not wall-ms. Realtime settings (VPX_DL_REALTIME, CBR, no lag);
  `cpu-used`/bitrate/fps are flags so the measurement is tunable + reproducible.
- **D-05:** The verdict is a typed **`gate_result`** (go/adjust) recorded in the
  ROADMAP Records + a machine-readable `perf/vp8-transcode-gate.json`, with the
  CPU ceiling + concurrent-session cap Phases 12–13 build to.
</decisions>

<canonical_refs>
- `perf/webrtc-budget.{md,json}` — the ceiling + gate rule (Phase-8 deliverable).
- `perf/corpus/` (48 × 1366×768 CDP JPEGs) + `perf/cpumsframe` — corpus + helper.
- `.planning/research/SUMMARY.md` / `PITFALLS.md` — pion transport-only; transcode cost is the one real gate.
- `internal/codec` (Phase 10) — the libwebp build-tag isolation pattern to mirror for libvpx.
</canonical_refs>

<code_context>
- `perf/cpumsframe.MeasureFunc = func(frame []byte) (time.Duration, error)` — swap in JPEG→VP8.
- `jpeg.Decode` yields `*image.YCbCr` (4:2:0 for CDP JPEG) → the Y/Cb/Cr planes map
  directly to I420 (fast plane copy; the realistic conversion cost). General fallback
  = RGB→I420 for non-420 sources.
- Second cgo introduction — isolate libvpx behind a build tag; verify BOTH build legs.
</code_context>

<specifics>
- Encoded VP8 size is a side output (not the gate metric — CPU is); report it for context.
- Validity: a produced keyframe must carry the VP8 keyframe start code `9d 01 2a`
  (proof the encoder emitted real VP8, not a stub) — checked in a test.
</specifics>

---

*Phase: 11-webrtc-feasibility-gate*
