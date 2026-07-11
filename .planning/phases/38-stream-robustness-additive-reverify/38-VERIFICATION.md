---
author: qa
responsible: qa
emitted_at: 2026-07-11T00:30:00.000Z
phase: 38
artifact_kind: verification
milestone: v6.1
phase_type: implementation
hard_bar: true
security_relevant: true
gates_milestone_close: true
status: complete
verdict: pass
parent_artifacts:
  - .planning/phases/38-stream-robustness-additive-reverify/38-CONTEXT.md
  - .planning/phases/38-stream-robustness-additive-reverify/38-PLAN.md
  - .planning/phases/38-stream-robustness-additive-reverify/38-SUMMARY.md
---

# Phase 38 — VERIFICATION (Stream Robustness & ADDITIVE-ONLY Re-verification) — CLOSES v6.1

**Independent QA gate.** Verdict re-derived from CODE + fresh authoritative re-runs, NOT from the build's
self-report. Branch `anvil/phase-31-dom-transport-feasibility-gate`, all work UNCOMMITTED. No source/test
edits made (the single sanctioned exception — a temporary, byte-exact-restored guard neutralization for the
REL-03 non-vacuity mutation proof — is documented below and verified reverted).

## VERDICT: **PASS** (v6.1 milestone-close gate PASSES)

All four success criteria (REL-03/04/05 + INV-11) are met and re-verified. The `dom_resnapshot` seam is
PURELY ADDITIVE. The REL-03 iframe-flood lock is proven NON-VACUOUS by mutation. Two INFO-level gaps
(automated cap-path coverage; a pre-existing, unrelated gofmt drift) are recorded as findings routed to the
architect — neither blocks the close.

---

## 1. Blast-radius / ADDITIVE-ONLY

`git diff --stat` spans Phases 35–38 (all uncommitted together; co-driver drives commits). Phase-38-attributable
edits isolated:

| File | Phase-38 change | Additive? |
|---|---|---|
| `internal/server/websocket.go` | new `case "dom_resnapshot"` in `readLoop` (@621) | **YES** — `git diff --numstat` = **58 insertions / 0 deletions** (whole file); the case calls only `dom.Resync(sess)` |
| `web/dom-client.js` | bounded drift-recovery gate (`maybeRequestResnapshot`, `resetDriftBudget`, `setResnapshotRequester`, `driftRecoveryRequests`) | YES (new fns/stat + one call in the existing `feedEvent` catch) |
| `web/client.js` | DOM-rung wiring `setResnapshotRequester(→ send{dom_resnapshot})` (@323-327) | YES (new guarded block in `handleCaps`) |
| `perf/domgate/corpus/reconnect-iframe-heavy.html` | NEW fixture | YES (new file) |
| `internal/server/dom_robustness_test.go` | NEW test file (4 tests) | YES (new file) |
| `docs/ARCHITECTURE.md` | DOM robustness posture | YES (docs) |

- **`internal/config/config.go` (M) is PRIOR-PHASE** — confirmed: its added lines are `AssetProxy`
  (Phase 35) + `DomDeflate` (Phase 36). `DomResnapshotInterval` and its `Duration(5*time.Second)` default
  are **unchanged context lines** (no `+`/`-`), so D-38-6 (cadence stays 5 s, no config.go change) is honored.
- `internal/dom/dom.go` (M, 99+/4−) is entirely Phase-36 (LOAD-01 deflate): the 4 deletions are the pre-deflate
  `SendFrameEnvelope`/`SnapshotBytes` lines of the DOM producer's `dom_snapshot` send (DOM tier, not pixel).
  `Resync`/`shouldCoalesceSnapshot`/`defaultResnapshotInterval` are pre-existing REL-01 primitives; Phase 38
  added nothing here.
- `internal/server/{proxy*,asset_cache,http}.go` (M/new) are Phase-35/36. `clipboard_dom_test.go` = Phase 37.

**ADDITIVE-ONLY verdict on the `dom_resnapshot` case (`internal/server/websocket.go:621-639`): PASS.** It is a
new switch case in the control-message dispatch whose entire body is `if dom.Resync(sess) { log }`. No change
to pixel/frame handling, `FrameEnvelope`, `writePump`, or `internal/session` mailbox semantics (0 deletions in
the whole file). `dom.Resync` (`internal/dom/dom.go:291-300`) returns `false` for any session with no live DOM
producer (pixel transports, nil-page), so the case is a safe no-op on every pixel path (INV-11 preserved).

---

## 2. REL-03 — reconnect + iframe-flood regression-lock — **PASS**

