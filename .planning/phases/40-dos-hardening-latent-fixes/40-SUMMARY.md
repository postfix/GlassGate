---
author: engineer
responsible: architect
emitted_at: 2026-07-11T07:30:00.000Z
phase: 40
plan: 40-PLAN
artifact_kind: summary
milestone: v7.0
subsystem: dom-transport
status: complete
completed: 2026-07-11
requirements: [DOS-01, DOS-02, FIX-01, FIX-02, FIX-03]
tags: [dom, dos-hardening, dos-01, dos-02, fix-01, fix-02, fix-03, decompression-cap, rate-limiter, additive-only, inv-11]
parent_artifacts:
  - .planning/phases/40-dos-hardening-latent-fixes/40-CONTEXT.md
  - .planning/phases/40-dos-hardening-latent-fixes/40-PLAN.md
  - .planning/phases/39-hybrid-fallback-coexistence/39-SUMMARY.md
  - .planning/phases/36-dom-loading-ux-first-paint/36-SUMMARY.md
  - .planning/phases/35-asset-proxy-speed/35-SUMMARY.md
---

# Phase 40 — SUMMARY (DoS Hardening & Latent Fixes)

**The two v6.1 merge-gate MEDIUM DoS levers (SEC-v6.1-1/2) are closed and the small latent DOM-tier debts
(D6.0-3/4/5) are resolved, so the reconstruction surface the Phase-41 INV-10 review audits is FINAL.** The DOM
snapshot decompression path is now bounded by a concrete 8 MiB cap on BOTH tiers — the server drops an over-cap
snapshot and degrades the session to the Phase-39 pixel fallback (`swapDomToPixel`), and the client aborts an
over-cap inflate mid-stream so a compression bomb cannot grow the client heap. `dom_resnapshot`→`dom.Resync` is
guarded by a per-connection NON-BLOCKING token-bucket limiter (drop-not-sleep). `cmd/ssbp/main.go` closes every
live session on exit (no orphaned Chromium under `--isolation process`). A synthetic composition-event browser
UAT proves the DOM-mode IME round-trip. The Service-Worker `/proxy` interception option is a TYPED REJECT.
Everything is ADDITIVE-ONLY: the pixel transport path, the shared `FrameEnvelope`/`writePump`, and
`video_mode.go` are byte-for-byte unchanged (INV-11; pixel smoke PASS both legs). Both build legs + the full
suite are green; work is UNCOMMITTED (co-driver drives commits).

## What was built

### DOS-01 — decompression cap on BOTH tiers, over-cap → pixel fallback (`internal/dom/dom.go`, `internal/dom/detect.go`, `internal/server/hybrid_fallback.go`, `web/dom-client.js`)
- **Concrete cap = a CONSTANT (D-40-1).** `internal/dom.domSnapshotMaxBytes = 8 << 20` (8 MiB) AND
  `web/dom-client.js DOM_SNAPSHOT_MAX_BYTES = 8 * 1024 * 1024`, kept in sync by comment. 8 MiB sits comfortably
  above the measured Wikipedia 3.6 MB baseline (the one live public HYBRID proof, which MUST still pass — a
  false-positive fallback is forbidden) + margin. A CONSTANT (not a config knob) is maximally concrete
  (red-team F6) and can never diverge between server + client (an operator raising a server-only knob above a
  hardcoded client bound would false-abort legit at-cap snapshots).
- **Server bound (SEC-v6.1-1).** In the producer `forward` closure, immediately after `json.Marshal(group)` and
  BEFORE deflate/send: `snapshotOverCap(payload)` (pure predicate = `len > cap`) → the snapshot is DROPPED (the
  marshaled bytes fall out of scope — never deflated, never shipped, REL-01 dedup hash NOT advanced), a
  per-session over-cap flag is raised (`domSnapshotOverCap` sync.Map, mirroring `domDeflateNegotiated`;
  `SnapshotOverCap(sid)`/`ForgetSnapshotOverCap(sid)`, cleared by the producer stop), and `Stats.SnapshotsOverCap`
  is bumped + a debug log.
