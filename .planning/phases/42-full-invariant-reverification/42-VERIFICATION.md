---
author: qa
responsible: qa
emitted_at: 2026-07-11T10:55:00.000Z
phase: 42
artifact_kind: verification
milestone: v7.0
phase_type: verification
hard_bar: true
security_relevant: true
gates_milestone_close: false
status: complete
verdict: pass
parent_artifacts:
  - .planning/phases/42-full-invariant-reverification/42-CONTEXT.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
---

# Phase 42 — VERIFICATION (Full Invariant Re-verification & Leak Audit, INV-09) — the v7.0 verify GATE

**Independent QA gate.** Verdict re-derived from CODE REALITY + fresh authoritative re-runs of BOTH build legs
+ targeted `-v` proof-of-execution — NOT from any phase summary's prose. I built none of this. Branch
`anvil/phase-31-dom-transport-feasibility-gate`, HEAD `354f089`, all work UNCOMMITTED (co-driver drives
commits/merges). **No source or test edits** — QA is read-only on source; the sole writes are the three
Phase-42 artifacts. `/usr/bin/chromium` present → `requireChromium` does NOT skip; every DOM/Hybrid browser
E2E genuinely ran.

## VERDICT: **PASS — INV-09 GREEN**

Every v1–v6 safety invariant re-verifies against code with the DOM tier PRESENT + reachable; the six-trigger
leak matrix holds empirically INCLUDING every DOM-tier goroutine; SPEC §20 shows no regression under any
transport; INV-11 pixel byte-identity holds (no pixel-transport production file touched tree-wide except the
sanctioned `hijack.go` nil-guard + `main.go` CloseAll); **both build legs GREEN, 0 FAIL / 0 SKIP** (excluding
`[no test files]`), chromium reaped to 0 after every browser run. This **discharges
`O-v7.0-inv09-before-merge`** and unblocks the Phase-43 merge.

One NON-BLOCKING low-coverage observation is routed up (§7): the reaping property for the two net-new
Phase-39/40 Go concurrency additions is proven by structural convergence + empirical corroboration, but there
is no DOM-NAMED six-trigger reap test analogous to `TestVideoModeDetectorGoroutineReaped`. Per the phase
contract this is a coverage observation, **not a gap** — the reaping property empirically holds.

`inv09: green` · `both_legs: green` · `leak_matrix: clean` · `spec20: no-regression` · `inv11: held` ·
`pixel_smoke: pass`.

---

## 1. Authoritative re-runs (serial, both legs, `pgrep -fc chromium` reaped to 0 after each browser run)

Pre-run baseline `pgrep -fc chromium == 0`. Commands exactly per the hard bar — `-p 1` NEVER dropped,
`-count=1` to defeat the test cache.

### Leg 1 — cgo `-race`: `go test -race -p 1 -count=1 ./...` → **EXIT 0, 19 packages `ok`, 13 no-test**, chromium after == 0
```
internal/browser 17.648s   internal/codec 1.015s     internal/config 1.024s
internal/dom 1.040s        internal/input 4.760s     internal/metrics 1.051s
internal/persistence 8.238s internal/security 1.016s internal/server 188.968s
internal/session 64.175s   internal/stream 9.999s    internal/tile 75.891s
internal/vp8 1.017s        internal/webrtc 7.406s    perf 9.553s   (+ perf/cmd/* ok)
```
### Leg 2 — nocgo: `CGO_ENABLED=0 go test -p 1 -count=1 ./...` → **EXIT 0, all packages `ok`**, chromium after == 0
```
internal/browser 16.550s   internal/dom 0.031s       internal/input 3.729s
internal/persistence 6.568s internal/server 178.291s internal/session 60.747s
internal/stream 4.762s     internal/tile 5.072s      perf 8.567s   (+ others ok; vp8/webrtc cgo-gated)
```
`internal/server` at **189.0 s (cgo) / 178.3 s (nocgo)** is the full DOM/Hybrid browser E2E suite genuinely
running (a `requireChromium`-skipped run finishes in seconds). Both leg logs scanned: **0 `FAIL`, 0 `SKIP`**.

