---
author: qa
responsible: qa
emitted_at: 2026-07-11T13:15:00.000Z
phase: 43
artifact_kind: verification
milestone: v7.0
phase_type: graduation
hard_bar: true
security_relevant: true
gates_milestone_close: true
status: complete
verdict: passed
parent_artifacts:
  - .planning/phases/43-merge-graduation/43-CONTEXT.md
  - .planning/phases/43-merge-graduation/43-PLAN.md
  - .planning/phases/43-merge-graduation/43-SUMMARY.md
  - .planning/phases/43-merge-graduation/43-MERGE-RECIPE.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
---

# Phase 43 — VERIFICATION (INDEPENDENT qa gate, MERGE-01 graduation-prep)

Independent, fresh-context adversarial verification of the Phase-43 graduation-prep span (I did NOT build it).
Scope: confirm the framing reconciliation is truly NON-behavioral, both legs stay GREEN, INV-11 holds, the
graduation docs are accurate (not aspirational), and the co-driver merge recipe is correct. READ-ONLY on
source; the `git merge` is NOT executed (co-driver-gated). Ground truth: `main=590be32`, `HEAD=354f089`,
`merge-base=72ac7cb` — reconfirmed live, matches the recipe.

> **Note on the diff surface.** The ENTIRE DOM tier (phases 32–43) is uncommitted vs the phase-31 committed
> tip (`354f089`), so `git diff HEAD` shows the whole graduation delta (30 files, +2547/−662), not just
> Phase 43. Phases 34–42 each carried their own qa gate; this gate verifies **Phase 43's** claims: the
> comment/doc framing is non-behavioral, the measurement plumbing is intact (not deleted), and the tree is
> still green + INV-11-clean + merge-ready.

## 1. Framing is NON-behavioral — CONFIRMED (comment-only + one behavior-neutral flag string)

**Character of the Phase-43 edits (git diff spot-check):**
- `internal/dom/dom.go` package header: `"Phase-31 (v6.0) EXPERIMENTAL, THROWAWAY … exists ONLY to MEASURE …
  not to ship … whole spike branch is dropped"` → `"DOM-transport producer … GRADUATED to main in v7.0 as a
  shipped, OPT-IN coexisting transport … fails safe to pixels … pixel path byte-for-byte identical (INV-11)."`
  REL-01 `"measured question whether that is sufficient / REL-02 required"` → `"REL-01 proved sufficient …
  REL-02 was evaluated and NOT needed."` COMMENT-ONLY.
- `Stats` / `statsRegistry` / `DriftCheck` comments reconciled to `"shipped diagnostics (retained per
  D-43-plumbing-retain)"` / `"PRODUCTION"`. COMMENT-ONLY.
- `internal/dom/bootstrap.go` (`throwaway-measurement design choices` → `design choices … DOM tier`),
  `internal/server/routes.go` (`EXPERIMENTAL Phase-31 … keep the spike self-contained` → `opt-in … DOM tier`),
  `internal/config/config.go` DOM comments (`EXPERIMENTAL Phase-31 … THROWAWAY spike knob` → `opt-in DOM
  transport, shipped v7.0`). COMMENT-ONLY.
- The ONE non-comment Go edit attributable to the framing: the `--transport dom` flag-help STRING
  (`config.go:473`) — now `"dom = opt-in DOM transport, graduated v7.0; auto-falls back to pixels …; known
  gaps: docs/ARCHITECTURE.md \"DOM Transport\""`. A `flag.String` help string: no signature/logic/control-flow
  change, behavior-neutral.

**No logic/signature/control-flow change; NO plumbing deletion — CONFIRMED.** All measurement plumbing is
present and intact:
- `type Stats` (`dom.go:108`), `statsRegistry` (`dom.go:492`), `func RegisterStats` (`dom.go:495`),
  `func StatsFor` (`dom.go:498`), `func DriftCheck` (`dom.go:468`), `perf/domgate` (retained, builds/tests).
- `DriftCheck` is genuinely PRODUCTION (justifies retain): called at `internal/dom/detect.go:193` inside
  `ClassifyNoGo` (the Phase-39 hybrid NO-GO node-count divergence signal). `D-43-plumbing-retain` is sound.

**Definitive non-behavioral proof:** both legs GREEN + pixel smoke byte-identity PASS both legs (§2) — a
comment/help-string edit cannot alter behavior, and the code is the prior-gate-verified code.