- **Over-cap → pixel fallback (reuses Phase 39).** The hybrid detector (`runHybridDetector`) checks
  `dom.SnapshotOverCap(sess.ID)` at the TOP of each tick (cheap + sticky) BEFORE the heavy CDP `ClassifyNoGo`;
  if set → `reason = dom.NoGoSnapshotTooLarge` (new `NoGoClass`), `gate.observe(now, true)`. An over-cap page
  thus routes through the SAME `contentGate` dwell/latch → `swapDomToPixel` as the Phase-39 NO-GO classes (one
  F2-safe swap path), degrading to the byte-identical ws-binary pixel transport with the affordance reason
  `snapshot-too-large` — not a bare error/OOM.
- **Client inflate bound (defense-in-depth).** `inflateRaw` was rewritten from the unbounded
  `new Response(stream).arrayBuffer()` to a reader loop that tracks CUMULATIVE inflated bytes and, the instant
  `total > cap`, bumps `stats.snapshotOverCapAborts`, `reader.cancel()`s (stops `DecompressionStream` pulling
  more), and rejects (→ `applySnapshot`'s `.catch`/`.finally`, which releases the `decodingSnapshots`
  ordering gate). At most ~cap+one-chunk is ever buffered. Because the server bounds the UNCOMPRESSED size to
  the same cap before shipping, a legit at-cap snapshot never trips this client bound.

### DOS-02 — per-session NON-BLOCKING resnapshot rate-limiter (`internal/server/dom_resnapshot_limiter.go`, `websocket.go`, `internal/config/config.go`)
- **Limiter (D-40-2).** New `resnapshotLimiter` — a lock-free token bucket (`burst` tokens, one refilled per
  `refill`). `allow()` refills for elapsed time (capped at burst), consumes a token if `>= 1`, else returns
  false IMMEDIATELY — it NEVER sleeps/blocks (red-team F7). `allowAt(now)` is the pure, time-injected core; the
  bucket is touched only by the single readLoop goroutine, so it is deliberately lock-free.
- **Wiring.** Created as a per-CONNECTION local in `readLoop` (a session has a single live WS connection),
  `burst = cfg.Streaming.DomResnapshotBurst`, `refill = DomResnapshotInterval` (or the 5s
  `defaultDomResnapshotRefill`). The `dom_resnapshot` case gates `dom.Resync` on `resnapLimiter.allow()`;
  over-budget → `s.log.Debug` drop + `continue` (keep reading). The Phase-38 client debounce is UNTRUSTED; this
  is the server-side bound. The periodic REL-01 re-snapshot (ticker) and the reconnect resync go through OTHER
  paths and are unaffected.
- **Config knob.** `Streaming.DomResnapshotBurst int` (default 8; fail-loud validated `>= 1` at `config.Load`).
  8 is generous headroom over the legit REL-05 bounded/debounced recovery (≤ 4 requests / 30s), so a real
  client is NEVER limited; an adversarial flood is bounded to ~burst + elapsed/refill Resyncs.

### FIX-01 — `cmd/ssbp/main.go` closes live sessions on exit (`internal/session/manager.go`, `cmd/ssbp/main.go`)
- `Manager.CloseAll() int` (D-40-3): snapshots the live-session ids under the lock, then calls the existing
  idempotent/nil-safe `Manager.Close(id)` on each OUTSIDE the lock (which kills the per-session browser process
  tree — leak-matrix-proven across triggers), returns the count.
- `main.go` shutdown branch: `mgr.CloseAll()` runs BEFORE `mgr.Shutdown()` (close sessions → dispose contexts /
  kill per-session processes, THEN stop the sweeper + tear down the shared process). CLI-entrypoint edit only —
  no pixel bytes change (explicit INV-11 exception, noted in CONTEXT/PLAN).

### FIX-02 — synthetic composition-event IME UAT (`internal/server/dom_ime_test.go`)
- A `requireChromium` DOM-mode browser E2E focuses the SERVER page's `<input>`, dispatches a
  `compositionstart`→`compositionend(data)` sequence on the client document (`data = "café 中文 🚀"`), and
  asserts `window.__ggIme.inserted`/`compositions` advanced AND the composed text ROUND-TRIPS into the server
  input's value (via `sess.Page`). Proves the previously code-only `compositionend`→`insert_text`→CDP
  `Input.insertText` path on real Chromium.

### FIX-03 — Service-Worker `/proxy` interception = TYPED REJECT (D-40-5, decision only, no code)
- See the `decision` record below. Self-derived (pre-registered outcome), NOT a `design_fork`.

## What was measured / verified (this span)

