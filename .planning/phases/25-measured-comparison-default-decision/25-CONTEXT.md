---
author: architect
responsible: architect
emitted_at: 2026-07-08T02:50:00.000Z
phase: 25
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - perf/tile-measurement-gate.md
  - perf/imgquality/imgquality.go
  - docs/benches.md
phase_type: implementation
hard_bar: true
security_relevant: false
design_fork: true
---

# Phase 25: Measured Comparison & Default-Transport Decision — Context

**Gathered:** 2026-07-08 (in-band). **Status:** Ready for planning

<domain>
## Phase Boundary
The milestone's **central falsifiable claim**, decided on measured evidence. On the
`docs/benches.md` methodology, measure **tile vs ws-binary vs WebRTC** across the four
regimes (idle/scroll/navigate/partial-repaint), commit a baseline record (PERF-06), then
make a documented **numeric default-transport decision** (PERF-07): does tile become the
default for document content, or ship as a selectable non-default coexisting tier?
**Requirements: PERF-06, PERF-07.** **Depends on:** Phases 23 (tile end-to-end), 24 (adaptive).

**Two plan-units:** 25-01 = the measured comparison harness → committed baseline; 25-02 =
the numeric decision (`gate_result`/`decision`) + baseline re-capture if the default changes.

**The default-transport decision is a co-driver-ratified posture call** (design_fork:true):
changing the shipped DEFAULT affects every user, so 25-02 computes the numbers against pinned
criteria and PRESENTS the recommendation to the co-driver for ratification before any default
flips. The measurement (25-01) is objective; the default flip is the ratified decision.
</domain>

<decisions>
## Implementation Decisions