### F-QA-43-1 (reported caveat — CONFIRMED, non-blocking)
`internal/dom/dom.go:271` still logs `"dom transport producer started (EXPERIMENTAL spike)"`. Verified this is
the **ONLY runtime-string** `EXPERIMENTAL` residual tree-wide (a package-wide sweep of `EXPERIMENTAL /
THROWAWAY / spike / not to ship / measured question` across `internal;cmd;web;perf` found no other RUNTIME
string — every other hit is either an unrelated word-sense of "spike" (transient/apply-error/area spikes), a
genuinely-throwaway Phase-21 tile perf harness (accurately labelled), or a comment/doc). It is a log message
(observable output), deliberately left OUTSIDE the "comments/docs/flag-help, no behavior change" contract.
Non-functional; a cheap co-driver reframe if wanted. Matches the SUMMARY's declared residual (line moved
266→271 under the other edits).

### F-QA-43-2 (NEW — non-blocking stale-framing residuals outside the sanctioned F5 file-set; route UP)
The F5 sweep enumerated a specific file-set; a few DOM-tier self-doc residuals with the old throwaway framing
were **not** swept. All are comment/doc-only (ZERO behavior impact), but they WILL reach `main` via the merge
and are now factually stale:
- `web/vendor/rrweb/PROVENANCE.md` (pre-existing, phase-31): *"THROWAWAY spike vendor … these bundles never
  reach `main`."* Directly contradicts the graduation (the bundles DO graduate). Most notable of the set.
- `perf/domgate/measure.go:20` (modified this branch): *"THROWAWAY-gate server config"* — a comment in the
  RETAINED harness (only `perf/domgate/main.go` was swept, not `measure.go`).
- `perf/domgate/uatspa/main.go:1`: *"throwaway UAT fixture for the v6.0 DOM-transport POC."*
- `internal/server/clipboard_dom_test.go:62`: test comment *"EXPERIMENTAL DOM transport under test."*

Disposition: **non-blocking** — none is a behavior change, a runtime string, a broken leg, or a recipe error;
each is a one-line doc/comment cleanup. Recorded for the co-driver, same class as F-QA-43-1. Does not fail the
gate. (Also pre-existing, out-of-scope: `gofmt -l` flags `internal/browser/dialogs_test.go` +
`internal/session/clipboard_norm_test.go`, both UNCHANGED vs HEAD; `gofmt` is clean on every touched `.go`
file.)

## 2. Both legs GREEN — CONFIRMED

Re-run fresh this gate (`-count=1`, browser SERIAL, `-p 1` never dropped):

| leg | command | result |
|-----|---------|--------|
| cgo | `go test -race -p 1 -count=1 ./...` | **all `ok`, EXIT 0** (`internal/server` 182.7s, `internal/tile` 73.4s, `internal/session` 62.6s) |
| nocgo | `CGO_ENABLED=0 go test -p 1 -count=1 ./...` | **all `ok`, EXIT 0** (`internal/server` 176.5s) |
| pixel smoke (cgo) | `-run '^TestTileBrowserPixelCorrectVsWSBinary$' ./internal/server` | **PASS (1.76s)** |
| pixel smoke (nocgo) | `CGO_ENABLED=0 … same` | **PASS (1.47s)** |

- `go vet ./...` (cgo) + `CGO_ENABLED=0 go vet ./...` — both clean (exit 0).
- `gofmt -l` clean on all touched `.go` files; `node --check web/client.js web/dom-client.js` OK.
- `pgrep -fc chromium` == **0** verified before + after EVERY browser run (pre-cgo, post-cgo, pre-nocgo,
  post-nocgo, pre-smoke, post-smoke). No orphaned Chromium.

## 3. INV-11 held (pixel path byte-for-byte identical) — CONFIRMED

- **Structural:** the pixel producer/encoder packages `internal/stream/*` and `internal/tile/*` are **ABSENT
  from the diff entirely** — the core pixel transport is untouched. The only pixel-ADJACENT code edits
  tree-wide are the two sanctioned earlier-phase fixes:
  - `internal/browser/hijack.go` — F-39 (v7.0) nil-URL guard in the shared request-guard; explicitly
    "no behavior change on the non-nil path" (a nil deref would panic the hijack goroutine for ANY transport).
  - `cmd/ssbp/main.go` — FIX-01 (D6.0-4) `mgr.CloseAll()` before `Shutdown` (session-lifecycle, not pixel
    rendering; unit + real-Chromium process-reap tests present).
- `internal/server/websocket.go` changes are all DOM-branch/hybrid-fallback ADDITIVE code (DomDeflate
  negotiation, `dom.FellBackToPixel` reconnect, `resnapshotLimiter`, `dom_resnapshot` handler), every one
  gated on `Transport=="dom"` or a dom-specific message — the native ws-binary/tile branch is unchanged.
  `caps.Dom = (Transport=="dom" && sess.Page!=nil)` (`websocket.go:138`): opt-in only.
- **Empirical:** `TestTileBrowserPixelCorrectVsWSBinary` (real-Chromium byte-identity assertion) PASS on BOTH
  legs. INV-11 holds.

## 4. Docs accuracy (`docs/ARCHITECTURE.md`) — CONFIRMED accurate, not aspirational

