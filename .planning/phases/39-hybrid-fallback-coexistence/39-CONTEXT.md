---
author: engineer
responsible: architect
emitted_at: 2026-07-11T04:30:00.000Z
phase: 39
artifact_kind: context
milestone: v7.0
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-SUMMARY.md
  - .planning/phases/38-stream-robustness-additive-reverify/38-SUMMARY.md
  - internal/dom/dom.go
  - internal/server/video_mode.go
  - internal/server/websocket.go
  - internal/session/session.go
status: active
---

# Phase 39: Hybrid Fallback & Coexistence — Context

**Gathered:** 2026-07-11
**Status:** Ready for planning
**Requirements:** HYBRID-01, HYBRID-02, HYBRID-03

<domain>
## Phase Boundary

Make a `--transport dom` session automatically + transparently FALL BACK to the pixel transport when it hits a
NO-GO content class (canvas/WebGL, `<video>`, a viewport-dominating cross-origin iframe, or a serializer-blind
closed shadow subtree), so the DOM tier can safely graduate to `main` as an opt-in coexisting transport (a
user opening a canvas/video/DRM page in DOM mode must get a WORKING page, not a broken mirror). Everything is
**ADDITIVE-ONLY** on the branch-experimental DOM tier: the pixel path — `ws-binary` (default), `tile`, WebRTC,
`ws-base64` — the shared `FrameEnvelope`, the single `writePump`, and `internal/server/video_mode.go` are
**byte-for-byte unchanged** (INV-11). `--transport dom` stays the opt-in guard; `ws-binary` stays the default.

## The three requirements

- **HYBRID-01 (server-side NO-GO detector).** Detect the NO-GO classes using the SERVER's renderer-level CDP
  access — a `DOMSnapshot.captureSnapshot` flattened-node-count vs the in-page rrweb-serializable-node-count
  DIVERGENCE (extending the existing `DriftCheck` in `dom.go`), NOT solely an in-page `attachShadow` hook
  (which provably misses DECLARATIVE closed shadow DOM `<template shadowrootmode="closed">`, parser-created,
  never calling `attachShadow` — red-team F3). The divergence catches serializer-blind subtrees (closed shadow,
  declarative or imperative); rich-media / opaque contexts (canvas, video, viewport-dominating cross-origin
  iframe) are caught by a direct element scan (rrweb serializes their element but never the bitmap/frames/opaque
  DOM). Residual detectability gap DOCUMENTED; posture FAIL-SAFE-to-pixel.
- **HYBRID-02 (mid-session swap + coexistence).** On a NO-GO detection, swap DOM→pixel MID-SESSION without
  dropping the session or forcing a client reconnect. The swap MUST invoke the OUTGOING (DOM) producer's stop
  BEFORE starting the incoming (pixel) one, and MUST NOT route both teardowns through `Session.SetStreamStop`'s
  single overwriting slot (a second `SetStreamStop` silently drops the DOM producer's teardown → rrweb
  binding/script/ticker leak + two producers on one mailbox — red-team F2): compose or stop-then-set. Tell the
  client over the single-writer WS to switch surface (Replayer→canvas re-init). `caps` coexistence preserved.
- **HYBRID-03 (hysteresis).** EXTRACT the signal-agnostic hysteresis CORE from `videoModeController` (enter-dwell
  + latch + no-flap) and drive it with a BOOLEAN content-class signal + its OWN dwell knob — NOT
  `videoModeController`'s `(fps,area)` observe or the `video_mode_*` config (red-team F8). Revert (pixel→DOM)
  re-evaluated on NAVIGATION only (NO-GO is sticky). Unit-tested on BOOLEAN sequences.

## Seams (grounded in the code)

- `internal/dom/dom.go`: `Start` (rrweb inject, `SetStreamStop` teardown), `Resync`, `DriftCheck` (the CDP
  `DOMSnapshot.captureSnapshot` node-count oracle — the HYBRID-01 base), `buildSnapshotFrame`, the
  `liveProducers`/`statsRegistry`/`domDeflateNegotiated` per-session `sync.Map` pattern.
- `internal/server/websocket.go`: connect-time sink selection + the `case "dom"` fork (~L165-251); the DOM
  producer start / `Resync` reconnect; `dom_resnapshot` readLoop.
- `internal/server/video_mode.go`: `videoModeController` (the proven enter-dwell+latch+no-flap machine to
  distill the core FROM — but NOT edit: it is pixel-path production, frozen by INV-11).
- `internal/session/session.go`: `SetStreamStop` (the single-slot L356-374 — the F2 hazard) — NOT edited.
- `web/dom-client.js` + `web/client.js`: both load on `browser.html`; the tile↔video surface-switch
  (`showVideo`/`fallbackToWS`) is the client surface-switch precedent.
- `internal/config/config.go`: fail-loud validated knobs (the `DomFallbackDwell` home).
- `perf/domgate/corpus/`: `canvas.html`, `video.html`, `article.html`, `static-doc.html` fixtures; the
  measurement harness.
</domain>

<hoare-frame>
## {P} Precondition (what holds entering Phase 39)

- v6.1 COMPLETE (branch-experimental): the DOM tier is usable for GO/HYBRID classes; ADDITIVE-ONLY held; pixel
  path byte-identical (INV-11); `git log` HEAD = `354f089` on `anvil/phase-31-dom-transport-feasibility-gate`.