- **Full suite, BOTH legs, GREEN:** `go test -race -p 1 -count=1 ./...` (cgo) → all packages `ok` (server
  180.1 s incl. the full browser E2E suite + pixel smoke; session 64.1 s; tile 76.6 s). `CGO_ENABLED=0 go test
  -p 1 -count=1 ./...` (nocgo) → all packages `ok` (server 174.0 s; session 60.9 s).
- **INV-11 / ADDITIVE-ONLY:** pixel smoke `TestTileBrowserPixelCorrectVsWSBinary` PASS on BOTH legs (cgo 2.8 s /
  nocgo 1.5 s). `git diff --stat` shows NO pixel-transport production file touched — `internal/stream/*`,
  `internal/tile/*`, `internal/server/video_mode.go`, `internal/metrics`, `internal/webrtc`, `internal/vp8` are
  all EMPTY in the diff; the `writePump`/`FrameEnvelope`/`SendFrameEnvelope` matches in `websocket.go` are
  COMMENTS only (no code change). `cmd/ssbp/main.go` is the entrypoint exception (FIX-01). `web/client.js` in
  the diff is prior-phase (37/39) branch work — NOT touched by Phase 40.
- **gofmt clean** on every touched Go file; `go vet` clean; `node --check web/dom-client.js web/client.js` OK.
- **Browser runs serial; `pgrep -fc chromium == 0` after every browser run** (checked repeatedly).

### DOS-01 evidence
- **Server (unit, both legs):** `TestSnapshotOverCapBoundary` — `snapshotOverCap(3.6 MB)==false` (Wikipedia
  passes), `snapshotOverCap(just-under-cap)==false`, `snapshotOverCap(cap+1)==true`, `snapshotOverCap(64 MiB)
  ==true` (bomb rejected); a guard asserts `domSnapshotMaxBytes >= 3.6 MB`. `TestSnapshotOverCapFlag` — flag
  default-false / set / read / per-session isolation / forget.
- **Server → fallback (browser E2E, 8.6 s):** `TestDOMSnapshotOverCapFallsBackToPixel` — a self-contained
  ~13.5 MiB-text fixture is DROPPED by the producer and the session degrades to pixel:
  `dom.FellBackToPixel==true`, `!dom.HasLiveProducer`, and the client received `transport_fallback`
  {to:"ws-binary", reason:"snapshot-too-large"}.
- **Client bound (browser E2E, 4.4 s):** `TestDOMDecompressionBombBounded` — a 64 MiB-inflating deflate-raw
  bomb (built streaming so the TEST stays tiny; **65 232 compressed bytes** → 64 MiB) fed to
  `applySnapshot(…,{enc:"deflate-raw"})` is ABORTED (`snapshotOverCapAborts` incremented) and NOT applied
  (`snapshotsApplied` unchanged); a sub-cap (2 MiB) payload does NOT trip the abort (no false-positive below cap).

### DOS-02 evidence
- **Unit (both legs):** `TestResnapshotLimiterFloodBounded` — a flood of 100 at one instant allows EXACTLY
  burst=8; `…Refills` — one token returns per refill interval, not more; `…RefillCapped` — a long idle caps at
  burst (not unbounded accumulation); `…NonBlocking` — 100 000 `allow()` calls complete far under any sleep
  budget (never sleeps); `…ZeroBurstFloored` — a nonsensical burst<1 is floored to 1.
- **Wired non-blocking (browser-free E2E):** `TestDOMResnapshotControlNoProducer` (extended) — a raw FLOOD of
  50 `dom_resnapshot` (≫ burst) neither crashes nor WEDGES the readLoop; a following `select_transport` is
  still applied (would time out if the flood had blocked the readLoop).
- **Config fail-loud:** `TestLoadRejectsBadDomResnapshotBurst` — `dom_resnapshot_burst` 0 / -3 → Load error; a
  valid override (16) loads and applies.

### FIX-01 evidence
- **Unit (both legs, fake launcher):** `TestCloseAllClosesEverySession` — 3 sessions → `CloseAll()==3`, all
  deregistered + `Closed`, a second `CloseAll()==0` (idempotent).
- **Process-count check (browser, real Chromium, 2 sessions):** `TestCloseAllReapsProcessSessionsBrowser` —
  under `--isolation process`, both sessions' Chromium pids alive before `CloseAll`; after, both pids dead,
  `countProcsUnder(root)==0` (no orphaned Chromium), `List()` empty.

