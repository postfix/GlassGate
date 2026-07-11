---
author: architect
responsible: architect
emitted_at: 2026-07-10T23:30:00.000Z
phase: 38
plan: 38-PLAN
artifact_kind: summary
milestone: v6.1
subsystem: dom-transport
status: complete
completed: 2026-07-10
tags: [dom, rel-03, rel-04, rel-05, inv-11, additive-only, robustness, milestone-close]
parent_artifacts:
  - .planning/phases/38-stream-robustness-additive-reverify/38-CONTEXT.md
  - .planning/phases/38-stream-robustness-additive-reverify/38-PLAN.md
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-VERIFICATION.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md
---

# Phase 38 — SUMMARY (Stream Robustness & ADDITIVE-ONLY Re-verification) — CLOSES v6.1

**The DOM transport's stream robustness is HARDENED and REGRESSION-LOCKED, and the ADDITIVE-ONLY +
preserve-isolation guardrail is re-verified.** The Phase-32 LIVE robustness fixes (F-32-reconnect,
F-32-iframe-flood) are now AUTOMATED, deterministic, `requireChromium`, `-p 1`-safe Go regressions against a
LOCAL heavy corpus fixture; a client rrweb drift-throw gains a BOUNDED (debounced + capped) event-driven
re-snapshot recovery on top of the tuned REL-01 periodic cadence; a mutation storm degrades gracefully. Both
build legs + the FULL test suite (cgo `-race -p 1` + nocgo `-p 1`) are green; the pixel path is byte-for-byte
unregressed (INV-11). Work stays branch-isolated on `anvil/phase-31-dom-transport-feasibility-gate`
(ADDITIVE-ONLY, NOT merged to `main`), UNCOMMITTED (co-driver drives commits).

## What was built

### REL-05 drift self-heal — event-driven recovery (server + client)
- **Server** (`internal/server/websocket.go`, `readLoop`): a new `case "dom_resnapshot"` control message →
  `dom.Resync(sess)`. Reuses the SHIPPED reconnect recovery path (reset the REL-01 fnv64a dedup + re-run the
  in-page recorder through the WARM binding → a fresh `FullSnapshot`). Producer-less / nil-page / pixel
  sessions are a safe no-op (`Resync` returns false); no new `controlMessage` field; forward-compatible;
  pixel paths never see it (INV-11).
- **Client** (`web/dom-client.js`): the existing `feedEvent` `addEvent`-throw catch (the rrweb #1414 desync
  signature) now calls `maybeRequestResnapshot()` — a BOUNDED gate: **debounced** (≥ `DRIFT_DEBOUNCE_MS`
  = 1500 ms between requests, so a burst of throws coalesces to one request) and **capped** (≤
  `DRIFT_MAX_PER_WINDOW` = 4 per rolling `DRIFT_WINDOW_MS` = 30 s), budget reset on a clean
  `fullsnapshot-rebuilded` (drift healed). It invokes a `resnapshotRequester` callback + a
  `driftRecoveryRequests` stat; `setResnapshotRequester(fn)` is added to `window.__ggDomClient`.
- **Client wiring** (`web/client.js`): the DOM rung of `handleCaps` wires the requester to
  `send({ type: "dom_resnapshot" })`. So drift → bounded client request → server `dom.Resync` → fresh
  snapshot → mirror re-syncs — faster than waiting up to a full 5 s interval, never a silent degradation.
- **Cadence tuning (D-38-6):** the REL-01 periodic cadence stays 5 s (`defaultResnapshotInterval`;
  `cfg.Streaming.DomResnapshotInterval` unchanged). The fnv64a content-hash dedup already bounds an
  identical-snapshot storm, so a shorter cadence is unnecessary and a longer one delays self-heal; the NEW
  lever is the bounded event-driven recovery above. No `config.go` change.

