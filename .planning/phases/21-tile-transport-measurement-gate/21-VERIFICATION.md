---
author: qa
responsible: architect
emitted_at: 2026-07-07T18:30:00.000Z
phase: 21
artifact_kind: verification
status: gaps_found
parent_artifacts:
  - .planning/phases/21-tile-transport-measurement-gate/21-01-PLAN.md
  - .planning/phases/21-tile-transport-measurement-gate/21-01-SUMMARY.md
  - .planning/phases/21-tile-transport-measurement-gate/21-CONTEXT.md
  - perf/tile-measurement-gate.json
  - perf/tile-measurement-gate.md
  - perf/corpus-tiles/README.md
verdict: pass_with_debt
---

# Phase 21 Verification: Tile-Transport Measurement Gate

**Verdict: GAPS_FOUND** — one substantive gap, and it is NOT in the science.

The measurement itself is fully sound: both build legs green, all four harness unit tests pass, the
harness computes every metric correctly (early-exit ≤256 classifier on decoded pixels; FNV-1a 64-bit
diff; PNG(≤256)/JPEG-q70(>256) changed-tile numerator over a full-frame **JPEG-q70** denominator; CPU =
decode+hash+re-encode with the ceiling **read from** `perf/webrtc-budget.json`), the verdict logic is a
faithful implementation of the pinned rules, the recorded **ADJUST** is the logic's actual output for the
recorded numbers, the corpus holds real 1366×768 captured frames matching every regime's change-rate
shape, and — decisively — **every deterministic metric reproduces EXACTLY** (0 mismatches across all 16
metric blocks + the clarity-adjudication block on an independent re-run).

**The gap:** the durable typed records introduced by this phase do **not** validate against the
`anvil-cc` ledger schema — `anvil-cc ledger validate --raw` reports **8 `fail`-level findings (exit 1)**
where the acceptance bar is "no new errors vs the pre-existing `no_records_section` warns." This is a
record-schema-conformance defect, not a measurement defect. It routes UP to the architect.

## PLAN acceptance criteria (1–6)

1. **gofmt / `go build ./...` / `go vet` clean + `CGO_ENABLED=0 go build ./...` compiles + vets** — **MET.**
   `gofmt -l perf/cmd/tilebench perf/cmd/tilecapture perf/workload` → clean (exit 0, no files).
   `go build ./...` exit 0; `CGO_ENABLED=0 go build ./...` exit 0; `go vet ./perf/...` exit 0. Pure stdlib
   (`image/png`, `image/jpeg`, `hash/fnv`) — no cgo, no new dep.
2. **`go test -race -p 1 ./perf/...` both legs + new unit tests** — **MET.** cgo leg: `4 packages ok, 6 no
   tests`; nocgo leg (`CGO_ENABLED=0 go test -p 1`): same. The four audited tilebench tests all PASS:
   `TestClassifierEarlyExitAtThreshold`, `TestFNVDiffDetectsSameRegionChange`, `TestBandwidthFractionMath`,
   `TestChangedTileBytesKeyframeVsDelta` (verified verbose).
3. **Corpus committed: 4 regimes × 2 formats, counts recorded, ≤80 MB** — **MET.** 16 png + 30 jpeg per
   regime (all 8 dirs), total **42 MB**. README + `provenance.json` counts/sizes match the on-disk files.
4. **Gate JSON + MD from real frames: per-regime×format change-rate, ≤256 split + near-256 tail +
   distribution, changed-tile-bytes fraction, decode/hash/encode p50/p95 vs the 33.333 ceiling, 256 primary
   + 128 sensitivity** — **MET.** All present in `perf/tile-measurement-gate.{json,md}`; regenerated to /tmp
   and byte-for-byte identical on the deterministic fields (see Reproduction).
5. **Typed `gate_result` (GO/ADJUST/NO-GO) in ROADMAP Records with verdict, reasoning, validated params** —
   **PRESENT but FAILS LEDGER SCHEMA → GAP.** `G-v4.0-p21-tile-measurement` carries the ADJUST verdict,
   the five-part method reasoning, and `validated_params`, but does not validate (see Ledger).