### FIX-02 evidence
- **Browser E2E (2.6 s):** `TestDOMIMECompositionRoundTrip` PASS — the composed `café 中文 🚀` round-trips to
  the server input; `__ggIme.inserted >= 1`.

## Honest caveats / residuals

- **DOS-01 client bound is defense-in-depth.** The server bounds the UNCOMPRESSED payload to the same 8 MiB cap
  BEFORE shipping (over-cap → drop + pixel fallback), so a legit snapshot never reaches the client over-cap; the
  client bound protects the client heap regardless (a distinct `snapshotOverCapAborts` counter makes the
  falsifiability clean — the sub-cap-no-false-abort assertion proves it does not trip below cap).
- **DOS-02 limiter is per-CONNECTION** (a session has a single live WS connection at a time). A reconnect gets a
  fresh budget, but a reconnect is heavyweight (full WS handshake + session lookup) AND the reconnect path
  already drives exactly one `dom.Resync` — so the reconnect-reset amplification is naturally throttled and is a
  connection-rate concern (the carried SPEC §22 connection-limit debt), not the in-connection resnapshot flood
  DOS-02 targets. Documented in the limiter header.
- **Over-cap fallback subject to the 1.5 s dwell.** The over-cap snapshot is DROPPED immediately (the heap
  protection is instant, DOS-01 SC "without unbounded heap"); the SWAP to pixel follows after the shared
  `DomFallbackDwell`, via the one F2-safe swap path (no second swap code path, no race). This is the intended
  fail-safe: immediate drop + UX recovery after dwell.
- **`F-39-hijack-nil-url` NOT fixed** (pre-existing pixel-path nil-deref in `internal/browser/hijack.go`, routed
  to Phase 41). All Phase-40 browser fixtures are SELF-CONTAINED (inline HTML, no subresources) to avoid it.
- **Did NOT author `40-VERIFICATION.md`** (the independent qa gate owns it). Work left UNCOMMITTED.

## Records

```yaml
decision:
  record_author: engineer
  accountable_owner: architect
  id: D-40-dos01-concrete-cap
  kind: implementation
  statement: >
    The DOS-01 decompression cap is a CONCRETE CONSTANT (8 MiB) hardcoded in BOTH internal/dom.domSnapshotMaxBytes
    and web/dom-client.js DOM_SNAPSHOT_MAX_BYTES, NOT a config knob. 8 MiB >= the measured Wikipedia 3.6 MB
    snapshot baseline + margin, so a legit large HYBRID page passes (no forbidden false-positive fallback) while a
    compression-bomb DOM is rejected. The SERVER bounds the UNCOMPRESSED payload before deflate/send (drop + raise
    a per-session over-cap flag that the Phase-39 hybrid detector reads to degrade the session to pixel via the
    existing swapDomToPixel); the CLIENT tracks cumulative inflated bytes and aborts the DecompressionStream the
    instant it exceeds the cap (defense-in-depth on the client heap).
  rationale: >
    A constant is maximally concrete (red-team F6) and eliminates a server/client divergence footgun (an operator
    raising a server-only knob above a hardcoded client bound would false-abort legit at-cap snapshots). Routing
    over-cap through the Phase-39 contentGate + swapDomToPixel reuses the proven, F2-safe single swap path rather
    than a second teardown route (INV-11 / no producer leak).
  status: accepted
  evidence_refs:
    - internal/dom/dom.go
    - internal/dom/detect.go
    - internal/server/hybrid_fallback.go
    - web/dom-client.js
    - internal/dom/dom_dos_test.go
    - internal/server/dom_dos_e2e_test.go
```

