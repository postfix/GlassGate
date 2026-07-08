---
author: engineer
responsible: architect
emitted_at: 2026-07-06T13:00:00.000Z
phase: 13
plan: "13-01"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/13-webrtc-signaling-negotiation-client/13-01-PLAN.md
subsystem: webrtc/client
tags: [RTC-04, RTC-05, signaling, negotiation]
completed: 2026-07-06
---

# Summary 13-01: WS signaling + caps + Connected-gated sink swap + CLI

**Requirement:** RTC-04 (+ server half of RTC-05). **Status:** COMPLETE + verified.

## What shipped
- **`internal/server/webrtc_signal.go`** — `webrtcSignaler` (per WS connection):
  server-offer signaling over the existing WS control channel. `start()` mints a
  `webrtc.Conn` via `Server.rtc.TryStart` (concurrent cap), registers
  `OnICECandidate`→`webrtc_ice`, creates + sends the `webrtc_offer`, and wires the
  Conn's `OnConnected`/`OnClosed` hooks to the **Connected-gated sink swap**
  (`sess.SetSink(webrtc.NewSink(conn))` on connect; revert to the prior WS sink on
  close). `onAnswer(sdp)` applies the answer + flushes buffered ICE; `onRemoteICE`
  buffers candidates until the remote description is set.
- **`internal/server/websocket.go`** — `caps.webrtc = cfg.WebRTC.Enabled`;
  `controlMessage` gains `SDP` + `Candidate`; `readLoop` dispatches
  `select_transport{mode:"webrtc"}`→`start()`, `webrtc_answer`, `webrtc_ice`
  (all control-plane, enqueued via `sess.Send` — single-writer preserved).
- **`internal/server/http.go`** — `Server.rtc *webrtc.Manager`
  (`webrtc.NewManager(cfg.WebRTC.MaxSessions)`).
- **`internal/config/config.go`** — `--webrtc`, `--webrtc-bitrate`,
  `--webrtc-keyframe-sec` CLI flags overlaying `WebRTCConfig`.

## Shed-to-WS on failure (RTC-03 coexistence)
`start()` degrades to WS (no offer) on `cfg.WebRTC.Enabled==false`,
`webrtc.ErrAtCapacity` (over the concurrent cap), or `vp8.ErrNoCGO` (cgo-free
build). The client keeps its WS-binary sink until (and unless) WebRTC connects.

## Verified (see 13-VERIFICATION)
Real-browser smoke: `caps.webrtc:true`; on opt-in a valid `webrtc_offer` (m=video
VP8) is produced; the sink swaps to WebRTC on connect. `--webrtc=false` → the
client stays on WS-binary (canvas renders). Both build legs green; `go vet` clean.

*Phase: 13-webrtc-signaling-negotiation-client*
