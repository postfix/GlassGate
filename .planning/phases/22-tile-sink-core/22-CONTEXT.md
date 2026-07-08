---
author: architect
responsible: architect
emitted_at: 2026-07-07T22:00:00.000Z
phase: 22
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/21-tile-transport-measurement-gate/21-01-SUMMARY.md
  - perf/tile-measurement-gate.md
  - perf/cmd/tilebench/metrics.go
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 22: Tile Sink Core — Context

**Gathered:** 2026-07-07 (in-band; parameterized by the Phase-21 gate).
**Status:** Ready for planning

<domain>
## Phase Boundary

Build the **pure-Go dirty-tile `session.FrameSink`** — the coexisting adaptive
tile transport — to the **Phase-21 validated params**: near-lossless capture
(CAP-01), decode → 256×256 tile → FNV-1a hash → diff (per-attach baseline) →
classify (≤256-colour → lossless PNG / else lossy JPEG-q70) → encode only changed
tiles → per-session bounded dedup cache. **Verified SERVER-SIDE against the
committed `perf/corpus-tiles/` corpus** — NO client, NO wire format yet (the
Phase-12 loopback precedent). Requirements: **CAP-01, TILE-01, TILE-02, TILE-03,
TILE-04**.

**Phase 22 / Phase 23 boundary (critical):** Phase 22 owns the Sink's *core
pipeline + correctness* (the diff/classify/encode/dedup logic, proven by unit +
corpus-driven tests) and the *capture-format coupling*. The **per-frame N-tile
wire envelope, the client canvas compositor, `caps` negotiation, and the periodic
full-tile refresh are Phase 23** — Phase 22 exposes the changed-tile set + encoded
bytes through a testable seam and does NOT need to pack the final envelope or
drive a browser. Do not build Phase 23's wire/client here.

**Validated params inherited from the Phase-21 gate (`pass_with_debt`):** tile
size **256×256**, colour threshold **256** (fixed KasmVNC cap, not tunable),
encoder **mixed stdlib PNG(≤256)/JPEG-q70(>256)** (both build legs), capture
**near-lossless PNG** (CAP-01; jpeg-q95 acceptable fallback), recommended
per-session concurrency cap **~3** (CPU at parity with the VP8 transcode).
</domain>

<decisions>
## Implementation Decisions

