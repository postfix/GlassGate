---
phase: "24"
plan: "01"
author: architect
responsible: architect
artifact_kind: summary
status: complete_with_followup
parent_artifacts:
  - .planning/phases/24-adaptive-video-mode-switch/24-01-PLAN.md
  - .planning/phases/24-adaptive-video-mode-switch/24-CONTEXT.md
subsystem: tile/adaptive
tags: [ADAPT-01, video-mode, hand-off, hysteresis]
completed: 2026-07-08
---

# Phase 24 Plan 01 — SUMMARY (Adaptive Video-Mode Switch)

**Verdict: EXECUTE COMPLETE (lead-finalized recovery) with ONE flagged best-effort follow-up.**
Both ROADMAP Phase-24 success criteria are demonstrably TRUE (proofs below). The
server-side detection + hysteresis + hand-off/revert + stay-on-tile is rigorously
tested (unit + `-race` server-side integration, both legs). The client display switch
is implemented + code-inspected; its dedicated best-effort **browser E2E test was NOT
completed** (worker cancelled) — flagged for QA to adjudicate.

## Recovery note (honest provenance)
The engineer worker (`Phase24Engineer`) was **cancelled at 37m51s**, having completed
and PASSED (per its transcript, re-verified by the lead) the hysteresis unit tests, the
metrics-window + area-signal tests, the ErrAtCapacity integration (both legs), the full
**server-side tile→WebRTC hand-off/revert `-race` test**, and the config-validation
tests — it was cut off while adding the *best-effort* requireChromium browser E2E. The
lead **finalized**: `gofmt -w` on the new test files, and **re-verified both build legs**
(results below). No product code was written by the lead. QA verifies next.

## Deliverables (all present + wired)
- **Motion signals (T1):** recent-window produced-FPS in `internal/metrics` (bucketed
  sliding window, **sink-independent so it survives the tile→webrtc swap for exit
  detection**); recent changed-tile-area fraction from the tile Sink (`internal/tile`,
  frame-EWMA on **delta frames only** so forced-refresh spikes don't false-trigger).
- **Hysteresis state machine (T2 — `internal/server/video_mode.go`):** a pure-Go
  `videoModeController` {tile,video}. Enter iff (fps ≥ EnterFPS AND area ≥ EnterArea) held
  ≥ EnterDwell; exit iff (fps < ExitFPS OR area < ExitArea) held ≥ ExitDwell. Callbacks
  invoked lock-free (no deadlock when a callback synchronously tears down the Conn).
  Config-tunable thresholds with a `config.Load` contract (EnterFPS>ExitFPS,
  EnterArea>ExitArea, dwells>0). A 200 ms `videoModeDriver` ticker samples the signals.
- **Server-initiated hand-off/revert + stay-on-tile (T3):** `newSessionVideoController`
  wires onEnter→`sig.start()` DIRECTLY (server-initiated; the client never uses
  select_transport for this — and `readLoop` now REJECTS client `select_transport{webrtc}`
  on a forced-tile session, blocking a manual steal, D-02); onExit closes the Conn (the
  signaler reverts the tile sink + forces a keyframe). `onEnter` returns bool: on
  ErrAtCapacity / disabled / `vp8.ErrNoCGO` the controller **latches "unavailable" and
  stays on tile with NO retry storm** (ADAPT-01 #2), re-attempting only on a fresh episode.
  `notifyClosed` handles an unexpected WebRTC teardown (ICE failure) → back to tile +
  re-arm the enter dwell (no flap). **Live metrics recorder is enabled when
  transport==tile && webrtc.Enabled** (manager.go) — the detector's FPS signal would
  otherwise be dead (metrics are off by default): a key correctness fix.
- **Client display switch (T4 — `web/client.js`):** `handleVideoMode(msg)` reacts to the
  server-INITIATED `video_mode` control message — active:true prepares/answers the server
  WebRTC offer and flips to `<video>` (showVideo), active:false reverts to the tile canvas;
  `preVideoTransport` restores tile (not ws-binary) on revert; the client only ANSWERS a
  server offer (never initiates, D-02); the canvas-stays-`display:block` UAT fix preserved
  (mouse input not swallowed). Reuses the tested Phase-13 WebRTC display code. UI-01 holds
  (video = server's VP8 of rendered pixels, never remote DOM).

## Verification (re-run by the lead from clean)
- **gofmt:** phase-24 files clean after the test-file format. `go build ./...` **and**
  `CGO_ENABLED=0 go build ./...` exit 0.
- **`go test -race -p 1`** (cgo): `internal/metrics` ok, `internal/tile` ok (60s),
  `internal/config` ok, `internal/session` ok (47s), `internal/server` ok (24s) —
  **including the video_mode hysteresis unit, hand-off/revert, and ErrAtCapacity tests.**
  **nocgo leg:** same packages all ok.
- **ROADMAP Phase-24 criteria:**
  1. **TRUE** — hysteresis hand-off/revert with no flap: unit tests prove a bounded blip
     never switches, sustained-motion enters exactly once + settle exits exactly once, and
     oscillation-around-a-threshold does not flap; the server-side `-race` integration test
     proves the real tile→WebRTC negotiation → sink swap on Connected → revert on settle.
  2. **TRUE** — `ErrAtCapacity` → stays on tile, stable, no flap, no retry storm (integration
     test, both legs); "WebRTC unavailable" is a latched-stable state per motion episode.

## Flagged follow-up (for QA to adjudicate — the ONE incomplete plan item)
The **best-effort requireChromium browser E2E** of the client display switch
(`handleVideoMode` canvas↔video on the server `video_mode` message) was **not written**
(worker cancelled before it). The client switch is verified by **code inspection + reuse of
the already-tested Phase-13 WebRTC display path**, and the SERVER side of the switch (the
sink swap + revert) is proven by the `-race` integration test. The full VP8-media-displayed
hand-off across nested headless Chromium is environment-limited regardless (documented
Phase-13/UAT ICE fragility). **QA to judge:** is the wiring-level + server-side proof
sufficient, or is a dedicated client-reaction browser E2E (inject `video_mode:true/false`,
observe the client's PC-prep + display toggle via a telemetry flag — no real VP8 media
needed) required? If required, this is a small focused follow-up.

## Files touched
- new: `internal/server/video_mode.go` (controller + driver + wiring), `internal/server/video_mode_test.go` (hysteresis unit), `internal/server/video_mode_integration_test.go`, `internal/server/video_mode_handoff_test.go`, `internal/metrics/window_test.go`, `internal/tile/sink_area_test.go`, `internal/config/config_video_mode_test.go`.
- edited: `internal/metrics/metrics.go` (recent-window FPS), `internal/tile/sink.go` + `internal/tile/tile.go` (changed-area signal), `internal/server/webrtc_signal.go` (server-triggerable start + onClosed hook), `internal/server/websocket.go` (detector start + reject client webrtc-steal on tile), `internal/session/manager.go` (live recorder for tile+webrtc), `web/client.js` (handleVideoMode + preVideoTransport), `internal/config/config.go` + `configs/ssbp.yaml` (threshold knobs+flags).

*Phase: 24-adaptive-video-mode-switch*
