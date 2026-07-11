---
author: qa
responsible: qa
emitted_at: 2026-07-11T08:20:00.000Z
phase: 40
artifact_kind: verification
milestone: v7.0
phase_type: implementation
hard_bar: true
security_relevant: true
gates_milestone_close: false
status: complete
verdict: pass
parent_artifacts:
  - .planning/phases/40-dos-hardening-latent-fixes/40-CONTEXT.md
  - .planning/phases/40-dos-hardening-latent-fixes/40-PLAN.md
  - .planning/phases/40-dos-hardening-latent-fixes/40-SUMMARY.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
---

# Phase 40 — VERIFICATION (DoS Hardening & Latent Fixes)

**Independent QA gate.** Verdict re-derived from CODE REALITY + fresh authoritative re-runs of BOTH build legs,
NOT from the build span's self-report. Branch `anvil/phase-31-dom-transport-feasibility-gate`, HEAD `354f089`,
all work UNCOMMITTED (co-driver drives commits). No source/test edits made — QA is read-only on source; the sole
write is this file. Every Phase-40-attributable production/test file was read and every claimed test was re-run
to a real (non-skipped) PASS on this Chromium-equipped host.

## VERDICT: **PASS**

DOS-01, DOS-02, FIX-01, FIX-02 are all MET and re-verified against code; FIX-03 is a sound, defensible typed
REJECT decision; INV-11 (ADDITIVE-ONLY) holds byte-for-byte on the pixel transport; both build legs are GREEN
including the full ~178 s server browser E2E suite. The SUMMARY's core claims (all packages `ok` both legs, the
8 MiB two-tier cap, the non-blocking limiter, the FIX-01 process reap, the IME round-trip, the pixel-smoke pass)
all CONFIRM against code and against re-run. No overclaims, no gaps. `both_legs: green`, `pixel_smoke: pass`.

---

## 1. Authoritative re-runs (serial, both legs, `pgrep -fc chromium == 0` before + after each browser run)

Pre-run baseline `pgrep -fc chromium == 0`; reaped (`pkill -9 -f chromium`) + re-confirmed `== 0` after every
browser run (cgo full, nocgo full, three targeted groups).

| Command | Result | Key timing |
|---|---|---|
| `go test -race -p 1 -count=1 ./...` (cgo, FULL) | **all packages `ok`, EXIT 0** | server **178.400s**, tile 76.217s, session 64.410s, browser 17.571s, stream 10.038s, dom 1.068s |
| `CGO_ENABLED=0 go test -p 1 -count=1 ./...` (nocgo, FULL) | **all packages `ok`, EXIT 0** | server **173.054s**, session 60.735s, browser 16.572s, persistence 6.567s, tile 5.331s |
| `go test -race/-p1 -run '^TestTileBrowserPixelCorrectVsWSBinary$' ./internal/server/` (both legs) | **PASS both legs** | cgo 1.84s / nocgo 1.46s |
| `-v -run` DOS-01/02 group `./internal/dom/` + `./internal/server/` | **all PASS, ran (not skipped)** | over-cap-fallback E2E 9.59s, bomb E2E 4.40s, IME E2E 2.62s, limiter units <0.01s |
| `-v -run` FIX-01 `./internal/session/` + config `./internal/config/` | **all PASS** | process-reap browser 2.53s, CloseAll unit 0.00s, config fail-loud 0.00s |
| `gofmt -l` (all 20 touched Go files) | **clean (empty)** | — |
| `go vet ./...` | **clean (exit 0)** | — |
| `node --check web/dom-client.js` / `web/client.js` | **both OK** | — |

The `internal/server` package ran **178.4 s (cgo) / 173.1 s (nocgo)** — CONFIRMS the SUMMARY's "server 180.1 s /
174.0 s incl. the full browser E2E suite" claim (within run-to-run noise; the browser E2E genuinely executed — a
`requireChromium`-skipped run finishes in seconds). Targeted `-v` runs PROVE the Phase-40 browser E2Es did NOT
skip: `TestDOMSnapshotOverCapFallsBackToPixel (9.59s)`, `TestDOMDecompressionBombBounded (4.40s)`,
`TestDOMIMECompositionRoundTrip (2.62s)`, `TestCloseAllReapsProcessSessionsBrowser (2.53s)` — all real
multi-second durations, all PASS.

---

## 2. DOS-01 — two-tier 8 MiB decompression cap, over-cap → pixel fallback — **PASS**

