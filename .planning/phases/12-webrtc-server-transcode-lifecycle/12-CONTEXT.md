---
author: architect
responsible: architect
emitted_at: 2026-07-06T10:15:00.000Z
phase: 12
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/11-webrtc-feasibility-gate/11-01-SUMMARY.md
  - perf/vp8-transcode-gate.json
  - .planning/research/PITFALLS.md
phase_type: implementation
hard_bar: true
security_relevant: false
design_fork: false
---

# Phase 12: WebRTC Server Transcode & Lifecycle — Context

**Gathered:** 2026-07-06 (in-band). Unblocked: Phase 11 gate = **GO**
(`perf/vp8-transcode-gate.json`, streaming p95 26.2 ≤ 33.33 CPU-ms/frame);
`internal/vp8` cgo libvpx encoder + decoder present; libvpx 1.15.0 installed.

<domain>
## Phase Boundary

The server produces a **live per-session VP8 track** from the CDP screencast
source and proves it **without a browser client** (in-process pion loopback).
Requirements **RTC-02** (server media pipeline) + **RTC-03** (enforced cap +
leak-free lifecycle).

**In scope:**
- `internal/webrtc`: per-session pion `PeerConnection` + a VP8
  `TrackLocalStaticSample`, fed by a JPEG→I420→VP8 transcode (the `internal/vp8`
  encoder wired to `WriteSample`).
- Wall-clock `media.Sample.Duration`; **idle keepalive** so a *static* page
  stays live (CDP emits only on repaint — a still page would otherwise stall the
  RTP flow).
- `WriteSample` **gated on `PeerConnectionStateConnected`** (pion `WriteSample`
  silently no-ops before negotiation — PITFALLS).
- **RTCP keyframe handling:** MediaEngine advertises `nack` + `nack pli` +
  `ccm fir`; an initial keyframe on connect; a received PLI/FIR forces a keyframe
  on the next encode; the `RTPSender.Read` loop is drained unconditionally.
- **Enforced concurrent-session cap** (`cfg.WebRTC.MaxSessions`, default 4 from
  the gate) as a runtime admission gate; an over-cap acquire fails so the caller
  (Phase 13 negotiation) sheds to WS-binary.
- **Leak-free lifecycle:** a `WebRTCSink` (implements `session.FrameSink`) +
  `Session.SetWebRTCStop`/`stopWebRTC` wired into `Manager.Close` **between
  `cancel()` and `launched.Stop()`**; PeerConnection + encoder + RTCP-reader
  goroutines and the cap slot all released on every teardown trigger.
- **No-client loopback verification:** an in-process pion *receiver*
  PeerConnection connected to the server side (SDP/ICE exchanged directly, no
  WS), that depacketizes VP8 and **decodes it via `internal/vp8.Decode`** to
  prove real frames flow — including on a static page (keepalive) and after a
  forced PLI (keyframe).

**Not in scope (Phase 13):** WS signaling (offer/answer/ICE over the control
channel), `caps.webrtc:true`, the Connected-gated sink swap in the live server,
the browser `<video>` client, glass-to-glass latency. Phase 12 builds the engine
and proves it in isolation; Phase 13 negotiates it with a real client.

## The bar (hard, falsifiable)

1. A pion loopback receiver **decodes a non-blank VP8 frame** produced by the
   server track — from a moving page AND a static page (keepalive) — and a
   forced PLI yields a decodable keyframe. (Not "WriteSample returned nil";
   frames must be *received and decoded*.)
2. The cap is **enforced**: the (cap+1)th `TryAcquire` fails; `Release` frees a
   slot; unit-proven.
3. `-race` clean; after N create→close cycles the goroutine count returns to
   baseline (leak audit) across teardown triggers incl. the crash path
   (`Manager.Close` → `stopWebRTC`).
4. Both build legs stay green: cgo (WebRTC live) and `CGO_ENABLED=0` (WebRTC
   reports unavailable via `vp8.ErrNoCGO`; WS/JPEG fallback intact).
</domain>

<decisions>
## Implementation Decisions

- **D-01 — new `internal/webrtc` package (pure Go).** pion/webrtc **v4** is
  pure Go, so the package needs **no build tag**: it imports `internal/vp8`,
  whose `!cgo` stub returns `vp8.ErrNoCGO` from `NewEncoder`. Under
  `CGO_ENABLED=0` the package compiles and WebRTC simply reports unavailable at
  construction — the fallback build stays green (mirrors how the codec layer
  degrades). Only the VP8-**decoding** loopback test carries `//go:build cgo`.
- **D-02 — transcode runs in a dedicated per-session encoder goroutine**, fed
  by a **1-slot latest-wins** channel from `WebRTCSink.SendFrame`. This is not a
  genuine fork: the idle-keepalive timer must own a goroutine regardless, and
  routing the transcode there also keeps the p95≈26 ms VP8 encode **off the CDP
  screencast event loop** (which must stay responsive to ack frames — Pitfall 2).
  `SendFrame` therefore only forwards the raw JPEG payload + dims (latest-wins,
  never blocks the producer); decode + I420 + VP8 + `WriteSample` all happen in
  the encoder goroutine. Recorded as a typed decision below.
