---
author: qa
responsible: architect
emitted_at: 2026-07-09T21:35:00.000Z
phase: 30
artifact_kind: verification
status: passed
parent_artifacts:
  - .planning/phases/30-isolation-regression-security-gate/30-CONTEXT.md
  - .planning/phases/30-isolation-regression-security-gate/30-01-PLAN.md
  - .planning/phases/30-isolation-regression-security-gate/30-01-SUMMARY.md
  - .planning/phases/30-isolation-regression-security-gate/30-SECURITY-REVIEW.md
verdict: passed
---

# Phase 30 Verification: Isolation Regression & Security Gate (INV-07, INV-08)

**Verdict: PASSED.** Verified goal-backward from the CONTEXT two-criterion contract. Every v1–v4 invariant
survived the clipboard channel (single-writer `-race`, SSRF, DL, session isolation, UI-01, persistence);
the copy-hook goroutine is named + reaped across the six teardown triggers; SPEC §20 shows no regression;
and the pastejacking residual (S30-1) is recorded as a conscious accepted risk. Full suite `-race -p 1`
green (253s); both build legs green.

## Per-criterion PASS/GAP table (CONTEXT "The phase contract")

| # | Criterion | Verdict | Evidence |
|---|-----------|---------|----------|
| INV-07 | v1–v4 invariants re-verified with clipboard active: single-writer (`-race`), SSRF, DL, session isolation (cross-session buffer + per-context scoping, incl. shared-mode), UI-01, persistence unchanged, copy-hook goroutine named in six-trigger leak matrix, both legs, SPEC §20 | PASS | `TestAllTriggersReleaseCopyHook` + `TestConcurrentTriggerReleasesCopyHookOnce` (six triggers, `-race`); `TestClipboardCopyCrossSessionIsolationE2E` (A copies→one, B→none); `TestClipboardCopySharedModeInertE2E` (shared inert); SPEC §20 `spec20_regression_test.go` green; persistence structural (BrowserState = Cookies+LocalStorage only); full `-race -p 1 ./...` green; both build legs green |
| INV-08 | Security review records the pastejacking residual as accepted: native-equivalent, text/plain-only, CLIP-02-capped, logged (direction+size not content) = DLP seam; DLP deferred | PASS | `30-SECURITY-REVIEW.md` finding S30-1 (MEDIUM, ACCEPTED) + the deferred DLP milestone |

**No GAP rows.** S30-1 is an ACCEPTED residual (documented decision, not a gap); its mitigation home is the
deferred DLP/content-policy milestone.

## "The bar (hard)" (CONTEXT)

| Bar item | Verdict | Evidence |
|----------|---------|----------|
| Copy-hook stop reaped exactly once on every teardown trigger + `-race` concurrent | PASS | `TestAllTriggersReleaseCopyHook` (6 subtests) + `TestConcurrentTriggerReleasesCopyHookOnce` (16 racers) |
| Cross-session copy E2E: A copies ⇒ B's WS receives nothing | PASS | `TestClipboardCopyCrossSessionIsolationE2E` (A one, B none, 3s window) |
| Clipboard absent from the persistence path (structural) | PASS | `browserstate.BrowserState` = {Cookies, LocalStorage} only (no clipboard field); clipboard flows only through `pushClipboardContent`/`ClipboardPaste`, never `Capture`/`Restore`/Store |
| SPEC §20 MVP green | PASS | `spec20_regression_test.go` green (clipboard additive, no §20 change) |
| Both build legs green | PASS | `go build ./...` + `CGO_ENABLED=0 go build ./...` OK |
| Full suite `-race -p 1` green | PASS | `go test -race -p 1 ./...` EXIT 0 (253s) |
| Security-review doc written + residual recorded | PASS | `30-SECURITY-REVIEW.md` (S30-1 accepted) |

## Re-run evidence (host, headless Chromium 149.0.7827.196)

```
# Copy-hook leak matrix (six triggers + concurrent, -race)
go test -race -p 1 -run 'TestAllTriggersReleaseCopyHook|TestConcurrentTriggerReleasesCopyHookOnce' ./internal/session/  -> ok (1.147s)

# Cross-session copy isolation (requireChromium, NOT skipped)
go test -race -p 1 -run 'TestClipboardCopyCrossSessionIsolationE2E' ./internal/server/  -> ok (7.957s)

# SPEC §20 regression
go test -race -p 1 -run 'Spec20' ./internal/session/  -> ok (17.559s)

# Build (both legs)
go build ./... ; CGO_ENABLED=0 go build ./...   -> OK

# FULL suite (-race -p 1, cgo)
go test -race -p 1 ./...   -> EXIT 0 (253.33s, no failures)
```

## Invariants re-verified under the clipboard channel

- **#1 single-writer:** `clipboard_paste` (inline, read-side) + `clipboard_content` (`session.Send`, single
  pump); no second writer. `-race` clean across the full suite.
- **SEC-01 SSRF:** clipboard is a control message, not a navigation; the SSRF `HijackRouter` untouched.
- **DL quarantine:** clipboard is text-only + 256 KiB-capped ⇒ not a file-exfil path; download router untouched.
- **ISO session isolation:** copy hook per-page/per-context, process-isolation-only; CLIP-04 buffer isolation
  (per-context + per-process) + cross-session E2E (A↔B confinement) + shared-mode inert.
- **UI-01:** client `writeText`-only (opaque string, never DOM).
- **Persistence:** clipboard never captured/restored/logged-as-content (structural — not in BrowserState).
- **Copy-hook goroutine:** reaped across six teardown triggers + concurrent (`-race`).
- **SPEC §20:** no regression (clipboard additive).

## Records

```yaml
gate_result:
  id: G-30-verify
  phase: 30
  evaluator: qa
  verdict: passed
  criteria: [INV-07, INV-08]
  evidence:
    - TestAllTriggersReleaseCopyHook + concurrent PASS
    - TestClipboardCopyCrossSessionIsolationE2E PASS
    - spec20_regression PASS
    - full -race -p 1 ./... EXIT 0
    - both build legs green
  accepted_residual: S30-1 (pastejacking, native-equivalent + text/plain-only + capped + logged)
```
