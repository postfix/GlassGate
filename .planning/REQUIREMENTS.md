---
author: architect
responsible: architect
emitted_at: 2026-07-07T18:30:00.000Z
phase: null
artifact_kind: requirements
parent_artifacts:
  - .planning/PROJECT.md
  - .planning/research/v4.0-adaptive-tile-transport-seed.md
  - docs/BACKLOG.md
  - SPEC.md
status: active
---

# Requirements: GlassGate v4.0 (Adaptive Tile Streaming — KasmVNC-inspired)

Derived from the v4.0 milestone seed (`.planning/research/v4.0-adaptive-tile-transport-seed.md`),
the source-verified KasmVNC research (`docs/BACKLOG.md`), the three UAT sessions
(`docs/UAT-SESSION-2026-07-07.md`), and an **independent roadmap red-team pre-mortem folded
2026-07-07** (verdict: **sound-with-folds**; 3 BLOCKER + 6 MAJOR + 4 MINOR, all grounded in the
real transport code — every one folded below). v1.0 (POC), v2.0 (Streaming Perf & WebRTC), and
v3.0 (Session Persistence) are validated and archived in git history; see `MILESTONES.md`.
REQ-IDs use fresh categories (MEAS / CAP / TILE / WIRE / ADAPT) and continue the `PERF` (→06/07)
and `INV` (→05/06) series from v2.0/v3.0.

## Why this milestone exists (UAT-confirmed root cause)

Three UAT sessions found WS-binary/JPEG consistently beats WebRTC/VP8 for text-heavy document
browsing: crisper text, faster navigation, and WebRTC intermittently freezing on navigation.
Root cause: GlassGate streams a **single full-frame video codec (VP8) always-on** as the primary
path — the wrong tool for document content. VP8's lossy DCT + chroma subsampling smears sharp text
edges; its inter-frame prediction means a lost/stalled keyframe holds the last good frame until PLI
recovery (the freeze). KasmVNC (mature RBI) does the inverse: content-classified **dirty-rectangle
tile** encoding for desktop/document content, reserving a video codec ONLY for detected sustained
large-area motion. v4.0 adopts that model, adapted to GlassGate's CDP-constrained capture, as a new
**coexisting** transport tier.

## The value proposition — reframed per red-team M2 (read this before scoping)

**The durable wins are CLARITY and NO-FREEZE; the bandwidth win is CONDITIONAL, not headline.**
CDP `Page.startScreencast` emits frames only on compositor repaint, so a static page already ≈ 1
frame (source-level change-gating already exists — see `ROADMAP.md` "Future Optimizations"), a
navigation changes ~100% of tiles, and the VP8 path *already* region-diffs for free via inter-frame
P-frames. So per-tile hash-diffing yields real bandwidth savings **only on partial-repaint frames**
(a small animated region forcing a full-frame CDP emit of which few tiles changed), measured against
the WS-binary full-JPEG path. The two wins that hold regardless are (1) **crisp text** — the
≤256-colour lossless classifier — and (2) **no VP8-style freeze** — independent tile updates with a
bounded-staleness refresh. v4.0 is scoped and gated around clarity + no-freeze first; bandwidth is
made explicitly falsifiable (P21, PERF-06), never assumed.

## Locked decisions (apply to the whole milestone)

- **Coexisting transport, not a replace.** The tile transport is a new negotiated tier alongside
  ws-base64 / ws-binary / WebRTC; the existing paths stay as fallbacks. Whether tile becomes the
  **default** for document content is a **measured decision** (PERF-07), not assumed.
- **Measure-first (locked v2.0 discipline).** The clarity/bandwidth/CPU wins are asserted from
  KasmVNC's design, not yet measured on GlassGate content. The FIRST phase is a **throwaway
  measurement PoC** with a numeric GO/NO-GO gate (Phase-11 precedent) that also measures **encode
  CPU** (folded B2). No build past the gate without GO.
- **Pure-Go, ships in BOTH build legs.** The tile Sink (decode + hash + PNG/JPEG encode) is pure-Go
  and compiles + streams under both `cgo` and `CGO_ENABLED=0` — a real advantage over VP8/WebP (cgo).
  Optional lossy WebP for tiles is cgo-only, behind a build tag, with a pure-Go JPEG fallback.