Test: `internal/server/dom_robustness_test.go:144 TestDOMStreamRobustnessRegression` (real Chromium,
`requireChromium`, DOM-transport server on the local heavy fixture; a 2nd loopback origin substituted for the
`%SUBFRAME_BASE%` cross-origin "ad" frames — the faithful F-32 scenario).

Fixture `perf/domgate/corpus/reconnect-iframe-heavy.html`: heavy static top-level DOM (400 rows, so a reconnect
must re-sync a real non-blank snapshot) + 4 srcdoc same-origin + 4 cross-origin sub-frames. Verified by read
that the sub-frames genuinely load and receive the rrweb bootstrap (test corroboration below confirms 8/8
injected at runtime).

### The iframe-flood lock is NON-VACUOUS — PROVEN BY MUTATION

I temporarily neutralized the top-frame-only guard `internal/dom/bootstrap.go:37`
(`if (window.self !== window.top) return;` → made a no-op), ran REL-03 alone, then restored byte-exact.

- **Guard NEUTRALIZED** → test **FAILS** at BOTH assertions:
  ```
  --- FAIL: TestDOMStreamRobustnessRegression (8.40s)
    dom_robustness_test.go:186: F-32-iframe-flood regression: SnapshotEvents=396 over the window (want <=3)
    dom_robustness_test.go:213: F-32-iframe-flood regression: 8 sub-frame(s) are recording (guard removed?)
    dom_robustness_test.go:215: iframe-flood corroboration: 8 server iframes, 8 injected, 8 recording; SnapshotEvents=396
  ```
- **Guard RESTORED** (byte-exact; sha256 `a728f106…ccb53` re-verified, `git status` clean) → test **PASSES**:
  ```
  dom_robustness_test.go:215: iframe-flood corroboration: 8 server iframes, 8 injected, 0 recording; SnapshotEvents=1
  --- PASS: TestDOMStreamRobustnessRegression (6.45s)
  ```

Perfect symmetry — the guard is exactly the difference between **1 vs 396 snapshots** and **0 vs 8 recording
sub-frames**. All 8 sub-frames (incl. the 4 genuinely cross-origin) are reachable, injected, and NOT recording
with the guard in place: the low count is the GUARD holding, not an absence of sub-frames. The `<=3` bound
(`dom_robustness_test.go:185`) and the per-frame `recording != 0` check (`:212`) are both load-bearing.

### F-32-reconnect lock (`dom_robustness_test.go:225-245`) — PASS
3 client reload cycles; each asserts `snapshotsApplied >= 1` (no blank), `addEventErrors == 0` (no apply
spike), `len(mgr.List()) == 1` AND same `sess.ID` (no session/browser accumulation — shared Chromium reused,
reconnect within the 30 s `DisconnectGrace`). All green.

`bbc.com` correctly documented as a MANUAL smoke only (fixture header + CONTEXT); never an automated dependency.

---

## 3. REL-04 — heavy/churn graceful degradation — **PASS**

Test: `dom_robustness_test.go:359 TestDOMStormGracefulDegradation` (`storm.html`, 200-node/rAF uncapped storm,
bounded 3 s window). Real run:
```
dom_robustness_test.go:395: storm degradation: snapshotsApplied=1 mutationsApplied=182 addEventErrors=0 driftRecoveryRequests=0 heap=10000000B
--- PASS: TestDOMStormGracefulDegradation (5.64s)
```
Session stays ALIVE (`mirrorDocPresent`), `mgr.List()==1` (never torn down), the producer keeps forwarding
mutations (cap-16 drop-oldest control mailbox bounds delivery — no wedge), client heap ≈ 10 MB ≪ the 256 MiB
ceiling. Bar = graceful degradation (survival), not fidelity — met (no crash/wedge). The assertions defend the
right contract (survival + bounded resource, not pixel fidelity, correct for a pixel-fallback class).

---

## 4. REL-05 — bounded drift self-heal + tuned cadence — **PASS**