### Package & seam
- **D-01 (package):** the tile Sink lives in a **new `internal/tile` package**
  (mirroring `internal/webrtc`'s separation from `internal/stream`) — it carries
  substantial logic (tiling, classify, hash-diff, dedup) that would bloat
  `internal/stream`. It implements `session.FrameSink`
  (`SendFrame(seq,ts,format,w,h,payload,encodeNS)`) and the optional
  `keyframeForcer` (`ForceKeyframe()`), exactly like `webrtc.Sink`. No import
  cycle: `internal/tile` imports `internal/session`, never the reverse.
- **D-02 (reuse vs re-author the P21 primitives):** the Phase-21
  `perf/cmd/tilebench/metrics.go` primitives (256-early-exit colour classifier,
  FNV-1a tile hash, tiling, PNG/JPEG tile encode) are the **reference algorithm**
  and are re-authored cleanly into `internal/tile` (the tilebench copy stays a
  throwaway spike). The re-authored classifier/hash MUST stay behaviourally
  identical to what the gate measured (same 256 early-exit, same FNV-1a-64).

### CAP-01 — capture-format coupling
- **D-03:** when the tile transport is the active/negotiated transport, the CDP
  screencast captures **near-lossless** (`Page.startScreencast` `format:png`, or
  jpeg q≈95–100) instead of the q70 default; **WS-binary / WS-base64 / WebRTC
  capture is UNCHANGED** (q70 jpeg). The capture quality is resolved at
  `stream.Start` from the configured/negotiated transport mode (the same point
  `WSBinarySink` is chosen in 09-02). A live runtime swap TO tile on an
  already-running screencast (rare; a config/CLI or Phase-24 concern) forces a
  screencast restart with the near-lossless format — but the common path
  (transport known at connect) needs no restart. The extra in-process full-frame
  decode cost stays within the Phase-21 CPU budget (at-parity; cap ~3).

### TILE-01 — dirty-tile diff
- **D-04:** decode each CDP frame once (`image/png` or `image/jpeg` per capture
  format); split into fixed 256×256 tiles (edge tiles clipped); FNV-1a **64-bit**
  hash per tile; diff against the **previous-frame per-sink-instance baseline**.
  The **baseline is reset on construction** — an empty baseline ⇒ every tile
  dirty ⇒ a full-tile frame (a fresh/reconnected attach always gets a complete
  frame). The Sink implements `keyframeForcer.ForceKeyframe()` = reset the
  baseline so the next frame is full-tile (connect/reconnect/resize/navigation).
- **D-05 (collision safety):** 64-bit FNV-1a is justified against tiles-per-session
  and covered by an **adversarial same-region/different-content test** (a hash
  collision = a silently-stale tile — the correctness risk). Mirror the
  `metrics_test.go` non-tautological diff test.

### TILE-02 — content classification (the clarity mechanism)
- **D-06:** classify each **changed** tile by unique-colour count with an
  early-exit at 256 on the **near-lossless decoded pixels**: ≤256 → lossless
  (`image/png`, byte-identical decode round-trip provable); >256 → lossy
  (`image/jpeg` q70). This one threshold is the entire text-clarity mechanism
  (source-verified `EncodeManagerBPP.cxx`).

### TILE-04 — pure-Go encode, both legs
- **D-07:** a **new decoded-image → bytes** encode path (NOT `codec.Transform`,
  which is whole-frame-`[]byte`-in and cannot encode a decoded sub-image):
  lossless via stdlib `image/png`, lossy via stdlib `image/jpeg` — both pure-Go,
  identical in BOTH build legs. Optional lossy **WebP for tiles** is cgo-only
  behind a `//go:build cgo` file with a `!cgo` fallback to JPEG — OPTIONAL, not
  required for the phase to pass (Phase 21 measured stdlib PNG/JPEG only).
  `CGO_ENABLED=0 go build ./... && go test` MUST stay green.

### TILE-03 — bounded per-session dedup cache
- **D-08:** a **per-session** content-addressed dedup cache (tile-hash →
  last-encoded bytes) reuses encoded bytes for recurring content (scroll-back,
  toolbars). **Memory-bounded** — a documented entry cap + LRU eviction — proven
  by a test that a long frame sequence cannot grow it without limit. Distinct
  from the TILE-01 per-attach diff baseline: content-addressed encoded bytes are
  safe to share across attaches; the diff baseline is not. Cache is created per
  Sink instance (per session); a documented default cap (planner picks a concrete
  number, e.g. bounded by tiles-per-screen × a small factor).

### Verification approach (no client — the Phase-12 loopback precedent)
- **D-09:** correctness proven SERVER-SIDE: unit tests on synthetic frames (two
  successive frames → exactly the changed tiles emitted; empty baseline → all
  dirty; classifier ≤256/>256; PNG lossless round-trip byte-identical; dedup
  reuse + bounded growth; collision adversarial test) AND an integration test
  driving the Sink over the committed **`perf/corpus-tiles/`** frames (the
  change-rate per regime matches the Phase-21 gate's measured shape). No browser,
  no wire envelope assertions (that is Phase 23).
</decisions>

<disciplines>
## Lenses surfaced for this phase

- **Invariant (correctness):** a tile hash collision ⇒ a silently-stale tile that
  never updates = a persistent visual corruption. The ≥64-bit hash + the
  adversarial same-region/different-content test is the guard; it belongs in
  `must_haves.truths`.
- **Separation / trust boundary (security_relevant):** the tile Sink decodes
  attacker-influenced pixels (the remote page's rendered content) — decode of
  untrusted image bytes (stdlib `image/png`/`image/jpeg` decoders) must be
  bounded (dimensions pinned to the frame; no unbounded allocation from a crafted
  frame). CAP-01 raises capture to near-lossless — confirm no new
  path exposes raw decoded state to the client (UI-01: images only). This is why
  `security_relevant: true`; route any decoder-DoS / info-exposure concern UP.
- **wp / refinement:** Phase 23 (wire + client) has `wp` = "the Sink emits a
  correct, complete changed-tile set with a full-tile frame on empty baseline."
  Phase 22 must establish exactly that postcondition (its Q), or Phase 23 builds
  on sand.
</disciplines>

<canonical_refs>
## Canonical References — downstream agents MUST read before planning/implementing

### Phase spec
- `.planning/ROADMAP.md` — Phase 22 section (goal, 5 success criteria, plans 22-01/02/03).
- `.planning/REQUIREMENTS.md` — CAP-01 (103-111), TILE-01 (113-121), TILE-02 (122-127), TILE-03 (128-133), TILE-04 (134-141).
- `perf/tile-measurement-gate.md` + `.json` — the validated params + the measured per-regime change-rate/clarity/CPU the Sink must be consistent with.

### The seam (mirror these shapes)
- `internal/session/session.go` — `FrameSink` interface (`SendFrame` signature), `Sink()`/`SetSink()` atomic storage, `keyframeForcer` + `ForceKeyframe()` (type-assert), `SendFrameEnvelope`/`FrameEnvelope`, `CacheFrame`/`lastFrame` seed-replay.
- `internal/webrtc/sink.go` + `internal/stream/sink.go` — the two sibling `FrameSink` implementations (`webrtc.Sink` also implements `keyframeForcer`; `WSBinarySink` is the meta+payload shape). The tile Sink mirrors `webrtc.Sink`'s package separation.
- `internal/stream/screencast.go` — `Start` (lines 60-199): where `Format:Jpeg, Quality` is set (CAP-01 coupling point) and `frameCodec.Transform` runs; the ack-first event loop; the sink-default logic.
- `internal/codec/` — the CODEC-01 seam (`codec.Lookup`/`Transform`) — the boundary TILE-04 must NOT reuse (whole-frame in). Read to confirm the boundary.

### Reference algorithm (re-author cleanly; do not import the spike)
- `perf/cmd/tilebench/metrics.go` — the 256-early-exit colour classifier, FNV-1a-64 tile hash, tiling, PNG/JPEG tile encode primitives + `metrics_test.go`'s non-tautological same-region/different-content diff test.

### Corpus for server-side verification
- `perf/corpus-tiles/` + `README.md` — the committed per-regime near-lossless frames the Sink's integration test replays (Phase 22 depends-on Phase 21).
</canonical_refs>

<code_context>
## Existing Code Insights

- **FrameSink seam:** `SendFrame(seq uint64, ts int64, format string, w, h int, payload []byte, encodeNS int64)`; sink stored `atomic.Pointer[FrameSink]`, loaded per frame by the `stream.Start` producer, swappable via `SetSink` (race-safe). The tile Sink is just another implementation.
- **keyframeForcer:** optional interface checked by `Session.ForceKeyframe()` via type assertion — already wired to fire on navigation (`internal/session/navigate.go`). The tile Sink implements it (baseline reset).
- **Latest-wins mailbox:** `SendFrameEnvelope(FrameEnvelope{Meta,Payload})` — 1-slot, drops stale. Phase 22 need not finalize the envelope (Phase 23), but the Sink must be shaped to feed it later without a seam change.
- **cgo isolation pattern:** `internal/codec/codec_webp.go` (`//go:build cgo`) + `codec_nowebp.go` (`!cgo`) is the exact pattern for the optional cgo-WebP tile path (TILE-04).
- **Concurrency cap:** the Phase-21 recommended per-session cap ~3 — surface a config knob / note; the existing `webrtc.MaxSessions`/`ErrAtCapacity` cap pattern (`internal/config`, `internal/webrtc`) is the precedent.
</code_context>

<specifics>
## Specific Ideas
- The PNG lossless-round-trip test (D-06) is the crisp-text proof: decode a ≤256-colour synthetic text tile, PNG-encode it, decode again, assert byte-identical pixels.
- The dedup-cache bound test (D-08) drives a long synthetic frame sequence with recurring + novel tiles and asserts the cache size never exceeds the cap (LRU evicts).
- The corpus integration test (D-09) is the strongest correctness evidence: replay `perf/corpus-tiles/navigate/png` and assert the first frame is full-tile (empty baseline) and subsequent changed-tile counts track the gate's measured change-rate.
</specifics>

<deferred>
## Deferred (Phase 23+)
- Per-frame N-tile wire envelope + server-side pack (WIRE-01) — Phase 23.
- Client canvas partial-redraw compositor, `caps` negotiation, transport fallback chain (WIRE-02/03/04) — Phase 23.
- Periodic full-tile refresh / bounded-staleness convergence (WIRE-05) — Phase 23.
- Adaptive video-mode switch (ADAPT-01) — Phase 24. Dynamic per-region quality — v4.1.
</deferred>

*Phase: 22-tile-sink-core*