- **Near-lossless capture for the tile path (folded B1).** The tile transport captures at
  near-lossless quality (CDP `png` or JPEG q≈95–100) so the classifier and the lossless path see
  crisp pixels — the current q70 JPEG capture is itself lossy and would defeat the clarity thesis.

## Milestone invariants (apply to every requirement)

- **Invariant preservation.** The v1.0 + v2.0 + v3.0 safety invariants MUST survive the
  tile-transport rework — **re-verified, not assumed**: single-writer WS (`-race`), no remote-page
  HTML in the client DOM (UI-01), download quarantine (DL), SSRF guard (SEC-01),
  `SetReadLimit(1<<20)`, WebRTC coexistence + WS fallback, session isolation + encrypted persistence.
- **Bounded-staleness, not permanent-staleness (folded B3).** Because the diff baseline advances on
  every *produced* frame while the capacity-1 latest-wins mailbox drops undelivered envelopes
  invisibly, a naive dirty-tile transport leaves permanently-stale tiles after a drop. A **periodic
  full-tile refresh** + per-attach baseline reset MUST bound staleness so the client canvas provably
  converges — there is no single keyframe whose loss stalls the stream (no VP8-style PLI dependency).
- **cgo-free fallback preserved.** Both build legs stay shippable (v2.0 CODEC-03/INV-01 not regressed).

## v4.0 Requirements

### Measurement Gate (MEAS) — the throwaway Phase-21 spike

- [ ] **MEAS-01** *(folded M2: partial-repaint regime added)*: A throwaway measurement PoC captures
  consecutive real CDP frames from a live page (bbc.com) in **four** regimes — **idle / scroll /
  navigate / partial-repaint** (a small animated region: cursor/spinner/ticker) — under
  **near-lossless capture** (CAP-01), tiles them (256×256, parameterized), hashes each, and reports
  per regime **(a) % tiles changed per frame**, **(b) the ≤256-colour (lossless-eligible) vs
  >256-colour split**, and **(c) changed-tile encoded bytes as a fraction of the full-frame JPEG**.
  The bandwidth claim is falsifiable *here*: it holds only if partial-repaint changed-tile bytes are
  materially below the full-frame baseline.
- [ ] **MEAS-02** *(new, folded B2)*: The same throwaway harness measures, per regime and under
  near-lossless capture, the genuinely-new **server CPU**: mandatory full-frame `jpeg`/`png` decode +
  per-tile hash + changed-tile (re)encode CPU-ms/frame (p50/p95), stdlib PNG vs stdlib JPEG, via the
  Phase-8 `perf/cpumsframe` helper (warm-up trim + percentiles), against the committed Phase-11
  per-session CPU ceiling. A recorded numeric **GO/NO-GO `gate_result`**: GO requires the colour-split
  favours lossless text, the partial-repaint bytes win, AND the p95 encode+decode+hash CPU ≤ the
  Phase-11 ceiling. "Adjust" tunes tile-size/threshold/encoder; "NO-GO" re-scopes or stops the
  milestone. (Numeric thresholds pinned at plan-time against the committed baseline/ceiling.)

### Near-Lossless Capture (CAP)

- [ ] **CAP-01** *(new, folded B1)*: When the tile transport is active, the CDP screencast captures
  at **near-lossless** quality (`Page.startScreencast` `format:png` or JPEG q≈95–100) so the tile Sink
  decodes crisp pixels — the ≤256-colour classifier and the lossless PNG path are meaningless on the
  current q70-JPEG-precompressed capture (DCT ringing recovers no crispness and inflates the tile
  colour count, misrouting text to the lossy branch). Capture format is **coupled to the active
  transport** (WS-binary keeps q70; tile gets near-lossless); the always-capture-near-lossless vs
  switch-on-transport-swap tradeoff (extra in-process decode cost) is decided in discuss-phase-22.

### Tile Transport Core (TILE)