### REL-03 regression substrate — the local heavy fixture
- `perf/domgate/corpus/reconnect-iframe-heavy.html`: a heavy top-level DOM (400-row list, so a reconnect must
  re-sync a real non-blank snapshot) + 4 `srcdoc` same-origin sub-frames + 4 cross-origin sub-frames (via a
  `%SUBFRAME_BASE%` placeholder the test substitutes with a 2nd loopback origin). The top-frame-only guard is
  origin-agnostic, so srcdoc frames exercise it identically to cross-origin ad iframes.

### Automated regression + robustness tests (`internal/server/dom_robustness_test.go`)
Four tests (3 `requireChromium` browser E2E + 1 non-browser), all `-p 1`-safe, serial, deterministic.

## REL-03 evidence — reconnect + iframe-flood regression-lock

`TestDOMStreamRobustnessRegression` (real Chromium client + DOM-transport server on the local heavy fixture):

- **F-32-iframe-flood LOCKED.** Over a bounded window `dom.Stats.SnapshotEvents == 1` (asserted `<= 3`). The
  server page has **8 sub-frames, ALL 8 with the rrweb bootstrap injected** by `EvalOnNewDocument`, yet
  **0 recording** (`window.__ggDomRecording !== true` in every sub-frame; the top frame is recording). This
  proves the low snapshot count is the top-frame-only GUARD holding, not merely an absence of injected
  sub-frames — removing the guard would make each of the 8 emit a distinct `FullSnapshot` → count ≈ 9 →
  the test fails at both the count bound AND the per-frame `recording != 0` check.
- **F-32-reconnect LOCKED.** 3 client reload cycles; each reconnect re-renders a fresh NON-BLANK mirror
  (`snapshotsApplied >= 1`, mirror `#hdr` text re-appears), `addEventErrors == 0` (no apply-error spike), and
  `len(mgr.List()) == 1` with the SAME `sess.ID` throughout (no session/browser accumulation — the shared
  Chromium is reused, the reload reconnects within the 30 s `DisconnectGrace`).
- **drift=0 sustained** on this (static, HYBRID) class: `addEventErrors == 0` over the window.
- **`bbc.com` stays a MANUAL smoke** (documented; never an automated-suite dependency).

## REL-04 evidence — heavy/churn stability + graceful storm degradation

`TestDOMStormGracefulDegradation` (`storm.html`, a 200-node-per-rAF uncapped mutation storm, bounded 3 s
window): `snapshotsApplied=1 mutationsApplied=183 addEventErrors=0 heap≈10 MB`. The session stays ALIVE (mirror
doc reachable), the producer keeps forwarding mutations (the cap-16 drop-oldest control mailbox bounds
delivery — no wedge), `len(mgr.List()) == 1` (never torn down), and the client heap is bounded (10 MB ≪ the
256 MiB ceiling). A storm is a pixel-fallback class → the bar is graceful degradation (survival), not fidelity,
and it is met (no crash, no wedge). `addEventErrors == 0` even under storm — rrweb's per-frame coalescing plus
the bounded mailbox kept the mirror consistent over the window.

## REL-05 evidence — bounded drift recovery + tuned cadence

`TestDOMDriftRecoveryBounded` (real Chromium; `addEvent` monkeypatched to throw to simulate rrweb #1414
drift): a synchronous burst of **15 forced throws** produced `addEventErrors=15` but **`driftRecoveryRequests=1`**
(DEBOUNCED — one request, not 15) and **1 server re-snapshot** (`dom.Stats.SnapshotEvents` +1, asserted `<= 4`).
This proves the full loop end-to-end: drift → bounded client request → server `dom.Resync` → fresh snapshot,
with the debounce/cap preventing a per-throw storm on the server. `TestDOMResnapshotControlNoProducer`
(non-browser, fake launcher) proves the `dom_resnapshot` control message is a safe no-op on a producer-less
session and the read loop keeps processing (a later `select_transport` is still applied). Cadence: 5 s
retained; the fnv64a dedup bounds identical periodic re-snapshots (a static page holds `SnapshotEvents==1`
across the window).

