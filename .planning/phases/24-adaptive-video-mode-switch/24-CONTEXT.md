---
author: architect
responsible: architect
emitted_at: 2026-07-08T01:20:00.000Z
phase: 24
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - internal/server/webrtc_signal.go
  - internal/tile/sink.go
  - internal/metrics/metrics.go
phase_type: implementation
hard_bar: true
security_relevant: false
design_fork: false
---

# Phase 24: Adaptive Video-Mode Switch — Context

**Gathered:** 2026-07-08 (in-band; builds on Phase 23 tile + Phase 13 WebRTC).
**Status:** Ready for planning

<domain>
## Phase Boundary

Make the transport hold up across content types: **detect real video** (sustained
near-cap frame production over a large changed-tile area) and **hand off
tile→WebRTC/VP8**, **revert on settle**, **without flapping** (hysteresis), and
**without assuming WebRTC is always available** (ErrAtCapacity → stay on tile).
**Requirement: ADAPT-01.** **Depends on:** Phase 23 (working tile transport),
Phase 13 (WebRTC path).

**In scope:** a motion detector (recent-window produced-FPS + changed-tile-area
signal), a hysteresis state machine (tile ↔ video), the server-initiated tile→WebRTC
hand-off + revert, the ErrAtCapacity/WebRTC-unavailable stay-on-tile stable state,
the client display switch (canvas ↔ video), config-tunable thresholds.
**Not in scope:** the measured tile-vs-ws-binary-vs-WebRTC default-transport decision
(PERF-07 = Phase 25); the final invariant re-verification + leak audit (Phase 26).
</domain>

<decisions>
## Implementation Decisions

### Hand-off mechanism — on-demand, server-INITIATED (resolved by ADAPT-01)
- **D-01:** the hand-off is **on-demand server-initiated WebRTC negotiation** at the
  switch, NOT a dormant WebRTC PC negotiated upfront. ADAPT-01's "**on
  `webrtc.ErrAtCapacity` stay on tile**" semantics REQUIRE the capacity check to
  happen AT the switch — which only design works if WebRTC is negotiated on-demand
  when the detector fires (a dormant-upfront PC would hit ErrAtCapacity at connect,
  not at the switch, and would burn a cap slot per tile session). So: motion
  detected → the server triggers the existing `webrtcSignaler.start()`
  (currently client-initiated via `select_transport{webrtc}`) → server-offer SDP →
  on `Connected` the sink swaps tile→`webrtc.Sink` (the existing mechanism at
  `webrtc_signal.go:208`); on settle the WebRTC Conn closes and the sink reverts to
  the tile Sink (`webrtc_signal.go:219` already reverts to the previous sink).
