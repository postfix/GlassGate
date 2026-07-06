---
author: architect
responsible: architect
emitted_at: 2026-07-06T11:30:00.000Z
phase: 13
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/12-webrtc-server-transcode-lifecycle/12-CONTEXT.md
  - perf/BENCHMARKS.md
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 13: WebRTC Signaling, Negotiation & Client — Context

**Gathered:** 2026-07-06 (in-band). Builds directly on the Phase-12
`internal/webrtc.Conn` (PeerConnection + VP8 track + transcode + lifecycle),
which is loopback-verified. This phase connects it to a REAL browser client.

<domain>
## Phase Boundary

The browser client **negotiates and renders** the WebRTC VP8 stream, **coexisting
with** and **falling back to** the WS binary path, over the **existing** WS
control channel — no second socket, no protocol family change beyond additive
control messages. Requirements **RTC-04** (config/CLI knobs) + **RTC-05**
(falsifiable latency).

**In scope:**
- **Signaling over the existing WS** (server-offer): SDP offer/answer + trickle
  ICE ride the WS as additive control messages (`webrtc_offer`/`webrtc_answer`/
  `webrtc_ice`). The `caps` handshake flips `webrtc:true` (from
  `cfg.WebRTC.Enabled`).
- **Connected-gated sink switch:** the session's active `FrameSink` swaps to the
  Phase-12 `webrtc.Sink` only when the `Conn` reaches Connected (screencast
  frames then route to VP8); on WebRTC failure/close it reverts to the WS sink
  (the always-available fallback). No new protocol vs Phase 9 — the swap reuses
  `sess.SetSink`.
- **Client:** on `caps.webrtc:true` + `RTCPeerConnection` support, the client
  opts in (`select_transport{mode:"webrtc"}`); it renders the VP8 track
  (`ontrack` → `<video>`) and **falls back** to the WS canvas path if WebRTC
  does not connect within a timeout or errors.
- **Config/CLI:** `--webrtc` (enable/disable) + encoder knobs (bitrate, keyframe
  interval) settable via config + CLI and take effect (RTC-04).
- **Latency (RTC-05, falsifiable):** WebRTC glass-to-glass measured via the
  PERF-04 hook — `<video>` `requestVideoFrameCallback` (RTP-timestamp / mediaTime
  → rAF) or `getStats()` `inbound-rtp` (jitterBufferDelay/framesDecoded) —
  compared to the frozen Phase-8 baseline + the shipped WS-binary default, so the
  low-latency claim can be **refuted**, not just asserted.

**Not in scope:** Phase 14 (invariant re-verification + leak matrix across
transports incl. WebRTC — the cross-transport audit).

## The bar (hard, falsifiable)
1. A real browser negotiates WebRTC over the WS and renders the VP8 `<video>`;
   killing/refusing WebRTC (e.g. block the codec) makes the client fall back to
   the WS canvas and keep streaming — proven, not assumed.
2. `--webrtc=false` disables the path (`caps.webrtc:false`, no offer); bitrate/
   keyframe knobs measurably change the encoder.