Code: `internal/dom/dom.go` (server cap), `internal/dom/detect.go` (`NoGoSnapshotTooLarge`),
`internal/server/hybrid_fallback.go` (detector union), `web/dom-client.js` (client inflate bound).

- **Concrete CONSTANT cap on BOTH tiers, in sync.** `internal/dom.domSnapshotMaxBytes = 8 << 20` (dom.go:351)
  AND `web/dom-client.js DOM_SNAPSHOT_MAX_BYTES = 8 * 1024 * 1024` (dom-client.js:388). 8 MiB ≥ the measured
  Wikipedia 3.6 MB baseline + margin. A constant (not a knob) — matches D-40-1 and eliminates the server/client
  divergence footgun.
- **Server bounds the UNCOMPRESSED payload BEFORE deflate/send.** In the producer `forward` closure
  (dom.go:174-200): `payload, _ := json.Marshal(group)`, then `if snapshotOverCap(payload)` (pure predicate
  `len(payload) > domSnapshotMaxBytes`, dom.go:356) → raise the per-session flag (`overCapFlag(sid).Store(true)`),
  bump `Stats.SnapshotsOverCap`, debug-log, and `continue` (DROP — never deflated, never shipped; the REL-01
  dedup hash is NOT advanced; the marshaled bytes fall out of scope). The bound is on the build, before any
  compression, so it protects the server heap AND prevents shipping an amplifiable payload.
- **Over-cap → Phase-39 pixel fallback (reuse, not a new path).** `runHybridDetector` (hybrid_fallback.go:243-247)
  checks `dom.SnapshotOverCap(sess.ID)` at the TOP of each tick, BEFORE the heavy CDP `ClassifyNoGo`; if set →
  `reason = dom.NoGoSnapshotTooLarge`, `gate.observe(now, true)`, `continue`. An over-cap page thus routes
  through the SAME `contentGate` dwell/latch → `swapDomToPixel` as the Phase-39 NO-GO classes (one F2-safe swap
  path) — NOT a bare error/OOM. Per-session flag plumbing (`domSnapshotOverCap sync.Map` /
  `SnapshotOverCap`/`ForgetSnapshotOverCap`) mirrors `domDeflateNegotiated`; deleted by the producer `stop`
  (dom.go:274).
- **Client inflate bound (defense-in-depth).** `inflateRaw` (dom-client.js:399-421) pulls the
  `DecompressionStream('deflate-raw')` reader chunk-by-chunk, accumulates `total`, and the instant
  `total > DOM_SNAPSHOT_MAX_BYTES` bumps `stats.snapshotOverCapAborts`, `reader.cancel()`s, and throws
  `gg-inflate-over-cap` → `applySnapshot`'s `.catch` (`snapshotDecodeErrors`). At most ~cap + one chunk buffered.
  This replaced the unbounded `new Response(stream).arrayBuffer()`.

### Non-vacuity — STRONG
- **`TestSnapshotOverCapBoundary`** (dom.go unit, both legs, PASS): `snapshotOverCap(3.6 MB)==false` (Wikipedia
  passes), `just-under-cap==false`, `just-over-cap==true`, `bomb-64MB==true`, PLUS a hard guard
  `if domSnapshotMaxBytes < 3_600_000 { t.Fatalf }` — a future cap that would false-reject Wikipedia FAILS the
  test. This is exactly the falsifiable "Wikipedia passes / bomb rejected" boundary.
- **`TestSnapshotOverCapFlag`** (PASS): flag default-false / set / read / **per-session isolation** / forget.
- **`TestDOMSnapshotOverCapFallsBackToPixel`** (browser E2E, ran 9.59s, PASS): a self-contained ~13.5 MiB-text
  fixture is DROPPED by the producer; the session degrades to pixel — asserts `dom.FellBackToPixel==true`,
  `!dom.HasLiveProducer` (producer torn down, no leak), and the client received `__ggFallback` = {switched:true,
  to:"ws-binary", reason:"snapshot-too-large"}. Falsifiable: without the cap+union the session would stay DOM and
  every assertion fails.