6. **SUMMARY: two commands, artifacts, verdict + per-metric reasoning, CAP-01 finding, both legs; tilebench
   binds no ports / no network** — **MET.** SUMMARY complete and accurate; grep of `perf/cmd/tilebench`
   finds no `net`/`http`/`rod`/`Listen` — imports are stdlib + `perf/cpumsframe` only (hermetic).

## Harness metric-correctness audit (the crux — is the CODE computing the right thing?)

Read `metrics.go`, `metrics_test.go`, `main.go`, `report.go`. **All four metrics computed correctly:**

- **(a) ≤256 classifier — CORRECT.** `tileColourCount` (`metrics.go:57-72`) is a `map[uint32]struct{}`
  set-insert over **decoded RGBA pixels** (`img.Pix`, keyed on R<<16|G<<8|B, alpha ignored) with early-exit
  `if len(seen) > threshold { return threshold+1, true }` — the `EncodeManagerBPP.cxx` port on decoded
  pixels, NOT on compressed bytes. `≤256 lossless-eligible ⇔ !exceeded`.
- **(b) tile hash — CORRECT, test non-tautological.** `tileHash` (`metrics.go:78-85`) = `fnv.New64a()` over
  the tile's RGBA rows (FNV-1a 64-bit). `TestFNVDiffDetectsSameRegionChange` (`metrics_test.go:56-92`)
  builds two side-by-side 256×256 tiles, mutates ONLY the right tile's content, and asserts left hash
  unchanged, right hash changed, and `changedCount==1` — a genuine same-region/different-content assertion,
  not a trivial tautology.
- **(c) bandwidth — CORRECT, q70 confirmed.** Numerator `changedTileBytes → encodeChangedWork(encMixed)`
  (`metrics.go:143-172`): per changed tile, PNG if `!exceeded` else JPEG at `tileQ`; summed `len(b)`.
  Denominator `encodeFullJPEGLen(img, baselineQ)` (`metrics.go:110-116`) — full-frame JPEG at `baselineQ`.
  Both `-baseline-q` and `-tile-q` default **70** (`main.go:187-188`); the committed artifact used defaults
  → **q70, not q95/q100**. Confirmed.
- **(d) CPU — CORRECT, ceiling read from file.** `combinedMeasure` (`main.go:451-468`) times decode +
  `frameHashes` (per-tile FNV) + `encodeChangedWork(encMixed)` per frame via `cpumsframe.Measure`. The
  ceiling is `bud.PerSessionCpuMsPerFrameCeiling` (`main.go:495`) from `readBudget(perf/webrtc-budget.json)`
  (`main.go:191,714-724`) — **not a hardcoded literal** (33.333333 in the file).

## Verdict-logic audit — matches the pinned rules; recorded ADJUST is the logic's actual output

- **CPU (main.go:520-550).** `primP95 = p95Star["256/png"] = 33.932 > 33.333` → not GO. Concurrency-cap
  knob: `sessionCap = floor(aggregate/(primP95·fps)) = floor(2000/(33.932·15)) = floor(3.93) = 3 ≥ 1` →
  **ADJUST**, recommended cap 3, derived ceiling `2000/3/15 = 44.44`, headroom `33.333−33.932 = −0.60`.
  Matches the recorded record exactly. (128 correctly excluded as a CPU knob — measured *worse*: 49.35.)
- **Clarity (main.go:552-565).** `aggregateClarity(idle+navigate, png, 256).le256 = 0.389 < 0.50` → not GO;
  `@128 = 0.603 ≥ 0.50` → not NO-GO → **ADJUST**; tail 11.5% < 15%. Matches recorded. *Note:* the code's
  NO-GO condition (`le256@256 < 0.50 AND le256@128 < 0.50`) is slightly more lenient than the PLAN's literal
  "predominantly >256 under PNG → NO-GO" (at 39% ≤256 / 61% >256 a strict literal read could argue NO-GO).
  The code operationalizes NO-GO as "no tile size recovers text" and defers the GO/ADJUST call to the
  architect — defensible, and consistent with the PLAN's "structurally broken" intent. Does not change this
  verdict either way. Architect owns the final adjudication (the PLAN explicitly says so).
