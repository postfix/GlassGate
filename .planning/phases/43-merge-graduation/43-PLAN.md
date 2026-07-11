---
author: engineer
responsible: engineer
emitted_at: 2026-07-11T12:10:00.000Z
phase: 43
artifact_kind: plan
milestone: v7.0
phase_type: graduation
hard_bar: true
security_relevant: true
gates_milestone_close: true
status: complete
parent_artifacts:
  - .planning/phases/43-merge-graduation/43-CONTEXT.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
---

# Phase 43 — PLAN (Merge to `main` & Graduation, MERGE-01)

Delivers MERGE-01 merge-readiness: F5 framing reconciliation, F10 docs/fail-safe, the co-driver merge recipe
(git-reconfirmed read-only), and the MAP refresh. The `git merge`/`commit`/`push` are the co-driver's
button-press and are NOT executed here.

## Success criteria (ROADMAP Phase 43)

1. Merge recipe proven (F1): outstanding branch work committed; 6 `.planning/*.md` conflicts resolve
   take-branch; CODE auto-resolves clean (`main`=590be32 carries no code since the `72ac7cb` fork); NOT a
   fast-forward. → `43-MERGE-RECIPE.md`, git-reconfirmed.
2. Package-wide throwaway/EXPERIMENTAL framing reconciled to shipped opt-in (F5) + a TYPED plumbing
   retain-decision (`D-43-plumbing-retain`). → code comments + `docs/ARCHITECTURE.md` + flag help.
3. DOM fails safe on `main` (F10): the STRUCTURAL Phase-41 fail-safe confirmed (no new code); flag help +
   `docs/ARCHITECTURE.md` state graduated opt-in + known gaps. Opt-in flag IS the default-safety guard.
4. Pixel path default + byte-identical (INV-11): both legs build+pass; pixel smoke PASS both legs. (Post-merge
   re-run on `main` is the co-driver's recipe step 3.)
5. Milestone close: security review disposition (Phase-41 output), archaeologist docs refresh, MILESTONE-AUDIT
   — the co-driver-gated close, staged here.

## Steps

### Step 1 — F5 framing reconciliation (comments only; NO behavior change, NO deletion)

- `internal/dom/dom.go`: package header (drop "EXPERIMENTAL, THROWAWAY … exists ONLY to MEASURE … not to
  ship … spike branch is dropped … open measured question") → SHIPPED OPT-IN status; reconcile `Stats` /
  `statsRegistry` throwaway comments → shipped diagnostics; reconcile `DriftCheck` → PRODUCTION (reused by the
  Phase-39 detector). `rewriteAssetURLs` already production-framed (Phase 41) — leave.
- `internal/config/config.go` + `internal/server/websocket.go`: "EXPERIMENTAL Phase-31" tags + REL-01 "open
  measured question" → shipped opt-in. Package-wide sweep also covers `internal/server/routes.go`,
  `internal/dom/bootstrap.go`, `web/client.js`, `web/dom-client.js`, and the retained-harness header in
  `perf/domgate/main.go`.
- Record `D-43-plumbing-retain` (RETAIN the measurement plumbing — not delete).
- Guard: the DOM-producer-start log string `"(EXPERIMENTAL spike)"` (`dom.go`) is a runtime log line, OUTSIDE
  the sanctioned comments/docs/flag-help set + "no behavior change" — left as-is (recorded, not a comment).

### Step 2 — F10 docs + fail-safe + flag help

- `docs/ARCHITECTURE.md`: rewrite the DOM narrative to GRADUATED, opt-in main-line coexisting transport
  (ws-binary default; pixel byte-identical, INV-11); document the v7.0 hybrid fallback / DoS bounds / INV-10
  mitigations, the KNOWN GAPS (closed-shadow <40-node residual, peripheral cross-origin iframe, one-way
  DOM→pixel swap, F-QA-41-1/F-QA-42-1), and the FAIL-SAFE posture (mitigation-fail / NO-GO → pixel fallback).
- `--transport dom` flag help (`config.go`): state the newly-graduated status + point to the known gaps.
- Confirm the fail-safe is STRUCTURAL (Phase 41) — CSP coupled to the `transport=="dom"` branch + sanitizer to
  the producer + `swapDomToPixel` on over-cap/NO-GO. No new code.

### Step 3 — MERGE RECIPE (`43-MERGE-RECIPE.md`), git-reconfirmed read-only — DO NOT EXECUTE

- (a) Commit the branch work (v6.1 close + all v7.0) with explicit file scope; EXCLUDE the strays.
- (b) Merge branch → `main`, resolving the 6 `.planning/*.md` conflicts TAKE-BRANCH; CODE auto-clean; NOT a
  fast-forward.
- (c) Post-merge: `go test -race -p 1 ./...` + `CGO_ENABLED=0 …` + pixel smoke green ON `main`.
- Reconfirm read-only: `git rev-parse`/`merge-base` + `git merge-tree --write-tree main HEAD`; record the
  actual output (exactly 6 `.planning/*.md` conflicts + code-clean, not-ff). No merge/commit executed.

### Step 4 — MAP refresh

- `.planning/codebase/MAP.md`: DOM tier graduated (opt-in main-line); new files `internal/dom/detect.go`,
  `internal/server/hybrid_fallback.go`, `internal/server/dom_resnapshot_limiter.go`, the DOM CSP in
  `web/browser.html`, producer sanitization; merge-gate debt CLOSED.

### Step 5 — Verify + gate

- gofmt + `node --check` clean; `go vet` both legs; `go test -race -p 1 ./...` (cgo) +
  `CGO_ENABLED=0 go test -p 1 ./...` (nocgo) GREEN; pixel smoke PASS both legs; `pgrep -fc chromium`==0 after.
- Record `G-43-graduation-prep`. Leave everything UNCOMMITTED; merge NOT executed.

## Non-goals

- No `git merge` / `git commit` / `git push` (co-driver).
- No behavior change / code deletion (F5 is comments + docs + a retain-decision + a behavior-neutral flag-help
  string).
- No pixel-transport production file touched (INV-11 / ADDITIVE-ONLY).
