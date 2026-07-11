---
author: engineer
responsible: architect
emitted_at: 2026-07-11T04:35:00.000Z
phase: 39
plan: 39-PLAN
artifact_kind: plan
milestone: v7.0
status: active
parent_artifacts:
  - .planning/phases/39-hybrid-fallback-coexistence/39-CONTEXT.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
---

# Phase 39: Hybrid Fallback & Coexistence — Plan

The plan executed to deliver HYBRID-01/02/03. ADDITIVE-ONLY throughout: new files + additive DOM-branch hooks
only; no pixel-production file (`internal/stream/*`, `internal/tile/*`, `internal/server/video_mode.go`, the
`FrameEnvelope`/`writePump`, `internal/session/session.go`) is touched.

## Step 0 — Measure-first: verify the detection mechanism (de-risk HYBRID-01)

Before committing to the CDP-divergence design, empirically confirm it works: author a closed-shadow fixture,
write the classifier, run a throwaway probe across the corpus, read the real divergence numbers, tune the
threshold to observed values. (Result: closed-shadow divergence 200, GO pages 0 — the mechanism holds and CDP
DOMSnapshot DOES pierce closed shadow DOM.)

## Step 1 — HYBRID-01 detector (`internal/dom/detect.go`, new; `perf/domgate/corpus/closed-shadow.html`, new)

1. `perf/domgate/corpus/closed-shadow.html`: a fixture with BOTH a declarative `<template shadowrootmode=
   "closed">` root (~60 nodes; the F3 case an attachShadow hook misses) and an imperative
   `attachShadow({mode:'closed'})` root (~40 nodes), plus a visible light-DOM header.
2. `ClassifyNoGo(page)`: capture the CDP flattened node count (reuse `DriftCheck`) + an in-page
   rrweb-visibility scan (`domScanJS` — a recursive node walk descending OPEN shadow roots + same-origin iframe
   docs, tallying real `<canvas>`, `<video>`, and viewport-dominating cross-origin iframes). `classifyCounts`
   (PURE, unit-testable) unions the two signals: rich-media/opaque element precedence, then the
   `blindSubtreeMargin` (40) node-count divergence for closed-shadow. Conservative + fail-safe (a CDP/eval
   error → NoGoNone, re-eval next tick).
3. Swap plumbing (same `sync.Map` pattern as `liveProducers`): `HasLiveProducer`, `StopProducer` (the F2
   OUTGOING stop — add a `stop func()` to `liveProducer`), `SetFellBack`/`FellBackToPixel`/`ForgetFellBack`.

## Step 2 — HYBRID-03 hysteresis core + HYBRID-02 swap (`internal/server/hybrid_fallback.go`, new)

1. `contentGate`: the signal-agnostic hysteresis core DISTILLED from `videoModeController` (enter-dwell + latch
   + no-flap), driven by a BOOLEAN NO-GO sample + `observe(now, noGo)`; `rearm()` for nav-only revert;
   `isLatched()`. NOT an edit of `video_mode.go` (D-39-hysteresis-core).
2. `runHybridSwap(stopOutgoing, startIncoming, setStop, notify)`: the PURE F2-safe orchestration — stop
   OUTGOING first, start incoming, record a COMPOSED teardown, notify. Extracted so the ordering + composed
   teardown are unit-testable without a browser.
3. `swapDomToPixel`: the live swap — `dom.StopProducer` (OUTGOING), `SetSink(ws-binary)` + `stream.Start`
   (INCOMING) + a transient repaint nudge (so a STATIC NO-GO page emits an initial pixel frame), composed
   `SetStreamStop`, `Send(transport_fallback)`, then `SetFellBack` LAST (so `FellBackToPixel==true` implies the
   swap completed).
4. `startHybridDetector`/`runHybridDetector`: the per-connection detector goroutine (bound to ctx) — build the
   gate wired to the swap, re-arm on top-frame navigation, tick `ClassifyNoGo` every `hybridDetectInterval`
   (500ms), feed the gate; exit on latch (sticky).

## Step 3 — Config knob (`internal/config/config.go`)

`DomFallbackDwell Duration` (own dwell knob, NOT the `video_mode_*` config): field + default (1.5s) +
fail-loud `> 0` validation. No enable flag (F10 — `--transport dom` is the guard).

## Step 4 — Wire the detector (`internal/server/websocket.go`, DOM branch only)

In the `case "dom"` connect path: (a) if `dom.FellBackToPixel(id)` → resume on the pixel transport (ws-binary
sink + `stream.Start`, tell the client to show the canvas) — never re-inject a DOM producer; (b) first connect →
`dom.Start` + `startHybridDetector`; (c) warm reconnect → `startHybridDetector`. Pixel sink selection untouched.

## Step 5 — Client surface switch (`web/dom-client.js` + `web/client.js`)

1. `dom-client.js`: `teardownForFallback()` — clear the guard/reveal timers, remove the Replayer mirror
   (`#gg-dom-root`) + loading overlay, drop the CLIP-05 listeners, restore the `#viewport` canvas to an opaque
   pixel surface. Exposed on `window.__ggDomClient`. (Hoist `guardTimer` to module scope.)
2. `client.js`: `case "transport_fallback"` → `handleTransportFallback` — teardown DOM, reveal canvas, flip
   `__ggTransport`, set out-of-band `window.__ggFallback`, `showFallbackNotice` (the fail-safe affordance in
   GlassGate's own chrome, UI-01/UI-02, textContent-only). Pixel frames then render via the shipped ws-binary
   path.

## Step 6 — Tests

- `internal/dom/detect_test.go` (no browser, both legs): `classifyCounts` per-class + precedence + the
  no-false-positive (GO divergence 0) + margin-boundary cases; margin-headroom lock.
- `internal/server/hybrid_fallback_test.go` (no browser, both legs): `contentGate` on BOOLEAN sequences
  (sustained latch-once, transient blip no-latch, GO never latches, sub-dwell flicker no-flap, sticky
  no-mid-page-revert, rearm-on-navigation) — the HYBRID-03 SC3 proof; `runHybridSwap` teardown-order + composed
  teardown — the F2 proof (the DOM stop is NEVER dropped).
- `internal/server/hybrid_fallback_e2e_test.go` (requireChromium, `-p 1`, serial): canvas/video/closed-shadow
  demonstrably swap DOM→pixel (leak check: no live producer + rrweb recording stopped; pixel sink up; client
  switched + affordance + pixel frames flow); static-doc demonstrably does NOT (no false-positive). Records the
  hand-off cost + classification matrix (the measured evidence).

## Step 7 — Verify

Both legs: `go test -race -p 1 ./...` + `CGO_ENABLED=0 go test -p 1 ./...` green; pixel smoke
`TestTileBrowserPixelCorrectVsWSBinary` PASS; browser runs serial + `pgrep -fc chromium`==0 after; gofmt+vet
clean on touched files; `git diff --stat` shows no pixel-production change. Author the SUMMARY. Leave UNCOMMITTED.

*Plan authored: 2026-07-11 by engineer (Phase 39 build span).*