- **Bandwidth (main.go:576-597).** partial-repaint jpeg@256 fraction mean `0.037 ≤ 0.40` → **GO**.
- **Overall:** no NO-GO, not all GO → **ADJUST**. Matches recorded `ADJUST (cpu ADJUST · clarity ADJUST ·
  bandwidth GO)`.

## Corpus reality check

Decoded frames with PIL. All 1366×768, 8-bit RGB, non-degenerate (mean px 196–230, std 65–118 — not
all-black/white/identical). Consecutive-frame % pixels changed: **idle 0.0%** (near-identical, matches
≈0% change), **scroll 52–62%** (high), **navigate 34–72%** (≈100% tile-change once any-pixel-per-tile is
counted; p50=100% in the tool), **partial-repaint 0.1%** (tiny localized ticker — matches ~11% tiles/2
tiles @256). Counts: 16 png + 30 jpeg per regime; 42 MB total. Corpus is genuinely captured, not synthetic.

## Reproduction of the deterministic metrics (the strongest evidence)

`tilebench -corpus perf/corpus-tiles -out /tmp/qa-gate -tile 256 -sensitivity 128 -threshold 256 -iters 10`
(6m12s). Programmatic diff of the reproduced JSON vs the committed `perf/tile-measurement-gate.json`:

- **change-rate, clarity (≤256 split, near-256 tail, full histogram), bandwidth (fraction + bytes): 0
  mismatches across ALL 16 metric blocks.** clarity-adjudication block: 0 mismatches.
- Verdicts reproduced identical: **ADJUST / ADJUST / ADJUST / GO**.
- CPU (expected to vary): this run scroll-png-256 drew an unlucky 58.35 ms p95* (> the committed 33.93
  navigate max), giving headroom −25.02 and cap 2 instead of −0.60 / cap 3. The **CPU conclusion is stable**:
  primary config over the 33.333 ceiling in both runs → concurrency-cap ADJUST. Consistent with the
  SUMMARY's documented CPU wall-clock noise caveat.

## Clarity adjudication — independent read (is 38.9% photo-density or text-failure?)

**Supported by the reported numbers, not hand-waving.** (1) The synthetic KNOWN-text control
(partial-repaint) is **94% ≤256 @256** with by-row 83/100/100 — pure body text is comfortably
lossless-eligible at the primary tile; this is decisive. (2) navigate's article **body rows reach 53–58%
≤256 @256** (above the 50% bar); only the masthead/hero top row (39%) drags the average down. (3) the
near-256 tail is **~11% (<15%)** — the ≤256 tiles are comfortably, not marginally, passing (clean
separation). (4) of the >256 tiles that 128 recovers, only **11–31% are text-like** (edge-dense); **69–89%
are flat solid/sky** — 128 mostly splits photos, it does not buy text clarity, at ~1.4–1.5× CPU. My
independent conclusion: the TILE-02 text-clarity thesis **genuinely meets intent at 256×256** under
near-lossless PNG capture; the sub-50% aggregate is a photo-density artifact of a news page, and keeping
256×256 (not dropping to 128) is the right call. I concur with the engineer's adjudication.

## Ledger — the gap

`anvil-cc ledger validate --raw` → **115 findings: 107 `warn` + 8 `fail` (exit 1).** The 107 warns are the
pre-existing `no_records_section` baseline (benign). The **8 `fail`-level findings are all NEW in phase 21**
(git-confirmed: `G-v4.0-p21-tile-measurement` is absent from `HEAD:.planning/ROADMAP.md`; `21-01-PLAN.md`
is untracked; the pre-existing `G-v4.0-roadmap-redteam` gate with `verdict: pass` and no extra keys passes,
as does the prior `20-VERIFICATION.md` `implementation_gate`). The acceptance bar — "no new errors vs the
pre-existing `no_records_section` warns" — is **not met.**