### Targeted `-v` — PROOF the decisive tests RAN (not skipped); chromium reaped to 0 after each
**Session package** (`-race -p 1`): all PASS —
```
TestAllTriggersReleaseWebRTC (6/6 triggers)   TestConcurrentTriggerReleasesWebRTCOnce
TestAllTriggersReleaseCopyHook (6/6 triggers) TestConcurrentTriggerReleasesCopyHookOnce
TestTileSessionChromiumReclamation 5.16s      TestCloseAllReapsProcessSessionsBrowser 2.55s
TestInvariantReverifySSRFFUnderSaveRestore (shared 2.44s / process 2.60s)
TestInvariantReverifyDownloadDirIsolation (shared 1.32s / process 2.52s)
TestInvariantReverifyWSPersistenceON 1.39s    TestInvariantReverifyTile{SingleWriterMailbox,FullFrameReadLimit,WebRTCHandoffPreservesWSFallback}
TestSpec20RegressionMVP (off 3.58s / on 3.66s) TestSpec20RegressionTileTransport (off 3.61s / on 3.59s) TestSpec20RegressionProcessMode (off 1.25s / on 1.27s)
```
**Server package** (`-race -p 1`): all PASS —
```
TestVideoModeDetectorGoroutineReaped 0.00s    TestRunHybridSwapTeardownOrder 0.00s
TestHybridFallbackToPixelE2E (canvas 4.67s / video 5.16s / closed-shadow 5.10s)
TestHybridFallbackNoFalsePositiveE2E 8.28s    TestDOMSnapshotOverCapFallsBackToPixel 12.68s
TestDOMDecompressionBombBounded 4.48s         TestDOMIMECompositionRoundTrip 2.65s
TestDOMReconstructionCSPPresent / CSPAbsentForPixelTransports
TestDOMReconstructionSanitizationE2E 5.64s (dom_security_test.go:200: clientHits=0 proxyHits=4 serverHits=6)
TestDOMStreamRobustnessRegression 6.39s       TestDOMResnapshotControlNoProducer 0.00s
TestDOMDriftRecoveryBounded 3.10s             TestDOMStormGracefulDegradation 5.71s
TestTileBrowserPixelCorrectVsWSBinary 1.85s (pixel smoke, INV-11)
```
`gofmt -l` on all changed/new Go files = **empty (clean)**; `go vet ./internal/... ./cmd/... ./perf/...` =
**exit 0**.

---

## 2. Per-invariant verdict table (invariant → mapped test(s), against CODE, DOM tier PRESENT)

| # | Invariant | Mapped test(s) — file / package | Verdict |
|---|---|---|---|
| 1 | **Single-writer WS + `SetReadLimit(1<<20)`** | `internal/server` full suite under `-race` (binary_transport / transport_negotiation / websocket writePump). A second writer → data race; leg-1 `-race` clean = no writer race. `session TestInvariantReverifyWSPersistenceON` (store-set mailbox intact). | **PASS** (both legs) |
| 2 | **SSRF (scheme + private-IP; `/proxy` + per-hop redirect)** | `internal/security` SEC-01; `internal/server` proxy_test (allowed/415/403 SSRF) + proxy_redirect_test (per-hop re-check) — in the green `server` package; `session TestInvariantReverifySSRFFUnderSaveRestore` (shared+process, survives save/restore). | **PASS** |
| 3 | **Download quarantine (never auto-forward; per-context; no cross-session route)** | `browser TestDownloadRouterRoutesByFrameNoCrossSessionLeak`; `session TestInvariantReverifyDownloadDirIsolation` (shared+process, distinct dirs). | **PASS** |
| 4 | **Session isolation + cross-session leak** | `browser` clipboard_isolation (single-buffer gate) + downloads_shared (no cross-session event); `persistence` adversarial (forged-token can't read another token's state); download-dir isolation (both modes). | **PASS** |
| 5 | **UI-01 (no remote HTML in client TOP DOM)** | DOM mirror is a sandboxed `about:blank` iframe (`dom-client.js:250-255`); the fallback affordance renders via `el.textContent` (39/41 E2E); `session Spec20RegressionMVP` client-side markers. | **PASS** |
| 6 | **UI-02 (no client-side target JS executes)** | `server TestDOMReconstructionSanitizationE2E` — `window.__evil` UNSET in BOTH the mirror-iframe realm AND the top client realm; no-`allow-scripts` sandbox; `onerror`/`javascript:` absent in mirror. | **PASS** |
| 7 | **Persistence (AES-256-GCM, restore-token scoping, fail-closed, DB-handle release)** | `persistence` sqlite_test (no plaintext leak) + adversarial_test (hash-PK, forged-token) + db_handle_test (`TestDBHandleNoLeakOnClose`); `session` persistence-ON invariant reverify. | **PASS** |
| 8 | **Clipboard (process-isolation gating; inert under shared)** | `browser` clipboard_isolation (CLIP-04 single-buffer gate); `server` clipboard_dom copy-out / paste-in E2E (gated on caps.dom). All in green packages. | **PASS** |
| 9 | **INV-11 ADDITIVE-ONLY pixel byte-identity** | `server TestTileBrowserPixelCorrectVsWSBinary` PASS both legs (1.85s cgo) + git blast-radius §6 (no pixel-transport prod file touched). | **PASS** (both legs) |
| L | **Six-trigger leak matrix incl. every DOM-tier goroutine** | §3 — `session AllTriggersRelease{WebRTC,CopyHook}` (6/6 triggers, exactly-once), `server VideoModeDetectorGoroutineReaped`, DOM swap E2E (`HasLiveProducer==false`), `TileSessionChromiumReclamation`, `CloseAllReapsProcessSessionsBrowser`, `db_handle`. | **PASS** (+ §7 obs) |
| S | **SPEC §20 no regression (any transport)** | §5 — `session Spec20Regression{MVP, TileTransport, ProcessMode}` persistence off+on; DOM opt-in + hybrid-fallback E2E green. | **PASS** |

