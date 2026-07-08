---
author: engineer
responsible: architect
emitted_at: 2026-07-06T13:02:00.000Z
phase: 13
plan: "13-02"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/13-webrtc-signaling-negotiation-client/13-02-PLAN.md
subsystem: webrtc/client
tags: [RTC-04, RTC-05, signaling, negotiation]
completed: 2026-07-06
---

# Summary 13-02: client RTCPeerConnection + <video> + fallback + latency

**Requirement:** RTC-05 (+ client half of RTC-04). **Status:** COMPLETE + verified
end-to-end in a real browser.

## What shipped
- **`web/browser.html` + `web/style.css`** — a `<video id="rtcvideo">` overlaying
  the canvas (full window, `pointer-events:none` so input still reaches the canvas
  underneath, hidden until WebRTC connects).
- **`web/client.js`** — WebRTC negotiation client: on `caps.webrtc:true` +
  `RTCPeerConnection` support, `startWebRTC()` opts in
  (`select_transport{mode:"webrtc"}`), handles the server `webrtc_offer`
  (`setRemoteDescription`→`createAnswer`→`webrtc_answer`), trickle ICE both ways
  (buffered until the offer is applied), and `ontrack`→`<video>`. On `connected`
  it shows the video (canvas hidden); on failure/timeout (8 s) it `fallbackToWS()`
  — the WS canvas path kept running underneath, so there is never a blank screen.
  UI-01 holds: `<video>` plays a decoded media track, no remote HTML in the DOM.
- **Latency hook `window.__ggRTCStats`** (RTC-05, parallel to PERF-04's
  `__ggMetrics`): `requestVideoFrameCallback` (per-frame media time) +
  `getStats()` inbound-rtp (framesDecoded, jitterBufferDelay, fps), read
  out-of-band, bounded, no DOM injection.

## Two engine fixes this plan surfaced (real bugs caught by the E2E smoke)
- **Static-page sink-swap starvation** → `session.CacheFrame` + `SetSink` replay:
  a Sink installed after a static page stopped repainting was never seeded, so the
  WebRTC keepalive had no frame to re-encode (blank video). The session now caches
  the last frame and replays it to any newly-installed sink.
- **VP8 encoder dimension mismatch** (`frame 1365x768 != encoder 1366x768`) →
  `Conn.ensureEncoder`: the encoder now recreates (with a keyframe) when a frame's
  dimensions differ from the current encoder, so it tracks the actual client
  viewport (and mid-session resizes) instead of a fixed guess.

## Verified end-to-end (see 13-VERIFICATION + perf/BENCHMARKS.md Phase 13)
Real headless Chromium client: negotiates WebRTC over the WS and renders the live
VP8 `<video>` (readyState 4, 1365×768, animated content, `currentTime` advancing).
`--webrtc=false` → WS-binary canvas renders (fallback/coexistence proven).
**Latency:** receiver jitter-buffer delay ≈ 9.1 ms/frame at ~13 fps (composed
localhost e2e ≈ 30–40 ms) — falsifiable; GAP #2 addressed.

*Phase: 13-webrtc-signaling-negotiation-client*