```yaml
decision:
  record_author: engineer
  accountable_owner: architect
  id: D-40-fix03-service-worker-reject
  kind: design
  statement: >
    FIX-03: the Service-Worker /proxy subresource-interception option is REJECTED (adopt = no); the current
    server-side rewriteAssetURLs stays. This is the TYPED decision FIX-03 requires; it is NOT a design_fork
    (self-derivable from the pre-registered outcome + the INV-10 concern, no co-driver call needed).
  rationale: >
    The v7.0 twist over the v6.1 ASSET-05 reject (D-35-5/G-35-asset05-fork) was: adopt IF the SW option measurably
    WINS AND its scope is INV-10-cleared. Neither holds. (1) NOT INV-10-cleared: a Service Worker registered on
    GlassGate's OWN origin is a NEW, PERSISTENT, origin-wide fetch-interception surface over /ws, /browser,
    /static, and every session's /proxy that OUTLIVES the session (SW lifecycle survives the page/tab) — precisely
    the control-plane-origin attack surface INV-10 (Phase 41) exists to MINIMIZE, so adopting it would EXPAND the
    surface at the moment we are hardening it to merge. It would additionally require its own fetch-handler
    allow-list + scope gate + update/unregister lifecycle hardening = net new attack surface, not a simplification.
    (2) NO measured win: Phase 36 measured the server-side rewrite/compress CPU at BELOW the 10 ms clock-tick
    resolution (effectively free), and Phase 35 already optimized the /proxy egress (shared keep-alive client +
    cookie-safe LRU cache eliminated the redundant upstream fetches) — a client-side SW moves interception without
    a demonstrable server-side or latency win, at a real client-complexity + attack-surface cost. Reaffirms
    D-35-5. Its home, if ever revisited, remains a scoped design behind an INV-10 gate + a fetch-handler
    allow-list — deferred, not adopted.
  status: accepted
  evidence_refs:
    - .planning/phases/35-asset-proxy-speed/35-SUMMARY.md
    - .planning/phases/35-asset-proxy-speed/35-CONTEXT.md
    - .planning/phases/36-dom-loading-ux-first-paint/36-SUMMARY.md
    - .planning/REQUIREMENTS.md
```

```yaml
gate_result:
  record_author: engineer
  accountable_owner: architect
  id: G-40-build
  kind: implementation_gate
  gates_subject: phase-40-dos-hardening-latent-fixes
  evaluator: engineer
  verdict: pass
  status: proposed
  method:
    - "DOS-01: 8 MiB cap on server snapshot build (drop over-cap + per-session flag → Phase-39 swapDomToPixel, reason snapshot-too-large) AND client DecompressionStream inflate (cumulative-byte abort). Unit: snapshotOverCap boundary (Wikipedia 3.6 MB passes / >cap rejected) + flag plumbing. E2E: ~13.5 MiB fixture falls back to pixel; a 64 MiB bomb (65232 compressed B) is aborted, not applied; a 2 MiB payload is not falsely aborted."
    - "DOS-02: per-connection NON-BLOCKING token-bucket limiter on dom_resnapshot→dom.Resync (drop-not-sleep, red-team F7); DomResnapshotBurst knob (default 8, fail-loud >=1). Unit: flood bounded to burst, refill, cap, non-blocking (100k allow() near-instant). Wired: a 50-msg flood never wedges the readLoop (following select_transport still applied)."
    - "FIX-01: Manager.CloseAll wired before mgr.Shutdown in cmd/ssbp/main.go. Unit: 3 sessions closed + idempotent. Real-browser: 2 process-isolation Chromium pids reaped, countProcsUnder==0."
    - "FIX-02: synthetic compositionstart→compositionend UAT — composed text round-trips to the server input; __ggIme.inserted advanced."
    - "FIX-03: TYPED REJECT of Service-Worker /proxy interception (not INV-10-cleared: control-plane-origin surface expansion; no measured win: Phase-36 rewrite/compress CPU below tick). Reaffirms D-35-5. Not a design_fork (self-derived)."
    - "ADDITIVE-ONLY / INV-11: pixel smoke TestTileBrowserPixelCorrectVsWSBinary PASS both legs; no pixel-transport production file touched (stream/tile/video_mode.go/metrics/webrtc/vp8 empty in git diff; writePump/FrameEnvelope matches are comments). cmd/ssbp/main.go = entrypoint exception. Full suite green both legs (go test -race -p 1 ./... + CGO_ENABLED=0 go test -p 1 ./...); gofmt+vet clean; node --check OK; pgrep -fc chromium==0 after browser runs."
  evidence_refs:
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
    - internal/session/close_all_test.go
  remediation_owner: architect
```

*Phase: 40-dos-hardening-latent-fixes. Summary authored 2026-07-11 by engineer (Phase 40 build span). Leave
uncommitted — the co-driver drives commits. The independent qa gate authors 40-VERIFICATION.md.*