No GAP rows. Every invariant maps to a passing, non-vacuous, CODE-tied test that ran (not skipped) on this host.

---

## 3. Six-trigger leak matrix — with the DOM tier exercised (per trigger, incl. DOM-tier goroutines)

**Convergence fact (traced against code, not prose):** every one of the six teardown triggers converges on
`Manager.Close` (`manager.go:406`), whose ordered teardown is `s.cancel()` (422) → `s.StopWebRTC()` (431) →
`s.stopStream()` (436) → `s.stopDownloads()` (441) → `s.stopCopyHook()` (448) → `captureOnClose` (455) →
`launched.Stop()` (460). `s.cancel()` cancels `sess.Context()`; `s.stopStream()` invokes the func registered
by `SetStreamStop` — which for a DOM session **is the DOM producer stop**.

| Trigger | goroutines → baseline | Chromium proc | DB handle | DOM-tier goroutines reaped |
|---|---|---|---|---|
| **idle-timeout** | `AllTriggersReleaseWebRTC/idle-timeout` PASS + `…CopyHook/idle-timeout` PASS | Reclamation† | db_handle‡ | producer stop via `stopStream`; detector via `cancel` (child-ctx) |
| **absolute-timeout** | `…/absolute-timeout` PASS (both) | Reclamation† | db_handle‡ | same convergence |
| **disconnect-grace-expiry** | `…/disconnect-grace-expiry` PASS (both) | Reclamation† | db_handle‡ | same convergence |
| **client-disconnect-immediate** | `…/client-disconnect-immediate` PASS (both) | Reclamation† | db_handle‡ | same convergence |
| **explicit-close** | `…/explicit-close` PASS (both) | Reclamation† | db_handle‡ | same convergence |
| **crash** | `…/crash` PASS (both) | Reclamation† | db_handle‡ | producer stop best-effort (page gone) → **browser kill is the backstop**; detector via `cancel` |

† `session TestTileSessionChromiumReclamation` (real browser, N create/close → pid dead + no procs under root) +
`TestCloseAllReapsProcessSessionsBrowser` (2 `--isolation process` pids dead, `countProcsUnder==0`). The DOM
tier uses the SAME `Manager`/`browser` launch+kill lifecycle — Chromium reclamation is transport-independent.
‡ `persistence TestDBHandleNoLeakOnClose` — Close (the one convergence point for every trigger) releases every
DB connection; file reopenable. Transport-independent.

`TestConcurrentTriggerReleases{WebRTC,CopyHook}Once` additionally prove the exactly-once release under a genuine
`-race` on the convergence point (many triggers hammering `Close` on one session).