- **D-02 (un-suppress WebRTC for tile):** today `websocket.go` SUPPRESSES the
  `caps.webrtc` advertisement when tile is forced ("advertising webrtc alongside
  forced tile would let the video path steal the screen"). Phase 24 makes WebRTC
  **available to a tile session for the ADAPT hand-off ONLY** — the server, not the
  client's manual `select_transport`, initiates it, and only on detected video. The
  client must NOT be able to manually steal to video; the switch is server-driven.

### Motion detection signals
- **D-03 (recent-window produced-FPS):** `metrics.Snapshot().ProducedFPS` is a
  session-TOTAL average — too slow to react. Add a **recent-window** produced-FPS
  (e.g. a short sliding window / EWMA over the last ~1–2 s) as the "near-cap
  production" signal. Reuses the existing `RecordProduced` counter; the window is new.
- **D-04 (changed-tile-area signal):** the tile `Sink.buildFrame` already knows the
  changed-tile count per frame (⇒ changed AREA fraction = changed tiles / total
  tiles). Expose a per-frame changed-tile-fraction signal (a recent-window mean) for
  the detector. Real video = high produced-FPS AND large changed-area; a static
  document = ~0 changed-area; scroll = high area but bursty, not sustained near-cap.

### Hysteresis state machine (the anti-flap core)
- **D-05:** a per-session state machine with states **{tile, video}**. **Enter video**
  only when BOTH (recent produced-FPS ≥ enterFPS) AND (recent changed-area ≥ enterArea)
  hold continuously for **enterDwell** (time threshold). **Exit to tile** when the
  motion falls below (exitFPS / exitArea) continuously for **exitDwell**. Separate
  enter/exit thresholds + dwell times = hysteresis (KasmVNC `enter/exit_video_
  encoding_mode`) → no flapping on a brief motion blip or a momentary settle.
  Thresholds are **config-tunable** with documented defaults derived from the
  KasmVNC reference + the Phase-21 measured regime change-rates (idle 0%, scroll
  ~87%, navigate ~94%, partial ~8% — real sustained video is the near-cap-FPS +
  large-area combination none of the browsing regimes sustain).

### WebRTC-unavailable is a STABLE state (ADAPT-01 criterion 2)
- **D-06:** when the detector fires but WebRTC is unavailable — **`ErrAtCapacity`**
  (cap full), WebRTC disabled, or a cgo-free build (`vp8.ErrNoCGO`) — the session
  **STAYS on tile** (degraded video, documented) with **no failure and no flap**: the
  state machine treats "WebRTC unavailable" as a terminal-stable state for this motion
  episode (it does NOT retry-storm the negotiation every frame). It may re-attempt on
  a NEW motion episode after a settle, but never flaps. `webrtcSignaler.start()`
  already degrades on all three failure modes — Phase 24 makes the detector honor that
  by staying put, not by erroring.

### Client display switch
- **D-07:** `web/client.js` must, on a tile session, accept a **server-initiated**
  WebRTC offer + switch its display **canvas → `<video>`** for the video episode, then
  **video → canvas** on revert. Reuse the existing Phase-13 WebRTC client code (PC
  handling, `<video>` element, the `showVideo()`/canvas-stays-visible fix from the UAT
  session). A server mode-switch control message tells the client which surface is live.
</decisions>

<disciplines>
## Lenses surfaced
- **Invariant (no-flap / linearizability of the mode):** the state machine must be a
  clean two-state hysteresis with a single owner per session — no torn state, no
  double-negotiation. Goes in `must_haves.truths`: given a bounded motion blip, the
  mode does NOT change; given sustained video then settle, it enters then exits exactly
  once. Prove with a unit test driving synthetic FPS/area sequences.
- **Stable-state / fault-tolerance:** "WebRTC unavailable" (ErrAtCapacity / disabled /
  no-cgo) is a first-class STABLE state, not an error path — the session keeps streaming
  tile with zero flap. This is ADAPT-01 criterion 2 and the M4 red-team fold.
- **Coexistence invariant:** the tile↔WebRTC swap must preserve the single-writer WS
  discipline (SetSink is atomic, proven) and never leak a WebRTC Conn on revert/teardown
  (the Phase-12 lifecycle owns teardown) — a concern to re-verify in Phase 26.
</disciplines>

<canonical_refs>
## Canonical References — MUST read before planning/implementing
- `.planning/ROADMAP.md` — Phase 24 (goal, 2 success criteria, plan 24-01).
- `.planning/REQUIREMENTS.md` — ADAPT-01 (178-184).
- `internal/server/webrtc_signal.go` — `webrtcSignaler.start()` (mint Conn → cap check → SDP offer → sink swap on Connected `:208`; revert to prev sink on close `:219`); `ErrAtCapacity` / `vp8.ErrNoCGO` degrade paths. THE hand-off machinery to trigger server-side.
- `internal/webrtc/webrtc.go` — `Conn`, the concurrent-session cap + `ErrAtCapacity`, `PeerConnectionStateConnected`/`Disconnected` (the WARN fix from the UAT session), `ForceKeyframe`.
- `internal/tile/sink.go` — `buildFrame` (changed-tile count/area per frame; expose the signal), `Sink` fields.
- `internal/metrics/metrics.go` — `Recorder.RecordProduced`, `Snapshot().ProducedFPS` (session-total; D-03 adds a recent window).
- `internal/server/websocket.go` — the `caps` webrtc suppression for forced tile (D-02); `select_transport`; the connect flow.
- `web/client.js` — the Phase-13 WebRTC client (PC, `<video>`, `showVideo()`, the canvas-stays-`display:block` UAT fix) + the Phase-23 tile compositor — the two surfaces the switch toggles.
- Phase-12/13 SUMMARY/CONTEXT — the WebRTC loopback-verification precedent (nested-Chromium media is fragile; verify server-side).
- `perf/workload/animation.html` — full-viewport motion (high FPS + large area) = a hermetic "video-like" trigger source; a static page = the negative.
</canonical_refs>

<code_context>
## Existing Code Insights
- The sink swap is already a proven atomic `SetSink`; `webrtc_signal.go` already swaps tile/WS↔webrtc on Connected and reverts on close — Phase 24 TRIGGERS this from a detector instead of a client `select_transport`.
- `webrtcSignaler.start()` is idempotent (one negotiation per connection) + degrades on disabled/ErrAtCapacity/no-cgo — the stay-on-tile behavior is mostly already there; Phase 24 wires the detector to honor it without flapping.
- The `<video>` display + `showVideo()` + the "canvas stays display:block so mouse input isn't swallowed" fix already exist in `web/client.js` (UAT session) — reuse, don't reinvent.
</code_context>

<specifics>
## Specific Ideas
- The no-flap unit test: drive the state machine with synthetic (fps, area) sequences — a 1-frame spike does NOT enter; sustained-video-then-settle enters once then exits once; an oscillating-just-around-the-threshold input does NOT flap (the dwell + separate thresholds absorb it).
- The trigger test: replay `perf/workload/animation.html`-like high-motion frames → detector decides "enter video"; replay a static/idle sequence → stays tile. Assert the DECISION + that `webrtcSignaler.start` is invoked (server-side), without requiring a real VP8-in-browser media path.
- ErrAtCapacity test: fill the concurrent WebRTC cap, then fire the detector on a session → it stays on tile, no error, no repeated negotiation storm.
- Full VP8-displayed-in-browser hand-off is environment-limited (nested-Chromium ICE/media is fragile — the documented Phase-13/UAT limit); prove the server-side swap-to-webrtc.Sink-on-Connected + document the browser limitation, per the Phase-13 loopback precedent.
</specifics>

<deferred>
## Deferred
- Measured tile-vs-ws-binary-vs-WebRTC default decision (PERF-06/07) — Phase 25.
- Invariant re-verification + leak audit incl. no-WebRTC-Conn-leak-on-revert — Phase 26.
- Dynamic per-region quality — v4.1.
</deferred>

*Phase: 24-adaptive-video-mode-switch*