- A `--transport dom` session on a NO-GO page produces a BROKEN mirror (canvas/video blank box, closed-shadow
  content missing) — no automatic fallback (the D6.0-1 merge-gate debt).
- `DriftCheck(page)` already captures the CDP `DOMSnapshot.captureSnapshot` flattened node count.
- `videoModeController` proves the enter-dwell+latch+no-flap hysteresis for the `(fps,area)` tile↔WebRTC swap.
- `Session.SetStreamStop` is a SINGLE overwriting slot (a second call drops the first stop — the F2 hazard).
- Both build legs green; `TestTileBrowserPixelCorrectVsWSBinary` passes.

## {Q} Postcondition (what must hold leaving Phase 39)

- A canvas/`<video>`/cross-origin-embed/closed-shadow page in `--transport dom` is DETECTED server-side (CDP
  node-count divergence for blind subtrees + an element scan for rich media/opaque contexts) and TRANSPARENTLY
  swaps DOM→pixel mid-session — no dropped session, no client reconnect; the client tears down the Replayer,
  reveals the pixel canvas, shows a "reconstruction incomplete → pixel fallback" affordance, and renders pixel
  frames over the SAME socket.
- The swap invokes the DOM producer's stop BEFORE starting the pixel producer and composes the teardown (NOT a
  single-slot overwrite) — the DOM producer does NOT leak (no live producer, rrweb recording stopped).
- A GO/HYBRID page (a text article; the Wikipedia baseline analog) is NEVER demoted (no false-positive fallback).
- The hand-off is hysteresis-guarded by a signal-agnostic core driven by a BOOLEAN signal + its own dwell knob
  (`DomFallbackDwell`); revert is nav-only; the core is unit-tested on boolean sequences.
- Hand-off cost + false-positive/negative rate MEASURED on the corpus (loopback-valid) and recorded.
- ADDITIVE-ONLY intact: pixel path byte-identical; `TestTileBrowserPixelCorrectVsWSBinary` PASS both legs;
  `go test -race -p 1 ./...` (cgo) + `CGO_ENABLED=0 go test -p 1 ./...` (nocgo) green; gofmt+vet clean on
  touched files. Work UNCOMMITTED.
</hoare-frame>

<folded-decisions>
## Folded red-team findings (REQUIREMENTS, not options)

- **F3 — CDP divergence, not an attachShadow hook.** Declarative `<template shadowrootmode="closed">` never
  calls `attachShadow`; a page-JS hook misses it. Use the CDP `DOMSnapshot` flattened count vs in-page
  rrweb-serializable count divergence (renderer-level, pierces closed shadow). Residual gap documented;
  fail-safe-to-pixel.
- **F2 — stop-then-set / compose, never the single slot.** The swap stops the OUTGOING DOM producer FIRST
  (its own teardown, via `dom.StopProducer`, NOT the `SetStreamStop` slot) then starts the pixel producer, and
  records a COMPOSED teardown — so the DOM producer's rrweb binding/script/ticker is never dropped.
- **F8 — extract a signal-agnostic hysteresis core.** A BOOLEAN content-class signal + its OWN dwell
  (`DomFallbackDwell`); do NOT overload `videoModeController`'s `(fps,area)` observe or the motion-typed
  `video_mode_*` config. Nav-only revert (NO-GO sticky).
- **F10 — the opt-in flag IS the guard.** No extra enable flag; hybrid fallback is on whenever `--transport dom`.
- **FAIL-SAFE (locked D-v7.0-fail-safe-fallback).** A suspected-but-unclassifiable blind subtree → pixel
  fallback + a user-visible affordance; NEVER a silent broken mirror. NO false-positive demotion (a GO/HYBRID
  page is never demoted); a transient CDP error is fail-safe (keep DOM, re-eval next tick).

## In-phase decisions (derived, documented — not design forks)

- **D-39-hysteresis-core (ADDITIVE-ONLY resolution of "extract from videoModeController").** The hysteresis
  core is RE-EXPRESSED (distilled) as a new signal-agnostic `contentGate` type, NOT a literal in-place refactor
  of `internal/server/video_mode.go`. That file is pixel-path production (tile↔WebRTC); editing it would break
  ADDITIVE-ONLY / INV-11 (the pixel path must stay byte-for-byte identical, its git-diff empty). The two
  explicit constraints (extract the core AND keep the pixel path byte-identical) jointly force this resolution.
- **D-39-cross-origin-viewport-frac.** A cross-origin iframe is NO-GO only when it dominates the viewport
  (>= 50%) — a page whose PRIMARY content is a cross-origin embed. Peripheral cross-origin AD iframes
  (300x250, 728x90, …) are "inert placeholders either way" (31-SUMMARY); demoting an ad-laden article for them
  would be a forbidden false-positive fidelity regression.
- **D-39-one-way-swap.** DOM→pixel is one-way within a connection (the sticky, fail-safe direction; pixels are
  universally correct). The nav-only pixel→DOM re-evaluation is implemented at the detection/hysteresis layer
  (the gate re-arms on navigation, unit-tested on boolean sequences); the physical pixel→DOM reverse swap
  within a live connection is a deferred fidelity optimization (a reconnect/new session re-enters DOM +
  re-detects). Not a correctness gap.
</folded-decisions>

*Context gathered: 2026-07-11 by engineer (Phase 39 build span).*
