---
phase: "05"
name: "Input (Mouse, Keyboard, Resize)"
created: 2026-07-05
author: architect
responsible: architect
artifact_kind: context
status: locked
phase_type: implementation
hard_bar: false
security_relevant: false
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/research/ARCHITECTURE.md
  - .planning/research/PITFALLS.md
  - SPEC.md
---

# Phase 5: Input (Mouse, Keyboard, Resize) - Context

**Goal:** The user can click, scroll, type (incl. non-US text), use local shortcuts
safely, and resize — with client canvas coordinates mapping 1:1 to the remote viewport
and staying correct across resize.

**Contract (Hoare):**
`{P: session shows live frames (Phase 4); WS read-loop dispatches control msgs (Phase 3)}` →
`{Q: mouse_move/down/up/wheel dispatch to CDP with 1:1 viewport coords; key_down/up +
insert_text type into the page (Enter/Backspace work; Cyrillic via insert_text); Ctrl+L
is intercepted client-side (never reaches the page); resize updates the device-metrics
viewport and keeps click coordinates correct.}`

**Requirements delivered:** INPUT-01, INPUT-02, INPUT-03, INPUT-04, INPUT-05, INPUT-06.

## Decisions

- **Raw CDP input (`internal/input`):** use `proto.InputDispatchMouseEvent` (move/down/up + wheel via type `mouseWheel` with deltaX/deltaY), `proto.InputDispatchKeyEvent` (keyDown/keyUp with `Key`,`Code`,`WindowsVirtualKeyCode`,`Text`), `proto.InputInsertText` (IME/non-US). Raw proto (not `page.Mouse`/`page.Keyboard`) for exact client-canvas→viewport 1:1 coordinates (SPEC §14.4). Split: `dispatcher.go` (dispatch entry + WS-event decode), `mouse.go`, `keyboard.go`, `resize.go`.
- **Coordinate mapping (Pitfall 4):** the client sends **viewport coordinates already scaled** — device scale factor is **pinned to 1** (viewport override from Phase 2/4 uses DeviceScaleFactor=1), so the server maps client (x,y) → CDP (x,y) 1:1. If the client canvas is CSS-scaled, the CLIENT pre-scales before sending (client.js). Server trusts the received coords.
- **Keyboard (Pitfall 5):** `key_down`/`key_up` carry `key`,`code`,`ctrl/alt/shift/meta` from the browser KeyboardEvent; build the CDP `InputDispatchKeyEvent` with proper `Key`/`Code`/modifiers/`WindowsVirtualKeyCode` (a small code→VK map for the common keys: Enter, Backspace, Tab, arrows, etc.) and `Text` for printable chars. `insert_text` → `InputInsertText{Text}` for reliable non-US/IME entry. **Ctrl+L is intercepted in client.js** (focuses the local URL bar, `preventDefault`, NOT forwarded) — SPEC §19 step 6.
- **Resize (`resize.go`):** `resize{width,height,device_scale_factor}` → `page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{Width,Height,DeviceScaleFactor:1,Mobile:false})` (keep DSF=1). A **resize barrier**: track the current viewport generation; input events carrying a stale viewport (if the client tags them) are dropped, or simply re-validate coords against the current size. Frames after resize match the new size (screencast already reflects viewport).
- **WS control messages (extend read-loop + controlMessage struct):** `mouse_move{x,y}`, `mouse_down{x,y,button,click_count}`, `mouse_up{...}`, `wheel{x,y,delta_x,delta_y}`, `key_down{key,code,ctrl,alt,shift,meta}`, `key_up{...}`, `insert_text{text}`, `resize{width,height,device_scale_factor}` (SPEC §12.2–12.9). Update `LastActivityAt` on input.
- **Client (`web/client.js`):** capture mouse (move/down/up/wheel) on the canvas → send viewport coords (pre-scale if canvas CSS-scaled), keydown/keyup → send (intercept Ctrl+L locally), resize observer → send resize. Do not inject HTML.

## Discretion Areas
- Exact code→WindowsVirtualKeyCode table scope (cover Enter/Backspace/Tab/Esc/arrows/Delete + let printable chars ride `Text`).
- Mouse button enum mapping (left/middle/right → CDP button).
- Resize barrier mechanism (generation counter vs coord clamp) — either is fine.
- Throttling mouse_move on the client (optional).

## Deferred Ideas
- Touch input, gestures → out of scope (SPEC §3 mobile).
- Full IME composition events → insert_text covers the POC need.

## Verification (QA, real Chromium headless)
- `go build/vet/test -race` clean; browser tests skip-if-absent + time-bounded.
- **Click lands (integration):** serve a local test page (httptest + allow-private) with a button that mutates DOM/state on click; dispatch a mouse_down+up at the button's coordinates; read back page state (`page.MustEval`) to confirm the click registered at the right place.
- **Typing (integration):** focus an `<input>` (click it), dispatch key events for a string incl. Enter/Backspace; assert the input value. **Non-US:** `insert_text` a Cyrillic string; assert the value equals it.
- **Resize (integration):** dispatch resize; assert `window.innerWidth/Height` (via eval) changed; a click at a coordinate valid only in the new size lands correctly.
- **Ctrl+L intercept:** client-side behavior (client.js preventDefault + focus URL bar; not forwarded) — verified by inspection / a client-logic note (no server round-trip).
- Unit: code→VK mapping table; WS event decoding.