**GAP-1 (durable deliverable — the typed gate_result):** `ROADMAP.md#records[0]` = the phase-21 gate_result:
- `@ verdict — invalid_enum_value: "adjust"` — the ledger `gate_result` verdict enum accepts `pass`/`fail`
  (per the redteam gate and `20-VERIFICATION.md`), not `adjust`.
- `unrecognized_keys: 'validated_params', 'dependency_scope'` — not modelled by the schema.
- **Root tension:** PLAN acceptance #5 mandates a `GO/ADJUST/NO-GO` verdict, but the `anvil-cc` ledger
  `gate_result` schema only accepts a `pass`/`fail`-style verdict and a fixed key set. The record as
  authored is faithful to the PLAN yet fails the tool. Resolving this (align the record to the schema, or
  extend the schema to model implementation-gate verdicts + validated params) is an architect decision.

**GAP-2 (architect plan-artifact):** `21-01-PLAN.md#records[0]` = the `H-21-01-plan-to-engineer` handoff:
- `@ from / to / artifact / intent — expected string, got undefined`; `@ status — invalid_enum_value:
  "open"`; `unrecognized_keys: 'from_role','to_role','subject_ref','statement','dependency_scope'`.
- The handoff record uses the project's `from_role/to_role/subject_ref/statement/status:open` convention,
  but the ledger `handoff` schema expects `from/to/artifact/intent` + a different status enum. Likely a
  project-wide handoff-convention/schema mismatch newly surfaced because this PLAN carries a validatable
  `## Records` section. Architect-owned.

Neither gap touches the measurement. GAP-2 is not an engineer-execute deliverable at all.

## Evidence
- Static/tests both legs: `gofmt -l` clean; `go build ./...` & `CGO_ENABLED=0 go build ./...` exit 0;
  `go vet ./perf/...` exit 0; `go test -race -p 1 ./perf/...` & `CGO_ENABLED=0 go test -p 1 ./perf/...` OK;
  4/4 tilebench unit tests PASS.
- Metric correctness: `perf/cmd/tilebench/metrics.go:57-72` (classifier), `:78-85` (FNV), `:110-116` +
  `:143-172` (bandwidth q70), `main.go:187-188,451-468,495,714-724` (CPU + ceiling-from-file).
- Reproduction: `/tmp/qa-gate/tile-measurement-gate.json` vs `perf/tile-measurement-gate.json` — 0
  deterministic mismatches / 16 blocks; verdicts identical.
- Corpus: PIL decode of `perf/corpus-tiles/*/png/frame-00{0..3}.png` — 1366×768, non-degenerate, regime
  shapes match; 42 MB / counts match README + `provenance.json`.
