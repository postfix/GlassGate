---
author: architect
responsible: architect
emitted_at: 2026-07-07T19:15:00.000Z
phase: 21
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/v4.0-adaptive-tile-transport-seed.md
  - perf/webrtc-budget.md
  - docs/BACKLOG.md
phase_type: implementation
hard_bar: true
security_relevant: false
design_fork: false
---

# Phase 21: Tile-Transport Measurement Gate — Context

**Gathered:** 2026-07-07 (in-band, co-driver interactive)
**Status:** Ready for planning

<domain>
## Phase Boundary

Quantify the real headroom — **clarity** (≤256-colour split), **bandwidth**
(changed-tile bytes vs full-frame), and **CPU** (decode+hash+encode) — on
GlassGate's own content, under **near-lossless capture**, BEFORE building the
tile transport. Produce a numeric **GO / ADJUST / NO-GO `gate_result`** that
parameterizes Phases 22–26 and never strands a half-built phase (the Phase-11
precedent). Requirements: **MEAS-01, MEAS-02** (CAP-01 informs the capture
format the harness measures).

This is a **throwaway measurement spike** — a standalone microbench with **no
server, no :8080 bind, no client**. It measures + decides. The Tile Sink itself
is Phase 22.

**The yardstick (fixed):** the committed Phase-11 per-session CPU ceiling
= **33.33 CPU-ms/frame (p95)** (`perf/webrtc-budget.json`). The tile
decode+hash+encode p95 must be ≤ it (the tile path must cost no more than the
VP8 transcode we already pay).

**Not in scope:** the real Tile `FrameSink`, wire format, client compositor,
dedup cache, negotiation, video-mode switch, WebP tiles (Phases 22–26).
</domain>

<decisions>
## Implementation Decisions

### Corpus & Capture (co-driver forks — resolved)
- **D-01 (corpus strategy):** **Capture-once → commit → replay** (the Phase-8/11
  pattern). A one-time capture tool records near-lossless per-regime frames from
  the target and commits them; the gate replays the committed frames
  deterministically. Reproducible, CI-safe, and **Phase 22 verifies its Sink
  against this exact corpus** (ROADMAP Phase-22 depends-on). *Rejected:* live
  capture every run (non-deterministic, network-dependent, no fixed corpus for
  Phase 22).
- **D-02 (regime content):** **bbc.com** (a text article) backs **idle / scroll /
  navigate**; the hermetic **`perf/workload/animation.html`** (a small controlled
  animated region) backs the **partial-repaint** regime. bbc.com has no reliable,
  controlled small animation; the workload gives a deterministic ticker/cursor so
  the partial-repaint changed-tile fraction is meaningful.
