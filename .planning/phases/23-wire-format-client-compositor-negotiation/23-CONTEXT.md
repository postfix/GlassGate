---
author: architect
responsible: architect
emitted_at: 2026-07-07T23:30:00.000Z
phase: 23
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/22-tile-sink-core/22-01-SUMMARY.md
  - internal/tile/sink.go
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 23: Wire Format, Client Compositor & Negotiation — Context

**Gathered:** 2026-07-07 (in-band; builds on the Phase-22 Sink seam).
**Status:** Ready for planning

<domain>
## Phase Boundary

Make the tile transport work **end-to-end in a real browser** — the first phase a
user can SEE tile-streamed browsing. Take the Phase-22 `Sink.buildFrame(...)
[]tileUpdate{Rect,Format,Data,Hash}` seam and: (WIRE-01) pack each frame's N tiles
into ONE `session.FrameEnvelope{Meta,Payload}` and enqueue it; (WIRE-02) composite
decoded tiles onto the `web/client.js` canvas; (WIRE-03) advertise + negotiate the
tile tier with a fallback chain; (WIRE-04) preserve latest-wins whole-frame
atomicity; (WIRE-05) emit a periodic full-tile refresh so any drop self-heals.
**Requirements: WIRE-01, WIRE-02, WIRE-03, WIRE-04, WIRE-05.**

**In scope:** server-side envelope pack (in `internal/tile`), `web/client.js` tile
compositor, `caps` tile tier + `select_transport` handling, the fallback chain,
config-tunable periodic refresh + baseline reset.
**Not in scope:** the adaptive video-mode switch (ADAPT-01 = Phase 24); the measured
tile-vs-ws-binary default-transport decision (PERF-07 = Phase 25). Whether tile
REPLACES ws-binary as the default is explicitly DEFERRED to Phase 25.
</domain>

<decisions>
## Implementation Decisions

