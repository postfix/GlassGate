---
author: architect
responsible: architect
emitted_at: 2026-07-09T20:00:00.000Z
phase: 28
artifact_kind: context
phase_type: implementation
status: active
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/STACK.md
  - .planning/phases/27-clipboard-channel-paste/27-VERIFICATION.md
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 28 — CONTEXT: Remote→Local Copy (COPY-01, COPY-02)

## Goal

The **second direction** of the v5.0 clipboard bridge: text the user copies **inside** the
isolated page reaches their LOCAL OS clipboard. This is the first phase a user can copy OUT of
the gateway — the symmetric twin of Phase 27's local→remote paste. Pure CDP / pure-Go → ships in
**both** build legs; no OS clipboard binary.

## Depends on

- **Phase 27** (the clipboard channel: `clipboard_content` S→C message declared in CLIP-01, the
  `clipboard.enabled` config + effective-clipboard rule, the `caps.clipboard` flag, the 256 KiB
  payload bound, and the shared `internal/browser/clipboard.go` seam).
- The single-writer WS control loop (`controlMessage` / `readLoop` / `writePump`, `session.Send`).
- go-rod `page.Expose` (JS→Go binding) + `Page.addScriptToEvaluateOnNewDocument`.

## The phase contract (what must be TRUE) — the bar

Each criterion is the falsifiable acceptance gate; qa verifies goal-backward against **code REALITY**.

1. **COPY-01 (capture hook):** A **per-session / per-`BrowserContext`** capture-phase `copy`/`cut`
   hook (`Page.addScriptToEvaluateOnNewDocument` + a go-rod `page.Expose` binding) reads the
   selection — `getSelection().toString()` for DOM/contenteditable,
   `activeElement.value[selectionStart..selectionEnd]` for `<input>`/`<textarea>` — AND
   **intercepts page-initiated `navigator.clipboard.writeText()` / `.write(ClipboardItem)`** text
   (wrap the original, call it, forward the string), because modern "Copy" buttons call `writeText`
   directly and fire NO copy event (folded MAJOR-1). Each capture pushes ONE
   `clipboard_content{text}` via `session.Send` (single writer). **No `readText` polling.** The
   binding + injected script are **session-scoped** so no session can observe another's clipboard
   (isolation). Installed ONLY when clipboard is effective (`clipboard.enabled && isolation=="process"`).

2. **Self-seed suppression seam:** the PASTE-02 seed (Phase 27) ALSO calls `writeText`, so its
   self-trigger MUST be tagged so it is NOT echoed back as a `clipboard_content` (the seed-guard;
   NORM-02 Phase 29 adds the full one-shot echo guard for the client-write leg).

3. **Empty/whitespace no-op (folded MAJOR-4):** an empty/whitespace-only selection or `writeText` is
   a **NO-OP — never push `""`** — pulled forward from NORM so a copy cannot clobber the user's real
   local clipboard the instant P28 lands.

4. **Size cap (CLIP-02):** over the 256 KiB bound the push is **dropped with a log** (never a
   partial-secret truncation; NORM-01/Phase 29 adds rune-safe truncation).

5. **COPY-02 (client writes the local clipboard):** on `clipboard_content`, `web/client.js` writes
   the text to the local OS clipboard via `navigator.clipboard.writeText()`. A not-focused rejection
   **queues the last value and retries on the next `focus`/`visibilitychange`** (never a silent drop).
   The text is an **opaque string written via `writeText` ONLY** — never `innerHTML`/DOM (UI-01).
   Gated on `caps.clipboard` (folded MINOR-3).

6. **Teardown / leak:** the copy-hook binding, injected script, and go-rod `Runtime.bindingCalled`
   pump goroutine are **recorded for `Manager.Close`** and reaped BEFORE the browser is killed (the
   INV-07 leak matrix will name this goroutine in Phase 30). Nil-safe on a fake-launched session.

7. **Verification is honest about its reach (folded MINOR-2):** the **automatable** requireChromium E2E
   asserts the pushed `clipboard_content` text is **byte-exact** for both capture paths (the E2E
   "client" is a Go WS reader capturing the frame — a faithful proxy for what `readText` would return,
   since `writeText`/`readText` is a byte-faithful browser guarantee); a **separate manual UAT** step
   confirms the true desktop-OS-clipboard leg (paste into a native app). Both build legs compile.

## The bar (hard)

- Both capture points proven end-to-end (requireChromium): a DOM selection + real Ctrl+C ⇒ exactly
  ONE `clipboard_content` byte-exact; a page-initiated `writeText` button ⇒ exactly ONE byte-exact;
  a whitespace-only selection ⇒ NO push.
- Shared-isolation **inertness** (Option 1 / INV-07): under the default shared isolation NO hook is
  installed, so caps.clipboard=false and neither capture path pushes anything (nothing leaks the
  process-global buffer out to the client).
- Both build legs green; touched-package `-race -p 1` green; cgo-free subset green.

## Non-goals (explicitly deferred)

- **NORM-01** (Phase 29): fuller wire normalization (canonical LF, UTF-8 rune-safe truncation,
  control-char handling). P28 drops over-cap, never rune-truncates.
- **NORM-02** (Phase 29): the one-shot, short-window self-echo guard with a user-gesture-paste
  bypass (for a value the *client* just wrote to its own clipboard). P28 ships only the seed-guard
  seam for the server seed; the client-write echo leg is Phase 29.
- The desktop-OS-clipboard UAT leg (manual).
- v1–v4 invariant re-verification under clipboard (Phase 30 / INV-07).

## Implementation note (state found at plan-time)

The COPY-01/COPY-02 implementation is **already present and passing in the working tree** — it was
constructed during the Phase-27 build span because `internal/browser/clipboard.go` is a **shared
seam**: the PASTE-02 `SeedClipboard` mechanism and the COPY-01 copy hook share the same injected
realm (the `window.__ggClipSeedGuard` self-seed suppression is set/cleared around the seed's
`writeText`, and the COPY-01 `writeText` wrapper reads it). Phase 27's contract + verification
scoped only the paste direction (PASTE-01/02); this phase formalizes the copy direction (COPY-01/02)
that shipped alongside it. The plan + summary therefore **document the existing implementation** and
qa **verifies it against this contract** (not a re-build).
