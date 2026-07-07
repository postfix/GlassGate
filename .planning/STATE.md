---
gsd_state_version: 1.0
status: milestone_active
stopped_at: "Phase 21 context gathered (discuss-phase-21 complete) 2026-07-07 — 21-CONTEXT.md + 21-DISCUSSION-LOG.md written (co-driver ratified: capture-once→commit→replay corpus; bbc.com text + animation.html partial-repaint; both PNG+q95 near-lossless; 33.33ms p95 ceiling; 3-way GO/ADJUST/NO-GO). Next: plan-phase-21. Still pending: co-driver roadmap approval + keyframe-fix commit decision."
last_updated: "2026-07-07T19:20:00.000Z"
last_activity: "2026-07-07 - discuss-phase-21 complete (CONTEXT authored, methodology decision recorded)"
progress:
  total_phases: 26
  completed_phases: 20
  total_plans: 26
  completed_plans: 15
  percent: 77
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-07)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's code, storage, and downloads stay entirely inside server-side Chromium — the local endpoint only sees rendered pixels and sends input.
**Current focus:** v4.0 Adaptive Tile Streaming (KasmVNC-inspired) — Phase 21 context gathered; next is plan-phase-21.

## Current Position

Milestone: v4.0 Adaptive Tile Streaming (KasmVNC-inspired) — DECOMPOSED. v1.0, v2.0, v3.0 SHIPPED.
Status: Requirements + roadmap authored (phases 21-26, 17 requirements); independent roadmap red-team pre-mortem folded (verdict sound-with-folds; 3 BLOCKER + 6 MAJOR + 4 MINOR). Awaiting co-driver approval, then discuss-phase-21.
Last activity: 2026-07-07 — v4.0 decomposed.

## ▶ Next Up

**Phase 21: Tile-Transport Measurement Gate** — context gathered (`21-CONTEXT.md`). Ready to plan.

`/anvil-plan-phase 21` — author the 21-01 plan (throwaway `perf/cmd/tilebench` harness +
committed `perf/corpus-tiles/` + `perf/tile-measurement-gate.{json,md}` + typed GO/ADJUST/NO-GO gate_result).

**Two co-driver decisions pending before build:**
1. Approve the v4.0 roadmap (phases 21-26) — or request adjustments.
2. The uncommitted v3.0-era **keyframe-on-navigation** WebRTC fix (see `docs/UAT-SESSION-2026-07-07.md`
   + RESUME): decide whether to commit it separately before v4.0 begins. It improves the current
   WebRTC path; v4.0's ADAPT-01 reserves WebRTC for detected video but does not remove it.

## v4.0 Decomposition Summary (2026-07-07)

New coexisting **adaptive tile transport** (KasmVNC-inspired dirty-tile encoding) plugged into the
`session.FrameSink` seam. Durable wins reframed (red-team M2) to **clarity + no-freeze**; bandwidth
is conditional (CDP already repaint-gates; the win is on partial-repaint frames). Pure-Go → both
build legs. 6 phases: 21 measurement gate → 22 tile Sink core → 23 wire format + client compositor
+ negotiation → 24 video-mode switch → 25 measured comparison + default decision → 26 invariant
re-verification + leak audit. Red-team folds: CAP-01 near-lossless capture (B1), MEAS-02 encode-CPU
gate (B2), WIRE-05 bounded-staleness refresh (B3), per-attach baseline + keyframeForcer (M1),
value-prop reframe (M2), dynamic-quality deferred to v4.1 (M3), WebRTC-cap-aware fallback (M4),
numeric gates (M5), decoded-image tile encoder (M6). See `REQUIREMENTS.md`, `ROADMAP.md`
(gate_result G-v4.0-roadmap-redteam).

## Shipped Milestones
- **v1.0 POC** — SHIPPED 2026-07-05 (phases 1–7).
- **v2.0 Streaming Performance & WebRTC** — SHIPPED 2026-07-06 (phases 8–14).
- **v3.0 Session Persistence via Isolated Contexts** — SHIPPED 2026-07-07 (phases 15–20).

## Session Continuity
Last session: 2026-07-07. Decomposed v4.0 (requirements + roadmap authored in-band; independent
roadmap red-team pre-mortem run + folded). Working tree: v4.0 planning artifacts + the uncommitted
keyframe-fix are all uncommitted (co-driver drives commits).