- **D-03 (capture format):** Capture and report **BOTH** near-lossless formats —
  CDP `format:png` (truest lossless baseline) **and** `format:jpeg` q95 — and
  report the ≤256-colour split under **each**. This *demonstrates* capture-format
  sensitivity (CAP-01's core caveat) rather than asserting it, and grounds the
  Phase-22 capture-format decision.

### Tiling & Classification
- **D-04:** Tile size **256×256** primary (KasmVNC `SubRectMaxArea=65536`),
  flag-parameterized; add a **128×128 sensitivity pass**. Report the **full
  per-tile colour-count distribution** (not just the binary ≤256/>256 split) —
  anti-aliased text can push text tiles toward the 256 boundary (BACKLOG line
  187; the MEAS caveat), so the near-256 tail is a first-class output.
- **D-05:** Colour classifier = `map[uint32]struct{}` insert with an **early-exit
  at 256** (the `EncodeManagerBPP.cxx` port), operating on the decoded
  near-lossless pixels.
- **D-06:** Tile hash = stdlib **`hash/fnv` FNV-1a 64-bit** (matches TILE-01, no
  new dep). Hash cost is folded into the CPU measurement.

### CPU Measurement (MEAS-02)
- **D-07:** Reuse **`perf/cpumsframe.Measure`** (warm-up trim + p50/p95, the R-7
  percentile used across the whole perf harness). The `MeasureFunc` for one frame
  = full-frame decode + per-tile hash + changed-tile (re)encode.
- **D-08:** Measure the changed-tile (re)encode **both** stdlib **PNG** (lossless
  path) and stdlib **JPEG** (lossy path) — the two pure-Go encoders TILE-04 will
  ship in both build legs. Report each separately.
- **D-09:** CPU verdict against the fixed **33.33 CPU-ms/frame p95** ceiling
  (D-01 yardstick). Exact "materially below" / headroom thresholds pinned at
  plan-time against the committed baseline.

### Bandwidth Metric (methodology)
- **D-10:** "changed-tile bytes as a fraction of the full-frame JPEG" — the
  **denominator = full-frame JPEG at the production capture quality (q70)**, the
  honest "what ws-binary sends today" baseline; the **numerator = summed
  changed-tile encoded bytes** (mixed PNG/JPEG per the classifier). The bandwidth
  claim is falsifiable here: it holds only if **partial-repaint** changed-tile
  bytes are materially below this baseline (MEAS-01).

### Gate & Artifacts
- **D-11 (verdict):** Three-way **`gate_result`**: **GO** / **ADJUST** (names the
  specific knob — tile-size | threshold | encoder | concurrency cap) / **NO-GO**
  (re-scope or stop the milestone). Unlike Phase-11 (WebRTC was locked, NO-GO
  impossible), **NO-GO is a real option here.**
- **D-12 (artifacts, durable):** `perf/tile-measurement-gate.json` (machine-readable:
  per-regime, per-capture-format numbers + ceiling + verdict + validated params) +
  `perf/tile-measurement-gate.md` (report) + the typed `gate_result` in
  ROADMAP Records. Corpus committed under **`perf/corpus-tiles/`** (per-regime,
  per-format), with a README mirroring `perf/corpus/README.md` provenance. Harness
  under **`perf/cmd/tilebench/`** (mirrors `perf/cmd/vp8bench`).

### Throwaway boundary
- **D-13:** The tiling/hashing/measuring **harness is measurement-ONLY** (NOT the
  Phase-22 Sink; Phase 22 may re-author the logic cleanly). The **corpus + gate
  JSON + report ARE durable** (Phase 22 reads the P21 corpus). ~48 frames per
  regime (match `perf/corpus/`), or enough for stable p50/p95 (≥30).

### the agent's Discretion
Exact per-regime frame counts, gate-JSON field names, report layout, and flag
names are planner/executor discretion within the above.
</decisions>

<disciplines>
## Lenses surfaced for this phase

No disciplines surfaced — phase scope didn't call for any (after applying the
override-signals test). Every candidate ("measure-don't-assert", "reproducible
committed corpus", "capture-format honesty: report a >256 text tile as
'capture not near-lossless', never 'tune the 256 threshold'") is a **hard
constraint of the gate**, not a lens with a realistic override — 256 is
KasmVNC's fixed palette cap, and the whole phase IS the measure-first gate.
These belong in the PLAN's `must_haves.truths`, not here.
</disciplines>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Phase spec
- `.planning/ROADMAP.md` — Phase 21 section (goal, 3 success criteria, plan 21-01).
- `.planning/REQUIREMENTS.md` — **MEAS-01** (4 regimes, near-lossless, the 3 reported metrics), **MEAS-02** (CPU + numeric GO/NO-GO), **CAP-01** (near-lossless capture), and TILE-01/TILE-02/TILE-04 (what the numbers gate).

### Measure-first precedent (mirror this shape)
- `.planning/phases/11-webrtc-feasibility-gate/11-CONTEXT.md`, `11-01-PLAN.md`, `11-01-SUMMARY.md` — the throwaway-gate + `gate_result` precedent.
- `perf/webrtc-budget.md` / `perf/webrtc-budget.json` — the **33.33 CPU-ms/frame p95** ceiling + the gate-rule JSON shape.
- `perf/corpus/README.md` — the committed-corpus provenance format to mirror for `perf/corpus-tiles/`.
- `perf/cpumsframe/cpumsframe.go` — the `Measure` helper: `MeasureFunc` seam, warm-up trim, p50/p95.

### KasmVNC source-verified params
- `docs/BACKLOG.md` — §"Source-verified algorithm parameters" (`SubRectMaxArea=65536` ⇒ 256×256; the ≤256-colour classifier from `EncodeManagerBPP.cxx`; the quality table) + the KasmVNC deep-dive.
- `.planning/research/v4.0-adaptive-tile-transport-seed.md` — milestone intent + the open design questions this gate answers.

### Capture path
- `internal/stream/screencast.go` — the production `proto.PageStartScreencast{Format: Jpeg, Quality: q70}` call; the near-lossless override (`format:png` / q95) the capture tool sets.
- `perf/workload/animation.html` — the hermetic deterministic animated workload for the partial-repaint regime.
</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- `perf/cpumsframe.Measure(frames [][]byte, measure MeasureFunc, opts) (Result, error)` — drop the per-frame tile decode+hash+encode into `MeasureFunc`; get p50/p95 with the SAME trim/percentile as every other perf number (directly comparable to the Phase-11 numbers).
- `perf/cmd/vp8bench/main.go` — the "microbench that reads a committed corpus and emits a gate JSON" pattern to mirror for `perf/cmd/tilebench`.
- `perf/corpus/` + its README — the committed-corpus + provenance pattern to replicate under `perf/corpus-tiles/`.
- `perf/workload/animation.html` — hermetic deterministic animation (content = pure function of a frame counter) for the partial-repaint regime.
- `internal/stream/screencast.go` — the Rod `proto.PageStartScreencast{Format, Quality}` call to adapt into a one-shot near-lossless capture tool.

### Established Patterns
- Standalone committed-corpus microbench (no server, no `:8080` bind) → deterministic, CI-safe, cross-phase comparable.
- `hash/fnv` FNV-1a 64-bit tile hashing (TILE-01; no new dependency).
- Typed `gate_result` record + machine-readable JSON + markdown report (Phase-11 deliverable shape).
- Pure-Go stdlib `image/png` + `image/jpeg` decode/encode → the harness is trivially green in BOTH build legs (no cgo).

### Integration Points
- **Phase 22** (Tile Sink Core) verifies its Sink server-side against **THIS phase's committed corpus** (`perf/corpus-tiles/`).
- The gate's **GO + validated params** (tile-size, colour threshold, encoder choice, capture format, CPU headroom) parameterize **Phases 22–26**.
</code_context>

<specifics>
## Specific Ideas

- The bandwidth claim is **falsifiable HERE** (MEAS-01): it holds only if
  partial-repaint changed-tile bytes are materially below the full-frame q70
  baseline. Expected shape (seed + BACKLOG): idle ≈ 0% tiles changed, scroll
  high, navigate ≈ 100%, partial-repaint a small localized fraction; a large
  ≤256-colour fraction on news text under near-lossless capture.
- A **text-tile >256-colour** result under near-lossless capture reads as
  "**capture must be near-lossless**", NOT "tune the 256 threshold" — 256 is
  KasmVNC's fixed palette cap, and the near-256 colour-count tail (D-04) is the
  evidence that distinguishes the two interpretations.
</specifics>

<deferred>
## Deferred Ideas

- **Dynamic per-region quality** (KasmVNC score-decay table) — deferred to v4.1 (red-team M3). Not measured here.
- **WebP tile encoder** (cgo) — Phase 22 optional path (TILE-04). P21 measures stdlib PNG / JPEG only.
- **Tile Sink, wire format, client compositor, dedup cache, negotiation, video-mode switch** — Phases 22–26.
</deferred>

## Records

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-v4.0-p21-methodology
  subject_ref: MEAS-01, MEAS-02, CAP-01
  statement: Phase-21 measurement methodology ratified with the co-driver.
  author: architect
  chosen: >
    (1) capture-once → commit → replay corpus under perf/corpus-tiles/ (Phase-8/11
    pattern, reused by Phase 22); (2) bbc.com text for idle/scroll/navigate +
    hermetic perf/workload/animation.html for partial-repaint; (3) capture BOTH
    near-lossless formats (CDP png + jpeg q95) and report the ≤256-colour split
    under each; (4) CPU verdict against the fixed 33.33 CPU-ms/frame p95 Phase-11
    ceiling via perf/cpumsframe; three-way GO/ADJUST/NO-GO gate_result.
  why: >
    Reproducible/CI-safe and gives Phase 22 a fixed corpus to verify against;
    real text where the clarity claim must hold; measuring both capture formats
    demonstrates (not asserts) CAP-01 sensitivity; the committed Phase-11 ceiling
    is the honest "no more than the VP8 transcode we already pay" yardstick.
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: live capture every run
      reason: non-deterministic, network-dependent, no fixed corpus for Phase 22
    - alternative: bbc.com live ticker for partial-repaint
      reason: uncontrolled/unreliable animated region; not repeatable
```

---

*Phase: 21-tile-transport-measurement-gate*
*Context gathered: 2026-07-07*