Test: `dom_robustness_test.go:279 TestDOMDriftRecoveryBounded` (real Chromium; `addEvent` monkeypatched to
throw = the rrweb #1414 desync signature). Real run:
```
dom_robustness_test.go:351: drift recovery: addEventErrors=15 driftRecoveryRequests=1 serverResnapshots=1
--- PASS: TestDOMDriftRecoveryBounded (3.01s)
```
**15 forced throws → 1 debounced client request → 1 bounded server re-snapshot** (not 15). End-to-end loop
verified: drift → `maybeRequestResnapshot` (debounced ≥1500 ms, capped ≤4/30 s) → `send{dom_resnapshot}` →
`readLoop` → `dom.Resync` → fresh `FullSnapshot`. Asserts `DR<=2` (`:332`) — the storm-preventing debounce is
locked — and server delta in `[1,4]` (`:345,:348`).

- **`-Infinity` sentinel fix (F-38-early-drift-debounce) PRESENT and load-bearing.** `web/dom-client.js:65`
  `var driftLastRequestAt = -Infinity;` and `:331` `resetDriftBudget` resets to `-Infinity`. The debounce
  `now - driftLastRequestAt < DRIFT_DEBOUNCE_MS` (`:346`) therefore always passes the FIRST drift
  (`now - (-Infinity) = Infinity`), so `dr=1` on a burst right after render — confirmed by the `DR>=1`
  assertion (`:328`) passing. Without the fix (init 0), a burst within the first 1500 ms of page life would be
  wrongly debounced to `dr=0` and this test would fail; the found+fixed defect is genuinely regression-locked.
- **`resetDriftBudget()` wired to `fullsnapshot-rebuilded`** (`web/dom-client.js:262`) — a clean rebuild heals
  the budget so a transient drift never permanently rate-limits.
- **No-producer safety** (`dom_robustness_test.go:252 TestDOMResnapshotControlNoProducer`, non-browser): a
  `dom_resnapshot` on a producer-less (fakeLaunch, nil-Page) session is a safe no-op and the read loop keeps
  processing (a later `select_transport` still applies). PASS.
- **Cadence tuning (D-38-6):** 5 s retained; the fnv64a content-hash dedup (`dom.go:186-193,309`) coalesces
  identical periodic re-snapshots (static fixture holds `SnapshotEvents==1`). No `config.go` change — confirmed.
- **drift=0 sustained on GO/HYBRID:** `addEventErrors==0` asserted on the static REL-03 page (`:218`) and
  observed under storm (`addEventErrors=0`).

---

## 5. INV-11 — ADDITIVE-ONLY + preserve-posture SUBSET re-verify — **PASS**

Both build legs + full suite re-run (§6). Per-invariant citation check — **every cited test EXISTS as a real
function and establishes the claimed invariant** (verified by definition + surrounding contract):

| Invariant | Cited test(s) — file:line | Establishes | Status |
|---|---|---|---|
| **Pixel ADDITIVE-ONLY** | `tile_integration_test.go:307 TestTileBrowserPixelCorrectVsWSBinary` (requireChromium, pixel-correct vs ws-binary) + transport-negotiation suite | tile pixel bytes unchanged vs ws-binary | **PASS** (both legs) |
| **INPUT-02** (incl. CLIP-05 selection) | `clipboard_dom_test.go:232 TestDOMClipboardCopyOutE2E`, `:377 TestDOMClipboardPasteInSharedModeInertE2E`; `dom_robustness_test.go` re-attaches `guardMirrorFocus` on rebuild | capture-phase native-nav suppression + inert selection-read | **PASS** |
| **ASSET-02** (SSRF/scheme/MIME/size, per-hop redirect, cross-user cache-leak) | `proxy_test.go:59/:100/:125` (allowed media / 415 active / 403 SSRF); `proxy_redirect_test.go:22/:61/:79/:98` (per-hop redirect re-check); `proxy_cache_test.go:27 TestProxyAssetCacheKeyCookieHash` + `proxy_cookie_browser_test.go:99 TestProxyCookieBrowserNoCrossUserLeakAndAmortize` (cross-user leak); `proxy_cache_test.go:126 TestProxyAssetSniffAndRestrict` | full /proxy egress boundary | **PASS** |
| **UI-02** (inert no-`allow-scripts` rebuild, LOAD-01 decompression, CLIP glue) | inert-rebuild via the clipboard/robustness E2E (reads inert text, no target JS runs); LOAD-01 `dom_load_test.go:38 TestDeflateRawRoundTrip`/`:70 TestBuildSnapshotFrameCompressesWhenNegotiated`/`:144 TestDeflateNegotiatedFlag` + `dom_deflate_test.go:43 TestCapsAdvertisesDomDeflate`/`:97 TestDomDeflateNegotiationFlag`; CLIP glue `TestDOMClipboardCopyOutE2E`/`:330 TestDOMClipboardPasteInProcessModeE2E` | sandboxed inert reconstruction + decompression + clipboard | **PASS** |

**INV-09 correctly noted DEFERRED (D6.0-1)** — `38-SUMMARY.md:115-117,129` + `REQUIREMENTS.md:172-173` +
`ROADMAP.md:566`. Not silently claimed done. This phase is the SUBSET re-verify only.

---

## 6. Authoritative re-runs (serial, both legs, `pgrep -fc chromium == 0` after each)

Pre-run baseline: `pgrep -fc chromium == 0`.

| Command | Result | Timing |
|---|---|---|
| `go test -race -p 1 -count=1 ./...` (cgo, FULL) | **all packages `ok`, EXIT 0** | server 136.483s, session 61.339s, tile 73.902s, dom 1.027s |
| `CGO_ENABLED=0 go test -p 1 -count=1 ./...` (nocgo, FULL) | **all packages `ok`, EXIT 0** | server 133.028s, session 57.872s, tile 5.267s |
| `go test -race -p 1 -run 'TestDOMStreamRobustness\|TestDOMResnapshot\|TestDOMDriftRecovery\|TestDOMStorm' ./internal/server/` | **4/4 PASS**, `ok 16.136s` | REL-03 6.45s, no-producer 0.00s, drift 3.01s, storm 5.64s |
| `node --check web/dom-client.js` / `web/client.js` | **both OK** | — |
| `go vet ./internal/... ./perf/...` | **clean (exit 0)** | — |
| `gofmt -l` (Phase-35..38 changed/new Go files) | **clean (empty)** | — |
| `anvil-cc debt query` | **`raw_debt=0 normalized=0`** | — |

Chromium reaped (`pkill -9 -f chromium`) and confirmed `== 0` after every browser run (mutation proof, targeted
group, cgo full, nocgo full). No parallel browser tests; all `-p 1` serial. Branch/`main` untouched; nothing
staged; benign strays (`ssbp`, `domgate`, `log/`, `rod-cli.yaml`, `rod/`) left untouched.

---

## 7. Adversarial test-quality assessment

- **REL-03 non-vacuity: STRONG.** The mutation proof (§2) demonstrates the lock bites (1→396 snapshots,
  0→8 recording). The per-frame corroboration (all 8 sub-frames injected + 0 recording) rules out the
  "passes because there are no sub-frames" failure mode. The reconnect assertions defend real contracts
  (no-blank, no accumulation, same session id).
- **REL-05 debounce: STRONG.** The test resets only the counters (not the debounce timestamp), so it genuinely
  relies on the `-Infinity` sentinel for the first request — locking F-38-early-drift-debounce.
- **REL-04: adequate.** Correctly asserts survival + bounded resource (not fidelity), the right bar for a
  pixel-fallback class.
- **OPEN QUESTION — cap-path (`≤4/30 s`) automated coverage gap (build-disclosed, `38-SUMMARY.md:121-124`).**
  `TestDOMDriftRecoveryBounded` drives a synchronous burst → the debounce coalesces to 1 request, so the
  rolling-window cap branch (`web/dom-client.js:354 if (driftReqTimestamps.length >= DRIFT_MAX_PER_WINDOW)
  return`) is never taken by an automated test (hitting it needs ≥5 requests spaced >1.5 s apart over >6 s,
  left to the manual `perf/domgate` probe to keep the suite fast). **QA assessment: ACCEPTABLE, NOT a blocker.**
  The storm-preventing property (debounce) IS locked; the cap is defense-in-depth on top (debounce alone already
  bounds to ~1 req/1.5 s); the cap logic is simple, `node --check`-clean, and unit-inspectable; the build
  disclosed it honestly. Recorded as INFO finding F-QA-38-1 with a cheap lock recommendation (a pure-JS/fast
  unit test of `maybeRequestResnapshot` driving spaced timestamps — no 6 s browser wait).

---

## 8. Gaps / findings (route to architect — QA fixes nothing)

See the typed `finding` records below. Both are INFO-level; neither blocks the v6.1 close.

- **F-QA-38-1** (info) — REL-05 rolling-window cap path lacks automated coverage (debounce-only). Recommend a
  fast unit test; not a blocker (debounce locked, cap is unit-obvious defense-in-depth).
- **F-QA-38-2** (info) — pre-existing, unrelated `gofmt` drift in two COMMITTED, Phase-38-untouched files
  (`internal/browser/dialogs_test.go`, `internal/session/clipboard_norm_test.go`). All Phase-35..38 changed/new
  Go files are gofmt-clean; `38-SUMMARY.md`'s "gofmt clean" claim is scoped-true for the changed set but the
  full `internal/` tree has these two drifted files. Route to architect for a separate hygiene cleanup.

---

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G-38-verify
  kind: verification_gate
  gates_subject: phase-38-stream-robustness-additive-reverify
  evaluator: qa
  verdict: pass
  status: accepted
  method:
    - "Blast-radius: git diff --numstat — websocket.go dom_resnapshot case = 58 insertions / 0 deletions, PURELY ADDITIVE; no pixel/FrameEnvelope/writePump/session-mailbox change; config.go M is prior-phase (35/36), D-38-6 honored (no resnapshot-cadence change)"
    - "REL-03 NON-VACUITY PROVEN BY MUTATION: neutralized bootstrap.go:37 top-frame-only guard -> TestDOMStreamRobustnessRegression FAILS (SnapshotEvents=396, 8/8 sub-frames recording); restored byte-exact (sha256 a728f106..ccb53 re-verified) -> PASS (SnapshotEvents=1, 8 injected, 0 recording); 3 reconnect cycles non-blank + mgr.List()==1 same sess.ID"
    - "REL-04: TestDOMStormGracefulDegradation PASS (session alive, cap-16 mailbox holds, heap~10MB<256MiB, no wedge)"
    - "REL-05: TestDOMDriftRecoveryBounded PASS (15 throws -> 1 debounced request -> 1 bounded server re-snapshot; -Infinity sentinel fix present + load-bearing); TestDOMResnapshotControlNoProducer PASS (safe no-op)"
    - "INV-11: FULL suite BOTH legs green (cgo go test -race -p 1 ./... + nocgo CGO_ENABLED=0 go test -p 1 ./..., all packages ok); pixel smoke + all INPUT-02/ASSET-02/UI-02/LOAD-01/CLIP cited tests EXIST + establish their invariant; INV-09 correctly deferred (D6.0-1); node --check + go vet clean; anvil-cc debt query raw_debt=0; pgrep -fc chromium==0 after every browser run"
  evidence_refs:
    - .planning/phases/38-stream-robustness-additive-reverify/38-VERIFICATION.md
    - internal/server/dom_robustness_test.go
    - internal/dom/bootstrap.go
    - internal/server/websocket.go
    - web/dom-client.js
  remediation_owner: architect
```

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F-QA-38-1
  subject_ref: web/dom-client.js maybeRequestResnapshot rolling-window cap (DRIFT_MAX_PER_WINDOW)
  finder: qa
  kind: test_coverage_gap
  severity: info
  statement: >
    The REL-05 bounded drift-recovery rolling-window cap (<=4 per 30s; web/dom-client.js:354) is never
    exercised by an automated test. TestDOMDriftRecoveryBounded drives a synchronous burst, which the debounce
    (>=1500ms) coalesces to exactly ONE request, so the cap branch is unreachable in-suite (hitting it needs
    >=5 requests spaced >1.5s apart over >6s, deferred to the manual perf/domgate probe to keep the suite fast).
    The storm-preventing property (debounce) IS locked; the cap is unit-obvious defense-in-depth on top.
  disposition: acknowledged
  recommendation: >
    Optional, cheap: a pure-JS/fast unit test of maybeRequestResnapshot that drives spaced timestamps (stub
    performance.now or seed driftReqTimestamps) to take the cap branch, without a 6s browser wait. Not a
    blocker for the v6.1 close.
  evidence_refs:
    - web/dom-client.js
    - internal/server/dom_robustness_test.go
    - .planning/phases/38-stream-robustness-additive-reverify/38-SUMMARY.md
```

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F-QA-38-2
  subject_ref: internal/browser/dialogs_test.go, internal/session/clipboard_norm_test.go (gofmt)
  finder: qa
  kind: hygiene
  severity: info
  statement: >
    `gofmt -l internal/` flags two COMMITTED files that Phase-38 (and all v6.1 uncommitted work) never touched:
    internal/browser/dialogs_test.go and internal/session/clipboard_norm_test.go. Every Phase-35..38 changed/new
    Go file is gofmt-clean and go vet is clean, so this is a pre-existing drift, NOT introduced by Phase 38.
    38-SUMMARY.md's "gofmt clean" claim is scoped-true for the changed set but not for the full internal/ tree.
  disposition: acknowledged
  recommendation: >
    Separate hygiene pass to gofmt the two drifted committed files (not part of the Phase-38 diff; do not fold
    into the v6.1 close artifact). Not a blocker.
  evidence_refs:
    - internal/browser/dialogs_test.go
    - internal/session/clipboard_norm_test.go
```

*Phase 38 independent QA verification — 2026-07-11. Verdict PASS (v6.1 milestone-close gate passes). No source/
test changed (the byte-exact-restored non-vacuity mutation of bootstrap.go:37 verified reverted). Findings route
to the architect. Left uncommitted — the co-driver drives commits.*