- **`TestDOMDecompressionBombBounded`** (browser E2E, ran 4.40s, PASS): builds a REAL 64 MiB-inflating deflate-raw
  bomb via a streaming `CompressionStream` (compressed body ~65 KB, so the test's own memory stays tiny), feeds it
  through `applySnapshot(bomb, {enc:"deflate-raw"})`, and asserts `snapshotOverCapAborts` incremented AND
  `snapshotsApplied` UNCHANGED (aborted, not applied). Then the falsifiability floor: a 2 MiB sub-cap payload does
  NOT trip the abort. The comment names the exact regression it kills (reverting to `new Response(...).arrayBuffer()`
  never bumps the counter) — a correct, non-vacuous falsifier.

Minor note (INFO, non-blocking): the CLIENT-side no-false-abort floor is proven at 2 MiB rather than 3.6 MB; the
Wikipedia-passes guarantee is anchored server-side (the unit boundary + the ≥3.6 MB guard). Since both cap
constants are 8 MiB, a 3.6 MB snapshot is comfortably sub-cap on both tiers. Not a gap.

---

## 3. DOS-02 — per-connection NON-BLOCKING resnapshot limiter (drop-not-sleep) — **PASS**

Code: `internal/server/dom_resnapshot_limiter.go` (new), `internal/server/websocket.go` (wiring),
`internal/config/config.go` (knob).

- **Lock-free token bucket, non-blocking by construction.** `resnapshotLimiter` (limiter.go:31-82): `allow()` →
  `allowAt(time.Now())`; `allowAt` refills `tokens += elapsed/refill` (capped at `burst`), consumes one if
  `>= 1`, else returns `false` IMMEDIATELY. There is NO sleep, channel wait, or lock anywhere — matches D-40-2 /
  red-team F7. Single-goroutine (readLoop) use, so lock-free is safe.
- **Wired per-CONNECTION, gating only `dom_resnapshot`.** `resnapLimiter := newResnapshotLimiter(cfg.Streaming
  .DomResnapshotBurst, resnapRefill)` is a local created at the TOP of `readLoop` before the read `for` loop
  (websocket.go:501-509); `resnapRefill = DomResnapshotInterval` or the 5 s `defaultDomResnapshotRefill`. In the
  `dom_resnapshot` case (websocket.go:674-682): `if !resnapLimiter.allow() { s.log.Debug(...drop...); continue }`
  THEN `dom.Resync(sess)`. Over-budget drops + keeps reading. The periodic REL-01 ticker + reconnect resync go
  through OTHER paths and are unaffected (correct scoping).
- **No blocking added to the readLoop.** `grep 'time\.Sleep' internal/server/websocket.go` → **no matches**.
  The readLoop's other cases (input/resize/select_transport/webrtc-signaling) are untouched by the limiter.
- **Config knob fail-loud.** `Streaming.DomResnapshotBurst` (config.go:201), default 8 (config.go:389),
  validated `< 1 → Load error` (config.go:646-647).

### Non-vacuity — STRONG
- **5 limiter unit tests** (both legs, PASS): `…FloodBounded` (100 calls at one instant allow EXACTLY burst=8);
  `…Refills` (exactly one token returns per interval, not more); `…RefillCapped` (a 100-interval idle caps at
  burst, not unbounded — kills the idle-then-unleash attack); `…NonBlocking` (100 000 `allow()` calls complete
  under 200 ms — proves it never sleeps); `…ZeroBurstFloored` (burst<1 floored to 1). Each pins a distinct
  bound-defeating bug.
- **`TestDOMResnapshotControlNoProducer`** (wired, browser-free, PASS): floods the readLoop with **50**
  `dom_resnapshot` (≫ burst 8), then sends a `select_transport{mode:dom,domDeflate:true}` and asserts (via
  `waitDeflate`) it was applied. A blocking/sleeping limiter (F7) would stall the readLoop and this following
  control message would time out — so this is a genuine non-blocking-in-the-wired-path proof.
- **`TestLoadRejectsBadDomResnapshotBurst`** (PASS): burst 0 / -3 → Load error; valid override 16 loads + applies.
- Bounded-Resync corroboration: the pre-existing `TestDOMDriftRecoveryBounded` still PASS in the full suite
  (server `ok`), asserting a debounced drift burst drives 1–4 server re-snapshots (bounded), not a per-throw storm.

---

## 4. FIX-01 — `cmd/ssbp/main.go` closes live sessions on exit — **PASS**

Code: `internal/session/manager.go` (`CloseAll`), `cmd/ssbp/main.go` (wiring).

- **`Manager.CloseAll() int`** (manager.go:633-644): snapshots the live ids under `RLock`, then calls the
  existing idempotent/nil-safe `Manager.Close(id)` on each OUTSIDE the lock (Close takes the lock itself), returns
  the count. Matches D-40-3.
- **Wired BEFORE `Shutdown`.** main.go shutdown branch (main.go:93-97): `if n := mgr.CloseAll(); n > 0 { log }`
  runs, THEN `mgr.Shutdown()`. Correct order — close sessions / kill per-session Chromium first, then stop the
  sweeper + tear down the shared process.

### Non-vacuity — STRONG
- **`TestCloseAllClosesEverySession`** (unit, both legs, PASS): 3 sessions → `CloseAll()==3`, all deregistered
  (`m.Get`→!ok) + `Closed`, a second `CloseAll()==0` (idempotent).
- **`TestCloseAllReapsProcessSessionsBrowser`** (real Chromium, ran 2.53s, PASS): the literal SC "process-count
  check" — under `--isolation process`, 2 sessions' Chromium pids alive before `CloseAll`; after, **both pids
  dead**, `countProcsUnder(RootDir)==0` (no orphaned Chromium), `List()` empty. This is exactly the FIX-01
  success criterion, on the orphan-risk isolation mode.

---

## 5. FIX-02 — synthetic composition-event IME UAT (DOM mode) — **PASS, not a stub**

Code: `internal/server/dom_ime_test.go` (new).

`TestDOMIMECompositionRoundTrip` (browser E2E, ran 2.62s, PASS): focuses the SERVER page's `<input>`
deterministically (via `sess.Page`), then dispatches a REAL `compositionstart → compositionupdate →
compositionend(data)` sequence with `data = "café 中文 🚀"` on the CLIENT document (dom_ime_test.go:56-61), and
asserts BOTH (a) client counters advanced (`__ggIme.inserted >= 1`, `compositions >= 1`) AND (b) the composed
text ROUND-TRIPS into the server input's `value` read back through `sess.Page` (dom_ime_test.go:88-95, returns on
`strings.Contains(got, composed)`). This drives the full `compositionend → insert_text → CDP Input.insertText`
path on real Chromium — a genuine round-trip, not a counter-only stub.

