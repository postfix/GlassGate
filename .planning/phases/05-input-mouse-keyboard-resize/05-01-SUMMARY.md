---
phase: "05"
plan: "01"
name: "Input (Mouse, Keyboard, Resize)"
author: engineer
responsible: engineer
artifact_kind: summary
status: locked
parent_artifacts:
  - .planning/phases/05-input-mouse-keyboard-resize/05-01-PLAN.md
---

# Phase 5 Summary — Input (Mouse, Keyboard, Resize)

## Delivered

Mouse (move/down/up/wheel), keyboard (key down/up + insert_text), and resize
forwarded from the thin client to the remote page via raw CDP input, with 1:1
coordinates (DeviceScaleFactor pinned to 1), non-US text via `InputInsertText`,
and Ctrl+L intercepted client-side. Verified against real headless Chromium.

**New:**
- `internal/input/dispatcher.go` — `Event` struct (SPEC §12 fields) + `Dispatch(page, ev)` switch.
- `internal/input/mouse.go` — `Move/Down/Up/Wheel` via `InputDispatchMouseEvent`; button map left/middle/right.
- `internal/input/keyboard.go` — `KeyDown/KeyUp` via `InputDispatchKeyEvent` with `codeToVK` map (Enter/Backspace/Tab/Esc/arrows/Delete/Home/End), modifier bitfield, `Text` for printables; `InsertText` via `InputInsertText` (non-US/IME).
- `internal/input/resize.go` — `Resize` via `page.SetViewport(EmulationSetDeviceMetricsOverride{DSF:1})`.
- `internal/session/input.go` — `sess.Input(ev)` forwarder (mirrors navigate.go).
- Tests: `input_test.go` (codeToVK + decoding), `integration_test.go` (click-lands, typing+Cyrillic, resize — real Chromium).

**Modified:**
- `internal/server/websocket.go` — `controlMessage` extended with all SPEC §12 input fields + cases mouse_move/mouse_down/mouse_up/wheel/key_down/key_up/insert_text/resize → `input.Dispatch` via session; `Touch()` activity; nav cases retained.
- `web/client.js` — canvas mouse/wheel capture (viewport coords, pre-scale), keydown/keyup capture with **Ctrl+L intercept** (preventDefault + urlbar.focus+select, not forwarded, both keydown & keyup), ResizeObserver → resize. No HTML injection.

## Requirements: INPUT-01..06 — delivered.

## Evidence
- Click-lands: Down+Up at button coords → `document.title == "CLICKED"` (1.25s).
- Typing: `"hello"` + Backspace → value `"hell"`; `InsertText("Привіт")` → value contains Cyrillic (1.26s).
- Resize: `Resize(1024,900)` → innerWidth/Height 1024/900; post-resize click lands (1.26s).
- Ctrl+L: client.js intercepts on both keydown+keyup (not forwarded).