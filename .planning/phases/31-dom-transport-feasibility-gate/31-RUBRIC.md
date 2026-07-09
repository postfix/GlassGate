---
author: engineer
responsible: architect
emitted_at: 2026-07-10T02:30:00.000Z
phase: 31
artifact_kind: rubric
milestone: v6.0
status: locked
gate: GATE-02a
parent_artifacts:
  - .planning/phases/31-dom-transport-feasibility-gate/31-CONTEXT.md
  - .planning/research/v6.0/PITFALLS.md
---

# Phase 31 — Pre-registered GO / NO-GO / HYBRID rubric (GATE-02a)

**This file is committed BEFORE the corpus run. The git timestamp is the
pre-registration proof (BLOCKER-1).** The DECISION (`31-DECISION.md`) scores the
measured corpus (`31-results/`) against THESE thresholds. Any post-hoc threshold
change is itself a recorded decision with rationale, so the gate cannot
soft-pass itself.

Thresholds are seeded from the source-verified research (PITFALLS §P1 mutation
storm, §P4 interaction latency, §P6 memory; STACK typical sizes; ARCHITECTURE
open questions). They are **MEDIUM-grade a-priori estimates** — the whole point
of the gate is to measure against them. Numbers are labeled **localhost-valid**
(CPU / latency / sizes / mutation rate — meaningful on loopback) vs
**network-dependent** (raw wire bytes — honest only over a real link; on loopback
they reflect the produce/send rate, so they are used only for DOM-vs-tile RATIO
comparisons, never as absolute link capacity).

## How a content class is scored

Each content class is graded on the dimensions below. A class's overall verdict:
- **GO** — every applicable dimension is in its GO band (DOM is a clear win or
  parity; no structural wall).
- **HYBRID-ONLY** — the class works over DOM but at least one dimension is in the
  HYBRID band (DOM acceptable but not a clear win, OR needs pixel-fallback for a
  sub-region), OR the class contains a structural wall (canvas/video) that
  mandates pixel-fallback for that subtree.
- **NO-GO** — any dimension is in its NO-GO band (DOM is a clear loss, breaks, or
  desyncs unrecoverably) with no HYBRID salvage for that class.

The milestone-level directional verdict is the aggregate: research pre-registers
the expectation of **HYBRID-ONLY** (win at the document end, loss at the
video/canvas/animation end).

## Dimension thresholds (localhost-valid unless noted)

### D1 — Mutation-storm cost (PITFALLS §P1, CRITICAL)
The governing quantity: rrweb records enqueued/sec + server main-thread long-task
time (the injected `PerformanceObserver` on the server page).

| Band | rrweb records/sec (steady) | server long-task in window |
|---|---|---|
| **GO** | < 100 | < 5% of window (e.g. < 300 ms over 6 s) |
| **HYBRID** | 100 – 500 | 5 – 20% of window |
| **NO-GO** | > 500 sustained | > 20% of window (main thread visibly stalled) |

Rationale: PITFALLS §P1 — "sustained mutation rate above ~a few hundred
records/sec … is where server long-tasks (>50 ms) begin"; the #1447 "10k gets
stuck" region. A class whose own page responsiveness degrades under our recorder
is NO-GO for the "transparent for heavy SPAs" claim.

### D2 — Steady-state wire bytes vs the tile/pixel baseline (network-dependent RATIO)
| Band | DOM produced bytes/sec ÷ tile bytes/sec |
|---|---|
| **GO** | < 1.0 (DOM cheaper — the bandwidth win) |
| **HYBRID** | 1.0 – 3.0 |
| **NO-GO** | > 3.0 (DOM strictly more expensive on the wire) |

### D3 — Glass-to-first-paint vs the pixel baseline + initial-snapshot weight
| Band | DOM firstPaint ÷ pixel firstPaint | initial snapshot bytes |
|---|---|---|
| **GO** | ≤ 1.5× | < 256 KB |
| **HYBRID** | 1.5× – 3× | 256 KB – 1 MB |
| **NO-GO** | > 3× | > 1 MB AND first paint > 3 s |

Rationale: STACK §3 "FullSnapshot ≈ tens to low-hundreds of KB … dominated by
inlined stylesheets"; ARCHITECTURE open-question 2.