## INV-11 ADDITIVE-ONLY + preserve-posture SUBSET re-verify (the close deliverable)

Both build legs: `go build ./...` + `CGO_ENABLED=0 go build ./...` → exit 0. FULL suite BOTH legs:
`go test -race -p 1 ./...` (all packages `ok`) + `CGO_ENABLED=0 go test -p 1 ./...` (all packages `ok`).
`gofmt -l` clean; `go vet ./internal/... ./perf/...` clean; `node --check web/dom-client.js` + `web/client.js`
OK. Serial browser runs; `pgrep -fc chromium == 0` after every browser run.

| Invariant (new-path re-verify) | Establishing test(s) | Result |
|---|---|---|
| **Pixel ADDITIVE-ONLY** — ws-binary + tile byte-for-byte unchanged | `TestTileBrowserPixelCorrectVsWSBinary` (real Chromium, tile pixel-correct vs ws-binary); transport-negotiation suite | **PASS** (both legs) |
| **INPUT-02** — native-interaction suppression incl. the CLIP-05 selection | `TestDOMClipboardCopyOutE2E` (CLIP-05 programmatic selection works ONLY because the opacity:0 overlay + `inert` mirror + capture-phase suppress hold — a READ of inert text, no native nav); `TestDOMClipboardPasteInSharedModeInertE2E` (mirror inert under shared); `TestDOMStreamRobustnessRegression` (guardMirrorFocus re-attaches the suppress handlers on every rrweb rebuild) | **PASS** |
| **ASSET-02** — SSRF/scheme/MIME/size on `/proxy`, per-hop redirect re-check (F4), cross-user cache-leak prevention (F2), no-Content-Type conservative | `TestProxyAssetPassesAllowedMedia`, `TestProxyAssetRejectsActiveContent` (415), `TestProxyAssetBlocksPrivateTarget` (403 SSRF); `TestProxyCheckRedirectBlocksSSRF` + `TestProxyAssetRedirectSchemeBlocked` + `TestProxyAssetRedirectDepthCapped` + `TestProxyAssetRedirectAllowedFollows` (per-hop redirect); `TestProxyAssetCacheKeyCookieHash` + `TestProxyCookieBrowserNoCrossUserLeakAndAmortize` (cross-user cache-leak); `TestProxyAssetSniffAndRestrict` | **PASS** |
| **UI-02** — sandboxed no-`allow-scripts` inert rebuild incl. LOAD-01 decompression + CLIP glue | DOM mirror rebuilt in rrweb's `allow-same-origin`, NO-`allow-scripts` iframe, verified inert by `TestDOMClipboardCopyOutE2E` / `waitDOMMirrorText` (reads inert text, no target JS runs) + my new robustness tests (mirror built + read, never executes target JS); LOAD-01 decompression round-trip `TestDeflateRawRoundTrip` / `TestBuildSnapshotFrameCompressesWhenNegotiated` / `TestDeflateNegotiatedFlag` / `TestCapsAdvertisesDomDeflate` / `TestDomDeflateNegotiationFlag`; CLIP glue `TestDOMClipboardCopyOutE2E` / `TestDOMClipboardPasteInProcessModeE2E` | **PASS** |

**NOTE:** this is the ADDITIVE-ONLY + preserve-existing-posture SUBSET only. The full v1–v5 invariant
re-verification with the DOM tier present (**INV-09**) remains the deferred merge-gate debt **D6.0-1**, NOT
done here (out of scope, per REQUIREMENTS.md + ROADMAP Phase 38).

## Honest caveats / scope boundaries

- **The bounded drift-recovery cap (≤ 4 / 30 s) is exercised only for the debounce path** (a synchronous burst
  → 1 request) in the automated test; the rolling-window cap itself would take > 6 s of spaced throws to hit,
  which is left to the (manual) `perf/domgate` robustness probe to keep the automated suite bounded/fast. The
  cap logic is `node --check`-clean and unit-obvious; the debounce (the storm-preventing property) IS locked.
