---
author: engineer
responsible: engineer
emitted_at: 2026-07-11T12:05:00.000Z
phase: 43
artifact_kind: context
milestone: v7.0
phase_type: graduation
hard_bar: true
security_relevant: true
gates_milestone_close: true
status: complete
parent_artifacts:
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
  - .planning/PROJECT.md
  - .planning/STATE.md
  - .planning/phases/39-hybrid-fallback-coexistence/39-SUMMARY.md
  - .planning/phases/40-dos-hardening-latent-fixes/40-SUMMARY.md
  - .planning/phases/41-reconstruction-security-review/41-SUMMARY.md
  - .planning/phases/42-full-invariant-reverification/42-SUMMARY.md
  - internal/dom/dom.go
  - internal/server/websocket.go
  - internal/config/config.go
  - docs/ARCHITECTURE.md
  - .planning/codebase/MAP.md
---

# Phase 43 — CONTEXT (Merge to `main` & Graduation, MERGE-01, closes v7.0)

The v7.0 milestone keystone. INV-09 is GREEN (`G-42-verify`; obligation `O-v7.0-inv09-before-merge`
discharged), so every merge-gate prerequisite is closed. Phase 43 does NOT press the `git merge` button
(co-driver-gated). It delivers the **merge-readiness proof + resolution recipe + docs + the framing
reconciliation** so the co-driver can merge the branch → `main` deterministically, then close the milestone.

## Goal

Graduate the hardened DOM transport tier to `main` as a first-class **opt-in** (`--transport dom`) coexisting
transport. `ws-binary` stays the default; the pixel path stays byte-for-byte identical (INV-11). Concretely:

1. **F5 — framing reconciliation (comments/docs only, NO behavior change, NO code deletion).** Rewrite the
   package-wide "EXPERIMENTAL / THROWAWAY / exists ONLY to MEASURE / not to ship / dropped on NO-GO / open
   measured question" self-documentation to shipped-opt-in status, with a TYPED decision to RETAIN the
   measurement plumbing.
2. **F10 — docs + fail-safe.** Update `docs/ARCHITECTURE.md` and the `--transport dom` flag help to state the
   graduated opt-in status + known gaps + the fail-safe posture. Confirm the fail-safe is STRUCTURAL (Phase 41)
   — no new code.
3. **MERGE RECIPE.** The exact commit + conflict-resolution + merge steps for the co-driver, git-reconfirmed
   read-only. Do NOT execute the merge.
4. **`.planning/codebase/MAP.md`** — note the DOM tier graduated + the new v7.0 files.

## What shipped over v6.0 → v7.0 (the tier being graduated)

- **v6.0 (31–33):** feasibility POC, HYBRID-ONLY; DOM producer + `/proxy` + sandboxed-iframe rebuild.
- **v6.1 (34–38):** fast SSRF-safe asset proxy, snapshot compression + first-paint, DOM-mode clipboard,
  regression-locked robustness. Branch-only, ADDITIVE-ONLY.
- **v7.0 (39–42, all qa-verified):**
  - **39 HYBRID-01/02/03** — server-side NO-GO detector (`internal/dom/detect.go`: CDP `DOMSnapshot`
    node-count divergence pierces declarative+imperative closed shadow + rich-media element scan), F2-safe
    mid-session DOM→pixel swap (`internal/server/hybrid_fallback.go`), signal-agnostic `contentGate`
    hysteresis (nav-only rearm), fail-safe + no false positive.
  - **40 DOS-01/02 + FIX-01/02/03** — 8 MiB decompression cap (over-cap → pixel), non-blocking
    `dom_resnapshot` limiter (`dom_resnapshot_limiter.go`), `ssbp` session-close on exit, IME UAT, typed SW
    REJECT.
  - **41 INV-10** — independent reconstruction attack-surface review; 2 HIGH exfil vectors mitigated by a
    load-bearing DOM-only CSP (`web/browser.html`) + producer sanitization (`dom.go`), proven non-vacuous
    (clientHits 1→0). No unmitigated HIGH/CRITICAL.
  - **42 INV-09** — full v1–v6 invariant re-verify + six-trigger leak matrix, BOTH legs GREEN. The verify
    gate. Discharges `O-v7.0-inv09-before-merge`.

## Merge ground truth (verified this phase, read-only)