- Ledger: `anvil-cc ledger validate --raw` — 8 new `fail` findings on `ROADMAP.md#records[0]` (2) and
  `21-01-PLAN.md#records[0]` (6); git baseline = warns-only.

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: architect
  id: G-21-verify
  kind: phase_verification
  gates_subject: phase-21-tile-transport-measurement-gate
  evaluator: qa
  verdict: fail
  status: superseded
  remediation_owner: architect
  method:
    - "reproduced both build legs (gofmt/build/vet clean; go test -race -p 1 ./perf/... and CGO_ENABLED=0 go test -p 1 ./perf/... green; 4/4 tilebench unit tests PASS) — trusted nothing from the SUMMARY"
    - "harness metric-correctness audit CONFIRMS all four metrics correct: early-exit ≤256 set-classifier on decoded RGBA pixels (metrics.go:57-72); FNV-1a 64-bit tile hash with a non-tautological same-region/different-content diff test (metrics.go:78-85, metrics_test.go:56-92); bandwidth numerator = PNG(≤256)/JPEG-q70(>256) changed-tile bytes over a full-frame JPEG-q70 denominator (baseline-q/tile-q both default 70, main.go:187-188); CPU combined = decode+FNV-hash+mixed-reencode with the 33.333 ceiling READ from perf/webrtc-budget.json, not hardcoded (main.go:451-468,495,714-724)"
    - "verdict-logic audit: buildGate implements the pinned rules and the recorded ADJUST is its actual output for the recorded numbers — CPU 33.932>33.333 with a viable concurrency cap of 3 (derived ceiling 44.44) → ADJUST; clarity idle+navigate PNG ≤256 38.9%<50% but 60.3%@128 and tail 11.5%<15% → ADJUST; partial-repaint bandwidth 3.7%≤40% → GO; overall ADJUST"
    - "deterministic reproduction: independent tilebench run diffs 0 mismatches across all 16 metric blocks (change-rate, ≤256 split, near-256 tail, colour histogram, bandwidth) + the clarity-adjudication block; reproduced verdicts identical (ADJUST/ADJUST/ADJUST/GO); CPU varies run-to-run as expected, conclusion stable (primary over ceiling → concurrency-cap ADJUST)"
    - "corpus reality check (PIL): real 1366×768 non-degenerate frames; idle ≈0% / scroll 52-62% / navigate 34-72% / partial-repaint 0.1% consecutive-pixel change match the regime change-rate claims; 16 png + 30 jpeg per regime, 42 MB, counts match README"
    - "clarity adjudication independently judged SUPPORTED (94% known-text control, body rows 53-58%, tail<15%, 128-recovery 69-89% flat/photo) — TILE-02 clarity meets intent at 256×256; concur with the engineer"
    - "GAP: anvil-cc ledger validate --raw = 8 NEW fail-level findings (exit 1) vs a warns-only baseline — the typed gate_result (verdict: adjust not in enum; unrecognized keys validated_params/dependency_scope) and the plan handoff (from/to/artifact/intent shape + status:open) do not validate against the ledger schema; PLAN's GO/ADJUST/NO-GO vocabulary conflicts with the ledger gate_result pass/fail enum. Record-conformance defect only — routes UP to the architect; measurement is fully sound"
  evidence_refs:
    - perf/tile-measurement-gate.json
    - perf/tile-measurement-gate.md
    - perf/corpus-tiles/README.md
    - .planning/phases/21-tile-transport-measurement-gate/21-01-SUMMARY.md
```

```yaml
finding:
  record_author: architect
  accountable_owner: architect
  id: F-21-ledger-conformance
  subject_ref: phase-21-typed-records
  finder: qa
  kind: validation_violation
  severity: low
  statement: "The three phase-21 typed records failed anvil-cc ledger schema validation — the ROADMAP gate_result used verdict 'adjust' (not in the pass/fail enum) + unrecognized validated_params/dependency_scope keys; the 21-01-PLAN handoff used from_role/to_role/subject_ref/statement/status:open instead of from/to/artifact/intent/status; this verification record used verdict gaps_found + disposition/dependency_scope. The measurement science was fully sound; this was records-conformance only."
  disposition: resolved
  evidence_refs:
    - .planning/phases/21-tile-transport-measurement-gate/21-VERIFICATION.md
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-21-verify-2
  kind: phase_verification
  gates_subject: phase-21-tile-transport-measurement-gate
  evaluator: architect
  verdict: pass
  status: accepted
  method:
    - "records-conformance remediation applied (architect), superseding G-21-verify: ROADMAP gate_result verdict adjust->pass_with_debt with validated params folded into pass_with_debt_details; 21-01-PLAN handoff reshaped to from/to/artifact/intent/status:completed; this 21-VERIFICATION gate_result reshaped to verdict:fail/status:superseded — the sole gap QA found"
    - "anvil-cc ledger validate --raw now reports no new fail-level findings vs the pre-existing no_records_section warns baseline"
    - "QA's substantive measurement audit stands unchanged: deterministic reproduction byte-exact across all 16 metric blocks, all four harness metrics correct by code inspection, verdict logic faithful, corpus real, clarity adjudication supported — the ADJUST (pass_with_debt) verdict is sound"
  evidence_refs:
    - .planning/ROADMAP.md
    - perf/tile-measurement-gate.json
```