- [ ] **TILE-01** *(dirty-tile diff; folded M1 + m1)*: A new `FrameSink` decodes each CDP frame once,
  splits it into fixed tiles, hashes each tile (**≥64-bit**, e.g. stdlib `hash/fnv` FNV-1a — no new
  dep; collision = a silently-stale tile, so the hash width is justified against tiles-per-session and
  covered by an adversarial same-region/different-content test), diffs against the **previous-frame
  tile-hash baseline**, and (re)encodes + emits ONLY changed tiles. The **diff baseline is
  per-sink-instance and reset on construction/attach** (NOT per-session) so a freshly-(re)connected
  client — whose canvas is blank — receives a full-tile frame, never a partial one; an **empty
  baseline ⇒ all tiles dirty** (natural keyframe-equivalent). The Sink implements the existing
  `keyframeForcer` seam so connect/reconnect/resize force a full-tile frame.
- [ ] **TILE-02** *(content classification — the clarity fix)*: Each changed tile is classified by
  unique-colour count with an early-exit at 256: **≤256 colours → lossless** (stdlib `image/png`,
  crisp text/UI); **>256 colours → lossy** (JPEG/WebP q~70, photos). Body text (few colours per tile
  under near-lossless capture) → always lossless. This one threshold is the entire text-clarity
  mechanism (source-verified from KasmVNC `EncodeManagerBPP.cxx`). Operates on the CAP-01
  near-lossless pixels.
- [ ] **TILE-03** *(dedup cache, bounded)*: A **per-session** content-addressed dedup cache
  (tile-hash → last-encoded bytes) reuses encoded bytes for recurring content (scroll-back, toolbars);
  the hash does double duty (change-detect + cache key). The cache is **memory-bounded** (documented
  cap / LRU eviction) so a long session cannot grow it without limit. (Distinct from the per-attach
  diff baseline of TILE-01 — content-addressed bytes are safe to share across attaches; the baseline
  is not.)
- [ ] **TILE-04** *(pure-Go, both legs; folded M6)*: The tile Sink uses a **new decoded-image →
  bytes** encode path (NOT `codec.Transform`, which is whole-frame-`[]byte`-in and cannot encode a
  decoded sub-image): lossless via stdlib `image/png`, lossy via stdlib `image/jpeg` — both pure-Go,
  identical in both legs. Optional lossy WebP for tiles is cgo-only behind a `//go:build cgo` file
  mirroring the existing `codec_webp.go`/`codec_nowebp.go` split, with the stdlib JPEG path as the
  cgo-free fallback. Both build legs (default + `CGO_ENABLED=0`) compile and stream the tile transport.

### Wire Format, Client Compositor & Negotiation (WIRE)

- [ ] **WIRE-01** *(per-frame N-tile envelope)*: The Phase-9 binary envelope carries a per-frame set
  of tile updates as **ONE** `FrameEnvelope{Meta,Payload}` per produced frame — `Meta` = a JSON
  manifest of N tile rects (x,y,w,h) + format + per-tile byte offset/length; `Payload` = the
  length-framed concatenation of the N tile byte blobs. This fits the current `{Meta,Payload}` mailbox
  shape with **no seam/pump change** and preserves the write pump's back-to-back `MessageText` +
  `MessageBinary` emission; latest-wins drops a whole frame's tiles **atomically**, never mid-frame.
  `SetReadLimit(1<<20)` preserved.
- [ ] **WIRE-02** *(client compositor; folded m2)*: `web/client.js` composites each decoded tile onto
  the `<canvas>` at its (x,y) offset (partial redraws), leaving unchanged regions intact. The canvas
  backing store is pinned to the **server frame dimensions 1:1** for the tile path (tile offsets are
  raw device coordinates); a viewport **resize** invalidates all offsets and forces a full-tile frame
  (via the WIRE-05 / `keyframeForcer` mechanism). **UI-01 holds — tiles are decoded images only, never
  remote HTML/DOM.**
- [ ] **WIRE-03** *(negotiation)*: The tile transport is advertised in the `caps` handshake as a new
  coexisting tier; the client selects it (like ws-binary today); transport mode is config/CLI-
  selectable. It sits in the fallback chain (tile → ws-binary → ws-base64; WebRTC reserved for
  detected video). A forced fallback still streams. Whether tile REPLACES ws-binary as the default is
  DEFERRED to the PERF-07 measured decision.