Spot-checked the "DOM Transport (v7.0 — graduated, opt-in coexisting transport)" section (§190+) against code:
- "SHIPPED, OPT-IN … `caps.Dom` advertised solely under `--transport dom`" ✓ `websocket.go:138`.
- "`ws-binary` remains the default" ✓ `config.go:367` `Transport: "ws-binary"` (v4.1 default).
- "pixel paths … byte-for-byte identical (INV-11) … `TestTileBrowserPixelCorrectVsWSBinary` passes on both
  legs" ✓ reproduced this gate (§2/§3).
- "fails safe to pixels on any NO-GO / mitigation failure" ✓ `hybrid_fallback.go swapDomToPixel` (:149),
  `detect.go ClassifyNoGo`.
- Known gaps stated accurately (not aspirational): closed-shadow < `blindSubtreeMargin` — `const
  blindSubtreeMargin = 40` (`detect.go:77`, used `:127`; `TestBlindSubtreeMarginHeadroom` asserts 40 <
  measured 200); peripheral cross-origin iframe; one-way DOM→pixel swap (`contentGate.rearm` nav-only);
  `F-QA-41-1` / `F-QA-42-1` labelled non-blocking QA residuals.
- Fail-safe posture STRUCTURAL (Phase 41, no new code): CSP coupled to `transport=="dom"` branch + sanitizer
  to producer + `swapDomToPixel` on over-cap (`NoGoSnapshotTooLarge`, reason `"snapshot-too-large"`,
  `dom_dos_e2e_test.go` asserts it) / NO-GO ✓. v6.1 merge-gate debts marked CLOSED — consistent with the
  shipped code.
- `--transport dom` flag help matches the graduated status + points to the ARCHITECTURE known-gaps section.

## 5. Merge-recipe correctness — RECONFIRMED read-only (NOT executed)

`git merge-tree --write-tree main HEAD` re-run live this gate:

```
$ git merge-tree --write-tree main HEAD ; echo "exit: $?"
ee7e989b1d601dd2e17ab6e037fa1f4103e24408
100644 163eff35… 1  .planning/MILESTONE-AUDIT.md   (…2, 3)
100644 1cf72156… 1  .planning/MILESTONES.md        (…2, 3)
100644 6040b9f3… 1  .planning/PROJECT.md           (…2, 3)
100644 208463cd… 1  .planning/REQUIREMENTS.md      (…2, 3)
100644 228317a3… 1  .planning/ROADMAP.md           (…2, 3)
100644 111a3951… 1  .planning/STATE.md             (…2, 3)

CONFLICT (content): Merge conflict in .planning/MILESTONE-AUDIT.md
CONFLICT (content): Merge conflict in .planning/MILESTONES.md
CONFLICT (content): Merge conflict in .planning/PROJECT.md
CONFLICT (content): Merge conflict in .planning/REQUIREMENTS.md
CONFLICT (content): Merge conflict in .planning/ROADMAP.md
CONFLICT (content): Merge conflict in .planning/STATE.md
exit: 1
```

- **EXACTLY 6 `.planning/*.md` content conflicts** (MILESTONE-AUDIT / MILESTONES / PROJECT / REQUIREMENTS /
  ROADMAP / STATE), **CODE clean** (0 code conflicts, no add/add on `docs/BACKLOG.md` or `31-*`), **exit 1 =
  NOT fast-forward**. Written-tree hash `ee7e989…` and all 18 stage-blob hashes are BYTE-IDENTICAL to
  `43-MERGE-RECIPE.md §1`.
- `main` since the fork carries only 3 `.planning/*` v6.0-close doc commits + NO code; its only non-`.planning`
  change is `docs/BACKLOG.md` (+30, one-sided → auto-merges, no 7th conflict). `git diff --name-only
  72ac7cb main | grep -v '^\.planning/'` → `docs/BACKLOG.md` only. Confirmed.
- **Take-branch resolution is correct:** the branch history is the strict superset (v6.0 close AND v6.1+v7.0),
  so `--theirs` on the 6 files is the right call.
- **Commit-scope excludes the strays — CONFIRMED:** `git add -n internal/ web/ docs/ cmd/ perf/domgate/
  .planning/` stages **94 work paths** (49 code/doc + 45 `.planning/`); the ONLY `ssbp` match is the intended
  `cmd/ssbp/main.go`. The root strays (`ssbp` binary, `domgate`, `rod-cli.yaml`, `rod/`, `log/`,
  `.smtc-cache/`) remain untracked/unstaged — structurally out of the path scope. (Count is 94 vs the recipe's
  recorded 92: the delta is the post-dry-run Phase-43 artifacts — the recipe + summary — created after the
  recipe snapshot; this VERIFICATION makes it 95. Expected drift; scope logic is sound.)

## Verdict

