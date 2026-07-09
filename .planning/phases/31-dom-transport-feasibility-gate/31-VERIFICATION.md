---
author: architect
responsible: architect
emitted_at: 2026-07-10T04:00:00.000Z
phase: 31
artifact_kind: verification
milestone: v6.0
status: complete
verdict: passed
parent_artifacts:
  - .planning/phases/31-dom-transport-feasibility-gate/31-DECISION.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-SUMMARY.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-results/
---

# Phase 31 — VERIFICATION (of the feasibility gate)

**Verdict: `passed` — the gate deliverable is real, measurement-grounded, and honest.**

**Assurance grade (honest):** this is an **architect verification of the gate artifacts**, NOT an
independent qa pass. The Phase-31 engineer worker was **cancelled at 55 min** (duration limit) — but it had
already committed all deliverables (4 commits) before abort; only its typed-summary return was lost. Because
a cancelled worker's output warrants extra scrutiny, the load-bearing claims were independently checked
against disk truth below. An independent qa re-run is available on request before Phase 32.

## Checks performed (evidence, not claims)

| Claim | Check | Result |
|---|---|---|
| Both build legs compile (ADDITIVE-ONLY structural) | `go build ./...` + `CGO_ENABLED=0 go build ./...` on the branch | **both EXIT 0** |
| Pixel-path dispatch not regressed by the additive wiring | `go test ./internal/server -run TestCapsOnConnect\|TestSinkResolutionPerMode\|TestForcedModeWireFormat` | **ok** |
| DOM producer has a passing test; config accepts `dom` | `go test ./internal/dom ./internal/config` | **ok** |
| Rubric was PRE-REGISTERED before the run (GATE-02a) | git order: rubric `532fd8c` precedes results `541e797`; DECISION cites 01:38 rubric vs 01:54 results | **holds** |
| Measurements are real (not placeholder) | read `31-results/domgate-results.json` — real per-class/per-transport numbers; DECISION's 1.23× = dom 432ms / tile 352ms traces to the JSON | **real + traceable** |
| The slice actually reconstructs a live page | viewed `31-results/mirror-wikipedia.png` — faithfully rebuilt live Wikipedia "Cat" (logo, search, live-linked body, infobox photos via `/proxy`) | **confirmed** |
| Interaction round-trip works | `mirror-interactive.png` + DECISION `clicks 0→1` after a forwarded client click | confirmed (per artifacts) |
| Methodology honesty | SUMMARY discloses named heavy public SPAs NOT driven live (bot-gated/auth) → content-class-equivalent local fixtures; Wikipedia the one live baseline | **honestly disclosed** |

## Not independently re-run this pass (engineer's claims, trusted-but-flagged)

- The full pixel/tile **real-Chromium E2E suite** the SUMMARY names (`TestTileBrowserPixelCorrectVsWSBinary`,
  `TestBinaryFrameRoundTripViaGoClient`, …) — the SUMMARY reports them green; I re-ran the fast non-browser
  subset (above), not the full requireChromium suite. A qa re-run would close this.
- The live corpus is one real baseline (Wikipedia) + local fixtures for the heavier classes. The
  HYBRID-ONLY conclusion rests partly on fixtures standing in for real Figma/Notion/YouTube. The structural
  walls (canvas/video not DOM-serializable) are fundamental, not fixture-dependent, so the NO-GO classes are
  robust; the "heavy-framework 5.5× loss" number is fixture-suggested and would firm up on a real app.

## Gate verdict (architect, ratifying the engineer's DECISION)

`HYBRID-ONLY` stands, measurement-grounded against the pre-registered rubric:
- **GO:** static-doc, dashboard, low-motion forms (crisp selectable text; dashboard **0.06× tile bandwidth**).
- **HYBRID:** Wikipedia-style articles (3.6 MB initial snapshot), infinite-scroll (1.86× tile).
- **NO-GO → pixel-fallback:** heavy-framework churn (5.5×), mutation-storm (63% CPU, 1.35 MB/s), canvas/WebGL
  + video (structural walls).
- **REL-02 fork → REL-01-sufficient** (60 s storm STEADY, 0 drift — rrweb batches to ~60 ev/s, mailbox never
  overflows). A genuinely load-bearing finding: the feared P2 catastrophe does not occur.
- **Pixel no-regression: pass.** Spike branch-isolated; `main` untouched.

This is the co-driver gate: HYBRID-ONLY → both Phase 32 (productionize GO/HYBRID classes) and Phase 33
(pixel-fallback for the NO-GO classes) would run per the decision→phase table.