- **REL-04/05 use bounded automated tests, not a full `perf/domgate` sweep** (D-38-7): the storm/mutation
  workloads are the most host-stressful in the repo, so the automated evidence is deliberately bounded (~3 s
  windows, `-p 1`, serial). The richer `measureStorm`/`measureRobustness`/`measureReconnect` probes remain
  MANUAL, and 34-BASELINE §4 already recorded the harness reconnect PASS.
- **INV-09 remains deferred (D6.0-1)** — this phase is explicitly the SUBSET re-verify. Also unchanged:
  D6.0-2/3/4/5, the Phase-33 pixel-fallback detector, the milestone security review.
- Did NOT author `38-VERIFICATION.md` (the independent qa gate owns it) and did NOT run the milestone-close
  work (security review / docs refresh / audit — architect-driven, AFTER the qa gate).

## Verification commands (all run this span)

- `go build ./...` + `CGO_ENABLED=0 go build ./...` → exit 0.
- `go test -race -p 1 -count=1 ./...` → all packages `ok` (server 135.7s incl. all browser E2E; tile 72.7s;
  session 59.6s). `pgrep -fc chromium == 0` after.
- `CGO_ENABLED=0 go test -p 1 -count=1 ./...` → all packages `ok`. `pgrep -fc chromium == 0` after.
- New tests both legs: `TestDOMStreamRobustnessRegression` / `TestDOMResnapshotControlNoProducer` /
  `TestDOMDriftRecoveryBounded` / `TestDOMStormGracefulDegradation` → PASS.
- `gofmt -l internal/ perf/domgate/*.go` clean; `go vet ./internal/... ./perf/...` clean;
  `node --check web/dom-client.js web/client.js` OK.