---

## 6. FIX-03 — Service-Worker `/proxy` interception = TYPED REJECT — **DECISION SOUND**

Recorded as a `decision` YAML block in `40-SUMMARY.md` (`id: D-40-fix03-service-worker-reject`, `kind: design`,
`status: accepted`). It is a decision, not code (correct — REQUIREMENTS FIX-03 asks for a typed adopt/reject).
The rationale is defensible and correctly grounded:
1. **NOT INV-10-cleared** — a Service Worker on GlassGate's OWN control-plane origin is a NEW, PERSISTENT,
   origin-wide fetch-interception surface over `/ws`/`/browser`/`/static`/`/proxy` that OUTLIVES the session —
   precisely the surface INV-10 (Phase 41) exists to minimize; adopting it would EXPAND the surface at the moment
   the tier is being hardened to merge, and would itself need a fetch-handler allow-list + scope gate +
   update/unregister lifecycle hardening.
2. **NO measured win** — Phase 36 measured server-side rewrite/compress CPU below the 10 ms clock-tick
   (effectively free); Phase 35 already optimized `/proxy` egress. A client SW moves interception without a
   demonstrable win, at real client-complexity + attack-surface cost.
It reaffirms the v6.1 ASSET-05 reject (`D-35-5`) and pre-registers the outcome, so it is correctly NOT a
`design_fork` (self-derivable, no co-driver call). Cross-checked against `.planning/REQUIREMENTS.md` FIX-03
("adopt IF measurably wins AND INV-10-cleared, else a pre-registered REJECT") — both adopt conditions fail, so
REJECT is the correct typed outcome.

---

## 7. INV-11 / ADDITIVE-ONLY — **PASS (byte-for-byte on the pixel transport)**

- **No pixel-transport production file changed — across the ENTIRE uncommitted working tree (all phases).**
  `git status --porcelain | grep -E 'internal/(stream|tile)/|video_mode\.go|internal/(metrics|webrtc|vp8)/'` →
  **NONE**. The pixel-transport owner file `internal/session/session.go` (which defines `FrameEnvelope` and
  `SendFrameEnvelope`) is **unchanged** (`git diff --stat -- internal/session/session.go` → empty). The only
  `websocket.go` diff mentions of `FrameEnvelope`/`writePump`/`SendFrameEnvelope` are two ADDED COMMENT lines
  (`// … before SendFrameEnvelope — never the shared envelope/writePump, INV-11`) — no code change — CONFIRMING
  the SUMMARY's "comments only" claim.
