---
author: architect
responsible: architect
emitted_at: 2026-07-09T21:05:00.000Z
phase: 30
artifact_kind: context
phase_type: implementation
status: active
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/29-bidirectional-hardening/29-VERIFICATION.md
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 30 — CONTEXT: Isolation Regression & Security Gate (INV-07, INV-08)

## Goal

The **milestone-close verification phase** (mirrors the v2/v3/v4 close pattern): prove every v1–v4 safety
invariant survived the v5.0 clipboard channel, the copy-hook goroutine is reaped across the six teardown
triggers, SPEC §20 shows no regression, and the **pastejacking residual** is recorded as a conscious,
accepted, minimized risk. After this phase's verify gate, the milestone close is **co-driver-gated**.

## Depends on

- Phases 27 (paste), 28 (copy), 29 (normalization+echo).
- The existing invariant suites (`invariant_reverify_test.go`, `leak_matrix_test.go`,
  `spec20_regression_test.go`) + the clipboard isolation suite (`clipboard_isolation_test.go`).

## The phase contract (what must be TRUE) — the bar

1. **INV-07 (isolation regression under clipboard):** all v1–v4 invariants re-verified with clipboard ACTIVE:
   - **single-writer WS** (`-race`), **SSRF guard**, **download quarantine** (clipboard is text-only +
     size-capped ⇒ provably NOT a file-exfil path), **UI-01** (client `writeText`-only);
   - **session isolation** — a **cross-session** test asserts the CLIP-04 clipboard-buffer isolation
     (buffer partition AND per-context permission scoping, incl. shared-mode incognito contexts), not merely
     "A can't read B";
   - **encrypted persistence unchanged** — clipboard text is never captured/restored/logged (structural:
     `BrowserState` carries only Cookies + LocalStorage; clipboard flows only through
     `pushClipboardContent`/`ClipboardPaste`, never `Capture`/`Restore`/the Store);
   - **leak audit names the copy-hook `page.Expose`/`EachEvent(bindingCalled)` goroutine + per-session
     binding** (folded MINOR-1) across the **six teardown triggers**;
   - **both build legs** compile + run the clipboard path; **SPEC §20** no regression.

2. **INV-08 (security posture + accepted residual):** the security review
   (`.planning/MILESTONE-SECURITY-REVIEW.md`) records the **pastejacking residual** as a conscious accepted
   risk: **native-equivalent** (any real tab can `writeText` on a copy gesture), constrained to **`text/plain`
   only** (never rich formats that hide payloads), **size-capped** (CLIP-02), with **session-scoped clipboard
   event logging** (direction + size, **NOT** content) as the seam the future DLP milestone attaches to. A
   documented decision, not a gap; DLP/content policy explicitly deferred.

## The bar (hard)

- Copy-hook stop reaped exactly once on every teardown trigger (the six-trigger leak matrix), + `-race` under
  concurrent triggers.
- A cross-session copy E2E: session A copies ⇒ session B's WS never receives it (process mode); shared mode
  installs no hook (already proven, cited).
- Clipboard is provably absent from the persistence path (structural assertion).
- SPEC §20 MVP criteria green; both build legs green; full suite `-race -p 1` green.
- The security-review doc written + the residual recorded.

## Implementation seam map (grounded)

- **NEW** `internal/session/leak_matrix_clipboard_test.go` — mirrors `TestAllTriggersReleaseWebRTC` with
  `SetCopyHookStop` (the copy-hook goroutine reaped across six triggers + concurrent -race).
- **NEW** `internal/server/clipboard_cross_session_test.go` — cross-session copy isolation (requireChromium,
  process mode): A copies, B's WS receives nothing.
- `internal/session/spec20_regression_test.go` — re-run (existing; clipboard is additive, no §20 change).
- **NEW** `.planning/MILESTONE-SECURITY-REVIEW.md` — the pastejacking residual (INV-08).

## Non-goals (deferred)

- **DLP / clipboard content policy + audit** — the home for the pastejacking residual; its own future
  milestone (changes the transparent contract).
- The desktop-OS-clipboard UAT leg (carried manual from P28).
- Rich-format clipboard (text/html) — future milestone (widens pastejacking + DLP surface).
