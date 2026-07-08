---
phase: "25"
plan: "02"
author: architect
responsible: architect
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/25-measured-comparison-default-decision/25-02-PLAN.md
  - .planning/phases/25-measured-comparison-default-decision/25-CONTEXT.md
  - .planning/phases/25-measured-comparison-default-decision/25-01-SUMMARY.md
  - .planning/ROADMAP.md
subsystem: tile/comparison
tags: [PERF-06, PERF-07, comparison, default-decision]
completed: 2026-07-08
---

# Phase 25 Plan 02 — SUMMARY (Default-Transport Decision, PERF-07)

**Verdict: EXECUTE COMPLETE.** The milestone's central falsifiable claim is decided on
measured evidence: **tile is now the shipped DEFAULT transport for document content.** The
four PINNED D-05 criteria (fixed in 25-CONTEXT *before* the 25-01 numbers were read) were
applied to the committed, QA-verified baseline; all four passed; the co-driver **ratified**
the posture change (a default flip is a product decision, not flipped unilaterally); the flip
was implemented and **independently QA-verified** (both build legs + both test legs green).

## The decision (ratified 2026-07-08)

Typed record: `decision: D-v4.0-transport-default` in `.planning/ROADMAP.md` Records
(schema-valid; `anvil-cc ledger validate` clean). All four pinned criteria MET on
`perf/tile-comparison.{json,md}` (deterministic, bit-identically QA-reproduced):

| # | Pinned criterion (D-05) | Threshold | Measured | Met |
|---|---|---|---|---|
| 1 | text SSIM tile ≥ ws-binary | ε = 0 (matches-or-beats) | tile **0.99973** ≥ ws-binary 0.99788 (text-dominant partial-repaint, 94.4% ≤256-colour) | ✓ |
| 2 | partial-repaint byte win | ≥ Z = 50% | **92.3%** (tile 9.2 KB vs ws-binary 120 KB) | ✓ |
| 3 | no-freeze convergence under ≥W loss | reconciles within refresh bound | **PASS** (TestTileBrowserDropConvergence; programmatic drops) | ✓ |
| 4 | server encode+hash CPU at cap 3 | p95 ≤ 33.333 ms/frame | tile p95 max **17.82 ms** | ✓ |

**Chosen:** tile-as-default for document content; the Phase-24 adaptive detector hands
sustained video off to WebRTC/VP8; `auto`/`ws-binary`/`ws-base64` retained as the explicit
operator escape hatch.

**Honest residuals weighed by the co-driver (not hidden):** tile LOSES bytes on high-motion
(scroll +18%, navigate +27% vs ws-binary; ~2.5× vs VP8) — mitigated by the Phase-24 hand-off,
though transient scroll may not trip video-mode; server CPU is under-ceiling but not cheaper
than ws-binary. The rejected alternative (D-07 selectable non-default tier) was offered and
declined — all four pinned criteria passed, so the measure-first rule earns tile-as-default.

## Implementation (engineer, lead-reviewed)

- **Default flipped in BOTH sources:** `config.Defaults().Streaming.Transport` "auto"→"tile"
  (config.go) and shipped `configs/ssbp.yaml` `transport: "tile"`; `config.Load(nil)` == "tile".
  The `Transport` field doc comment rewritten (tile = default; auto/ws-binary/ws-base64 = the
  WS escape hatch).
- **Escape hatch intact (verified):** explicit `--transport auto|ws-binary|ws-base64`, a YAML
  `streaming.transport` override, and flag-beats-YAML all still win.
- **6 test files reconciled**, each classified + justified (no behavioral regression masked):
  - `config_test.go` `TestTransportDefaultAuto` → `TestTransportDefaultTile` — (a) default-value assertion.
  - `binary_transport_test.go`, `webrtc_signal_test.go`, `metrics_test.go`,
    `screencast_integration_test.go`, `metrics_wiring_test.go` — (b) pinned their transport
    explicitly (`ws-binary`/`auto`/`ws-base64`) to keep testing the WS/base64/binary path each
    exercises rather than riding the new tile default. `metrics_wiring` confirmed against real
    Phase-24 code (`manager.go:310-311` force-enables a live recorder on tile+WebRTC for the
    adaptive detector's RecentProducedFPS) — the pin isolates the `Metrics.Enabled` toggle, hides no bug.
- **Baseline anchor (Criterion 2):** the committed `perf/tile-comparison.{json,md}` (25-01) IS
  the fresh, deterministic tile-default measure-first baseline; a post-flip re-capture would be
  byte-identical, so no separate browser base64 capture was taken (QA judged this a sound reading
  of Criterion 2). netem/`tc` remains host-unavailable (pre-accepted, D-03).
- **Docs updated:** README (`--transport` row), `docs/DEVELOPMENT.md`, `docs/best-practices.md`,
  `docs/benches.md` — all state tile-as-default + the escape hatch + cite `perf/tile-comparison`.
- **No git commit** (co-driver drives commits); `ssbp`/`log/`/`rod-cli.yaml` untouched.

## Verification (independent QA — PASSED)

`.planning/phases/25-measured-comparison-default-decision/25-VERIFICATION.md` §"Plan 25-02"
(records G25-2/E25-4/E25-5). Re-run from disk uncached: both build+vet legs exit 0, gofmt clean;
`go test -race -p 1 -count=1 ./...` = 18 pkgs ok; `CGO_ENABLED=0 go test -p 1 -count=1 ./...` = 17
pkgs ok. Flip proven; escape hatch intact; all 6 reconciliations judged honest (no masked
regression); `anvil-cc ledger validate` exit 0 with the decision record schema-valid and its
criteria re-confirmed against `tile-comparison.json`; docs correct. **0 gate-blocking gaps.**

## Non-goals (respected)
No re-running of the 25-01 measurement; no change to tile/negotiation/Phase-24 behavior; the
invariant re-verification + leak audit is Phase 26.

*Phase: 25-measured-comparison-default-decision*