### Measurement harness (25-01, PERF-06)
- **D-01 (reuse, don't reinvent):** reuse the existing perf infra — `perf/cmd/compare`'s
  committed-comparison shape, `perf/runner.go` / the hybrid harness, `perf/cpumsframe`
  (server encode+hash CPU + worst-case client decode+composite CPU), `perf/imgquality.SSIM`
  (already present — 8×8-window luma SSIM, documented approximation) + `PSNR`, and the
  committed **`perf/corpus-tiles/`** frames for the four regimes. The three transports:
  tile (the real `internal/tile.Sink`), ws-binary (`stream.WSBinarySink`), WebRTC
  (`internal/vp8` transcode, cgo — reported where available).
- **D-02 (the six metric families):** per regime × transport: (a) per-frame **bytes**
  (tile changed-tile envelope vs ws-binary full-frame q70 vs VP8 stream); (b) server
  **encode+hash CPU** (ms/frame p50/p95 via cpumsframe); (c) **worst-case client
  decode+composite CPU** (the navigate/all-tiles fan-out — tile composites N tiles vs
  ws-binary one decode); (d) **text SSIM** at matched content (tile lossless-PNG text ⇒
  SSIM 1.0 vs ws-binary q70 < 1.0); (e) **navigation latency** (glass-to-glass, the
  docs/benches methodology); (f) the **no-freeze drop-convergence** result (the canvas
  reconciles within the refresh bound under forced loss — Phase-23's test, re-reported).
- **D-03 (netem-absent honesty):** `tc`/netem is unavailable on this host (the documented
  perf caveat). Bytes are measured on loopback / from real captures; the tile-vs-WebRTC
  bytes comparison is **reported honestly** (tile may lose bytes to VP8 on high-motion
  while winning clarity — PERF-06 says so explicitly). Loss-dependent numbers use
  programmatic drops; real netem is an optional documented manual step.
- **D-04 (committed baseline):** `perf/tile-comparison.{json,md}` — machine-diffable
  per-regime × per-transport numbers + the methodology + the netem caveat, mirroring
  `perf/compare-09-binary-vs-base64.{json,md}` and `perf/BENCHMARKS.md`.

### The numeric default-transport decision (25-02, PERF-07)
- **D-05 (pinned criteria — ε/Z/W + CPU):** tile becomes the **default for document
  content** IFF ALL hold, else it ships as a **selectable non-default coexisting tier**:
  - **SSIM:** tile text SSIM ≥ ws-binary text SSIM (margin **ε = 0**, i.e. matches-or-beats;
    tile is lossless PNG on ≤256-colour text so it is expected to hit SSIM 1.0 ≥ q70).
  - **Partial-repaint bytes:** tile changed-tile bytes beat ws-binary full-frame by
    **≥ Z = 50%** on the partial-repaint regime (Phase-21 measured ~96% — comfortably met).
  - **No-freeze convergence:** the canvas reconciles within the refresh bound under
    **≥ W** forced loss (programmatic drops; W = the drop level Phase-23's test forces —
    document it; real-netem ≥W is an optional manual confirmation).
  - **CPU:** within the Phase-11 **33.333 ms/frame** ceiling **at the recommended
    per-session concurrency cap (3)** (Phase-21: at-parity, mitigated by cap 3).
- **D-06 (decision is a typed record + a co-driver ratification):** 25-02 emits a
  `decision`/`gate_result` with the numeric criteria + the measured values + the outcome.
  Because the default flip is a product posture change, the architect PRESENTS the numbers
  + recommendation to the co-driver and records the **ratified** choice. If the default
  changes, a **new committed baseline** is captured (the v2.0 measure-first discipline).
- **D-07 (conservative fallback):** if any criterion misses OR the co-driver prefers
  caution, tile ships as a **selectable non-default coexisting tier** (config `--transport
  tile`), ws-binary stays the default, WebRTC reserved for detected video (ADAPT-01). This
  is the no-posture-change outcome and requires no default flip.
</decisions>

<disciplines>
## Lenses surfaced
- **refinement / falsifiability:** this phase is where the milestone's thesis is put to a
  falsifiable numeric test. The criteria (D-05) must be pinned BEFORE the numbers are read
  (no post-hoc threshold tuning) — measure-first discipline. Goes in `must_haves.truths`.
- **Honest reporting (graded assurance):** tile-vs-WebRTC bytes are reported honestly
  (tile can lose bytes while winning clarity); the netem-absent caveat is stated, not
  hidden; SSIM is the documented 8×8 approximation, not overclaimed as full MSSIM.
- **Decision authority:** the default flip is the co-driver's ratified call — the architect
  computes + recommends; it does not unilaterally change the shipped default posture.
</disciplines>

<canonical_refs>
## Canonical References — MUST read before planning/implementing
- `.planning/ROADMAP.md` — Phase 25 (goal, 2 criteria, plans 25-01/02).
- `.planning/REQUIREMENTS.md` — PERF-06 (188-194), PERF-07 (195-201).
- `docs/benches.md` + `perf/BENCHMARKS.md` — the fixed-workload measurement methodology.
- `perf/imgquality/imgquality.go` — `SSIM(a,b)` (8×8-window luma, documented approximation), `PSNR`.
- `perf/cmd/compare/main.go` + `perf/compare-09-binary-vs-base64.{json,md}` — the committed-comparison harness + artifact shape to mirror.
- `perf/cmd/vp8bench/main.go` + `perf/webrtc-budget.json` — the WebRTC/VP8 CPU + the 33.333 ceiling.
- `perf/cmd/tilebench/` + `perf/tile-measurement-gate.{json,md}` — the Phase-21 tile metrics + the pinned params (256 tiles, threshold 256, mixed encoder, cap 3).
- `perf/cpumsframe/cpumsframe.go` — the p50/p95 CPU harness. `perf/corpus-tiles/` — the four-regime frames.
- `internal/tile/sink.go` (buildFrame — the real tile bytes/CPU), `internal/stream/sink.go` (WSBinarySink), `internal/vp8` (VP8 transcode, cgo).
- Phase-23 `internal/server/tile_integration_test.go` — the no-freeze drop-convergence result to re-report.
</canonical_refs>

<code_context>
## Existing Code Insights
- `perf/imgquality.SSIM` exists → no new SSIM impl needed (text clarity metric is ready).
- The Phase-21 tilebench already computes tile bytes + CPU per regime from the corpus — 25-01 extends the comparison to ws-binary (full-frame q70) + WebRTC (VP8) on the SAME corpus for an apples-to-apples table.
- The no-freeze convergence is already proven (Phase 23); 25-01 re-reports it as one comparison metric, not a fresh build.
- netem-absent is a known, documented perf-harness condition (perf/BASELINE.md) — the honest-caveat pattern is established.
</code_context>

<specifics>
## Specific Ideas
- The apples-to-apples table (25-01): rows = {tile, ws-binary, WebRTC} × columns = {idle, scroll, navigate, partial-repaint} × metrics {bytes, encode CPU, client decode CPU, SSIM}. Computed from the committed corpus-tiles frames so it is deterministic + reproducible.
- The decision (25-02): the four pinned criteria are all EXPECTED to favour tile-as-default on the Phase-21/23 evidence (SSIM 1.0 on text, ~96% partial-repaint byte win, convergence proven, CPU at-parity-with-cap-3) — but the measurement decides, and the co-driver ratifies the posture flip. The honest borderline is CPU-at-parity; the conservative fallback (D-07) is tile-as-selectable-non-default.
</specifics>

<deferred>
## Deferred (Phase 26 / future)
- Invariant re-verification + leak audit under the tile path (INV-05/06) — Phase 26.
- The O24-1 client video_mode reaction test + the 1 MB envelope large-viewport bound — milestone-close.
- Dynamic per-region quality — v4.1.
</deferred>

*Phase: 25-measured-comparison-default-decision*
