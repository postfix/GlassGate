---
phase: "04"
plan: "01"
name: "Rendering Pipeline"
author: engineer
responsible: engineer
artifact_kind: summary
status: locked
parent_artifacts:
  - .planning/phases/04-rendering-pipeline/04-01-PLAN.md
---

# Phase 4 Summary — Rendering Pipeline (Screencast)

## Delivered

CDP screencast → base64 JPEG → WebSocket → canvas, with mandatory frame-ack, FPS cap,
and 1-slot latest-wins backpressure. Single-writer WS invariant preserved.

**New:**
- `internal/stream/screencast.go` — `Start(page,sess,cfg,log) (stop,err)`: `PageStartScreencast{Jpeg, Quality, EveryNthFrame=max(1,60/MaxFPS)}`; one `EachEvent(PageScreencastFrame)` goroutine that **acks FIRST** (`PageScreencastFrameAck`) then `sess.SendFrame`; per-session atomic seq; idempotent nil-safe stop (`sync.Once` cancel + `PageStopScreencast`). Frame envelope `Data []byte` re-encodes to base64 exactly once via json.Marshal (rod decodes the CDP wire string to raw JPEG on unmarshal) — no double-encoding.
- Tests: `stream/screencast_integration_test.go` (ack-keeps-alive + post-nav, real headless Chromium), `session/screencast_test.go` (backpressure + lifecycle, no browser).

**Modified:**
- `internal/session/session.go` — `frames chan []byte` (cap 1) + `SendFrame` (latest-wins, no-op after Close) + `Frames()`; `streamStop`/`SetStreamStop`/`stopStream` (nil-safe idempotent).
- `internal/server/websocket.go` — `writePump` adds `case f := <-frames:` (still one writer); `handleWS` starts the screencast on connect + stores the stop func.
- `internal/session/manager.go` — `Close` calls `stopStream()` before killing the browser.
- `web/client.js` — draws base64 JPEG into the canvas via `Image.onload`, sizes to frame w/h; no HTML injection.

## Requirements: STREAM-01, STREAM-02, STREAM-03 — delivered.

## Evidence
Ack test: **28 frames in 2s** (≥5 required; ~1 without the ack) — 1366×768, valid JPEG (FF D8). Post-nav: 22 frames/1.5s. Backpressure: 1000 `SendFrame` with no consumer → never blocked, len ≤1, newest kept. Headless-new sufficed (no xvfb needed).