- [ ] **WIRE-04** *(latest-wins whole-frame atomicity)*: Latest-wins ordering guarantees a stale
  tile-frame never lands after a newer one and corrupts the canvas; a dropped intermediate frame's
  tiles are reconciled by the next delivered frame **within the WIRE-05 refresh bound** (the server
  has no per-frame delivery feedback, so convergence is guaranteed by the refresh, not by the drop
  alone — see WIRE-05).
- [ ] **WIRE-05** *(bounded staleness / periodic full-tile refresh; new, folded B3)*: Because the
  diff baseline advances on every produced frame while the mailbox drops undelivered envelopes
  invisibly, the Sink emits a **full-tile (keyframe-equivalent) refresh every N frames / T seconds**
  (config-tunable) and resets the diff baseline, so staleness from any drop self-heals within the
  refresh interval. There is no single keyframe whose loss stalls the stream. Falsifiably verified:
  under `netem` loss/slowdown that forces mailbox drops, the canvas reconciles to pixel-correct within
  the refresh interval (PERF-06 drop-convergence test). *(Design alternative for discuss: a
  delivery-aware baseline that only advances on drained frames — evaluated vs the simpler periodic
  refresh.)*

### Adaptive Video-Mode Switch (ADAPT)

- [ ] **ADAPT-01** *(video-mode switch; folded M4)*: On detected sustained near-cap frame production
  over a large changed-tile area (real video playback), hand off to the existing VP8/WebRTC path;
  revert to tile mode when motion settles. **Hysteresis** (enter/exit time+area thresholds, KasmVNC
  `enter/exit_video_encoding_mode`) prevents flapping. Reuses `internal/metrics` produced-FPS + the
  TILE-01 changed-tile-area signal. **On `webrtc.ErrAtCapacity`** (the concurrent-session cap is full)
  the session **stays on tile** (degraded video, documented) — no failure, no flap; the state machine
  treats "WebRTC unavailable" as a stable state.

### Measured Comparison & Default Decision (PERF, continuing v2.0's series)

- [ ] **PERF-06** *(folded M2/m3 + B3)*: On the `docs/benches.md` fixed-workload methodology, the tile
  transport is measured head-to-head vs ws-binary vs WebRTC across the four regimes: per-frame
  **bytes** (via `netem`; the tile-vs-WebRTC bytes comparison is reported honestly — tile may lose
  bytes to VP8 while winning clarity), server **encode+hash CPU**, **worst-case** client
  decode+composite CPU (navigate / all-tiles fan-out), **text clarity** (SSIM at matched content), the
  **navigation latency** + the **no-freeze drop-convergence test** (canvas reconciles within the
  refresh bound under forced loss). Numbers committed as a baseline record.
- [ ] **PERF-07** *(folded M5: numeric decision)*: A documented, evidence-backed **default-transport
  decision** (`gate_result`/`decision`) with **explicit numeric criteria**: tile becomes the default
  for document content iff it matches/beats ws-binary SSIM by ≥ε, wins partial-repaint bytes by ≥Z%,
  passes the no-freeze convergence test under ≥W% `netem` loss, and stays within the Phase-11 CPU
  ceiling — else it ships as a selectable non-default coexisting tier. If the default changes, a new
  committed baseline is captured (v2.0 measure-first discipline). (ε/Z/W pinned at plan-time against
  the committed baseline.)

### Invariant Re-verification & Leak Audit (INV, continuing the series → 05/06)

- [ ] **INV-05**: All v1.0 + v2.0 + v3.0 safety invariants are **re-verified** to survive the
  tile-transport rework — single-writer WS (`-race`), no remote HTML in the client DOM (UI-01),
  download quarantine (DL), SSRF guard (SEC-01), `SetReadLimit(1<<20)`, WebRTC coexistence + WS
  fallback, session isolation + encrypted persistence — exercised under the tile path; both build legs
  (default + `CGO_ENABLED=0`) compile and stream.
