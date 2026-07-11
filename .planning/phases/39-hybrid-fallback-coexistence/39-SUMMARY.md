---
author: engineer
responsible: architect
emitted_at: 2026-07-11T05:10:00.000Z
phase: 39
plan: 39-PLAN
artifact_kind: summary
milestone: v7.0
subsystem: dom-transport
status: complete
completed: 2026-07-11
tags: [dom, hybrid-01, hybrid-02, hybrid-03, pixel-fallback, coexistence, hysteresis, additive-only, inv-11]
parent_artifacts:
  - .planning/phases/39-hybrid-fallback-coexistence/39-CONTEXT.md
  - .planning/phases/39-hybrid-fallback-coexistence/39-PLAN.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-SUMMARY.md
  - .planning/phases/38-stream-robustness-additive-reverify/38-SUMMARY.md
---

# Phase 39 — SUMMARY (Hybrid Fallback & Coexistence)

**A `--transport dom` session now automatically + transparently FALLS BACK to the pixel transport when it hits
a NO-GO content class, and DOM/pixel coexist under one negotiation — the correctness precondition for graduating
the DOM tier to `main`.** A server-side NO-GO detector (CDP `DOMSnapshot` node-count divergence for
serializer-blind subtrees + an element scan for rich-media/opaque contexts) drives a signal-agnostic,
boolean-driven hysteresis gate that swaps DOM→pixel mid-session — WITHOUT dropping the session, WITHOUT a client
reconnect, and WITHOUT leaking the DOM producer. A canvas/video/closed-shadow fixture demonstrably falls back;
a text/article fixture demonstrably does NOT (no false-positive demotion). Everything is ADDITIVE-ONLY: the
pixel path, the shared `FrameEnvelope`/`writePump`, and `video_mode.go` are byte-for-byte unchanged (INV-11).
Both build legs + the full suite are green; work is UNCOMMITTED (co-driver drives commits).

## What was built