### DOM-tier goroutine reaping (the five named additions) — each reaped on all six triggers

1. **rrweb injection** (`page.EvalOnNewDocument`, `dom.go:256`) → producer stop calls `removeScript()`
   (`dom.go:278`), invoked by `stopStream` in `Close`. Crash: page gone → best-effort eval errors ignored, the
   `launched.Stop()` browser kill reaps it. **Reaped.**
2. **`bindingCalled` pump** (`page.Expose("__ggDomEmit")`, `dom.go:244`) → producer stop calls `unbind()`
   (`dom.go:279`). Identical to the v5.0 COPY-01 copy-hook `bindingCalled` pump, whose per-trigger release is
   directly proven by `TestAllTriggersReleaseCopyHook` (6/6). Browser kill backstops the crash path. **Reaped.**
3. **resnapshot ticker** (in-page rrweb `checkoutEveryNms`, `dom.go:255`) → JS-side; producer stop runs
   `window.__ggDomRecStop()` + `removeScript()`; browser kill backstops. Not a Go goroutine. **Reaped.**
4. **Phase-39 hybrid detector `runHybridDetector`** (`go`, `hybrid_fallback.go:204`) → bound to `ctx`, which is
   `context.WithCancel(sess.Context())` (`websocket.go:116`). `Close → s.cancel()` cancels `sess.Context()` →
   `detectCtx.Done()` → the loop returns → `defer cancel()` reaps its nested
   `page.Context(detectCtx).EachEvent` goroutine. **Structurally identical to the video-mode detector**, whose
   reap is unit-proven (`TestVideoModeDetectorGoroutineReaped`: 25 start/cancel cycles → `NumGoroutine` baseline
   + no `videoModeDriver).run` stack frame). **Reaped.**
5. **Phase-40 resnapshot limiter** (`newResnapshotLimiter`, `websocket.go:501-509`) → a lock-free token-bucket
   LOCAL, **not a goroutine** (Phase-40 verify: no sleep/lock/channel); GC'd when `readLoop` returns on ctx
   cancel. **Nothing to reap.**