`D-v7.0-merge-ground-truth` confirmed against live git:
- `main` = `590be32` ("v6.0 milestone close: SHIPPED as feasibility POC"); branch HEAD = `354f089`
  (`anvil/phase-31-dom-transport-feasibility-gate`); merge-base = `72ac7cb`.
- `main` since the fork carries 3 `.planning/*` v6.0-close doc commits (`590be32`, `93e94d2`, `1a510f6`) and
  **no code**. Its only non-`.planning` change is `docs/BACKLOG.md` (+30, one-sided) plus the added
  `.planning/phases/31-*` files.
- `git merge-tree --write-tree main HEAD` → exit 1 with **exactly 6 `.planning/*.md` content conflicts**
  (MILESTONE-AUDIT / MILESTONES / PROJECT / REQUIREMENTS / ROADMAP / STATE) and **CODE auto-resolves clean**.
  `docs/BACKLOG.md` and the `31-*` files auto-merge (not modified on the branch's uncommitted tree, so no 7th
  conflict). `.planning/codebase/MAP.md` and `docs/ARCHITECTURE.md` are branch-only → clean. NOT a
  fast-forward. Full output recorded in `43-MERGE-RECIPE.md`.

## Scope / locked constraints (from REQUIREMENTS + PROJECT)

- **GRADUATION, opt-in.** `caps.Dom` advertised only under `--transport dom` (a runtime user cannot stumble
  in; a second enable-flag is redundant — red-team F10). Pixel path byte-identical (INV-11).
- **F5 is comments + docs + a retain-decision — NO behavior change, NO code deletion.** `DriftCheck` is now
  PRODUCTION (the Phase-39 detector reuses it — `detect.go:ClassifyNoGo`); `Stats`/`statsRegistry`/
  `RegisterStats`/`StatsFor` are shipped diagnostics; `perf/domgate` is the shipped perf harness → RETAIN ALL
  (`D-43-plumbing-retain`). A behavior-neutral `--transport dom` flag-help string edit is allowed.
- **ADDITIVE-ONLY / INV-11 holds.** No pixel-transport production file touched; pixel smoke PASS both legs.
- **Merge is co-driver-gated.** Do NOT run `git merge` / `git commit` / `git push`. Reconfirm the recipe
  read-only.
- Both legs green (`go test -race -p 1 ./...` cgo + `CGO_ENABLED=0 go test -p 1 ./...`), gofmt+vet clean.
  Strays never committed/cleaned: `ssbp` / `domgate` / `log/` / `rod-cli.yaml` / `rod/` / `.smtc-cache/`.

## Fail-safe posture (STRUCTURAL — Phase 41, no new code)

Where the DOM path cannot guarantee fidelity or safety it falls back to pixels; it never serves a broken or
unsanitized mirror. The CSP is coupled to the `transport=="dom"` template branch and the sanitizer to the
producer (both always-on for a DOM session); an un-sanitizable event degrades to CSP + sandbox; an over-cap
snapshot or a NO-GO detection routes to `swapDomToPixel`. Confirmed present; no new code needed.

## Known gaps (documented, bounded, fail-safe) — carried into the graduation docs

- `D-39` closed-shadow-below-`blindSubtreeMargin` (40 nodes) — small blind region, backstopped by REL-01,
  conservative no-false-positive bias.
- `D-39-cross-origin-viewport-frac` — a cross-origin iframe <50% viewport shown blank (never a wrongly-served
  page).
- `D-39-one-way-swap` — in-connection pixel→DOM reverse swap deferred; nav-only rearm implemented. Not a
  correctness gap.
- `F-QA-41-1` (CSP-off baseline-toggle regression-lock) + `F-QA-42-1` (DOM-named six-trigger reap test) —
  non-blocking QA coverage observations, tracked.

## Files reconciled this phase (comments/docs/flag-help only)

`internal/dom/dom.go` (header + `Stats`/`statsRegistry`/`DriftCheck` comments), `internal/dom/bootstrap.go`,
`internal/config/config.go` (DOM comments + `--transport dom` flag help), `internal/server/websocket.go`,
`internal/server/routes.go`, `web/client.js`, `web/dom-client.js`, `perf/domgate/main.go` (retained-harness
header), `docs/ARCHITECTURE.md` (the DOM Transport narrative), `.planning/codebase/MAP.md` (DOM tier map).
`internal/dom/dom.go`'s `rewriteAssetURLs` comment was already production-framed (INV-10, Phase 41) — no change
needed.
