---
author: engineer
responsible: architect
emitted_at: 2026-07-06T12:00:00.000Z
phase: 12
plan: "12-01"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/12-webrtc-server-transcode-lifecycle/12-01-PLAN.md
subsystem: webrtc/server
tags: [RTC-01, RTC-02, RTC-03, transcode, lifecycle]
completed: 2026-07-06
---

# Summary 12-01: internal/webrtc engine + WebRTCSink + loopback verify

**Requirement:** RTC-02. **Status:** COMPLETE + verified.

## What shipped
- **`internal/webrtc/webrtc.go`** — `Conn` (per-session pion v4 PeerConnection +
  VP8 `TrackLocalStaticSample` + `internal/vp8` encoder). `New(opts, release)`
  builds the custom MediaEngine (VP8 payload 96, RTCP feedback `nack`/`nack pli`/
  `ccm fir`), default interceptors, adds the track, and starts two goroutines:
  - `encodeLoop` — drains a latest-wins JPEG mailbox; per frame `jpeg.Decode` →
    `enc.Encode` → `track.WriteSample`. A keepalive ticker re-encodes the last
    frame when the source is idle (static page stays live). Keyframe forced on
    first post-connect frame, on RTCP PLI/FIR, and every `KeyframeInterval`.
    `Sample.Duration` = wall time since the previous sample.
  - `rtcpLoop` — drains `sender.ReadRTCP()`; a `PictureLossIndication`/
    `FullIntraRequest` sets an atomic `forceKey`.
  - `emit` gates on `connected` (set from `OnConnectionStateChange`) so a
    pre-negotiation push is a safe no-op (pion `WriteSample` no-ops then anyway).
  - `Close` (idempotent via `closeOnce`): stops both loops, closes the
    PeerConnection + encoder, `wg.Wait()`s them out, calls `release()`.
- **`internal/webrtc/sink.go`** — `Sink` implements `session.FrameSink`; forwards
  only `jpeg` payloads (VP8 transcode needs JPEG) to `Conn.PushFrame`
  (latest-wins, never blocks the CDP loop).
- **pion/webrtc/v4 v4.2.16** added (pure Go). `CGO_ENABLED=0` compiles; `New`
  returns `vp8.ErrNoCGO` there.

## Verification (hard bar)
`internal/webrtc/webrtc_test.go` (`//go:build cgo`) — an in-process pion loopback
(no browser, no WS): server `Conn.PC()` offers a sendonly VP8 track, a default
receiver PeerConnection reassembles RTP via `samplebuilder`+`codecs.VP8Packet`
and decodes with `internal/vp8.Decode`:
- `TestLoopbackDecodesMovingFrames` — first delivered frame is a VP8 keyframe
  (`data[0]&1==0` + start code `9d 01 2a`) and ≥1 frame decodes to a non-blank
  image. **The full pipeline is proven end-to-end, not stubbed.**
- `TestKeepaliveStaticPage` — after one push the source idles yet frames keep
  decoding (keepalive re-encode).
- `TestForcedPLIYieldsKeyframe` — receiver `WriteRTCP` a PLI (KeyframeInterval=30s
  so no periodic keyframe masks it) → a keyframe arrives.
- `TestWriteSampleGatedBeforeConnected` — pre-connect push is a safe no-op; frames
  flow after negotiation.
- `TestNewClosesOnEncoderErr` — 0×0 dims → error, no PeerConnection/goroutine leak.

`go test -count=1 -race ./internal/webrtc/...` PASS (6.4s); `-count=3` stable.

*Phase: 12-webrtc-server-transcode-lifecycle*