### HYBRID-01 — server-side NO-GO detector (`internal/dom/detect.go`, new; `perf/domgate/corpus/closed-shadow.html`, new)
- `ClassifyNoGo(page)` unions TWO CDP-grounded signals:
  1. **Node-count divergence** — the CDP `DOMSnapshot.captureSnapshot` flattened node count (renderer ground
     truth; reuses `DriftCheck`) minus an in-page rrweb-VISIBILITY walk (`domScanJS`: a recursive node walk
     descending only OPEN shadow roots + same-origin iframe docs). A divergence `>= blindSubtreeMargin` (40) is
     a serializer-BLIND subtree — a CLOSED shadow root, **declarative or imperative**. This catches the
     red-team F3 case (`<template shadowrootmode="closed">`, parser-created, never calling `attachShadow`) that
     a page-JS hook provably misses. **Empirically confirmed CDP DOMSnapshot pierces closed shadow DOM**
     (measured divergence 200 on the fixture's ~100-node closed roots; a GO page measures 0).
  2. **Rich-media / opaque-context element scan** — real `<canvas>`/WebGL (bitmap area `>= 64x64`), `<video>`,
     and a VIEWPORT-DOMINATING (`>= 50%`) cross-origin iframe. These are serialized structurally but never
     usefully (canvas bitmap / decoded video frames / SOP-opaque DOM), so they need direct detection, not
     divergence. Peripheral cross-origin AD iframes are ignored (D-39-cross-origin-viewport-frac).
- `classifyCounts` is the PURE decision (rich-media precedence, then divergence, else GO), unit-tested without a
  browser. Fail-safe: a nil page / CDP / eval error → `NoGoNone` (keep DOM, re-eval next tick), never a spurious
  demotion. Swap plumbing (same `sync.Map` pattern as `liveProducers`): `HasLiveProducer`, `StopProducer` (the
  F2 OUTGOING stop — a `stop func()` was added to `liveProducer`), `SetFellBack`/`FellBackToPixel`/`ForgetFellBack`.

### HYBRID-02 — mid-session swap + coexistence (`internal/server/hybrid_fallback.go`, new; `websocket.go`; `web/*.js`)
- `runHybridSwap` — the F2-SAFE orchestration (pure, unit-tested): stop the OUTGOING (DOM) producer FIRST (via
  `dom.StopProducer`, its OWN teardown — NOT the `SetStreamStop` slot), start the INCOMING (ws-binary pixel)
  producer, record a COMPOSED teardown (both stops, idempotent — the DOM stop is NEVER dropped by a single-slot
  overwrite, red-team F2), then notify the client.
- `swapDomToPixel` — the live swap: `dom.StopProducer` → `SetSink(WSBinarySink)` + `stream.Start` + a transient
  `<html>` opacity nudge (so a STATIC NO-GO page emits an initial pixel frame) → composed `SetStreamStop` →
  `Send({type:"transport_fallback", to:"ws-binary", reason})` → `SetFellBack` LAST (so `FellBackToPixel==true`
  implies the swap completed). `ws-binary` is the byte-identical default pixel transport; no new client
  compositor needed.
- `websocket.go` DOM branch (additive): first connect → `dom.Start` + `startHybridDetector`; a reconnect to an
  already-fallen-back session RESUMES on pixel (never re-injects a DOM producer); a warm reconnect re-starts the
  detector for that connection. Pixel sink selection untouched.
- Client (`web/dom-client.js`): `teardownForFallback()` dismantles the Replayer mirror + loading overlay +
  focus/reveal timers + CLIP-05 listeners and restores the `#viewport` canvas to an opaque pixel surface.
  (`web/client.js`): `case "transport_fallback"` → `handleTransportFallback` reveals the canvas, flips
  `__ggTransport`, sets out-of-band `window.__ggFallback`, and shows the fail-safe affordance
  (`#gg-fallback-notice`, "This page can't be fully reconstructed (reason) — switched to pixel streaming.") in
  GlassGate's OWN chrome (UI-01/UI-02, textContent-only). Pixel frames then render via the shipped ws-binary path.

### HYBRID-03 — signal-agnostic hysteresis core (`contentGate`, in `hybrid_fallback.go`; `DomFallbackDwell` in `config.go`)
- `contentGate` DISTILLS `videoModeController`'s enter-dwell + latch + no-flap into a signal-agnostic core
  driven by a BOOLEAN NO-GO sample (`observe(now, noGo)`), with its OWN dwell (`DomFallbackDwell`, default 1.5s,
  fail-loud `> 0` validated) — NOT `videoModeController`'s `(fps,area)` observe or the motion-typed
  `video_mode_*` config (red-team F8). One-way latch within a page (NO-GO sticky, no mid-page flap); `rearm()`
  on navigation is the pixel→DOM re-evaluation seam (nav-only). Unit-tested on BOOLEAN sequences.
- `runHybridDetector` ticks `ClassifyNoGo` every `hybridDetectInterval` (500ms) into the gate; re-arms on a
  top-frame navigation; exits on latch (sticky). `startHybridDetector` is the opt-in guard (F10: `--transport
  dom` IS the guard, no extra flag).

## What was measured (loopback-valid, on the perf/domgate corpus)

### Classification matrix (false-positive / false-negative rate)
| Fixture | CDP nodes | serializable | divergence | canvas | video | xo | class | correct? |
|---|---|---|---|---|---|---|---|---|
| `canvas.html` (NO-GO) | 18 | 18 | 0 | 1 | 0 | 0 | `canvas` | ✓ (element scan) |
| `video.html` (NO-GO) | 18 | 18 | 0 | 0 | 1 | 0 | `video` | ✓ (element scan) |
| `closed-shadow.html` (NO-GO, F3) | 230 | 30 | **200** | 0 | 0 | 0 | `blind-subtree` | ✓ (CDP divergence, declarative+imperative closed shadow) |
| `static-doc.html` (GO, 427 nodes) | 427 | 427 | **0** | 0 | 0 | 0 | `` (GO) | ✓ (no false positive) |

**False negatives: 0/3 NO-GO fixtures. False positives: 0/1 GO fixture.** The `blindSubtreeMargin` (40) sits
5× under the measured closed-shadow divergence (200) and far above the GO baseline (0) — huge headroom, so the
conservative fail-safe bias costs no real detection.

### Hand-off cost (mirror-built → pixel fallback, `DomFallbackDwell`=1.5s, detect interval 500ms)
- `canvas.html` ≈ **2.0s**, `video.html` ≈ **1.9s**, `closed-shadow.html` ≈ **2.0s** (≈ the 1.5s dwell +
  ~0.5s detection/swap). `static-doc.html` held DOM for **5.5s** (dwell + 4s margin) with **no demotion**.

## Verification (this span)

- `go test -race -p 1 -count=1 ./...` (cgo) → all packages `ok` (ran twice, deterministic — server pkg incl.
  the full browser E2E suite ~160s). `CGO_ENABLED=0 go test -p 1 -count=1 ./...` (nocgo) → all packages `ok`.
- **ADDITIVE-ONLY / INV-11:** pixel smoke `TestTileBrowserPixelCorrectVsWSBinary` PASS (both legs); no
  `internal/stream/*`, `internal/tile/*`, `internal/server/video_mode.go`, `FrameEnvelope`, or `writePump`
  touched (`git diff --stat` shows only DOM-tier + additive-hook files: `config.go`, `dom.go`, `websocket.go`,
  `web/*.js`, + new files).
- New tests (both legs): `TestClassifyCounts`/`TestBlindSubtreeMarginHeadroom` (dom); `TestContentGate*` (6
  boolean-sequence cases: sustained-latch-once, transient-blip-no-latch, GO-never-latches, sub-dwell-flicker,
  sticky-no-mid-page-revert, rearm-on-navigation), `TestRunHybridSwapTeardownOrder` (F2), and the 4 browser
  E2E (canvas/video/closed-shadow fall back + leak check; static-doc no false positive) → PASS.
- `gofmt -l` clean + `go vet` clean on touched files; `node --check web/dom-client.js web/client.js` OK.
- Serial browser runs; `pgrep -fc chromium == 0` after every browser run.

## Leak check (HYBRID-02 / red-team F2) — the swap does NOT leak the DOM producer
Proven two ways: (1) `TestRunHybridSwapTeardownOrder` (deterministic, both legs) asserts the OUTGOING stop runs
BEFORE the incoming start AND that the recorded teardown composes BOTH stops (invoking it calls the DOM stop
again — outgoingStops==2 — proving it was NOT dropped). (2) The browser E2E asserts, after every swap,
`dom.HasLiveProducer(sid)==false` AND the server page's `window.__ggDomRecording===false` (rrweb recorder
stopped) AND a `*stream.WSBinarySink` is installed — i.e. the rrweb binding/script/ticker were torn down, not
leaked, and the session stayed alive (same id, count 1).

