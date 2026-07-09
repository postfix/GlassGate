---
phase: "27"
plan: "27-01"
name: Clipboard channel foundation — config + caps + wire pair + Session.ClipboardPaste seam
subsystem: clipboard-channel / config / websocket
tags:
  - CLIP-01
  - CLIP-02
  - CLIP-03
  - clipboard
  - effective-clipboard
  - option-1
author: engineer
responsible: architect
artifact_kind: summary
status: locked
completed: 2026-07-09
parent_artifacts:
  - .planning/phases/27-clipboard-channel-paste/27-CONTEXT.md
  - .planning/phases/27-clipboard-channel-paste/27-01-PLAN.md
  - .planning/REQUIREMENTS.md
---

# Phase 27 — SUMMARY (27-01: channel foundation, under D-27-clip04-fork Option 1)

**Verdict: DONE.** With the CLIP-04 fork resolved (Option 1), the additive clipboard channel + config/caps gate +
`Session.ClipboardPaste` seam are built and tested. **Effective-clipboard = `clipboard.enabled &&
browser.isolation == "process"`** is the single predicate every gate reads (caps advertise, readLoop paste gate,
startup notice), so under the default `shared` isolation clipboard is inert (`caps.clipboard=false`, no honored
paste) — no seed ever enters the shared process-global buffer (INV-07). Both build legs compile; touched-package
`-race -p 1` is green.

## What was built (CLIP-01/02/03)

### CLIP-03 — config knob `clipboard.enabled` (default true) + effective rule
`internal/config/config.go`: new `ClipboardConfig{Enabled bool}` + `Config.Clipboard` (yaml `clipboard`);
`Defaults()` sets `Enabled:true`; `Load` adds `fs.Bool("clipboard", true, …)` + the `fs.Visit` `"clipboard"`
overlay (mirrors the `MetricsConfig`/`UIConfig` pattern). New accessor **`Config.ClipboardEffective()`** =
`Clipboard.Enabled && Browser.Isolation == "process"` — the Option-1 rule. `configs/ssbp.yaml` documents the
`clipboard:` section + `browser.isolation` (default on but inert under shared).

### CLIP-03 — startup notice
`internal/server/http.go` `server.New`: when `cfg.Clipboard.Enabled && !cfg.ClipboardEffective()` (enabled but
inert), one `Warn` line — clipboard advertised unavailable under this isolation (process-global buffer / INV-07),
enable via `browser.isolation: process`. Mirrors the debug-token startup warn.

### CLIP-01 — caps advertise the effective bit
`internal/server/websocket.go`: `caps.Clipboard bool` (json `clipboard`), set in `handleWS` to
`s.cfg.ClipboardEffective()`. Additive/forward-compatible (an older client ignores it) — no protocol bump; the
client gates ALL local-clipboard access on it (folded MINOR-3).

### CLIP-01/CLIP-02 — `clipboard_paste` decode + payload bound + inline dispatch; `clipboard_content` declared
`readLoop` `switch` gains `case "clipboard_paste"` (reuses `controlMessage.Text`): (1) dropped as a logged no-op
when `!ClipboardEffective()` (defensive INV-07 guard); (2) server-side payload bound `clipboardMaxBytes = 256 KiB`
— over-cap is **dropped with a log** (never a partial-secret truncation, never wedges — the whole message already
fits `SetReadLimit(1<<20)`); (3) INLINE `sess.ClipboardPaste(msg.Text)` (never writes the socket → single-writer
#1 holds). The S→C wire type `clipboardContentMessage{Type,Text}` is **declared** so the bidirectional contract is
fixed, but NOT emitted (Phase 28 COPY emits it via `session.Send`).

### PASTE-02 seam — `Session.ClipboardPaste`
`internal/session/clipboard.go` (new): mirrors `Session.Input` — `Touch()`, no-op on nil `Page`/`Browser`, never
touches the WS. The concrete grant + seed + dedicated Ctrl+V mechanism it orchestrates lands in 27-03.

## Files changed (27-01)
- `internal/config/config.go` — `ClipboardConfig`, `Config.Clipboard`, `Defaults`, `--clipboard` flag+overlay,
  `Config.ClipboardEffective()`.
- `internal/server/websocket.go` — `caps.Clipboard`, `handleWS` wiring, `clipboard_paste` readLoop case,
  `clipboardMaxBytes` const, `clipboardContentMessage` type.
- `internal/server/http.go` — enabled-but-inert startup notice.
- `internal/session/clipboard.go` (new) — `Session.ClipboardPaste` seam (nil-safe; mechanism wired in 27-03).
- `configs/ssbp.yaml` — documented `clipboard:` + `browser.isolation` sections.
- Tests: `internal/config/config_clipboard_test.go` (new), `internal/session/clipboard_test.go` (new),
  `internal/server/clipboard_test.go` (caps matrix; new — E2Es shared with 27-03).

## Evidence
```
$ go build ./... && CGO_ENABLED=0 go build ./...        # both legs OK
$ go test -race -p 1 -run TestClipboard ./internal/config/ ./internal/session/   # ok
$ go test -race -p 1 -run TestCapsAdvertisesClipboardEffectiveOnly -v ./internal/server/
--- PASS: TestCapsAdvertisesClipboardEffectiveOnly (0.01s)
    --- PASS: .../process+enabled   (caps.clipboard=true)
    --- PASS: .../shared+enabled    (caps.clipboard=false)
    --- PASS: .../process+disabled  (caps.clipboard=false)
    --- PASS: .../shared+disabled   (caps.clipboard=false)
```

## Invariants preserved (this slice)
- **#1 single-writer WS** — C→S `clipboard_paste` dispatched inline in `readLoop` (never writes the socket);
  `-race -p 1` green on `internal/server`.
- **#5 session isolation / INV-07** — effective-clipboard confines any future seed to process isolation; shared
  mode advertises `caps.clipboard=false` and the readLoop drops the message → nothing seeds the process-global
  buffer.
- **Wire budget** — 256 KiB paste cap enforced server-side within the 1 MiB `SetReadLimit(1<<20)` contract.
- **#11 persistence** — clipboard text is ephemeral, never captured/restored, never logged (only lengths/reasons).

*Phase: 27-clipboard-channel-paste*
