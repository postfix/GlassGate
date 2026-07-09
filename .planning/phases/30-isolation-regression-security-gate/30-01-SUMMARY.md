---
phase: "30"
plan: "30-01"
name: isolation regression under clipboard + copy-hook leak-matrix naming + security review
subsystem: session / server / browserstate
tags:
  - INV-07
  - INV-08
  - leak-matrix
  - cross-session-isolation
  - pastejacking
  - security-gate
author: engineer
responsible: architect
artifact_kind: summary
status: locked
completed: 2026-07-09
parent_artifacts:
  - .planning/phases/30-isolation-regression-security-gate/30-CONTEXT.md
  - .planning/phases/30-isolation-regression-security-gate/30-01-PLAN.md
---

# Phase 30 — SUMMARY (30-01: isolation regression + leak-matrix naming + security gate)

**Verdict: DONE.** Every v1–v4 safety invariant survived the v5.0 clipboard channel, the copy-hook goroutine
is named in the six-trigger leak matrix, SPEC §20 shows no regression, and the pastejacking residual is
recorded as a conscious accepted risk (S30-1). The clipboard channel is additive over the single-writer WS,
text-only + size-capped, confined to process isolation, and never touches the persistence path. Both build
legs green.

## What was built (INV-07 / INV-08)

### `internal/session/leak_matrix_clipboard_test.go` (new — MINOR-1)
- **`TestAllTriggersReleaseCopyHook`** — mirrors `TestAllTriggersReleaseWebRTC` with a counter injected via
  `SetCopyHookStop`: every one of the six teardown triggers → `Manager.Close` → `copyHookStop` fires exactly
  once; a racing second Close is a no-op (still 1); the session is deregistered. Names the copy-hook
  `page.Expose`/`bindingCalled` pump goroutine + injected script in the leak matrix.
- **`TestConcurrentTriggerReleasesCopyHookOnce`** — 16 racers `Close` one session; `copyHookStop` fires once
  (the `-race` defense at the convergence point).

### `internal/server/clipboard_cross_session_test.go` (new — INV-07)
- **`TestClipboardCopyCrossSessionIsolationE2E`** (requireChromium, process mode): two sessions on one
  manager, copy in A (DOM selection + Ctrl+C) ⇒ A receives exactly ONE `clipboard_content`, B receives NONE.
  Proves per-session binding + per-context scoping end-to-end (the CLIP-04 buffer unit proves the underlying
  per-context buffers; this proves the WS path).

### `.planning/phases/30-isolation-regression-security-gate/30-SECURITY-REVIEW.md` (new — INV-08)
- Records the **S30-1 pastejacking residual** (MEDIUM, ACCEPTED): native-equivalent, text/plain-only,
  CLIP-02-capped, logged (direction+size, not content) = the DLP seam. DLP/content policy deferred to a
  future milestone (changes the transparent contract).

## Proven (re-verification)

- Copy-hook leak matrix: `TestAllTriggersReleaseCopyHook` + concurrent variant green (`-race`).
- Cross-session isolation: `TestClipboardCopyCrossSessionIsolationE2E` green (A gets one, B gets none).
- SPEC §20 regression: `spec20_regression_test.go` green (clipboard additive, no §20 change).
- Persistence unchanged (structural): `browserstate.BrowserState` = Cookies + LocalStorage only; clipboard
  flows only through `pushClipboardContent`/`ClipboardPaste`, never `Capture`/`Restore`/the Store.
- Existing invariant suites (SSRF / DL / single-writer / UI-01 / CLIP-04 buffer isolation) green under
  `-race -p 1` (re-run this phase); both build legs green.

## Notes

- The leak-matrix copy-hook test uses a fake-launcher Manager + an injected stop counter (mirroring the
  WebRTC matrix), so it proves the trigger→Close→copyHookStop wiring without a real browser — the real
  copy-hook goroutine is exercised by the copy/cross-session E2E (real Chromium).
- No HIGH finding. The single MEDIUM (S30-1) is accepted + documented; its mitigation home is the deferred
  DLP milestone.