- **`cmd/ssbp/main.go` is the sanctioned entrypoint exception** (FIX-01) — a CLI shutdown edit that alters no
  pixel-transport bytes; explicitly noted in CONTEXT/PLAN and consistent with this gate's INV-11 note.
- **Pixel smoke PASSES both legs.** `TestTileBrowserPixelCorrectVsWSBinary` (`tile_integration_test.go:307`) —
  in the FULL cgo + nocgo runs (§1, server `ok`) and explicitly targeted: `--- PASS … (1.84s cgo / 1.46s nocgo)`.
  Pixel bytes remain identical vs ws-binary.
- **gofmt -l clean + go vet clean on the whole tree; node --check OK** — re-run, confirmed (§1).

---

## 8. Honesty / adversarial residual assessment

- **F-39-hijack-nil-url correctly scoped OUT.** The pre-existing pixel-path nil-URL deref in
  `internal/browser/hijack.go` is a PIXEL-path file not touched by Phase 40; all Phase-40 browser fixtures are
  SELF-CONTAINED (inline HTML, no subresources) to avoid it, and the disposition (routed to Phase 41) is
  honest. Not a Phase-40 gap.
- **DOS-01 over-cap SWAP is subject to the 1.5 s `DomFallbackDwell`.** The over-cap snapshot is DROPPED
  IMMEDIATELY (the heap-protection is instant — the DOS-01 SC "without unbounded heap" is met at drop time); the
  actual DOM→pixel SWAP follows after the shared dwell via the single F2-safe path. This is the intended
  fail-safe (immediate drop + UX recovery after dwell), correctly documented in the SUMMARY. Not a gap.
- **DOS-02 limiter is per-CONNECTION.** A reconnect gets a fresh budget, but a reconnect is heavyweight and the
  reconnect path itself drives exactly one Resync; the reconnect-rate amplification is a separate connection-limit
  concern (carried SPEC §22 debt), not the in-connection flood DOS-02 targets. Honestly documented. Not a gap.
- **Uncommitted tree spans Phases 35–40.** The working tree carries the whole v6.1+v7.0 DOM span uncommitted
  (co-driver drives commits); the SUMMARY (lines 104-107) correctly accounts for this in its INV-11 statement
  (naming web/client.js and proxy.go as prior-phase/branch work). No imprecision to flag.
- **SUMMARY timings vs re-run.** SUMMARY: server 180.1 s cgo / 174.0 s nocgo; measured 178.4 s / 173.1 s —
  within noise. CONFIRMED, not an overclaim.

No overclaims requiring correction; no gaps.

---

## 9. Gaps / findings (route to architect — QA fixes nothing)

**None.** All five requirements (DOS-01, DOS-02, FIX-01, FIX-02, FIX-03) are met against code; INV-11 holds; both
legs are green; every key test is non-vacuous and ran (not skipped). The residuals in §8 are pre-documented,
decision-backed, and non-blocking.

