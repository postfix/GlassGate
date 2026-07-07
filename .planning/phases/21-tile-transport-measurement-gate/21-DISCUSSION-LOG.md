# Phase 21: Tile-Transport Measurement Gate — Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-07-07
**Phase:** 21-tile-transport-measurement-gate
**Areas discussed:** Corpus strategy, Regime content, Near-lossless capture format

---

## Corpus strategy

| Option                             | Description                                                                                                        | Selected |
| ---------------------------------- | ------------------------------------------------------------------------------------------------------------------ | -------- |
| Capture-once → commit → replay     | One-time capture tool commits near-lossless per-regime frames; gate replays deterministically; Phase 22 reuses it. | ✓        |
| Live capture every run             | Gate drives Rod→target live each run; freshest but non-deterministic, network-dependent, no fixed Phase-22 corpus. |          |

**User's choice:** Capture-once → commit → replay
**Notes:** Matches the Phase-8/11 committed-corpus pattern; CI-safe, reproducible, and Phase 22's server-side Sink verification reads this exact corpus (ROADMAP Phase-22 depends-on).

---

## Regime content

| Option                                            | Description                                                                                                             | Selected |
| ------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- | -------- |
| bbc.com text + local animation.html (partial-repaint) | Real news text where the ≤256-colour clarity claim matters; hermetic deterministic animation for partial-repaint.  | ✓        |
| bbc.com for all four regimes                      | Use a bbc.com live ticker/spinner for partial-repaint — uncontrolled, unreliable, non-deterministic frame-to-frame.     |          |
| Different / additional target site                | e.g. Wikipedia (more layout-stable) or another preferred text-heavy site.                                               |          |

**User's choice:** bbc.com text + local animation.html for partial-repaint
**Notes:** bbc.com has no reliable, controlled small animated region; `perf/workload/animation.html` gives a deterministic ticker/cursor so the partial-repaint changed-tile fraction is meaningful and repeatable.

---

## Near-lossless capture format

| Option                                        | Description                                                                                                       | Selected |
| --------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- | -------- |
| Both PNG and JPEG q95 — colour-split under each | Demonstrates capture-format sensitivity (CAP-01's core caveat) rather than asserting it; doubles corpus size.    | ✓        |
| PNG only                                      | Truest lossless, simplest; doesn't show what a q95-JPEG capture costs the ≤256-colour classifier.                 |          |
| JPEG q95 only                                 | Closest to a likely-shippable capture format; loses the clean lossless baseline.                                  |          |

**User's choice:** Both PNG and JPEG q95 — report colour-split under each
**Notes:** A text-tile >256-colour result reads as "capture must be near-lossless", not "tune the threshold"; measuring both formats + the near-256 colour-count tail grounds the Phase-22 capture-format decision.

---

## the agent's Discretion

- Tile size 256×256 primary + 128×128 sensitivity pass; full colour-count distribution reported (not just the binary split).
- Hash = stdlib `hash/fnv` FNV-1a 64-bit (from TILE-01).
- CPU yardstick = the committed Phase-11 33.33 ms/frame p95 ceiling via `perf/cpumsframe`.
- Bandwidth denominator = full-frame JPEG at production quality (q70).
- Artifact naming (`perf/cmd/tilebench`, `perf/corpus-tiles/`, `perf/tile-measurement-gate.{json,md}`), per-regime frame counts, JSON schema, report layout — planner/executor discretion.

## Deferred Ideas

- Dynamic per-region quality (KasmVNC score-decay) — v4.1 (red-team M3).
- WebP tile encoder (cgo) — Phase 22 (TILE-04 optional path).
- Tile Sink / wire format / compositor / video-mode switch — Phases 22–26.
