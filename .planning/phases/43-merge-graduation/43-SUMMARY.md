---
author: engineer
responsible: engineer
emitted_at: 2026-07-11T12:30:00.000Z
phase: 43
artifact_kind: summary
milestone: v7.0
phase_type: graduation
hard_bar: true
security_relevant: true
gates_milestone_close: true
status: complete
verdict: pass
parent_artifacts:
  - .planning/phases/43-merge-graduation/43-CONTEXT.md
  - .planning/phases/43-merge-graduation/43-PLAN.md
  - .planning/phases/43-merge-graduation/43-MERGE-RECIPE.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
---

# Phase 43 — SUMMARY (Merge to `main` & Graduation, MERGE-01, closes v7.0)

Graduation-prep for the DOM transport tier. INV-09 GREEN (`G-42-verify`), so every merge-gate prerequisite is
closed. This phase delivered the merge-readiness proof + recipe + the package-wide framing reconciliation +
the graduation docs — NOT the merge itself (co-driver-gated). MERGE-01 is proven-ready; the `git merge` is the
co-driver's button-press.

## What was done

### F5 — framing reconciliation (comments/docs only; NO behavior change, NO code deletion)

Rewrote the package-wide "EXPERIMENTAL / THROWAWAY / exists ONLY to MEASURE / not to ship / dropped on NO-GO /
open measured question" self-documentation to shipped-opt-in status:
- `internal/dom/dom.go` — package header → "SHIPPED, OPT-IN (`--transport dom`)"; `Stats` + `statsRegistry`
  "throwaway … only" → shipped diagnostics (retained per `D-43-plumbing-retain`); `DriftCheck` → PRODUCTION
  (reused by the Phase-39 detector `detect.go:ClassifyNoGo`, verified); REL-01 "measured question … whether
  sufficient" → "proved sufficient (REL-02 evaluated, NOT needed)". `rewriteAssetURLs` was already
  production-framed (INV-10, Phase 41) — no change.
- `internal/config/config.go` + `internal/server/websocket.go` — all "EXPERIMENTAL Phase-31" tags →
  opt-in/graduated framing.
- Package-wide sweep: `internal/server/routes.go`, `internal/dom/bootstrap.go`, `web/client.js`,
  `web/dom-client.js`, and the retained-harness header in `perf/domgate/main.go`.
- Scope guard: the DOM-producer-start log line `"(EXPERIMENTAL spike)"` (`dom.go:266`) is a RUNTIME log
  string, outside the sanctioned comments/docs/flag-help set + the "no behavior change" constraint — left
  as-is by design (a log message is observable output, not a comment).

### F10 — docs + flag help + fail-safe

- `docs/ARCHITECTURE.md` — the DOM narrative is now "DOM Transport (v7.0 — graduated, opt-in coexisting
  transport)": status blockquote rewritten; NEW sections for the v7.0 hybrid pixel-fallback & coexistence
  (Phase 39), DoS bounds (Phase 40), the reconstruction attack-surface review & mitigations (Phase 41), and
  the INV-09 re-verify (Phase 42); a **Known gaps & fail-safe posture** section (closed-shadow <40-node
  residual, peripheral cross-origin iframe, one-way DOM→pixel swap, F-QA-41-1/F-QA-42-1) + the STRUCTURAL
  fail-safe (CSP + sanitizer always-on for a DOM session; over-cap/NO-GO → `swapDomToPixel`). The v6.1
  merge-gate debts are marked CLOSED (SEC-v6.1-1→DOS-01, SEC-v6.1-2→DOS-02, D6.0-1→HYBRID+INV-09,
  D6.0-2→INV-10).
- `--transport dom` flag help — now states the graduated v7.0 status + the auto-fallback + points to
  `docs/ARCHITECTURE.md "DOM Transport"` for the known gaps. (Behavior-neutral help-text string.)
- Fail-safe confirmed STRUCTURAL (Phase 41) — no new code needed.

### `.planning/codebase/MAP.md`