---

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: architect
  id: G-40-verify
  kind: verification_gate
  gates_subject: phase-40-dos-hardening-latent-fixes
  evaluator: qa
  verdict: passed
  status: accepted
  method:
    - "Both legs re-run from repo root, serial, pgrep -fc chromium==0 before+after each browser run: go test -race -p 1 -count=1 ./... (cgo) -> ALL packages ok EXIT 0 (server 178.4s incl. full browser E2E, tile 76.2s, session 64.4s); CGO_ENABLED=0 go test -p 1 -count=1 ./... (nocgo) -> ALL packages ok EXIT 0 (server 173.1s, session 60.7s). Targeted -v runs PROVE the Phase-40 browser E2Es RAN (not skipped): over-cap-fallback 9.59s, bomb-bound 4.40s, IME round-trip 2.62s, process-reap 2.53s — all PASS."
    - "DOS-01: 8 MiB CONSTANT cap on BOTH tiers. Server bounds UNCOMPRESSED json.Marshal(group) via snapshotOverCap BEFORE deflate/send (dom.go:174-200) -> drop + per-session flag; hybrid detector unions dom.SnapshotOverCap at tick-top BEFORE ClassifyNoGo -> NoGoSnapshotTooLarge -> contentGate -> swapDomToPixel (hybrid_fallback.go:243-247, one F2-safe path). Client inflateRaw (dom-client.js:399-421) tracks cumulative inflated bytes, reader.cancel()+reject at cap. Non-vacuous: boundary unit (Wikipedia 3.6MB passes + >=3.6MB guard / >cap rejected) + flag isolation; E2E 13.5MiB fixture -> pixel (reason snapshot-too-large, FellBackToPixel, !HasLiveProducer); 64MiB bomb (~65KB compressed) ABORTED not applied; 2MiB sub-cap not falsely aborted."
    - "DOS-02: per-connection lock-free NON-BLOCKING token bucket (limiter.go:67-82, no sleep/lock/channel), created at readLoop top (websocket.go:501-509), gates dom_resnapshot->dom.Resync (allow() else debug-log+continue, websocket.go:674-682). No time.Sleep in websocket.go. DomResnapshotBurst knob default 8, fail-loud <1. Non-vacuous: 5 limiter units (flood->exactly burst, refill, refill-capped, 100k-allow<200ms, zero-floored) + wired 50-msg flood then select_transport still applied (would time out if blocked) + config fail-loud + bounded-drift-recovery."
    - "FIX-01: Manager.CloseAll (snapshot ids under lock, idempotent Close each outside) wired BEFORE mgr.Shutdown in cmd/ssbp/main.go:93-97. Unit: 3 sessions closed+deregistered, second CloseAll==0. Browser (real Chromium, --isolation process): 2 dedicated pids dead after CloseAll, countProcsUnder==0, List empty — the literal process-count check."
    - "FIX-02: TestDOMIMECompositionRoundTrip (real Chromium) dispatches compositionstart/update/end(data='café 中文 🚀') on the client document; asserts __ggIme.inserted>=1 AND the composed text round-trips into the server input value via sess.Page. Genuine compositionend->insert_text->CDP Input.insertText round-trip, not a stub."
    - "FIX-03: TYPED REJECT of Service-Worker /proxy interception recorded as a decision block (D-40-fix03-service-worker-reject, kind design, accepted). Rationale sound + grounded: not INV-10-cleared (persistent control-plane-origin fetch-interception surface expanding what INV-10 minimizes) AND no measured win (Phase-36 rewrite/compress CPU below tick, Phase-35 /proxy egress already optimized). Reaffirms D-35-5/ASSET-05; correctly not a design_fork (pre-registered, self-derived). Matches REQUIREMENTS FIX-03 adopt-conditions (both fail -> reject)."
    - "INV-11 / ADDITIVE-ONLY: no pixel-transport production file changed across the whole uncommitted tree (git status/diff -- internal/stream internal/tile video_mode.go metrics webrtc vp8 = NONE; internal/session/session.go owning FrameEnvelope/SendFrameEnvelope = unchanged; websocket.go FrameEnvelope/writePump mentions are added COMMENTS only). cmd/ssbp/main.go = sanctioned FIX-01 entrypoint exception. Pixel smoke TestTileBrowserPixelCorrectVsWSBinary PASS both legs (1.84s/1.46s). gofmt -l + go vet clean tree-wide; node --check OK."
  evidence_refs:
    - .planning/phases/40-dos-hardening-latent-fixes/40-VERIFICATION.md
    - internal/dom/dom.go
    - internal/dom/detect.go
    - internal/server/hybrid_fallback.go
    - internal/server/dom_resnapshot_limiter.go
    - internal/server/websocket.go
    - internal/config/config.go
    - internal/session/manager.go
    - cmd/ssbp/main.go
    - web/dom-client.js
    - internal/dom/dom_dos_test.go
    - internal/server/dom_dos_e2e_test.go
    - internal/server/dom_ime_test.go
    - internal/server/dom_resnapshot_limiter_test.go
    - internal/server/dom_robustness_test.go
    - internal/session/close_all_test.go
    - internal/config/config_test.go
  remediation_owner: architect
```

*Independent QA verification — Phase 40-dos-hardening-latent-fixes. Authored 2026-07-11 by qa. Verdict PASSED —
DOS-01/DOS-02/FIX-01/FIX-02 met against code, FIX-03 decision sound, INV-11 held, both legs GREEN, pixel smoke
PASS both legs. No gaps, no overclaims. QA fixed nothing (read-only on source). Left uncommitted — the co-driver
drives commits.*
