---
author: qa
responsible: qa
emitted_at: 2026-07-11T05:45:00.000Z
phase: 39
artifact_kind: verification
milestone: v7.0
phase_type: implementation
hard_bar: true
security_relevant: true
gates_milestone_close: false
status: complete
verdict: pass
parent_artifacts:
  - .planning/phases/39-hybrid-fallback-coexistence/39-CONTEXT.md
  - .planning/phases/39-hybrid-fallback-coexistence/39-PLAN.md
  - .planning/phases/39-hybrid-fallback-coexistence/39-SUMMARY.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
---

# Phase 39 — VERIFICATION (Hybrid Fallback & Coexistence)

**Independent QA gate.** Verdict re-derived from CODE REALITY + fresh authoritative re-runs of BOTH build legs,
NOT from the build span's self-report (that span was cancelled at a time cap immediately after writing the
SUMMARY, so its pass claims were UNCONFIRMED). Branch `anvil/phase-31-dom-transport-feasibility-gate`, HEAD
`354f089`, all work UNCOMMITTED (co-driver drives commits). No source/test edits made — QA is read-only on
source; the sole write is this file.

## VERDICT: **PASS**

HYBRID-01, HYBRID-02, HYBRID-03 are all MET and re-verified against code; INV-11 (ADDITIVE-ONLY) holds; both
build legs are GREEN including the ~160 s server browser E2E. The SUMMARY's core claims (both legs `ok`, the F2
no-leak swap, the no-false-positive detector, the pixel-smoke pass) all CONFIRM. One INFO-level narrative
imprecision (the SUMMARY's `git diff --stat` "shows only …" phrasing) and three already-documented,
decision-backed detectability residuals are recorded below — none unmet a requirement, none blocks the gate.

---

## 1. Authoritative re-runs (serial, both legs, `pgrep -fc chromium == 0` before + after each browser run)

Pre-run baseline `pgrep -fc chromium == 0`; reaped (`pkill -9 -f chromium`) + re-confirmed `== 0` after every
browser run (cgo full, nocgo full, targeted group).

| Command | Result | Key timing |
|---|---|---|
| `go test -race -p 1 -count=1 ./...` (cgo, FULL) | **all packages `ok`, EXIT 0** | server **159.400s**, session 61.661s, tile 74.015s, dom 1.024s, browser 17.611s |
| `CGO_ENABLED=0 go test -p 1 -count=1 ./...` (nocgo, FULL) | **all packages `ok`, EXIT 0** | server **156.352s**, session 58.257s, browser 16.499s, dom 0.005s |
| `go test -count=1 -v -run 'TestClassifyCounts\|TestBlindSubtreeMarginHeadroom' ./internal/dom/` | **2/2 PASS** (11 subcases), `ok 0.004s` | — |
| `go test -race -p 1 -v -run 'TestContentGate\|TestRunHybridSwapTeardownOrder\|TestHybridFallback\|TestTileBrowserPixelCorrectVsWSBinary' ./internal/server/` | **11/11 PASS, EXIT 0**, `ok 25.393s` | E2E fallback 14.37s, no-false-pos 8.15s, pixel smoke 1.83s |
| `gofmt -l` (touched Go files) | **clean (empty)** | — |
| `go vet ./internal/dom/... ./internal/server/... ./internal/config/...` | **clean (exit 0)** | — |
| `node --check web/dom-client.js` / `web/client.js` | **both OK** | — |

The `internal/server` package ran **159.4 s (cgo) / 156.4 s (nocgo)** — CONFIRMS the SUMMARY's "~160s server
browser E2E" claim: the browser E2E genuinely executed (a `requireChromium`-skipped run finishes in seconds).
The targeted `-v` run PROVES the Phase-39 browser E2E did NOT skip: `--- PASS: TestHybridFallbackToPixelE2E
(14.37s)` with real subtests `canvas.html` / `video.html` / `closed-shadow.html`, and `--- PASS:
TestHybridFallbackNoFalsePositiveE2E (8.15s)`.

---

## 2. HYBRID-01 — server-side NO-GO detector — **PASS**

Code: `internal/dom/detect.go` (new) + `perf/domgate/corpus/closed-shadow.html` (new).

- **Two unioned CDP-grounded signals, correct precedence.** `classifyCounts` (detect.go:111-132): rich-media /
  opaque-element precedence (`canvas > video > cross-origin > divergence > GO`), then the `blindSubtreeMargin`
  (40) node-count divergence catch-all. `domScanJS` (detect.go:141-172) is the in-page rrweb-VISIBILITY walk:
  it descends only OPEN shadow roots (`node.shadowRoot` — null for closed, exactly rrweb's blindness) + SAME-
  ORIGIN iframe docs, and tallies real `<canvas>` (`>= canvasMinArea` = 64×64), `<video>`, and cross-origin
  iframes covering `>= crossOriginViewportFrac` (0.5) of the viewport. `ClassifyNoGo` (detect.go:189-205)
  unions the CDP flattened count (`DriftCheck`, the renderer ground truth) against that walk.
- **The F3 closed-shadow case is caught by CDP divergence, NOT an attachShadow hook.** The detector uses NO
  `attachShadow` hook anywhere — it is the DOMSnapshot flattened-vs-serializable divergence, which pierces
  BOTH declarative (`<template shadowrootmode="closed">`, parser-created) and imperative closed roots. The
  fixture carries both (12 declarative cards + 12 imperative articles); the E2E `TestHybridFallbackToPixelE2E/
  closed-shadow.html` asserts `wantReason = NoGoBlindSubtree` and PASSES → the live CDP divergence really fires.
- **No false positive.** `TestHybridFallbackNoFalsePositiveE2E` holds `static-doc.html` (427 nodes, 0
  divergence) on DOM for `dwell + 4 s` and asserts NO fallback + producer still live + client not switched.
  PASS.
- **Fail-safe.** `ClassifyNoGo` returns `NoGoNone` on a nil page / CDP / eval / decode error (detect.go:190,
  195, 198, 201) → the driver treats a transient failure as "keep DOM, re-eval next tick" (`runHybridDetector`
  logs Debug + `continue`, hybrid_fallback.go:243-246). Never a spurious demotion.

### Non-vacuity — STRONG
`TestClassifyCounts` locks the class boundaries against plausible detector bugs: `go_at_margin_minus_one`
(div 39 → GO) vs `blind_subtree_at_margin` (div 40 → NO-GO) pins the `>=` margin (a `>` regression FAILS the
40-case); the three `*_over_divergence` cases pin rich-media precedence (a divergence-first bug returns
`blind-subtree` and FAILS); the GO cases are the forbidden-false-positive guard.
`TestBlindSubtreeMarginHeadroom` fails if the margin is set `<= 0` or `>= 200` (would miss the measured F3
case). Both non-vacuous.

---

## 3. HYBRID-02 — mid-session swap + coexistence (red-team F2) — **PASS**

Code: `internal/server/hybrid_fallback.go` (`runHybridSwap`, `swapDomToPixel`), `internal/dom/detect.go`
(`StopProducer`, `HasLiveProducer`, `SetFellBack`), `internal/dom/dom.go` (`liveProducer.stop`),
`internal/server/websocket.go` (DOM branch), `web/dom-client.js`, `web/client.js`.

- **F2-safe order + composed teardown.** `runHybridSwap` (hybrid_fallback.go:134-142): `stopOutgoing()` FIRST,
  then `startIncoming()` (capturing `stopIncoming`), then `setStop(func(){ stopIncoming(); stopOutgoing() })`,
  then `notify()`. `swapDomToPixel` (hybrid_fallback.go:149-187) wires `stopOutgoing = dom.StopProducer(sess)`
  — the DOM producer's OWN idempotent teardown, invoked DIRECTLY via the `liveProducers` map, **NOT** left in
  the `Session.SetStreamStop` single slot. The DOM stop is therefore (a) invoked eagerly before the pixel start
  AND (b) re-recorded in the composed `SetStreamStop`, so a later `Close` re-runs it (idempotent no-op). The F2
  single-slot-overwrite leak is structurally impossible here.
- **`TestRunHybridSwapTeardownOrder` is the F2 proof and is NON-VACUOUS.** It asserts the exact order
  `[stopOutgoing, startIncoming, setStop, notify]`, that `outgoingStops == 1` with `incomingStarted == true`
  (outgoing stop ran before incoming start), and — critically — that invoking the recorded teardown yields
  `incomingStops == 1` AND **`outgoingStops == 2`**. If `runHybridSwap` dropped `stopOutgoing` from the composed
  teardown (the F2 leak), `outgoingStops` would stay 1 and the test FAILS with the named message. PASS.
- **Live leak check (browser E2E) — the real wiring.** `TestHybridFallbackToPixelE2E`, after every swap,
  asserts: `dom.HasLiveProducer(sid) == false`; the server page's `window.__ggDomRecording !== true` (the rrweb
  recorder/binding/script/ticker torn down — dom.go:252 sets it false in the producer's `stop`); `sess.Sink()`
  is `*stream.WSBinarySink` (pixel producer installed); and the SAME session survives (`mgr.List()` len 1, same
  ID — no drop, no reconnect). PASS across canvas/video/closed-shadow. This is the assignment's exact contract.
- **Client surface switch + fail-safe affordance (UI-01/UI-02, textContent-only).** `client.js`
  `handleTransportFallback` (client.js:254-268) calls `__ggDomClient.teardownForFallback()` (dom-client.js:597-
  620: clears `guardTimer`/`revealTimer`, removes `#gg-dom-root` mirror + overlay + CLIP-05 listeners, restores
  the opaque `#viewport` canvas), flips `__ggTransport`, sets out-of-band `__ggFallback = {switched, to,
  reason}`, and `showFallbackNotice` (client.js:274-292) renders `#gg-fallback-notice` via **`el.textContent`**
  (client.js:288 — never innerHTML; the reason is a server enum). E2E asserts `__ggFallback.switched`,
  `reason == wantClass`, `__ggTransport == "ws-binary"`, the notice text matches `/pixel streaming/`, and pixel
  frames flow (`window.__ggMetrics.length >= 1`). All PASS.
- **Coexistence / reconnect.** `websocket.go:223-235` — a reconnect to an already-fallen-back session RESUMES on
  pixel (`WSBinarySink` + `stream.Start` + composed `SetStreamStop{…; ForgetFellBack}`), never re-injects a DOM
  producer; first connect (238-246) does `dom.Start` + `startHybridDetector`; warm reconnect (247-251) restarts
  the detector. `ws-binary` stays the default; `--transport dom` is the guard (F10).

---

## 4. HYBRID-03 — signal-agnostic hysteresis core — **PASS**

Code: `contentGate` in `internal/server/hybrid_fallback.go:64-119`; `DomFallbackDwell` in
`internal/config/config.go`.

- **Signal-agnostic, boolean-driven, own dwell.** `contentGate` (hybrid_fallback.go:64-70) holds only `dwell`,
  `onLatch`, `latched`, `since` — driven by `observe(now, noGo bool)` (78-102), NOT `videoModeController`'s
  `(fps, area)` observe or the motion-typed `video_mode_*` config. Enter-dwell + one-way latch + no-flap (a GO
  sample zeroes `since`, restarting the dwell) + `rearm()` (107-112) for nav-only revert. `onLatch` is fired
  WITHOUT the lock (drives the swap without re-entrancy). Its own knob `DomFallbackDwell` (config.go:188,
  default 1500 ms @372, fail-loud `<= 0` validation @621-622) — distinct from the video-mode dwells.
- **`video_mode.go` is UNTOUCHED (INV-11).** `git status`/`git diff --stat` show NO change to
  `internal/server/video_mode.go`; the core is a distilled re-expression, not an in-place edit (D-39-hysteresis-
  core). Confirmed in §5.
- **Nav-only revert wired.** `runHybridDetector` (hybrid_fallback.go:213-251) subscribes to `PageFrameNavigated`
  and calls `gate.rearm()` only for a TOP-frame nav (`e.Frame.ParentID == ""`); sub-frame (ad) navs are ignored.
  Ticks `ClassifyNoGo` every 500 ms; exits on latch (NO-GO sticky).

### Non-vacuity — STRONG
The 6 `TestContentGate*` cases exercise the full boolean state machine: sustained→latch-exactly-once;
transient-blip (0.6 s < 1 s dwell) → no latch; sustained GO → never; sub-dwell flicker (0.7 s NO-GO / 0.3 s GO
×6) → never (each GO re-arms `since`); sticky (post-latch GO does NOT un-latch); rearm-on-navigation (re-latch
only after `rearm()` + fresh sustained NO-GO, and NOT on a GO page). A dropped dwell, a missing GO-re-arm, a
latch-reset-on-GO, or a rearm that fails to clear the latch each FAILS a distinct case. All PASS.

---

## 5. INV-11 / ADDITIVE-ONLY — **PASS**

- **No pixel-production file changed — across the ENTIRE uncommitted working tree (all phases).**
  `git status --porcelain | grep -E 'internal/(stream|tile)/|video_mode\.go'` → **NONE**.
  `git diff --stat -- internal/server/video_mode.go internal/stream internal/tile` → **empty**. The only diff
  mention of `FrameEnvelope`/`writePump` is a COMMENT in `websocket.go` ("… never the shared envelope/writePump,
  INV-11") — no code change. The `FrameEnvelope`, `writePump`, `internal/session/session.go` mailbox, tile, and
  WebRTC video-mode paths are byte-for-byte identical.
- **Phase-39 changes are additive.** New files: `internal/dom/detect.go`(+`_test`),
  `internal/server/hybrid_fallback.go`(+`_test`, +`_e2e_test`), `perf/domgate/corpus/closed-shadow.html`.
  Additive DOM-branch hooks in `dom.go` (added `stop func()` to `liveProducer`; `StopProducer`),
  `websocket.go` (DOM-branch fallback/resume arms), `config.go` (`DomFallbackDwell`), `web/*.js`
  (`teardownForFallback` / `handleTransportFallback` / `showFallbackNotice`).
- **Pixel smoke PASSES both legs.** `TestTileBrowserPixelCorrectVsWSBinary` (`tile_integration_test.go:307`):
  in the FULL cgo + nocgo runs (§1, server `ok`) and in the targeted `-v` run (`--- PASS … (1.83s)`). Pixel
  bytes unchanged vs ws-binary.

---

## 6. Honesty checks — **PASS**

- **F-39-hijack-nil-url is REAL and correctly scoped out.** `internal/browser/hijack.go:44` `u :=
  ctx.Request.URL()` may be nil; `check(u)` (line 45) and `onBlock(u.String(), …)` (line 47) then dereference a
  nil `*url.URL` → panic. It is genuinely pre-existing, in a PIXEL-PATH browser file **not touched by Phase 39**
  (INV-11), and surfaces only for subresource-loading fixtures (article.html) under the DOM test harness — the
  reason the GO test uses the self-contained static-doc. Disposition (tracked → Phase 40 FIX/DOS or INV-10) is
  correct; QA does not fix it here.
- **`gofmt -l` clean + `go vet` clean on touched files; `node --check` OK** — re-run, confirmed (§1).

---

## 7. Adversarial residual / overclaim assessment

- **SUMMARY `git diff --stat` phrasing — INFO overclaim, non-blocking (F-QA-39-1).** The SUMMARY (line 106)
  says `git diff --stat` "shows only DOM-tier + additive-hook files: config.go, dom.go, websocket.go, web/*.js,
  + new files." The ACTUAL `git diff --stat` spans Phases 35–39 (proxy.go, http.go, MILESTONE docs, asset_cache,
  etc. — all uncommitted together, co-driver drives commits). The phrasing is imprecise about the working-tree
  scope. It does NOT falsify INV-11: the substantive claim (no pixel-production file touched) is independently
  verified TRUE across the whole tree (§5). Recorded as INFO.
- **Closed-shadow-below-margin residual — documented, bounded, fail-safe (accept).** A closed shadow subtree
  smaller than `blindSubtreeMargin` (40 nodes) is not flagged. Bounded (a small blind region), backstopped by
  the periodic re-snapshot + REL-01 drift oracle, posture fail-safe-to-pixel. Honestly bounded; consistent with
  the locked NO-FALSE-POSITIVE bias. Not a gap.
- **`D-39-cross-origin-viewport-frac` 50% cut — a real but decision-backed detectability residual (accept).**
  A cross-origin iframe covering < 50% of the viewport that IS primary content would be classified GO and not
  fall back (shows blank in the mirror). This is a knowing tradeoff to honor the locked NO-FALSE-POSITIVE
  decision (never demote an ad-laden article), documented as `D-39-cross-origin-viewport-frac`; per 31-SUMMARY a
  blank peripheral embed is acceptable and the missed case degrades to the same blank the mirror shows (a
  fidelity residual, never a wrongly-served page). QA assessment: a defensible conservative cut, honestly
  documented, fail-safe posture preserved. Not a correctness gap; flagged so the architect is aware the residual
  is larger than the closed-shadow one.
- **`D-39-one-way-swap` — acceptable scope call, matches red-team F8 (accept).** The physical pixel→DOM reverse
  swap within a live connection is deferred; nav-only pixel→DOM re-evaluation is implemented at the hysteresis
  layer (`contentGate.rearm()` on top-frame nav, unit-tested). This is EXACTLY red-team F8's "NO-GO is sticky,
  revert nav-only" — the sticky behavior is the requirement, not a gap against it. Coexistence (DOM + pixel
  under one caps negotiation with fallback available) holds. The reverse swap is a fidelity optimization; a
  reconnect / new session re-enters DOM + re-detects. Not a correctness gap.
- **Closed-shadow E2E granularity — INFO note, non-blocking.** The closed-shadow fixture combines declarative +
  imperative closed roots, so the E2E does not ISOLATE that the DECLARATIVE root alone produces sufficient
  divergence. However the detector is HOOK-FREE (CDP DOMSnapshot), which structurally pierces both regardless of
  creation path, so the F3 case is addressed by construction, not by a hook that could miss declarative. The
  combined fixture demonstrably falls back as `blind-subtree`. Acceptable; recorded as a test-granularity
  observation only.

---

## 8. Gaps / findings (route to architect — QA fixes nothing)

One INFO-level finding; it does NOT block the phase. The residuals in §7 are pre-documented decisions, not new
findings.

---

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: architect
  id: G-39-verify
  kind: verification_gate
  gates_subject: phase-39-hybrid-fallback-coexistence
  evaluator: qa
  verdict: pass
  status: accepted
  method:
    - "Both legs re-run from repo root, serial, pgrep -fc chromium==0 after each: go test -race -p 1 -count=1 ./... (cgo) -> ALL packages ok EXIT 0 (server 159.4s incl. browser E2E); CGO_ENABLED=0 go test -p 1 -count=1 ./... (nocgo) -> ALL packages ok EXIT 0 (server 156.4s). Targeted -v run confirms the Phase-39 browser E2E RAN (not skipped): TestHybridFallbackToPixelE2E PASS 14.37s, TestHybridFallbackNoFalsePositiveE2E PASS 8.15s."
    - "HYBRID-01: classifyCounts precedence + margin boundary verified against code (detect.go:111-132); hook-free CDP DOMSnapshot divergence (no attachShadow hook) catches declarative+imperative closed shadow (F3); GO static-doc not demoted (E2E); fail-safe NoGoNone on nil/CDP/eval/decode error. TestClassifyCounts (11 cases) + TestBlindSubtreeMarginHeadroom NON-VACUOUS (margin 39<40 boundary + precedence)."
    - "HYBRID-02: runHybridSwap stops OUTGOING (dom.StopProducer, direct — not the SetStreamStop slot) BEFORE incoming start, composes both stops (F2). TestRunHybridSwapTeardownOrder NON-VACUOUS (asserts outgoingStops==2 in the composed teardown; a dropped DOM stop FAILS). Browser E2E leak check PASS: HasLiveProducer==false + window.__ggDomRecording!=true + *stream.WSBinarySink installed + same session alive (mgr.List==1, no reconnect); client surface switch + textContent-only affordance (#gg-fallback-notice) + pixel frames flow."
    - "HYBRID-03: contentGate signal-agnostic boolean core with own DomFallbackDwell + latch + no-flap + nav-only rearm (hybrid_fallback.go:64-119); video_mode.go UNTOUCHED (INV-11). 6 TestContentGate* boolean-sequence cases NON-VACUOUS."
    - "INV-11: no pixel-production file changed across the whole uncommitted tree (git status/diff -- internal/stream internal/tile video_mode.go = empty; FrameEnvelope/writePump only in a comment); pixel smoke TestTileBrowserPixelCorrectVsWSBinary PASS both legs. gofmt -l + go vet clean on touched files; node --check OK."
    - "Honesty: F-39-hijack-nil-url is a REAL pre-existing nil-URL panic in internal/browser/hijack.go:44-47 (pixel-path file, not touched by Phase 39), correctly scoped out."
  evidence_refs:
    - .planning/phases/39-hybrid-fallback-coexistence/39-VERIFICATION.md
    - internal/dom/detect.go
    - internal/dom/detect_test.go
    - internal/server/hybrid_fallback.go
    - internal/server/hybrid_fallback_test.go
    - internal/server/hybrid_fallback_e2e_test.go
    - internal/server/websocket.go
    - internal/config/config.go
  remediation_owner: architect
```

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F-QA-39-1
  subject_ref: 39-SUMMARY.md line 106 (git diff --stat "shows only …" claim)
  finder: qa
  kind: summary_imprecision
  severity: info
  statement: >
    The SUMMARY states `git diff --stat` "shows only DOM-tier + additive-hook files: config.go, dom.go,
    websocket.go, web/*.js, + new files." The actual working-tree diff spans Phases 35-39 (proxy.go, http.go,
    asset_cache.go, .planning/* docs, etc. — all uncommitted together per the co-driver-drives-commits
    convention), so the "shows only" phrasing is inaccurate about the diff scope. It does NOT affect INV-11:
    the substantive claim (no pixel-production file — internal/stream/*, internal/tile/*, video_mode.go,
    FrameEnvelope, writePump — was touched) is independently verified TRUE across the whole uncommitted tree.
  disposition: acknowledged
  recommendation: >
    Cosmetic: on the eventual commit, scope the INV-11 blast-radius statement to the Phase-39-attributable
    files (or note the diff spans the uncommitted v6.1+v7.0 span). Not a blocker; the INV-11 fact holds.
  evidence_refs:
    - .planning/phases/39-hybrid-fallback-coexistence/39-SUMMARY.md
    - internal/server/video_mode.go
```

*Independent QA verification — Phase 39-hybrid-fallback-coexistence. Authored 2026-07-11 by qa. Verdict PASS.
Residuals + one INFO finding routed to the architect; QA fixed nothing. Left uncommitted — the co-driver drives
commits.*