DOM tier updated to graduated/opt-in main-line; version-lineage v7.0 row added; new file rows for
`internal/dom/detect.go`, `internal/server/hybrid_fallback.go`, `internal/server/dom_resnapshot_limiter.go`,
the DOM CSP in `web/browser.html`, and producer sanitization; the merge-gate debt block rewritten to CLOSED.

### MERGE RECIPE (`43-MERGE-RECIPE.md`) — git-reconfirmed read-only, NOT executed

Exact co-driver steps: (a) commit the branch work by path scope `git add internal/ web/ docs/ cmd/
perf/domgate/ .planning/` (dry-run reconfirmed 92 work paths, strays excluded); (b) `git merge --no-ff` branch
→ `main`, resolve the 6 `.planning/*.md` conflicts TAKE-BRANCH, code auto-clean, NOT a fast-forward; (c)
post-merge both legs + pixel smoke green ON `main`. Reconfirmed via `git rev-parse`/`merge-base`/`diff`/
`merge-tree --write-tree main HEAD` — the actual output (exactly 6 `.planning/*.md` conflicts + code-clean,
exit 1 = not-ff) is embedded verbatim in the recipe. No merge/commit/push executed.

## Verification (this span)

- `gofmt -l` clean on all touched Go files; `node --check web/client.js web/dom-client.js` OK.
- `go vet ./...` (cgo) + `CGO_ENABLED=0 go vet ./...` — both clean.
- `go test -race -p 1 ./...` (cgo) → all packages `ok`, **EXIT 0** (`internal/server` 186.2s incl. browser
  E2E + pixel smoke, `internal/dom` 1.06s, `internal/config` 1.02s all re-ran from the comment edits).
- `CGO_ENABLED=0 go test -p 1 ./...` (nocgo) → all packages `ok`, **EXIT 0** (`internal/server` 176.6s).
- Pixel smoke `TestTileBrowserPixelCorrectVsWSBinary` → **PASS both legs** (cgo 1.76s, nocgo 1.43s).
- Browser runs SERIAL; `pgrep -fc chromium` == 0 after every browser run (verified before + after each leg).
- INV-11 held: NO pixel-transport production file touched — the only non-comment Go edit is the behavior-
  neutral `--transport dom` flag-help string in `config.go`; pixel path byte-identical, pixel smoke
  byte-identical PASS.

## Merge-tree reconfirmation verdict

`git merge-tree --write-tree main HEAD` → EXACTLY 6 `.planning/*.md` content conflicts
(MILESTONE-AUDIT/MILESTONES/PROJECT/REQUIREMENTS/ROADMAP/STATE), CODE clean, exit 1 (not fast-forward).
Matches `D-v7.0-merge-ground-truth` exactly → no `blocked` condition. `docs/BACKLOG.md` (main's only
non-`.planning` change) is one-sided and auto-merges (no 7th conflict); `.planning/codebase/MAP.md` +
`docs/ARCHITECTURE.md` are branch-only → clean.

## Honest caveats / residuals

- **Log string left (scope-bounded).** `dom.go:266` still logs "(EXPERIMENTAL spike)" — deliberately left
  (a runtime log line is outside the "comments/docs/flag-help, no behavior change" contract). Cheap future
  cleanup if the co-driver wants it reframed.
- **The merge is NOT executed** (co-driver-gated). The recipe is proven-ready + reconfirmed read-only; the
  post-merge on-`main` re-run is the co-driver's recipe step 2c.
- **Non-blocking QA residuals carried into the docs** (not this phase's to fix): `F-QA-41-1` (CSP-off
  baseline-toggle lock), `F-QA-42-1` (DOM-named reap test). The `D-39*` fidelity residuals are
  documented + fail-safe.
- Everything UNCOMMITTED; strays never committed/cleaned.

## Records