## Honest caveats / residuals

- **Closed-shadow detectability residual (documented, fail-safe).** A closed shadow subtree SMALLER than the
  `blindSubtreeMargin` (40 nodes) is below the divergence threshold and not flagged. This is bounded (a small
  blind region), the periodic re-snapshot + REL-01 drift oracle still bound whole-page fidelity, and the locked
  posture is fail-safe-to-pixel. The margin is a conservative fail-safe bias (fewer false positives at the cost
  of missing a tiny closed root). Tunable via `blindSubtreeMargin`.
- **One-way swap within a connection (D-39-one-way-swap).** DOM→pixel is one-way per connection (the sticky,
  fail-safe direction; pixels are universally correct). The nav-only pixel→DOM re-evaluation is implemented at
  the hysteresis layer (`contentGate.rearm()` on navigation, unit-tested on boolean sequences); the physical
  pixel→DOM reverse swap within a live pixel connection is a deferred fidelity optimization — a reconnect / new
  session re-enters DOM and re-detects. NOT a correctness gap (a broken mirror is never served).
- **Pre-existing, out-of-scope:** `article.html` (and other subresource-loading fixtures) trip a latent
  nil-URL panic in `internal/browser/hijack.go` (`installGuard` calling `(*url.URL).String()` on a nil
  `ctx.Request.URL()`) under this test harness — unrelated to hybrid fallback, in a pixel-path file I did not
  touch. `static-doc.html` (self-contained) is the GO representative used for the no-false-positive test. Flag
  for the FIX/DOS family (Phase 40) or a security-review follow-up; NOT fixed here (out of scope, INV-11).
- **Measurement scope (per the 38 precedent):** the classification matrix + hand-off cost are the deterministic
  automated E2E evidence, not a full `perf/domgate` sweep (host-safety). The richer harness sweep remains manual.
- Did NOT author `39-VERIFICATION.md` (the independent qa gate owns it). Work left UNCOMMITTED.

## Records

```yaml
decision:
  record_author: engineer
  accountable_owner: architect
  id: D-39-hysteresis-core
  kind: implementation
  statement: >
    The HYBRID-03 hysteresis core is RE-EXPRESSED (distilled) as a NEW signal-agnostic contentGate type
    (boolean NO-GO signal + its own DomFallbackDwell + latch + no-flap + nav-only rearm), NOT a literal
    in-place refactor of internal/server/video_mode.go. That file is pixel-path production (tile<->WebRTC);
    editing it would break ADDITIVE-ONLY / INV-11 (the pixel path must stay byte-for-byte identical, git-diff
    empty). The two explicit constraints (extract the core AND keep the pixel path byte-identical) jointly
    force this resolution.
  rationale: >
    Satisfies "extract the signal-agnostic hysteresis core from videoModeController" (the proven
    enter-dwell+latch+no-flap logic is distilled) while preserving the milestone-wide ADDITIVE-ONLY guardrail
    that has held since v6.0. The new core is simpler than videoModeController (one boolean signal, no
    exit-dwell mid-page since revert is nav-only), so it is not a verbatim copy.
  status: accepted
  evidence_refs:
    - internal/server/hybrid_fallback.go
    - internal/server/hybrid_fallback_test.go
```

