---
phase: "28"
plan: "28-02"
name: client clipboard_content → writeText + retry-on-focus + UI-01 opaque-string; E2E + manual UAT
subsystem: client (web/client.js)
tags:
  - COPY-02
  - clipboard
  - writeText
  - retry-on-focus
  - UI-01
  - manual-UAT
author: engineer
responsible: architect
artifact_kind: summary
status: locked
completed: 2026-07-09
parent_artifacts:
  - .planning/phases/28-remote-local-copy/28-CONTEXT.md
  - .planning/phases/28-remote-local-copy/28-02-PLAN.md
---

# Phase 28 — SUMMARY (28-02: client clipboard_content → local OS clipboard)

**Verdict: DONE.** On a `clipboard_content` control message, `web/client.js` writes the text to the
local OS clipboard via `navigator.clipboard.writeText()`, gated on `caps.clipboard`. A not-focused
rejection (Chrome "Document is not focused") **queues the last value and retries on the next
`focus`/`visibilitychange`** — last-value-wins, never a silent drop. The text is an **opaque string
written via `writeText` ONLY** (UI-01: no innerHTML/DOM/parsing). The automatable E2E proves the push
byte-exact both capture paths; the desktop-OS-clipboard leg is a documented manual UAT.

## What was built (COPY-02)

### `web/client.js`
- **`writeLocalClipboard(text)`** — `clipboardEnabled` gate (MINOR-3); empty no-op;
  `navigator.clipboard.writeText(text).then(clear+telemetry, queue+armRetry+status)`.
- **`pendingClipboardWrite` + `clipboardRetryArmed`** — the not-focused queue; `armClipboardRetry()`
  wires `focus`/`visibilitychange` (once) that drain the queued value last-value-wins on regained focus.
- **`clipboard_content` switch case** — `case "clipboard_content": writeLocalClipboard(msg.text);`
  (opaque string, writeText only).
- **Telemetry** — `__ggClipboard.contentWritten / writeQueued / writeRetries` (out-of-band, UI-01-safe).

## Proven

- The byte-exact push both capture paths is proven by `TestClipboardCopyProcessModeE2E` (28-01): the
  `clipboard_content.text` the client receives — and would `writeText` — is byte-exact for a DOM
  selection + Ctrl+C and for a page-initiated `writeText` button (incl. non-ASCII / CJK / emoji).
- `writeLocalClipboard` + retry queue are present in the served `client.js`; UI-01 holds (writeText-only,
  opaque string).

## Honest reach (folded MINOR-2)

- **Automatable:** the Go WS reader captures the pushed `clipboard_content.text` byte-exact — a faithful
  proxy for what client `readText` would return (`writeText`/`readText` is a byte-faithful browser
  guarantee). A headless Go test cannot drive `client.js`'s `writeText`→desktop-OS-clipboard round-trip.
- **Manual UAT (the desktop leg):** with a real browser client on localhost, copy text inside the
  isolated page, then paste into a native app — the local OS clipboard holds the exact copied text. This
  step is recorded for the co-driver; it is the only unverifiable-in-headless leg.

## Notes

- The retry queue means a copy that lands while the tab is backgrounded is NOT lost — it syncs on the
  next focus. This matches the "transparent/native" goal (the user never sees a dropped copy).
- NORM-02 (Phase 29) will attach the one-shot self-echo guard so a value the *client* just wrote to its
  own clipboard (and then re-reads on a paste) does not storm; P28 ships no client-side dedup.