### WIRE-01 — the per-frame N-tile envelope
- **D-01:** the tile Sink's `SendFrame` now PACKS + enqueues (Phase 22 deliberately
  stopped before this). One `FrameEnvelope{Meta,Payload}` per produced frame:
  - **`Meta`** (WebSocket text) = JSON `{type:"tile_frame", seq, ts, w, h, full:bool,
    tiles:[{x,y,w,h,format,off,len}, …]}` — the manifest of N tile rects + per-tile
    format + byte offset/length into Payload. `full:true` marks a full-tile
    (keyframe-equivalent) frame (empty baseline / refresh).
  - **`Payload`** (WebSocket binary) = the length-framed concatenation of the N tile
    blobs (each tile's bytes at its `off`/`len`).
  - Reuses the existing `{Meta,Payload}` mailbox + the single-writer back-to-back
    `MessageText` + `MessageBinary` pump with **NO seam/pump change**. `SetReadLimit
    (1<<20)` preserved (a frame's tiles must fit; a very large full frame is bounded
    by tiles-per-screen × per-tile size — confirm within 1 MB, or document the bound).
- **D-02 (atomicity, WIRE-04):** ALL of a frame's tiles go in ONE envelope; the
  capacity-1 `frames` channel drops a whole frame atomically (never mid-frame). A
  stale frame never lands after a newer one (single-writer + latest-wins). No new
  ordering machinery needed — this is a property of the existing mailbox; the Sink
  just must never split a frame across envelopes.

### WIRE-02 — client compositor
- **D-03:** a new `tile_frame` handler in `web/client.js`: on the Meta manifest,
  pin the canvas backing store to server dims (`w,h`) 1:1 (tile offsets are raw
  device coords); for each tile, slice its bytes from the binary Payload, decode it
  (reuse the client's existing decode path — the Phase-6 UAT finding preferred
  base64+`Image`/`data:` over `createImageBitmap`/blob-URL; per-tile decode may
  revisit this, planner/engineer's call, but stay off the main thread where it
  matters), and `drawImage` at `(x,y)`. Unchanged regions are left intact (partial
  redraw). A `full:true` frame may clear+repaint. **UI-01 holds — tiles are decoded
  images only, NEVER remote HTML/DOM.**
- **D-04 (resize):** a viewport resize invalidates all tile offsets → the client
  sends the existing resize control message → the server (which already calls
  `ForceKeyframe` on resize via the session seam) emits a full-tile frame that
  repaints the resized canvas. Confirm the resize→full-tile path is wired for tile.

### WIRE-03 — negotiation & fallback
- **D-05:** add `Tile bool` to the `caps` control message (additive, forward-compatible
  — the existing `caps` doc says fields are additive). The client selects tile via
  `select_transport` when the server offers it AND config/CLI selects it (the
  Phase-22 `--transport tile` knob already exists). Fallback chain: **tile →
  ws-binary → ws-base64** (WebRTC reserved for detected video, Phase 24). A forced
  fallback (client without tile support, or config) still streams. A fresh/reconnected
  client's first tile frame is ALWAYS full (per-attach baseline + `keyframeForcer`).

### WIRE-05 — bounded staleness / periodic full-tile refresh
- **D-06 (DECISION — periodic refresh, NOT delivery-aware baseline):** the Sink emits
  a **full-tile refresh every N frames / T seconds** (config-tunable) and resets the
  diff baseline, so staleness from any invisible mailbox drop self-heals within the
  refresh interval. **Chosen over** the "delivery-aware baseline that only advances
  on drained frames" alternative (WIRE-05's noted design fork) because the server has
  **no per-frame delivery feedback** (the latest-wins mailbox drops undelivered
  envelopes invisibly) — periodic refresh guarantees convergence without a delivery
  channel, is far simpler, and there is no single keyframe whose loss stalls the
  stream. The delivery-aware baseline is recorded as a **deferred refinement**
  (REQUIREMENTS future-work), not built here. *(This fork was folded in the v4.0
  roadmap red-team B3; recording it as a locked decision, not re-opening it.)*

### Verification approach (netem is UNAVAILABLE on this host)
- **D-07:** `tc`/netem is absent on this host (unprivileged — the documented
  `perf/BASELINE.md` caveat). The falsifiable no-freeze / drop-convergence proof
  (WIRE-05, PERF-06) therefore uses **programmatic drop injection** — a test drives
  frames through the real latest-wins mailbox with a slow/blocked consumer that
  forces envelope drops, then asserts the client reconciles to pixel-correct within
  the refresh interval. Real `netem` is an OPTIONAL documented manual step (mirroring
  the existing perf netem-absent pattern), not a CI gate.
- **D-08 (real-browser E2E — this phase's hard bar):** the client compositor is
  browser code; correctness is proven with a REAL headless Chromium loading
  `web/client.js` against a running `ssbp --transport tile` (the `requireChromium`
  integration-test pattern): (a) a browse session renders **pixel-correctly vs the
  ws-binary path** (same content → same canvas); (b) after forced mailbox drops, the
  canvas reconciles to pixel-correct within the refresh interval; (c) the fallback
  chain streams when tile is disabled. Server-side unit tests cover the envelope
  pack/manifest correctness; the browser test covers the composite + convergence.
</decisions>

<disciplines>
## Lenses surfaced for this phase
- **Invariant (no-freeze — the milestone's headline durable win):** WIRE-05's
  bounded-staleness convergence is THE structural anti-freeze property (the whole
  reason tile beats VP8 for document browsing per the UAT sessions). It must be
  *falsifiably* proven (forced drops → convergence within the refresh bound), not
  asserted. Goes in `must_haves.truths`.
- **Separation / trust boundary (security_relevant):** the client now parses an
  attacker-influenceable **tile manifest** (offsets/lengths into a binary Payload).
  A crafted manifest (off/len out of Payload bounds, overlapping, negative) must be
  rejected client-side (bounds-checked slicing, no OOB read / no giant alloc) — a
  decoded-image compositor must never be tricked into reading past the buffer or
  rendering non-image bytes. UI-01 (images only) holds. Route any manifest-parsing
  DoS/RCE-shaped concern UP. Server-side, the manifest is server-authored so the
  risk is client-side robustness.
- **refinement:** Phase 23 refines the milestone spec to "a user SEES crisp,
  no-freeze tile browsing." The MILESTONE-AUDIT will check this holds end-to-end.

## Design alternative folded (not a live fork)
Delivery-aware diff baseline (advance only on drained frames) vs periodic refresh —
resolved to periodic refresh (D-06), per the roadmap red-team B3. Recorded, not re-opened.
</disciplines>

<canonical_refs>
## Canonical References — MUST read before planning/implementing

### Phase spec
- `.planning/ROADMAP.md` — Phase 23 (goal, 4 success criteria, plans 23-01/02/03).
- `.planning/REQUIREMENTS.md` — WIRE-01 (143-149), WIRE-02 (150-155), WIRE-03 (156-160), WIRE-04 (161-165), WIRE-05 (166-174).

### The Phase-22 seam (build on this)
- `internal/tile/sink.go` — `Sink.buildFrame(format,w,h,payload) []tileUpdate{Rect,Format,Data,Hash}` (the changed-tile set to pack); `SendFrame` (currently records metric, does NOT enqueue — Phase 23 makes it pack+enqueue); `ForceKeyframe` (baseline reset). `tileUpdate` doc comment already describes the envelope target.

### Wire + negotiation seam (mirror ws-binary exactly)
- `internal/session/session.go` — `FrameEnvelope{Meta,Payload}`, `SendFrameEnvelope` (capacity-1 latest-wins, atomic drop), `Frames()`, `keyframeForcer`/`ForceKeyframe`.
- `internal/server/websocket.go` — `caps` struct (add `Tile bool`), the connect flow (caps → select_transport → sink resolve → stream.Start), the single-writer write pump (MessageText meta + MessageBinary payload, back-to-back, atomic; `SetReadLimit(1<<20)`), `select_transport`/control-message handling.
- `internal/stream/sink.go` — `WSBinarySink.SendFrame` (the `frame_meta` text + raw payload pattern the tile envelope generalizes to N tiles).

### Client
- `web/client.js` — the existing binary `frame_meta`+binary-payload handler, the `caps`/`select_transport` handshake, the canvas draw + decode path (the Phase-6 UAT base64+`Image` decode finding), resize handling. Add the `tile_frame` compositor here.

### Verification precedents
- `perf/BASELINE.md` — the netem-absent caveat (why D-07 uses programmatic drops).
- the `requireChromium` skip-guarded browser integration tests (e.g. `internal/server/indicator_integration_test.go`) — the real-Chromium E2E pattern for D-08.
- `perf/corpus-tiles/` — deterministic frames usable to drive the compositor in tests.
</canonical_refs>

<code_context>
## Existing Code Insights
- **The mailbox already gives WIRE-04 for free:** capacity-1 `frames chan FrameEnvelope`, latest-wins, whole-`{Meta,Payload}`-pair dropped atomically by the single writer. The Sink only has to pack a whole frame into one envelope.
- **caps is additive:** its doc says a later phase can add fields without a protocol bump — `Tile bool` slots in cleanly; the client ignores unknown keys.
- **The write pump needs NO change:** it already writes MessageText(Meta) then MessageBinary(Payload) back-to-back. A tile frame is just a larger Meta + a concatenated Payload.
- **resize→ForceKeyframe** is already wired at the session seam (navigate.go fires it; resize should too) — confirm/extend for the tile Sink.
</code_context>

<specifics>
## Specific Ideas
- The pixel-correct-vs-ws-binary test (D-08a) is the crispness+correctness proof: browse the same content over `--transport tile` and `--transport ws-binary`, screenshot both canvases, assert they match (tile should be equal-or-crisper on text).
- The drop-convergence test (D-08b / D-07): drive frames with a stalled consumer forcing drops, then assert the canvas equals the ground-truth full frame within N frames / T seconds (the refresh interval) — the falsifiable no-freeze gate.
- The manifest-robustness test (security): feed the client a crafted `tile_frame` Meta with an out-of-bounds off/len and assert it rejects the frame (no crash, no OOB) rather than composites garbage.
</code_context>

<deferred>
## Deferred (Phase 24+)
- Adaptive video-mode switch (ADAPT-01) — Phase 24.
- Measured tile-vs-ws-binary default-transport decision (PERF-07) — Phase 25.
- Delivery-aware diff baseline (WIRE-05 refinement) — future work.
</deferred>

*Phase: 23-wire-format-client-compositor-negotiation*