```yaml
decision:
  record_author: engineer
  accountable_owner: architect
  id: D-39-cross-origin-viewport-frac
  kind: implementation
  statement: >
    A cross-origin iframe is classified NO-GO only when it covers >= 50% of the viewport (a page whose PRIMARY
    content is a cross-origin embed). Peripheral cross-origin AD iframes (300x250, 728x90, ...) are ignored:
    31-SUMMARY establishes they are "inert placeholders either way" (the mirror shows them blank, which is
    acceptable), so demoting an ad-laden article for them would be a forbidden false-positive fidelity
    regression (locked NO-FALSE-POSITIVE).
  rationale: >
    Reconciles the HYBRID-01 "cross-origin iframe is NO-GO" class with the locked NO-FALSE-POSITIVE decision.
    Distinguishing a primary embedded app from peripheral ads by viewport dominance is the conservative,
    fidelity-preserving cut.
  status: accepted
  evidence_refs:
    - internal/dom/detect.go
```

```yaml
decision:
  record_author: engineer
  accountable_owner: architect
  id: D-39-one-way-swap
  kind: implementation
  statement: >
    DOM->pixel is a ONE-WAY swap within a connection (the sticky, fail-safe direction; pixels are universally
    correct). The HYBRID-03 nav-only pixel->DOM re-evaluation is implemented at the detection/hysteresis layer
    (contentGate.rearm() on top-frame navigation, unit-tested on boolean sequences); the physical pixel->DOM
    reverse swap within a live pixel connection is a deferred fidelity optimization (a reconnect/new session
    re-enters DOM and re-detects). Not a correctness gap: a broken mirror is never served, and the requirement
    frames NO-GO as sticky specifically to avoid mid-page flap.
  rationale: >
    The correctness deliverable (never a broken mirror; NO-GO -> pixels) is the one-way swap. The reverse swap
    is a fidelity nicety whose mid-connection client Replayer re-init adds surface + flap risk the hysteresis
    exists to prevent. Deferring it keeps INV-11 rock-solid and the swap deterministic.
  status: accepted
  evidence_refs:
    - internal/server/hybrid_fallback.go
    - internal/server/hybrid_fallback_test.go
```

```yaml
finding:
  record_author: engineer
  accountable_owner: architect
  id: F-39-hijack-nil-url
  subject_ref: internal/browser/hijack.go installGuard router callback
  finder: engineer
  kind: latent_defect
  severity: low
  statement: >
    Loading a fixture with subresources (e.g. article.html) under the DOM-transport test harness triggers a
    nil-pointer panic in installGuard's hijack router: ctx.Request.URL() can be nil, and check(nil) ->
    u.String() dereferences nil (hijack.go:47). Pre-existing, in a pixel-path file NOT touched by Phase 39;
    surfaced incidentally while choosing a GO fixture (static-doc, self-contained, is used instead).
  disposition: tracked (out of scope for Phase 39 / INV-11; candidate for Phase 40 FIX/DOS family or the INV-10 review)
  evidence_refs:
    - internal/browser/hijack.go
```

```yaml
gate_result:
  record_author: engineer
  accountable_owner: architect
  id: G-39-build
  kind: implementation_gate
  gates_subject: phase-39-hybrid-fallback-coexistence
  evaluator: engineer
  verdict: pass
  status: proposed
  method:
    - "HYBRID-01: ClassifyNoGo detects canvas/video (element scan) + closed-shadow (CDP DOMSnapshot divergence 200, declarative+imperative, F3) + viewport-dominating cross-origin iframe; GO page divergence 0 (no false positive). classifyCounts unit-tested; live behavior E2E-proven."
    - "HYBRID-02: mid-session DOM->pixel swap (no dropped session, no reconnect); F2-safe (stop OUTGOING before incoming, composed teardown); TestRunHybridSwapTeardownOrder + browser leak check (HasLiveProducer==false, __ggDomRecording==false, WSBinarySink installed) PASS; client switches surface + affordance + pixel frames flow."
    - "HYBRID-03: signal-agnostic contentGate (boolean + own DomFallbackDwell, enter-dwell+latch+no-flap, nav-only rearm); 6 boolean-sequence unit tests PASS."
    - "Measured (loopback): classification matrix 0 false-neg / 0 false-pos; hand-off ~2s (dwell 1.5s + detection)."
    - "ADDITIVE-ONLY / INV-11: pixel smoke TestTileBrowserPixelCorrectVsWSBinary PASS both legs; no pixel-production file touched. Full suite green both legs (go test -race -p 1 ./... + CGO_ENABLED=0 go test -p 1 ./...); gofmt+vet clean on touched files; pgrep -fc chromium==0 after browser runs."
  evidence_refs:
    - internal/dom/detect.go
    - internal/server/hybrid_fallback.go
    - internal/server/hybrid_fallback_e2e_test.go
    - internal/server/hybrid_fallback_test.go
    - internal/dom/detect_test.go
  remediation_owner: architect
```

*Phase: 39-hybrid-fallback-coexistence. Summary authored 2026-07-11 by engineer (Phase 39 build span). Leave
uncommitted — the co-driver drives commits. The independent qa gate authors 39-VERIFICATION.md.*