3. A WebRTC glass-to-glass latency number exists, measured by the PERF-04 hook,
   recorded next to the WS-binary + base64 numbers in `perf/BENCHMARKS.md`
   (closes GAP #2). The comparison is honest about method + caveats.
4. v1.0 invariants hold at the seams touched here (single-writer WS unchanged —
   signaling is control messages through `sess.Send`; UI-01 — `<video>` renders a
   media track, never remote HTML). Full re-verification is Phase 14.
</domain>

<decisions>
## Implementation Decisions

- **D-01 — server-offer signaling.** The server owns the track, so on
  `select_transport{mode:"webrtc"}` it `mgr.TryStart`s a `Conn`, creates the
  offer from `Conn.PC()`, and sends `webrtc_offer`. Rationale: the browser then
  only answers (no client-side recvonly transceiver / renegotiation dance); the
  m-line in the offer makes `ontrack` fire. Recorded below.
- **D-02 — opt-in via the existing `select_transport`.** Extends the Phase-9
  channel with `mode:"webrtc"` (forward-compatible; no new opt-in protocol). The
  client keeps its WS-binary sink active until WebRTC connects, so there is
  never a gap.
- **D-03 — Connected-gated swap + revert.** The server swaps `sess.SetSink` to
  `webrtc.Sink` in the `Conn`'s `OnConnectionStateChange`→Connected; it remembers
  the prior WS sink and reverts on Failed/Closed. The WS screencast never stops —
  both transports draw from the same latest-wins frame source; only the sink
  differs.
- **D-04 — over-cap + disabled + cgo-free → shed to WS.** `mgr.TryStart`
  returning `ErrAtCapacity`, `cfg.WebRTC.Enabled==false`, or `vp8.ErrNoCGO`
  (cgo-free build) all mean: do not offer; the client stays on WS-binary. Graceful,
  never an error surfaced to the user.
- **D-05 — CLI knobs** (RTC-04): add `--webrtc` (bool), `--webrtc-bitrate`,
  `--webrtc-keyframe-sec` to `config.Load` (mirror the Phase-10 `--codec`/
  `--quality` flag pattern); they overlay onto `WebRTCConfig`.
- **D-06 — latency measurement** (RTC-05): a client-side WebRTC latency hook
  parallel to `__ggMetrics` (e.g. `__ggRTCStats` via `requestVideoFrameCallback`
  + periodic `getStats`), read out-of-band by the perf harness; a runner records
  the WebRTC number vs the frozen baseline into `perf/BENCHMARKS.md` (GAP #2).
</decisions>

<canonical_refs>
- `internal/webrtc` (Phase 12) — `Conn.PC()` (signaling), `webrtc.NewSink(conn)`,
  `webrtc.Manager.TryStart`, `ErrAtCapacity`.
- `internal/server/websocket.go` — `caps`, `handleWS` connect sequence,
  `controlMessage` + `readLoop` dispatch, `selectTransport`/`SetSink` swap.
- `web/client.js` — `handleCaps` (add webrtc branch), `send`, the WS message
  router; `web/browser.html` — add the `<video>` element.
- `perf/BENCHMARKS.md` + `web/client.js __ggMetrics` + `perf/netem.go` — the
  PERF-04 latency harness GAP #2 plugs into.
- `.planning/research/PITFALLS.md` — trickle ICE ordering; `ontrack` timing.

## Security note (why security_relevant: true)
WebRTC negotiation opens an ICE surface: the server gathers host candidates
(local IPs) and exchanges them over the WS. For the localhost/trusted-network
POC this matches the existing posture (WS Origin check already disabled, SPEC §4),
but it is new attack surface — the milestone-close security review must cover
SDP/ICE handling, the RTCP reader's input trust, and that no target HTML/JS ever
reaches the client via the media path (UI-01 holds — it is a decoded VP8 track).
</canonical_refs>

<specifics>
## Records

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-13-server-offer-signaling
  subject_ref: phase-13-webrtc-signaling-direction
  statement: "WebRTC signaling is server-offer over the existing WS control channel"
  author: architect
  chosen: "server creates the SDP offer from Conn.PC() on client opt-in; client answers; trickle ICE both ways over the existing WS"
  why: "the server owns the sendonly VP8 track, so the offer's m-line makes the browser ontrack fire with no client-side transceiver/renegotiation; it reuses the single-writer WS (sess.Send) for signaling — no second socket, no protocol-family change (XPORT-05 seam)"
  status: locked
  dependency_scope: local_only
  rejected_alternatives:
    - alternative: "client-offer"
      reason: "forces the client to declare a recvonly transceiver and a renegotiation round-trip for a track it does not originate"
```
</specifics>

---

*Phase: 13-webrtc-signaling-negotiation-client*