- **D-03 — idle keepalive.** The encoder goroutine runs a ticker
  (`cfg.WebRTC.KeepaliveInterval`, default 1s). On a tick with no new frame
  since the last encode, it re-encodes the **last decoded image** (kept in the
  goroutine; not re-decoded) so the RTP flow never stalls on a static page.
  Periodic keyframes also come from this path.
- **D-04 — Connected gate + wall-clock duration.** An atomic connection-state
  flag (set from `OnConnectionStateChange`) gates `WriteSample`; frames encoded
  before Connected are dropped (WriteSample would no-op). The first frame after
  Connected is a forced keyframe. `media.Sample.Duration` = wall time since the
  previous delivered sample (pion derives RTP timestamps from it).
- **D-05 — RTCP keyframe path.** `MediaEngine.RegisterCodec` for VP8 with
  `RTCPFeedback` = `{nack, nack pli, ccm fir}`. A goroutine loops
  `RTPSender.Read` (draining always, else the interceptor buffer fills); on a
  `rtcp.PictureLossIndication`/`FullIntraRequest` it sets an atomic `forceKey`
  the next encode consumes.
- **D-06 — concurrent cap = admission counter.** An atomic counter in a small
  `webrtc.Manager` (or free functions over an atomic): `TryAcquire()` succeeds
  iff live < `MaxSessions`; `Release()` decrements once (idempotent per Conn).
  Phase 12 builds + unit-tests it; Phase 13 calls it at negotiation and sheds to
  WS-binary on failure.
- **D-07 — lifecycle wiring mirrors `streamStop`.** `Session` gains
  `webrtcStop func()` + `SetWebRTCStop` + `stopWebRTC` (mutex-guarded,
  nil-safe, idempotent). `Manager.Close` calls `s.stopWebRTC()` right after
  `s.cancel()` and before `s.launched.Stop()`. `Conn.Close()` closes the
  PeerConnection (ending its goroutines), closes the encoder, and releases the
  cap slot — idempotent (once).
- **D-08 — config.** New `WebRTCConfig{ Enabled bool; BitrateKbps int;
  KeyframeIntervalSec int; MaxSessions int; KeepaliveInterval Duration }`.
  Defaults: `Enabled:true`, `BitrateKbps:2000` (the gate's incumbent),
  `KeyframeIntervalSec:2`, `MaxSessions:4`, `KeepaliveInterval:1s`. CLI knobs
  land in Phase 13 (RTC-04); Phase 12 only needs the struct + defaults + YAML.
</decisions>

<canonical_refs>
- `internal/vp8` — `NewEncoder(w,h,bitrateKbps,fps,cpuUsed)`, `Encode(img, forceKey)`,
  `Decode(frame)` (cgo); `ErrNoCGO` stub (!cgo). The transcode engine + the
  loopback verifier's decoder.
- `internal/session` — `FrameSink` seam, `Session` struct (`streamStop` pattern
  to mirror), `Manager.Close` teardown order.
- `internal/stream/screencast.go` — the source: `sess.Sink().SendFrame(...)` per
  frame with the encoded JPEG payload + `format`.
- `perf/vp8-transcode-gate.json` — GO; ceiling 33.33 CPU-ms/frame; cap 4;
  encoder = realtime CBR, g_threads=1, cpu-used=8.
- `.planning/research/PITFALLS.md` — pion `WriteSample` no-ops before
  negotiation; RTCP PLI keyframe handling; drain `RTPSender.Read`.
</canonical_refs>

<specifics>
- pion/webrtc **v4** (`github.com/pion/webrtc/v4`), `pion/rtp`, `pion/rtcp`,
  `pion/webrtc/v4/pkg/media` for `media.Sample`. Verify exact API surface with
  `go doc` at implementation time (verify-don't-recall).
- Validity gate (mirrors Phase 11): a received keyframe must decode to a
  non-blank image; the VP8 keyframe start code is `9d 01 2a`.
- The loopback test uses `HeadlessNew`-free, browser-free pion only — a pure Go
  test, fast, deterministic; gated `//go:build cgo` (needs the VP8 decoder).
- Leak audit: `runtime.NumGoroutine()` before/after N cycles with a settle
  window; `-race` on the webrtc + session packages.

## Records

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-12-transcode-goroutine
  subject_ref: phase-12-webrtc-transcode-placement
  statement: "the JPEG->VP8 transcode + WriteSample run in a dedicated per-session encoder goroutine, not on the screencast goroutine"
  author: architect
  chosen: "a dedicated per-session encoder goroutine fed by a 1-slot latest-wins channel from WebRTCSink.SendFrame"
  why: "the idle-keepalive ticker must own a goroutine regardless; it keeps the p95~26ms VP8 encode off the CDP screencast event loop (Pitfall 2); latest-wins forwarding means the sink never blocks the frame producer (SPEC 14.5)"
  status: locked
  dependency_scope: local_only
  rejected_alternatives:
    - alternative: "transcode synchronously in SendFrame on the screencast goroutine"
      reason: "no home for the keepalive timer and couples encode latency to the CDP loop"
```
</specifics>

---

*Phase: 12-webrtc-server-transcode-lifecycle*
