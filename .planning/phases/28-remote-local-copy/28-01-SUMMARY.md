---
phase: "28"
plan: "28-01"
name: per-session copy/cut hook + writeText/ClipboardItem interception → clipboard_content push
subsystem: browser / session / manager
tags:
  - COPY-01
  - clipboard
  - copy-hook
  - writeText-intercept
  - seed-guard
author: engineer
responsible: architect
artifact_kind: summary
status: locked
completed: 2026-07-09
parent_artifacts:
  - .planning/phases/28-remote-local-copy/28-CONTEXT.md
  - .planning/phases/28-remote-local-copy/28-01-PLAN.md
  - .planning/research/STACK.md
---

# Phase 28 — SUMMARY (28-01: per-session copy hook → clipboard_content push)

**Verdict: DONE.** The remote→local capture mechanism ships. On a copy/cut (or a page-initiated
`writeText`/`ClipboardItem`) inside the isolated page, a **per-`BrowserContext` capture-phase hook**
reads the selection and forwards the exact string through a JS→Go binding to the single Go chokepoint,
which enforces the **empty-no-op** (MAJOR-4) and the **256 KiB drop** (CLIP-02) and pushes ONE
`clipboard_content` over the single write pump. The PASTE-02 self-seed is suppressed upstream by the
`window.__ggClipSeedGuard` tag so a server paste is never echoed back as a copy. Installed ONLY under
process isolation (Option 1); provably inert under the default shared isolation. Pure CDP/Go → both legs.

## What was built (COPY-01)

### `internal/browser/clipboard.go` — injected JS + binding
- **`copyHookFn`** (realm-guarded IIFE): capture-phase `copy`/`cut` listeners call `readSelection()`
  (`activeElement.value[selectionStart..selectionEnd]` for input/textarea, else `getSelection().toString()`);
  `navigator.clipboard.writeText` wrapped to call-then-`emit` (seed-guarded); `navigator.clipboard.write`
  (`ClipboardItem`) wrapped to resolve the `text/plain` Blob and `emit` it (seed-guarded). `emit` forwards
  to `window.__ggCopyEmit`.
- **`InstallCopyHook(page, onText)`**: `page.Expose("__ggCopyEmit", …)` + `EvalOnNewDocument` (survives
  nav) + best-effort current-doc `Eval`. Returns a stop that removes the script + unbinds the pump
  goroutine. Nil-safe. Session-scoped to this page (no cross-session observation).

### `internal/session/clipboard.go` — session layer + chokepoint
- **`clipboardContentEvent{Type:"clipboard_content", Text}`** — the S→C push (rides `session.Send`,
  single writer).
- **`Session.InstallCopyHook(log)`** — forwards to `browser.InstallCopyHook`, records stop via
  `SetCopyHookStop`. Nil-page no-op; never touches the WS.
- **`pushClipboardContent(text, log)`** — the SINGLE chokepoint: `TrimSpace==""` ⇒ no-op (MAJOR-4);
  `> clipboardMaxBytes (256 KiB)` ⇒ drop-with-log (CLIP-02); else `Send(clipboardContentEvent{…})`.
  NORM-02 (Phase 29) seam documented at this chokepoint.

### `internal/session/{session.go,manager.go}` — lifecycle
- `copyHookStop` field + `SetCopyHookStop` + mutex-guarded teardown reader; `Manager.Close` invokes it
  before the browser is killed (the copy-hook pump goroutine is reaped — INV-07 names it in P30).
- `Manager.Create` installs the hook ONLY when `ClipboardEffective()` (process isolation), non-fatally,
  before the session is published (so the new-document script covers the kiosk nav).

## Proven

- `TestClipboardCopyProcessModeE2E` PASS (requireChromium, real headless Chromium 149): a DOM selection
  + real Ctrl+C ⇒ exactly ONE `clipboard_content` byte-exact (incl. non-ASCII); a `writeText` copy-button
  ⇒ exactly ONE byte-exact (incl. CJK/emoji); a whitespace-only selection + Ctrl+C ⇒ NO push.
- `TestClipboardCopySharedModeInertE2E` PASS: shared isolation ⇒ no hook installed, no push either path.
- Both build legs green; touched-package `-race -p 1` green (browser/session/server/config/input).

## Notes

- The empty-no-op and the size cap are enforced at the single Go chokepoint (`pushClipboardContent`), so
  the injected JS forwards verbatim and the policy stays central + auditable.
- The seed-guard (`__ggClipSeedGuard`) is set/cleared synchronously around `SeedClipboard`'s `writeText`,
  and the wrapper's guard check runs inside `writeText` before the promise resolves — a clean suppression
  seam; NORM-02 (Phase 29) extends this to the client-write echo leg.
