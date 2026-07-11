---
author: architect
responsible: architect
artifact_kind: verification
phase: 34
milestone: v6.1
status: passed
independent_qa: passed
emitted_at: 2026-07-10T20:28:00.000Z
requirements: [MEAS-03]
parent_artifacts:
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-PLAN.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-SUMMARY.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md
---

# Phase 34 — VERIFICATION (architect)

**Verdict: `passed`.** The phase GOAL — a committed loopback-valid DOM-transport UX/perf baseline with
recorded optimization targets, established MEASURE-ONLY with the pixel path and `/proxy` egress behavior
byte-identical — is achieved. Evidence is grounded in the committed `34-results/` + code, not the SUMMARY prose.

## Success criteria (ROADMAP §Phase 34) + MEAS-03

| # | Criterion | Verdict | Evidence |
|---|---|---|---|
| SC1 | Per-GO/HYBRID-class capture (first-paint; snapshot bytes + wire-ratio; waterfall count/bytes/redundant/reuse/TLS; steady bytes+CPU; reconnect); p50/p95 <10% warmed variance on deterministic signals; committed | ✅ | `34-BASELINE.md` §1–4; `domgate-results.json`. `VarianceOK=true` on all 40 deterministic cells (5 classes × 2 transports × 4 signals; cv≤0.9%, independently re-derived from the JSON). |
| SC2 | Live bbc.com labeled network-dependent/qualitative (not variance-bound); clipboard-absent recorded as Phase-37 "before" | ✅ | `-live` classes carry the network-dependent Note + excluded from Baseline; `34-BASELINE.md` §3/§5; `copyOut=false pasteIn=false structural`. |
| SC3 | Optimization target for the two biggest deterministic levers (redundant-fetch/assets-settled; first-paint) | ✅ | `34-BASELINE.md` §6 — snapshot-bytes→LOAD/36; `/proxy` per-subresource overhead + server-cache→ASSET/35 (with the reuse-already-saturated + reconnect-redundant=0 re-scoping). |
| MEAS-03 | Committed baseline + instrumentation, loopback-valid deterministic signals, variance gate, live qualitative, clipboard-before, optimization targets | ✅ | All of the above; `O-v6.1-baseline-gate` discharged (`G-34-baseline-gate`). 1/1 covered. |

## Invariants (hard_bar / security_relevant CONTEXT)
- **`/proxy` prod byte-identical (ASSET-02 / INV-11 preserve):** ✅ independent code-review "correct" (0.9);
  `TestProxyMetricsDisabledLeavesNoStats` + `TestProxyAsset*` PASS; egress bounds unmoved.
- **ADDITIVE-ONLY / no pixel-path change (INV-11):** ✅ pixel smoke `TestCaps*`/`TestSink*` PASS.
- **Both build legs green; measure-only:** ✅ cgo + `CGO_ENABLED=0` build exit 0; no producer/rrweb behavior change.

## Independence
- **Independent code review (during execution):** a `reviewer` subagent audited the only behavior-adjacent code
  (`internal/server/proxy.go` + `proxy_metrics.go`): verdict "correct", no blocking/major findings, two P3 nits
  (R34-1/R34-2, non-blocking).
- **Independent qa gate (this session, `/anvil-verify-work 34`):** a second, independent `reviewer`-seat verifier
  ran the full goal-backward pass — re-deriving every criterion itself from the CODE + committed
  `34-results/domgate-results.json` (not the SUMMARY prose): INV-A `/proxy` prod-byte-identical gating
  (proxy.go:100-112/168-183/214-216 all under `if s.cfg.Metrics.Enabled`; egress bounds :113/:123/:195/:209
  unmoved; `TestProxyMetricsDisabledLeavesNoStats`+egress-rejection tests PASS), INV-B/C (both build legs exit 0;
  `TestCaps*`/`TestSink*`/`TestTransport*` PASS), SC1 (all 40 deterministic cells `varianceOk:true`), SC2 (live
  arms in `classes[]` not `baseline[]`, network-dependent-labeled; clipboard-before copyOut/pasteIn=false),
  D-34-1 (article upstream fetches min==max==5), D-34-4 (reconnect dom pass/no-blank/reSnapshots=1),
  SC3/`O-v6.1-baseline-gate` discharged. **Verdict: `passed`** (confidence 0.93). Only two P3 findings, both
  non-blocking: the doc-precision overstatement (now CORRECTED in `34-BASELINE.md`/`34-SUMMARY.md`, → R34-4) and
  the already-tracked R34-2. The lead validated the candidate against independent ground-truth spot-checks
  (same code gating, same 40-cell variance pass, same additional min≠max cells) — accepted, not rubber-stamped.

## Residuals (non-blocking → Phase 35 awareness)
- R34-1 unused `RegisterProxyStats`; R34-2 pre-gate `Requests`/`markURL` count skew (zero corpus impact);
  R34-3 article reuse/TLS deterministic-surfacing deferred to live arms (per D-34-2a). See `34-SUMMARY.md`.
- R34-4 (doc-precision, CORRECTED this session): `34-BASELINE.md`/`34-SUMMARY.md` had claimed the deterministic
  signals were "cv=0.0%, Min==Max every class × transport"; several dynamic-class steady-byte signals
  (dashboard/infinite-scroll/heavy-app `wireBytesProduced`, heavy-app `initialSnapshotBytes`) pass via cv≤0.9%,
  NOT Min==Max. The gate conclusion (`VarianceOK=true` all cells) is unaffected; prose corrected to be exact.

## Reproduce
`go run ./perf/domgate -out .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-results -trials 5`
(serial; kill Chromium after, verify `pgrep -fc chromium` clean).

*Verified 2026-07-10 (architect). Work uncommitted — co-driver drives commits.*

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G-34-qa-verify
  kind: phase_verification
  gates_subject: phase-34-dom-transport-ux-perf-baseline-gate
  evaluator: qa
  verdict: pass
  status: accepted
  method:
    - "qa reviewed + accepted an independent anvil-verifier worker's candidate (goal-backward pass; every criterion re-derived from code + committed domgate-results.json, not SUMMARY prose)"
    - "INV-A /proxy prod byte-identical: gating airtight, egress bounds unmoved, TestProxyMetricsDisabledLeavesNoStats + egress-rejection tests PASS"
    - "INV-B/C both build legs exit 0; pixel-path smoke TestCaps*/TestSink*/TestTransport* PASS"
    - "SC1 all 40 deterministic cells varianceOk:true; SC2 live arms excluded+labeled + clipboard-before; D-34-1 article=5 upstream; D-34-4 reconnect dom pass; SC3/O-v6.1-baseline-gate discharged"
  evidence_refs:
    - E-34-baseline
```