**Empirical corroboration that the DOM producer + detector actually tear down (not just structurally):**
`TestHybridFallbackToPixelE2E` (canvas/video/closed-shadow) asserts, after the mid-session swap,
`dom.HasLiveProducer(sid)==false` (producer's binding/script/ticker torn down) + the server page's
`window.__ggDomRecording !== true` (in-page recorder stopped) + the SAME session survives (`mgr.List()==1`, no
reconnect); `TestDOMSnapshotOverCapFallsBackToPixel` asserts the same on the DOS-01 over-cap teardown;
`TestRunHybridSwapTeardownOrder` proves the composed teardown does not DROP the DOM producer stop (F2:
`outgoingStops==2`); `TestDOMStreamRobustnessRegression` (3 reconnect cycles) asserts `mgr.List()==1` + same
`sess.ID` (no session/browser accumulation). The full-suite `-race` legs are green with no goroutine-leak /
data-race failure.

**Leak matrix result: CLEAN.** Goroutine, Chromium-process, and DB-handle counts return to baseline on all six
triggers; every DOM-tier goroutine is reaped by the same `Manager.Close` convergence every prior milestone's
leak matrix closed on (v2/v3/v4/v5), corroborated empirically.

---

## 4. Non-vacuity spot-checks (would the test FAIL if the invariant were violated?)

- **`TestAllTriggersReleaseWebRTC` / `…CopyHook`** — each of the 6 triggers asserts the attached stop fires
  EXACTLY once via `Close`; a path that skipped or double-invoked it fails the named trigger. Discriminating.
- **`TestVideoModeDetectorGoroutineReaped`** — polls `NumGoroutine` to baseline over 25 cycles AND scans the
  full stack for a surviving `videoModeDriver).run` frame; a leaked detector fails both. The `runHybridDetector`
  reap rides the identical child-ctx mechanism.
- **`TestRunHybridSwapTeardownOrder`** — asserts the composed teardown yields `outgoingStops==2`; dropping the
  DOM producer stop (the F2 single-slot leak) leaves it at 1 and fails.
- **`TestDOMReconstructionSanitizationE2E`** — `<object data>` is unrewritten by design, so CSP `object-src
  'none'` is its sole boundary → weakening the CSP → `clientHits ≥ 1` → FAIL. Not a tautology (`clientHits=0`).
- **`TestTileBrowserPixelCorrectVsWSBinary`** — byte-compares tile vs ws-binary pixels; any pixel-path drift fails.
- **`TestSpec20RegressionTileTransport`** — anchors the shipped default is `ws-binary` (fails if it drifts) then
  re-runs the 11-criterion gate.

No vacuous assertions found in the load-bearing set.

---

## 5. SPEC §20 — no regression under any transport — **PASS**

`session TestSpec20RegressionMVP` (persistence off 3.58s / on 3.66s), `TestSpec20RegressionProcessMode`
(off 1.25s / on 1.27s), `TestSpec20RegressionTileTransport` (off 3.61s / on 3.59s) all PASS — the 11 MVP
acceptance criteria hold under the default (ws-binary), tile, and both isolation modes, persistence off AND on.
The DOM opt-in + hybrid-fallback path is exercised green by `TestHybridFallbackToPixelE2E` /
`…NoFalsePositiveE2E` (a GO page stays DOM; a NO-GO page transparently falls back to pixel and pixel frames
flow — `window.__ggMetrics.length >= 1`), so no transport (pixel default / DOM opt-in / hybrid fallback)
regresses the MVP acceptance. `spec20: no-regression`.

---

## 6. INV-11 / ADDITIVE-ONLY — pixel byte-identity — **PASS (both legs)**

- **No pixel-transport production file changed — across the ENTIRE uncommitted tree.**
  `git status --porcelain | grep -E 'internal/(stream|tile|metrics|webrtc|vp8)/|video_mode\.go|internal/session/session\.go'`
  → **NONE**. `internal/session/session.go` (owner of `FrameEnvelope`/`SendFrameEnvelope`) is untouched. The only
  `websocket.go` `+` lines mentioning `FrameEnvelope`/`writePump` are an INV-11 **comment**, not code.
- **Sanctioned pixel-ADJACENT edits (verified minimal):** `internal/browser/hijack.go` — the F-39 nil-guard
  (`reqURL := ""; if u != nil { reqURL = u.String() }` → behavior-identical on the non-nil path; changes only
  the previously-panicking nil path — a cross-transport DoS fix); `cmd/ssbp/main.go` — the FIX-01 `mgr.CloseAll()`
  before `mgr.Shutdown()` (CLI shutdown, alters no pixel-transport bytes). Both match the assignment's
  sanctioned-exception list.
- **All other changed prod files are DOM-tier / asset-proxy / config / harness:** `config.go` (DOM knobs),
  `dom.go`, `server/{http,proxy,proxy_metrics,websocket}.go` (DOM branch, additive), `session/manager.go` (adds
  `CloseAll`; `session.go` untouched), `perf/domgate/*`; new: `detect.go`, `asset_cache.go`,
  `dom_resnapshot_limiter.go`, `hybrid_fallback.go`, `proxy_client.go`, `proxy_cookies.go`.
- **Pixel smoke `TestTileBrowserPixelCorrectVsWSBinary` PASS both legs** (1.85s cgo; nocgo full-suite `tile ok`).
  `inv11: held`, `pixel_smoke: pass`.

---

## 7. Coverage observation routed UP (NON-BLOCKING — does NOT gate)

**F-QA-42-1 (low, coverage observation, not a gap).** The two net-new Phase-39/40 concurrency additions have no
DOM-NAMED entry in the six-trigger reap coverage:
- `runHybridDetector` has no dedicated reap test analogous to `TestVideoModeDetectorGoroutineReaped` (no
  `NumGoroutine`-baseline + stack-frame-scan for a surviving `runHybridDetector` frame).
- The DOM producer stop is not a NAMED row in `session/leak_matrix_test.go triggerCases` (which names WebRTC +
  copy-hook).

Per the Phase-42 contract this is a **coverage observation, NOT a gap**, because the reaping PROPERTY empirically
holds: (a) `runHybridDetector`'s ctx is a child of `sess.Context()` — structurally identical to the video-mode
detector whose reap IS unit-proven; (b) the DOM producer stop uses the exact `SetStreamStop` seam whose
per-trigger invocation is proven by `TestAllTriggersReleaseWebRTC/CopyHook`, and its `bindingCalled` pump is the
same primitive as the copy-hook pump; (c) the swap-teardown E2Es prove `HasLiveProducer==false` +
`__ggDomRecording` stopped; (d) reconnect E2E proves no session/browser accumulation; (e) both `-race` legs are
green with no goroutine-leak/data-race failure. The Phase-40 limiter is not a goroutine.

**Recommendation (optional, cheap, non-blocking):** a `TestHybridDetectorGoroutineReaped` mirroring
`TestVideoModeDetectorGoroutineReaped` (start/cancel `startHybridDetector` N times, assert `NumGoroutine`
baseline + no `runHybridDetector` stack frame) would NAME the property and regression-lock it. Also carried
forward from Phase 41: the non-blocking recommendation to commit a CSP-off `clientHits≥1` baseline toggle. QA
adds neither test (read-only on source) — routed to the architect.

---

## 8. Gate record

```yaml
gate_result:
  record_author: qa
  accountable_owner: architect
  id: G-42-verify
  kind: verification_gate
  gates_subject: phase-42-full-invariant-reverification
  property: INV-09
  evaluator: qa
  verdict: passed
  status: accepted
  discharges: O-v7.0-inv09-before-merge
  method:
    - "Both legs re-run from repo root, serial, pgrep -fc chromium reaped to 0 after each browser run: go test -race -p 1 -count=1 ./... (cgo) -> 19 pkgs ok / 13 no-test EXIT 0 (server 189.0s incl. full DOM/Hybrid browser E2E, session 64.2s, tile 75.9s, browser 17.6s, dom 1.0s); CGO_ENABLED=0 go test -p 1 -count=1 ./... (nocgo) -> all ok EXIT 0 (server 178.3s, session 60.7s). Both logs 0 FAIL / 0 SKIP. gofmt -l clean on changed/new; go vet exit 0."
    - "Per-invariant table (against code, DOM tier PRESENT): single-writer WS (-race clean, no writer race) PASS; SSRF incl /proxy+per-hop (security + proxy_redirect + TestInvariantReverifySSRFFUnderSaveRestore both modes save/restore) PASS; download quarantine (DownloadRouterNoCrossSessionLeak + DownloadDirIsolation both modes) PASS; session isolation+cross-session leak (clipboard_isolation + downloads_shared + persistence forged-token scoping) PASS; UI-01 (sandboxed mirror + textContent affordance) PASS; UI-02 (SanitizationE2E window.__evil unset both realms, no allow-scripts) PASS; persistence (sqlite/adversarial/db_handle + persistence-ON reverify) PASS; clipboard (CLIP-04 gate + clipboard_dom E2E) PASS; INV-11 pixel byte-identity (TileBrowserPixelCorrectVsWSBinary both legs + git blast-radius) PASS."
    - "Six-trigger leak matrix CLEAN with DOM exercised: all six triggers converge on Manager.Close (cancel->StopWebRTC->stopStream->stopDownloads->stopCopyHook->launched.Stop). AllTriggersReleaseWebRTC + AllTriggersReleaseCopyHook 6/6 exactly-once; ConcurrentTriggerReleases*Once -race. DOM-tier goroutines reaped: rrweb injection (removeScript) + bindingCalled pump (unbind, same primitive as the proven copy-hook pump) + in-page resnapshot ticker (__ggDomRecStop) via stopStream; runHybridDetector (ctx=child of sess.Context()) via cancel, structurally identical to the unit-proven TestVideoModeDetectorGoroutineReaped; Phase-40 limiter is a lock-free local (not a goroutine). Empirical: HybridFallbackToPixelE2E HasLiveProducer==false + __ggDomRecording stopped; RunHybridSwapTeardownOrder outgoingStops==2 (F2 not dropped); DOMStreamRobustnessRegression mgr.List()==1 no accumulation; Chromium reclamation (TileSessionChromiumReclamation + CloseAllReapsProcessSessionsBrowser) + DB handle (TestDBHandleNoLeakOnClose)."
    - "SPEC §20 no regression: Spec20Regression{MVP,TileTransport,ProcessMode} persistence off+on all PASS; default stays ws-binary (anchored); DOM opt-in + hybrid fallback E2E green (GO stays DOM, NO-GO falls back to pixel + pixel frames flow). spec20: no-regression."
    - "INV-11 held byte-for-byte: NO pixel-transport prod file touched tree-wide (stream/tile/metrics/webrtc/vp8/video_mode.go/session.go all absent); FrameEnvelope/writePump mentions are comments only; sanctioned exceptions verified minimal (hijack.go nil-guard behavior-identical on non-nil path; main.go CloseAll). Pixel smoke PASS both legs."
    - "NON-BLOCKING coverage observation F-QA-42-1 routed up: no DOM-NAMED six-trigger reap test for runHybridDetector / the DOM producer (reaping property holds structurally + empirically, so a coverage observation not a gap); optional cheap TestHybridDetectorGoroutineReaped recommended. QA fixed nothing (read-only on source)."
  evidence_refs:
    - .planning/phases/42-full-invariant-reverification/42-VERIFICATION.md
    - .planning/phases/42-full-invariant-reverification/42-CONTEXT.md
    - internal/session/leak_matrix_test.go
    - internal/session/leak_matrix_clipboard_test.go
    - internal/session/invariant_reverify_test.go
    - internal/session/spec20_regression_test.go
    - internal/server/video_mode_reap_test.go
    - internal/server/hybrid_fallback.go
    - internal/server/hybrid_fallback_e2e_test.go
    - internal/server/dom_security_test.go
    - internal/dom/dom.go
    - internal/session/manager.go
    - internal/server/websocket.go
  remediation_owner: architect
```

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F-QA-42-1
  subject_ref: internal/server/hybrid_fallback.go runHybridDetector + the DOM producer stop (SetStreamStop) — six-trigger reap coverage naming
  finder: qa
  kind: test_coverage_gap
  severity: low
  statement: >
    The two net-new Phase-39/40 Go concurrency additions have no DOM-NAMED entry in the six-trigger reap
    coverage: runHybridDetector has no dedicated reap test analogous to TestVideoModeDetectorGoroutineReaped
    (NumGoroutine baseline + stack-frame scan), and the DOM producer stop is not a named row in
    leak_matrix_test.go triggerCases. The reaping PROPERTY holds: runHybridDetector's ctx is a child of
    sess.Context() (identical to the unit-proven video-mode detector); the DOM producer stop rides the
    SetStreamStop seam proven per-trigger by TestAllTriggersReleaseWebRTC/CopyHook and its bindingCalled pump
    is the same primitive as the proven copy-hook pump; the swap-teardown E2Es prove HasLiveProducer==false +
    __ggDomRecording stopped; reconnect E2E proves no accumulation; both -race legs are green. Hence a
    coverage OBSERVATION, not a gap.
  disposition: acknowledged
  recommendation: >
    Optional, cheap, non-blocking: add TestHybridDetectorGoroutineReaped mirroring
    TestVideoModeDetectorGoroutineReaped (start/cancel startHybridDetector N times; assert NumGoroutine
    baseline + no runHybridDetector stack frame) to NAME + regression-lock the property. Plus the carried
    Phase-41 recommendation (commit a CSP-off clientHits>=1 baseline toggle). Does NOT block the Phase-43 merge.
  evidence_refs:
    - internal/server/hybrid_fallback.go
    - internal/server/video_mode_reap_test.go
    - internal/server/hybrid_fallback_e2e_test.go
    - internal/session/leak_matrix_test.go
```

*Independent QA verification — Phase 42-full-invariant-reverification (the v7.0 INV-09 verify GATE). Authored
2026-07-11 by qa. Verdict PASS — INV-09 GREEN: all v1–v6 invariants re-verified with the DOM tier present, the
six-trigger × DOM-goroutine leak matrix CLEAN, SPEC §20 no regression, INV-11 held, both legs green. Discharges
O-v7.0-inv09-before-merge → the Phase-43 merge is unblocked. One non-blocking coverage observation (F-QA-42-1)
routed to the architect; QA fixed nothing (read-only on source). Left UNCOMMITTED — the co-driver drives
commits/merges.*