All five acceptance dimensions pass. The three gate-failing conditions are NOT met: the framing edits did NOT
change behavior (comment/doc + one behavior-neutral flag string; plumbing intact; both legs green + pixel smoke
byte-identical), the merge recipe is correct (merge-tree reconfirmed byte-identical, strays excluded,
take-branch right), and NEITHER leg failed. F-QA-43-1 (log string) and F-QA-43-2 (stale-framing comment/doc
residuals) are documented non-blocking follow-ups routed to the co-driver.

```yaml
gate_result:
  record_author: qa
  accountable_owner: architect
  id: G-43-verify
  kind: graduation_verification
  gates_subject: MERGE-01 (DOM tier merge-readiness + framing reconciliation + graduation docs + merge recipe)
  evaluator: qa (Phase43Verify)
  verdict: passed
  status: accepted
  method:
    - "Framing NON-behavioral: git-diff confirmed the reconciliation is comments/docs only + the one behavior-neutral --transport dom flag-help string (config.go:473). No logic/signature/control-flow change. Measurement plumbing intact — Stats/statsRegistry/RegisterStats/StatsFor (dom.go) + DriftCheck (dom.go:468, PRODUCTION via detect.go:193 ClassifyNoGo) + perf/domgate all present; D-43-plumbing-retain sound."
    - "Both legs GREEN (re-run this gate): go test -race -p 1 -count=1 ./... (cgo, all ok, exit 0) + CGO_ENABLED=0 go test -p 1 -count=1 ./... (nocgo, all ok, exit 0). Pixel smoke TestTileBrowserPixelCorrectVsWSBinary PASS both legs (cgo 1.76s / nocgo 1.47s). gofmt clean on touched files; go vet clean both legs; node --check OK; pgrep -fc chromium==0 before+after every browser run."
    - "INV-11 held: internal/stream/* + internal/tile/* absent from the diff entirely (pixel producer/encoder untouched); only sanctioned pixel-adjacent edits tree-wide are hijack.go (F-39 nil-guard, non-behavioral on happy path) + cmd/ssbp/main.go (FIX-01 CloseAll). websocket.go changes are DOM-branch-gated additive. Empirical byte-identity smoke PASS both legs."
    - "Docs accurate (not aspirational): docs/ARCHITECTURE.md DOM-Transport claims spot-checked green vs code — opt-in caps.Dom (websocket.go:138), ws-binary default (config.go:367), byte-identity, structural fail-safe (swapDomToPixel/blindSubtreeMargin=40/snapshot-too-large all grounded), the four known gaps stated. Flag help accurate."
    - "Merge recipe RECONFIRMED read-only (not executed): git merge-tree --write-tree main HEAD = tree ee7e989… + EXACTLY 6 .planning/*.md content conflicts (take-branch) + CODE clean, exit 1 (not-ff) — byte-identical to 43-MERGE-RECIPE.md §1. main carries no code since 72ac7cb (only docs/BACKLOG.md one-sided). Commit path-scope excludes all root strays (94 paths; only ssbp match is cmd/ssbp/main.go). Take-branch resolution correct (branch = strict superset)."
  findings:
    - "F-QA-43-1 (non-blocking): dom.go:271 log string '(EXPERIMENTAL spike)' — the ONLY runtime-string residual, non-functional, deliberately outside the comments/docs/flag-help contract."
    - "F-QA-43-2 (non-blocking, route UP): stale throwaway-framing comment/doc residuals outside the F5 sweep set — web/vendor/rrweb/PROVENANCE.md ('bundles never reach main', now contradicts the graduation), perf/domgate/measure.go:20 + uatspa/main.go:1 (retained-harness comments), clipboard_dom_test.go:62 (test comment). All comment/doc-only, zero behavior impact; trivial co-driver cleanup. Also pre-existing/out-of-scope: gofmt flags 2 UNCHANGED test files (dialogs_test.go, clipboard_norm_test.go)."
  evidence_refs:
    - .planning/phases/43-merge-graduation/43-MERGE-RECIPE.md
    - .planning/phases/43-merge-graduation/43-SUMMARY.md
    - docs/ARCHITECTURE.md
    - internal/dom/dom.go
    - internal/dom/detect.go
    - internal/server/websocket.go
    - internal/server/hybrid_fallback.go
    - internal/config/config.go
```

*Phase 43 graduation-prep INDEPENDENTLY VERIFIED (verdict PASSED). Framing reconciliation is non-behavioral
(comments/docs + one neutral flag string; plumbing intact), both legs GREEN, pixel smoke byte-identical both
legs, INV-11 held, docs accurate, merge recipe byte-identically reconfirmed (6 `.planning/*.md` conflicts +
code-clean, not-ff). F-QA-43-1 + F-QA-43-2 recorded non-blocking. The merge is the co-driver's button-press;
everything left UNCOMMITTED.*