## Records

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-38-drift-recovery
  kind: implementation
  statement: >
    REL-05 drift self-heal is EVENT-DRIVEN recovery added as the complement to the TIME-DRIVEN periodic
    re-snapshot. A client rrweb addEvent drift-throw (#1414) requests a fresh snapshot via a new
    dom_resnapshot WS control message -> the server's dom.Resync (the shipped reconnect recovery path). It is
    BOUNDED client-side: debounced (>=1500ms between requests) and capped (<=4 per rolling 30s window), budget
    reset on a clean rebuild, so a continuously-drifting adversarial page cannot storm the server. The REL-01
    periodic cadence stays 5s (the fnv64a content-hash dedup already bounds an identical-snapshot storm); no
    config.go change. Bounds are client-side constants (recovery is a client behavior).
  rationale: >
    Reuses the proven Resync path; heals faster than waiting a full interval; bounded to prevent a
    server-side re-snapshot storm; additive + forward-compatible (a producer-less/pixel session no-ops).
  status: accepted
  evidence_refs:
    - .planning/phases/38-stream-robustness-additive-reverify/38-SUMMARY.md
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-38-regression-home
  kind: implementation
  statement: >
    The REL-03 automated regression lives in internal/server as a requireChromium browser E2E against a LOCAL
    heavy corpus fixture (reconnect-iframe-heavy.html) with srcdoc same-origin + cross-origin sub-frames; the
    iframe-flood lock is the server-side dom.Stats.SnapshotEvents<=3 bound plus per-frame corroboration (all
    sub-frames injected, 0 recording). "No browser accumulation" is the in-process mgr.List()==1 + same
    sess.ID signal across reconnect cycles. REL-04/05 evidence is bounded automated tests, not a heavy
    perf/domgate sweep (host-safety). bbc.com stays a manual smoke.
  rationale: >
    Deterministic, -p 1-safe, host-safe, and durable (regression-locked) vs a manual non-deterministic sweep;
    the per-frame corroboration proves the guard is load-bearing (8/8 sub-frames injected, 0 recording).
  status: accepted
  evidence_refs:
    - internal/server/dom_robustness_test.go
```

```yaml
finding:
  record_author: architect
  accountable_owner: architect
  id: F-38-early-drift-debounce
  subject_ref: web/dom-client.js maybeRequestResnapshot debounce init
  finder: architect
  kind: implementation_defect
  severity: low
  statement: >
    The drift-recovery debounce initialized driftLastRequestAt=0, so a drift-throw in the first 1500ms of the
    client page's life (performance.now() < DRIFT_DEBOUNCE_MS) was wrongly debounced and never requested
    recovery (the 5s periodic re-snapshot would still eventually self-heal, but the fast event-driven path was
    dead early). Caught during build by TestDOMDriftRecoveryBounded (dr=0 right after render). FIXED: init the
    sentinel to -Infinity ("never requested" -> the first drift always passes the debounce); resetDriftBudget
    resets to -Infinity. Re-verified: dr=1 on a burst right after render.
  disposition: resolved
  evidence_refs:
    - internal/server/dom_robustness_test.go
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-38-build
  kind: implementation_gate
  gates_subject: phase-38-stream-robustness-additive-reverify
  evaluator: architect
  verdict: pass
  status: accepted
  method:
    - "go build both legs (exit 0); gofmt -l internal/ perf/domgate/*.go clean; go vet ./internal/... ./perf/... clean; node --check both client JS"
    - "REL-03: TestDOMStreamRobustnessRegression PASS (SnapshotEvents=1, 8/8 sub-frames injected + 0 recording, 3 reconnect cycles non-blank + no accumulation, drift=0)"
    - "REL-04: TestDOMStormGracefulDegradation PASS (session alive, cap-16 mailbox holds, heap~10MB<256MiB, no wedge)"
    - "REL-05: TestDOMDriftRecoveryBounded PASS (15 throws -> 1 debounced request -> 1 bounded server re-snapshot); TestDOMResnapshotControlNoProducer PASS (safe no-op)"
    - "INV-11: FULL suite both legs green (go test -race -p 1 ./... + CGO_ENABLED=0 go test -p 1 ./...), pixel smoke + INPUT-02/ASSET-02/UI-02 tests PASS; pgrep -fc chromium==0 after each browser run"
  evidence_refs:
    - .planning/phases/38-stream-robustness-additive-reverify/38-SUMMARY.md
    - internal/server/dom_robustness_test.go
  remediation_owner: architect
```

```yaml
evidence:
  record_author: architect
  accountable_owner: architect
  evidence_producer: go test (cgo -race -p 1 + nocgo -p 1) + go build both legs
  commissioned_by: architect
  id: E-38-reverify
  subject_ref: internal/server/dom_robustness_test.go
  kind: test_run
  issuance:
    kind: substrate_issued
  warrant:
    kind: tests_passed
    scope:
      - internal/server/dom_robustness_test.go
      - perf/domgate/corpus/reconnect-iframe-heavy.html
      - web/dom-client.js
      - web/client.js
      - internal/server/websocket.go
    rationale: >
      FULL suite both legs ok. REL-03 TestDOMStreamRobustnessRegression: SnapshotEvents=1 (bound<=3), 8 server
      iframes all with rrweb bootstrap injected + 0 recording, 3 reconnect cycles non-blank + addEventErrors=0
      + mgr.List()==1 same sess.ID. REL-04 TestDOMStormGracefulDegradation: snapshotsApplied=1
      mutationsApplied=183 addEventErrors=0 heap~10MB (bar: graceful degradation). REL-05
      TestDOMDriftRecoveryBounded: addEventErrors=15 driftRecoveryRequests=1 serverResnapshots=1;
      TestDOMResnapshotControlNoProducer safe no-op. INV-11 pixel smoke TestTileBrowserPixelCorrectVsWSBinary
      PASS; INPUT-02/ASSET-02/UI-02 cited tests PASS.
  freshness:
    status: fresh
    checked_against: HEAD
```

*Phase: 38-stream-robustness-additive-reverify. Summary authored 2026-07-10 by architect (engineer build span,
closing v6.1). Leave uncommitted — the co-driver drives commits. The independent qa gate authors
38-VERIFICATION.md.*