```yaml
decision:
  record_author: engineer
  accountable_owner: architect
  id: D-43-plumbing-retain
  kind: implementation
  statement: >
    RETAIN the DOM-tier measurement plumbing as shipped diagnostics/tooling — do NOT delete any of it as part
    of the graduation. DriftCheck (internal/dom/dom.go) is now PRODUCTION: the Phase-39 hybrid NO-GO detector
    (internal/dom/detect.go ClassifyNoGo) reuses it for the CDP DOMSnapshot node-count divergence signal.
    Stats / statsRegistry / RegisterStats / StatsFor are shipped DOM-tier diagnostics (out-of-band
    observability + the perf harness). perf/domgate is the retained, shipped DOM-transport perf harness. The
    "throwaway/EXPERIMENTAL/measure-only" self-documentation is reconciled to shipped-opt-in status
    (comments/docs/flag-help only); no behavior change, no code deletion.
  basis: >
    red-team F5 (throwaway framing is package-wide, requires a typed plumbing decision); MERGE-01; verified
    detect.go:193 calls DriftCheck inside ClassifyNoGo; both build legs green after the comment reconciliation;
    pixel smoke PASS both legs (INV-11).
  owner: architect
  status: accepted
```

```yaml
gate_result:
  record_author: engineer
  accountable_owner: architect
  id: G-43-graduation-prep
  kind: graduation_readiness
  gates_subject: MERGE-01 (DOM tier merge-readiness + framing reconciliation + docs)
  evaluator: engineer (Phase43Build)
  verdict: passed
  status: accepted
  method:
    - "F5 framing reconciled to shipped-opt-in across the DOM production tier (dom.go header + Stats/statsRegistry/DriftCheck comments; config.go/websocket.go/routes.go/bootstrap.go EXPERIMENTAL-Phase-31 tags; web/client.js + web/dom-client.js; perf/domgate/main.go retained-harness header) + REL-01 open-measured-question resolved. D-43-plumbing-retain recorded (retain, not delete)."
    - "F10 docs: docs/ARCHITECTURE.md rewritten to graduated opt-in coexisting transport + v7.0 hybrid/DoS/INV-10/INV-09 narrative + Known gaps & fail-safe posture; --transport dom flag help states graduated status + known-gaps pointer. Fail-safe confirmed STRUCTURAL (Phase 41, no new code)."
    - "MERGE-01 recipe (43-MERGE-RECIPE.md) reconfirmed read-only: git rev-parse main=590be32 / HEAD=354f089 / merge-base=72ac7cb; git merge-tree --write-tree main HEAD = EXACTLY 6 .planning/*.md content conflicts (take-branch) + CODE clean, exit 1 (not-ff); docs/BACKLOG.md one-sided auto-merge (no 7th conflict); commit scope dry-run = 92 work paths, strays excluded. Merge NOT executed (co-driver-gated)."
    - "MAP.md updated: DOM tier graduated, new files (detect.go, hybrid_fallback.go, dom_resnapshot_limiter.go, DOM CSP in browser.html, producer sanitization), merge-gate debt CLOSED."
    - "Both legs GREEN: go test -race -p 1 ./... (cgo, exit 0) + CGO_ENABLED=0 go test -p 1 ./... (nocgo, exit 0). Pixel smoke TestTileBrowserPixelCorrectVsWSBinary PASS both legs. gofmt+vet clean; node --check OK; pgrep -fc chromium==0 after browser runs. INV-11 held (no pixel-transport prod file touched; only comments + a behavior-neutral flag-help string)."
  evidence_refs:
    - .planning/phases/43-merge-graduation/43-MERGE-RECIPE.md
    - .planning/phases/43-merge-graduation/43-CONTEXT.md
    - .planning/phases/43-merge-graduation/43-PLAN.md
    - docs/ARCHITECTURE.md
    - .planning/codebase/MAP.md
```

*Phase 43 graduation-prep COMPLETE (verdict pass). MERGE-01 proven-ready: framing reconciled, docs graduated,
recipe git-reconfirmed (6 `.planning/*.md` conflicts + code-clean, not-ff), both legs GREEN, pixel smoke PASS
both legs, INV-11 held. `D-43-plumbing-retain` + `G-43-graduation-prep` recorded. Everything UNCOMMITTED; the
merge is the co-driver's button-press.*
