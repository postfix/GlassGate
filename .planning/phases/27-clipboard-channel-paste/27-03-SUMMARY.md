---
phase: "27"
plan: "27-03"
name: Server paste mechanism (grant + seed + dedicated Ctrl+V) + client sole-paste-driver + paste E2E
subsystem: clipboard-channel / browser / input / client
tags:
  - PASTE-01
  - PASTE-02
  - clipboard
  - dedicated-ctrl-v
  - sole-paste-driver
  - option-1
author: engineer
responsible: architect
artifact_kind: summary
status: locked
completed: 2026-07-09
parent_artifacts:
  - .planning/phases/27-clipboard-channel-paste/27-CONTEXT.md
  - .planning/phases/27-clipboard-channel-paste/27-03-PLAN.md
  - .planning/phases/27-clipboard-channel-paste/27-01-SUMMARY.md
  - .planning/research/STACK.md
---

# Phase 27 — SUMMARY (27-03: local→remote paste mechanism + client sole-paste-driver + E2E)

**Verdict: DONE.** The real local→remote paste ships under D-27-clip04-fork **Option 1**: on a `clipboard_paste`
the server (only when effective — process isolation) grants the session's browser context clipboard-read+write,
seeds the page clipboard via `writeText`, and dispatches a **dedicated, real Ctrl+V** so the isolated page's OWN
`paste` handler fires with `isTrusted:true` carrying the exact text. The client is the SOLE paste driver: it reads
the local clipboard on the gesture, sends one `clipboard_paste`, and SUPPRESSES the forwarded `key_down`/`key_up`
for the paste combo (never Ctrl+C). Proven end-to-end against a real headless Chromium: **one client paste ⇒
exactly one trusted page paste, byte-exact text.** Shared isolation is provably inert. Both build legs green;
touched-package `-race -p 1` green.

## What was built (PASTE-01 / PASTE-02)

### PASTE-02 — server mechanism (pure CDP, both legs)
- `internal/browser/clipboard.go` (new):
  - `GrantClipboard(b)` — `Browser.setPermission` clipboard-read+write scoped to `b.BrowserContextID`
    (`AllowWithoutSanitization:true`), the production twin of the CLIP-04 gate's `grantClipboardCtx`; mirrors the
    `downloadBehaviorCtx` per-context scoping so a grant never leaks across shared contexts. Idempotent, nil-safe.
  - `SeedClipboard(page,text)` — `Emulation.setFocusEmulationEnabled{true}` (headless focus hardening) then
    `page.Eval("(t)=>navigator.clipboard.writeText(t)", text)` (awaited). nil-safe.
- `internal/input/keyboard.go` — new **`Paste(page)`**: the DEDICATED Ctrl+V, NOT the printable `KeyDown` path
  (which sets `Text='v'` and would insert a literal char — folded MAJOR-2). Sends Control keydown (VK 0x11,
  Modifiers=Ctrl), V keydown (`WindowsVirtualKeyCode=0x56`, `Code="KeyV"`, Modifiers=Ctrl, **no Text**), V keyup,
  Control keyup. nil-safe.
- `internal/session/clipboard.go` — `Session.ClipboardPaste` now wires the three steps (grant → seed → Ctrl+V)
  behind the `Session.Input`-style Touch + nil-page no-op + never-touch-WS discipline.

### PASTE-01 — client sole-paste-driver (`web/client.js`)
- `handleCaps` stores `msg.clipboard` into `clipboardEnabled`, asserts `window.isSecureContext` +
  `navigator.clipboard.readText`, and degrades LOUDLY (console.warn + status) if advertised but unavailable.
- `keydown`: when `clipboardEnabled && isPasteCombo(e)` (Ctrl/Cmd+V only — NOT alt, NOT Ctrl+C) → `preventDefault`,
  read the local clipboard, cap-check (256 KiB via `TextEncoder`, matching the server), `send({type:
  "clipboard_paste", text})`, and DO NOT send the `key_down` (return). Event-driven only, never polling.