- [ ] **INV-06** *(folded M1)*: A **leak audit** (pprof + pgrep) after many sessions on the tile
  transport confirms goroutine, Chromium-process, DB-handle, and the **per-session dedup cache**
  (bounded) + **per-attach diff baseline** (cleared on teardown/attach) return to baseline / stay
  bounded across all **six** teardown triggers (idle/absolute/grace/disconnect/explicit/crash), with
  **no regression** in the SPEC §20 MVP acceptance criteria.

## Future Requirements (Deferred)

- [ ] **Dynamic per-region quality** (KasmVNC `updateQualities`: score/16 decay, 5s idle drop) —
  frequently-repainting regions downgraded, static regions full-quality. *(Was ADAPT-01 in the draft;
  deferred to v4.1 per red-team M3 — a bandwidth optimization on the lossy path, marginal to v4.0's
  clarity+no-freeze thesis; the TILE-02 classifier is the primary clarity mechanism.)*
- [ ] **Downscale-then-high-quality** encode lever (KasmVNC `scaledpb`/`scaledrect`) — orthogonal
  bandwidth/quality knob.
- [ ] Delivery-aware diff baseline (advance only on drained frames) as a refinement of WIRE-05's
  periodic refresh.
- [ ] xxhash (or similar) tile hashing if FNV-1a collision headroom proves insufficient at scale.
- [ ] Carried v1/v2/v3 debt (SPEC §22): SSRF rebinding TOCTOU · WS Origin check · WebRTC ICE local-IP
  disclosure + UDP egress · PLI-flood rate limiting · live Chromium-crash watcher · off-host/KMS key
  mgmt · real auth/accounts · sessionStorage/IndexedDB persistence.

## Out of Scope

- **Dynamic per-region quality + downscale lever** — deferred to v4.1 (see Future Requirements).
- **Replacing WebRTC/VP8** — v4.0 RESERVES VP8/WebRTC for detected video (ADAPT-01); it does not
  remove the WebRTC path. The keyframe-on-navigation fix (v3.0-era, uncommitted) improves the current
  WebRTC path independently.
- **Removing the ws-binary / ws-base64 fallbacks** — coexisting tiers; tile is added, nothing removed.
- **A raw-framebuffer / dirty-rect capture path** — CDP gives full frames only; "dirty" is
  reconstructed server-side by design.
- **Client-side remote HTML/DOM rendering** — UI-01 stands; tiles are images only.
- All v1.0 + v2.0 + v3.0 out-of-scope items remain out of scope (container/microVM isolation, DLP,
  audio, upload passthrough, clustering, admin UI, accounts — SPEC §3, §22).

## Traceability

Requirement → phase mapping (from `.planning/ROADMAP.md`). Every v4.0 requirement maps to exactly
one phase.

| REQ-ID | Phase |
| ------ | ----- |
| MEAS-01 | Phase 21 — Tile-Transport Measurement Gate |
| MEAS-02 | Phase 21 — Tile-Transport Measurement Gate |
| CAP-01 | Phase 22 — Tile Sink Core |
| TILE-01 | Phase 22 — Tile Sink Core |
| TILE-02 | Phase 22 — Tile Sink Core |
| TILE-03 | Phase 22 — Tile Sink Core |
| TILE-04 | Phase 22 — Tile Sink Core |
| WIRE-01 | Phase 23 — Wire Format, Client Compositor & Negotiation |
| WIRE-02 | Phase 23 — Wire Format, Client Compositor & Negotiation |
| WIRE-03 | Phase 23 — Wire Format, Client Compositor & Negotiation |
| WIRE-04 | Phase 23 — Wire Format, Client Compositor & Negotiation |
| WIRE-05 | Phase 23 — Wire Format, Client Compositor & Negotiation |
| ADAPT-01 | Phase 24 — Adaptive Video-Mode Switch |
| PERF-06 | Phase 25 — Measured Comparison & Default Decision |
| PERF-07 | Phase 25 — Measured Comparison & Default Decision |
| INV-05 | Phase 26 — Invariant Re-verification & Leak Audit |
| INV-06 | Phase 26 — Invariant Re-verification & Leak Audit |