### D4 — Mirror coherence / drift under REL-01 (PITFALLS §P3)
`driftDrops` = rrweb records enqueued − records applied on the client, over the
steady window (mailbox drops that desync the mirror), plus `addEventErrors`
(rrweb `applyMutation` throws, #1414).

| Band | driftDrops over window | addEventErrors |
|---|---|---|
| **GO** | 0 (no drops) | 0 |
| **HYBRID** | occasional drops, fully healed by the ≤5 s re-snapshot | 0 |
| **NO-GO** | continuous drops the re-snapshot never clears | > 0 uncaught crash |

### D5 — P2 ordered-delivery under a 60 s storm (PITFALLS §P2, CRITICAL — resolves REL-02)
Measured for BOTH the lossy-mailbox+re-snapshot POC posture AND the bounded-ordered
probe (derived from produced-rate vs delivered-rate: if produced outruns
delivered, a lossless ordered queue grows without bound).

| Band | backlog slope (records/sec) | interpretation |
|---|---|---|
| **steady** | ≤ 10 (plateaus) | producer ≤ consumer → **REL-01 sufficient** |
| **monotonic-growth** | > 10 sustained AND producedRate > 1.15× deliveredRate | producer outruns consumer |

REL-02 fork resolution:
- **steady for the storm class** → REL-01 (periodic re-snapshot) is sufficient; no
  dedicated reliable channel needed.
- **monotonic-growth for the storm class only, but the storm class is otherwise a
  known LOSS/pixel-fallback class** → REL-01 sufficient for the GO/HYBRID classes;
  REL-02 not required (the class that breaks it is a pixel-fallback class anyway).
- **monotonic-growth on a class we WANT (a GO/HYBRID content class)** → REL-01
  insufficient → **REL-02** (dedicated reliable-ordered `Session.SendDOM()`).
- **monotonic-growth for BOTH postures on a class we want AND a bounded-ordered
  channel also cannot reach steady state** → **approach-fatal → NO-GO**.

### D6 — Interaction + IME echo (PITFALLS §P4, MAJOR-1) — pass/fail
Return-path latency = server-driven change → client-mirror reflect (the
DOM-transport-specific cost; the client→server uplink is transport-agnostic and
excluded). Correctness = the mirror shows the exact expected text.

| Band | click + type + CJK echo correct? | return latency |
|---|---|---|
| **GO (pass)** | all correct | < 300 ms |
| **HYBRID** | correct but split-brain noted, OR 300 ms – 1 s | — |
| **NO-GO (fail)** | echo wrong / missing / mirror unusable | — |

### D7 — Memory ×N under shared isolation (PITFALLS §P6, MAJOR-1)
Per-session server-browser RSS growth (rss@N − rss@1)/(N−1).

| Band | per-session server RSS |
|---|---|
| **GO** | < 50 MB / session |
| **HYBRID** | 50 – 150 MB / session |
| **NO-GO** | > 150 MB / session (caps concurrency far below the pixel path's flat profile) |

### D8 — rrweb robustness on adversarial/heavy pages (PITFALLS §P5, MAJOR-2)
| Band | verdict |
|---|---|
| **GO** | `captured` — mutations stream faithfully despite anti-instrumentation |
| **HYBRID** | `captured` with holes the re-snapshot recovers |
| **NO-GO** | `disabled` (capture defeated) or `threw` (replay crashes) with no recovery |

### D9 — Structural walls (PITFALLS §P5b/§P5c/§P5d)
`<canvas>`/WebGL and `<video>` cannot be DOM-serialized (rrweb `recordCanvas:false`
in the spike). These classes are **NO-GO for pure DOM by construction → HYBRID
pixel-fallback mandatory** (this is expected, not a failure of the transport).

## Pre-registered per-class expectation (the a-priori grade the decision scores against)

| Content class | Expected verdict | Primary dimensions |
|---|---|---|
| static-doc (baseline) | **GO** | D1 low, D2 win, D3 fast, D4 clean |
| dashboard (low-motion) | **GO** | D1 low, D2 win |
| infinite-scroll (moderate) | **GO / HYBRID** | D1, D2, D5 |
| interactive / CJK-IME | **GO** if echo correct | D6 |
| heavy-app (very-heavy framework) | **HYBRID / NO-GO** | D1, D3 snapshot weight, D5, D7 |
| mutation-storm | **NO-GO** (loss end) | D1, D2, D5 |
| canvas | **NO-GO → pixel-fallback** | D9 |
| video | **NO-GO → pixel-fallback** | D9 |
| anti-instrument (adversarial) | robustness probe | D8 |

A measured result that MATCHES this shape confirms the research's **HYBRID-ONLY**
directional verdict. A result where the document-end classes FAIL their GO band,
or the P2 storm grows monotonically on a class we want, pushes the aggregate
toward **NO-GO**. A result where even the storm/heavy classes stay steady and
cheap would push toward a broader **GO** (not expected).