- `keyup`: suppresses the paste combo's `key_up` too, so the page sees ONLY the server's dedicated Ctrl+V.
- Out-of-band `window.__ggClipboard` telemetry (UI-01-safe: enabled/unavailable flags, `pasteSent`,
  `keydownSuppressed`, `overCap`) exposes the sole-driver branch for manual UAT.

## Tests (what ran + result)
- **requireChromium E2E, process isolation — `TestClipboardPasteProcessModeE2E` — PASS (1.36s):** real server +
  real browser, kiosk-navigated to a loopback contenteditable with a REAL `paste` handler. caps.clipboard=true;
  click-to-focus over WS (folded MINOR-4); one `clipboard_paste` over WS ⇒ page paste **count==1**,
  **isTrusted==true**, **text byte-exact** (incl. a non-ASCII + tab payload). A synthetic event or a literal-'v'
  insert would fail this.
- **requireChromium E2E, shared inert — `TestClipboardSharedModeInertE2E` — PASS (4.26s):** shared isolation
  advertises **caps.clipboard=false**, and a `clipboard_paste` driven over WS is a no-op — the page paste count
  stays 0 for the whole window (the readLoop effective gate drops it; nothing seeds the shared buffer, INV-07).
- **caps matrix — `TestCapsAdvertisesClipboardEffectiveOnly` — PASS** (4 subtests, no Chromium).
- **unit — `TestClipboardPasteNilPageNoOp` / `TestClipboardPasteBrowserNilNoOp` — PASS** (nil-safety).
- **Full touched-package `-race -p 1`:** `internal/config` (1.0s), `internal/input` (4.7s), `internal/browser`
  (14.5s), `internal/session` (60.1s), `internal/server` (32.9s) — all `ok`, no data race, no regression.
- **Both build legs:** `go build ./...` + `CGO_ENABLED=0 go build ./...` green; cgo-free test-compile green.

## Manual UAT (client sole-driver, per REQUIREMENTS folded BLOCKER-1)
The one-Ctrl+V-⇒-one-paste **client** suppression (the client NOT also forwarding its own `key_down` Ctrl+V) is
proven server-side (ClipboardPaste yields exactly one paste) and left for one manual UAT check: with
`browser.isolation=process`, focus an editable in the isolated site and press Ctrl+V once → the site fires exactly
ONE `paste` with the local text (not two, not an empty one). `window.__ggClipboard.pasteSent==1` /
`keydownSuppressed==1` confirm the branch fired.

## Files changed (27-03)
- `internal/browser/clipboard.go` (new) — `GrantClipboard`, `SeedClipboard`.
- `internal/input/keyboard.go` — `Paste` (dedicated Ctrl+V).
- `internal/session/clipboard.go` — `Session.ClipboardPaste` mechanism wiring.
- `web/client.js` — clipboard caps gate, `driveLocalPaste`, keydown/keyup sole-driver suppression, telemetry.
- Tests: `internal/server/clipboard_test.go` (process + shared E2E; caps matrix shared with 27-01).

## Invariants exercised
- **#1 single-writer WS** — paste is C→S only, dispatched inline; `-race -p 1` green on `internal/server`.
- **#5 isolation / INV-07** — process-mode paste works; shared-mode paste is inert (caps false + readLoop drop) —
  no seed ever reaches the shared process-global buffer.
- **#7 UI-01** — client writes/reads clipboard via `navigator.clipboard` only; received content path uses
  `writeText` (never `innerHTML`/DOM).
- **#3 SSRF / #4 download quarantine** — paste adds no navigation/fetch, text-only + 256 KiB capped → not a
  file-exfil path.
- **#11 persistence** — clipboard text ephemeral, never captured/restored/logged.

*Phase: 27-clipboard-channel-paste*
