---
author: architect
responsible: architect
emitted_at: 2026-07-05T20:35:00.000Z
phase: null
artifact_kind: roadmap
parent_artifacts:
  - .planning/PROJECT.md
  - .planning/REQUIREMENTS.md
  - .planning/research/SUMMARY.md
status: active
---

# Roadmap: GlassGate

## Milestones

- ✅ **v1.0 POC** — Phases 1–7 (shipped 2026-07-05)
- ✅ **v2.0 Streaming Performance & WebRTC** — Phases 8–14 (shipped 2026-07-06)
- ✅ **v3.0 Session Persistence via Isolated Contexts** — Phases 15–20 (shipped 2026-07-07)
- ✅ **v4.0 Adaptive Tile Streaming (KasmVNC-inspired)** — Phases 21–26 (shipped 2026-07-08)
- ✅ **v5.0 Transparent Clipboard Sync** — Phases 27–30 (shipped 2026-07-09)
- ✅ **v6.0 Semantic DOM Transport (Feasibility POC)** — Phases 31–33 (CONCLUDED AS POC 2026-07-10; gate → HYBRID-ONLY; Phase 33 deferred as accepted debt D6.0-1; ADDITIVE-ONLY, branch-only, not merged to `main`)
- ✅ **v6.1 DOM Transport — Speed, Robustness & Clipboard** — Phases 34–38 (COMPLETE branch-experimental 2026-07-11; all qa-verified; ADDITIVE-ONLY, NOT merged to `main`)
- 🚧 **v7.0 DOM-Tier Merge-Gate Hardening** — Phases 39–43 (planned; graduates the branch DOM tier to `main` as opt-in; independent red-team folded)

## Phases

**Phase Numbering:** integer phases are planned milestone work; decimal phases (e.g. 11.1) are urgent insertions (marked INSERTED). Numbering is continuous across milestones (never restarts).

- [x] **Phase 1: Transport & Session Skeleton** (v1.0, 2026-07-05)
- [x] **Phase 2: Per-Session Browser Lifecycle** (v1.0, 2026-07-05)
- [x] **Phase 3: Navigation & SSRF Safety** (v1.0, 2026-07-05)
- [x] **Phase 4: Rendering Pipeline** (v1.0, 2026-07-05)
- [x] **Phase 5: Input (Mouse, Keyboard, Resize)** (v1.0, 2026-07-05)
- [x] **Phase 6: Downloads** (v1.0, 2026-07-05)
- [x] **Phase 7: Cleanup Reliability & Hardening** (v1.0, 2026-07-05)
- [x] **Phase 8: Performance Instrumentation & Baseline** (v2.0, 2026-07-05) - measured the current path; built the yardstick + the WebRTC gate artifacts
- [x] **Phase 9: Binary Frame Transport (Option B)** (v2.0, 2026-07-05) - binary WS transport + `stream.Sink` seam + capability handshake; the permanent fallback
- [x] **Phase 10: Codec Tuning** (v2.0, 2026-07-06) - configurable codec/quality/FPS; measured JPEG-vs-WebP (default stays jpeg, webp opt-in); cgo behind a build tag
- [x] **Phase 11: WebRTC Feasibility Gate** (v2.0, 2026-07-06) - JPEG→VP8 transcode-cost measured; **GO** (p95 26.2 ≤ 33.33 ms/frame); CPU ceiling + 4-session cap recorded
- [x] **Phase 12: WebRTC Server Transcode & Lifecycle** (v2.0, 2026-07-06) - per-session VP8 track (JPEG→VP8), keepalive, RTCP keyframes, enforced cap, leak-free — loopback-verified
- [x] **Phase 13: WebRTC Signaling, Negotiation & Client** (v2.0, 2026-07-06) - SDP/ICE over the existing WS, capability negotiation, client `<video>`, fallback, measured latency (GAP #2)
- [x] **Phase 14: Invariant Re-verification & Leak Audit** (v2.0, 2026-07-06) - v1.0 invariants re-verified (-race, both build legs); six-trigger WebRTC leak matrix; no SPEC §20 regression
- [ ] **Phase 15: Isolated Contexts & Origin Tracking** (v3.0) - isolation-mechanism decision + origin-tracking (hook the SSRF `HijackRouter`) + capture/restore hook seam; existing wipe/lifecycle guarantees regression-checked
- [ ] **Phase 16: State Capture & Restore Mechanics** (v3.0) - all-origin cookies (`Browser.GetCookies`) + per-origin localStorage over tracked origins; restore ordering + SSRF/kiosk sequencing; proven vs a controlled local fixture
- [ ] **Phase 17: Persistence Integration & Lifecycle** (v3.0) - graceful-only capture hook (pre-`Stop`, non-canceled ctx) + ctx-bound periodic snapshots + in-process `Store` seam + restore-on-create + E2E
- [ ] **Phase 18: Encrypted Persistent Store** (v3.0) - pure-Go SQLite + AES-256-GCM (nonce-per-record) at rest; restore-token flow; bounded retention; crypto-design note up front; off-by-default; `CGO_ENABLED=0` intact
- [ ] **Phase 19: Persistence Threat Model & Hardening** (v3.0) - threat model (posture inversion, co-located key, bearer-theft, nonce) + adversarial verification (no client/log leak, token-scoping, fail-closed key)
- [ ] **Phase 20: Invariant Re-verification & Leak Audit** (v3.0) - v1.0/v2.0 invariants re-verified under both paths; leak audit across six triggers (named snapshot goroutine, DB handles, context metric per arch); no SPEC §20 regression
- [ ] **Phase 21: Tile-Transport Measurement Gate** (v4.0) - throwaway PoC: tile-change-rate + ≤256-colour split + changed-tile bytes + encode/decode/hash CPU on real CDP frames (idle/scroll/navigate/partial-repaint) under near-lossless capture; numeric GO/NO-GO
- [ ] **Phase 22: Tile Sink Core** (v4.0) - pure-Go dirty-tile `FrameSink`: near-lossless capture + decode→tile→hash→diff (per-attach baseline)→classify(≤256 lossless / else lossy)→encode changed tiles; bounded per-session dedup cache; both build legs; verified server-side vs the P21 corpus
- [ ] **Phase 23: Wire Format, Client Compositor & Negotiation** (v4.0) - per-frame N-tile envelope (manifest meta + concatenated payload, atomic drop) + canvas partial-redraw compositor (pinned dims, resize→full refresh) + `caps` negotiation + periodic full-tile refresh (bounded staleness, drop-convergence) — first end-to-end tile transport
- [ ] **Phase 24: Adaptive Video-Mode Switch** (v4.0) - detect sustained large-area motion → hand off to WebRTC/VP8 (hysteresis, WebRTC-cap-aware stay-on-tile fallback), revert on settle
- [ ] **Phase 25: Measured Comparison & Default Decision** (v4.0) - tile vs ws-binary vs WebRTC on the benches methodology (bytes, CPU, text SSIM, nav latency, no-freeze drop-convergence); numeric default-transport decision
- [ ] **Phase 26: Invariant Re-verification & Leak Audit** (v4.0) - v1/v2/v3 invariants re-verified under the tile path (both legs, `-race`); leak audit (per-attach baseline cleared + bounded dedup cache) across six triggers; no SPEC §20 regression
- [ ] **Phase 27: Clipboard Channel + Local→Remote Paste** (v5.0) - additive `clipboard_paste`/`clipboard_content` pair + payload bound + `clipboard.enabled`/caps flag + shared-mode buffer-isolation gate (CLIP-04); client SOLE-paste-driver (suppress forwarded Ctrl+V, not Ctrl+C); server permission-grant + seed + DEDICATED Ctrl+V so the site's own paste handler fires (`isTrusted`)
- [x] **Phase 28: Remote→Local Copy** (v5.0) - per-session in-page copy/cut hook (`addScriptToEvaluateOnNewDocument` + `page.Expose`) reads the selection, pushes via the single-writer pump; client `writeText` to the local OS clipboard (retry-on-focus, UI-01 opaque-string)
- [x] **Phase 29: Bidirectional Hardening — Normalization & Echo** (v5.0) - LF / UTF-8-rune-safe / control-char normalization + size-cap rune-safe truncation, both directions; self-echo kept suppressed at the JS seed-guard source + a gesture-bypass one-shot client guard (no value-equality dedup — would false-positive on re-copy); a copy = exactly one round-trip, no echo storm
- [x] **Phase 30: Isolation Regression & Security Gate** (v5.0) - v1–v4 invariants re-verified under clipboard (single-writer `-race`, SSRF, DL-quarantine, session-isolation + cross-session leak test, UI-01, persistence; both legs); SPEC §20 no-regression; copy-hook goroutine named in the six-trigger leak matrix; security review records the accepted pastejacking residual (native-equivalent, text/plain, capped, logged = DLP seam)
- [x] **Phase 31: DOM-Transport Feasibility Spike & Gate** (v6.0, 2026-07-10) - COMPLETE — feasibility gate scored against a pre-registered, git-timestamped rubric → **`D-31-gate` = HYBRID-ONLY** (GO: static-doc/dashboard/low-motion forms; HYBRID: articles/infinite-scroll; NO-GO→pixel-fallback: heavy-churn/storm/canvas/video); REL-02 fork resolved `REL-01-sufficient` at the gate (60 s storm steady, drift 0); pixel path unregressed in-gate (GATE-01a). Branch-isolated. (GATE-01/01a/02/02a/03 + minimal DOM/ASSET/INPUT/REL)
- [x] **Phase 32: DOM Producer, Asset Proxy & Reliable Delivery** (v6.0, 2026-07-10) - COMPLETE (`G-32-verify: pass_with_debt`) — productionized the GO/HYBRID classes: cookie/MIME/SSRF-bounded `/proxy` (ASSET-02), watertight capture-phase INPUT-02 suppression, client-side IME composition capture, REL-01 content-hash self-heal + CDP `DOMSnapshot` drift oracle, slimDOM; live-hardened vs the real `ssbp --transport dom` binary (F-32-reconnect + F-32-iframe-flood FIXED; F-32-leak withdrawn as tooling-churn misdiagnosis). (DOM-01..04, ASSET-01/02, INPUT-01/02, REL-01/02)
- [ ] **Phase 33: Hybrid Fallback, Coexistence & Invariant Re-verification** (v6.0) — **DEFERRED (accepted debt D6.0-1; v6.0 closed early as POC 2026-07-10).** Automatic pixel-fallback for DOM-unfaithful content (canvas/WebGL, `<video>`/DRM, cross-origin iframes, closed shadow DOM) via a NEW DOM content-type detector reusing ONLY the v4.0 `videoModeController` hysteresis (not its pixel motion signal — MAJOR-5); DOM tier `caps`-negotiated coexistence with `ws-binary` staying the unchanged default; full v1–v5 invariant re-verification with the DOM tier present (single-writer `-race`, SSRF incl. `/proxy`, six-trigger teardown incl. rrweb injection + `bindingCalled` pump, both legs, SPEC §20; INV-09); milestone security review of the enumerated-and-deferred reconstruction attack surface (INV-10). **Prerequisite gate before the DOM tier could merge to `main`.** (HYBRID-01/02, INV-09/10)
- [x] **Phase 34: DOM-Transport UX/Perf Baseline & Gate** (v6.1, 2026-07-10) - COMPLETE (architect-verified `passed`; `O-v6.1-baseline-gate` discharged via `G-34-baseline-gate`) — committed loopback-valid baseline (`34-BASELINE.md` + `34-results/`, -trials 5): per-class first-paint / snapshot-bytes + wire-ratio / subresource waterfall / steady bytes+CPU / reconnect outcome; deterministic byte/count signals variance-gate PASS (cv=0%); labeled qualitative bbc/wikipedia arms; clipboard-absent Phase-37 "before"; optimization targets recorded (snapshot-bytes→36; `/proxy` per-subresource overhead + server-cache→35, connection-reuse shown ALREADY-saturated). MEASURE-ONLY, prod `/proxy` byte-identical, ADDITIVE-ONLY. UNCOMMITTED. (MEAS-03)
- [x] **Phase 35: Asset Proxy Speed** (v6.1, 2026-07-10) - COMPLETE (qa-verified `passed`, `G-35-verify`; +revalidate-race gap-closed F-35-QA-revalidate-race) — shared keep-alive `http.Client` with **per-hop redirect SSRF re-check** (`CheckRedirect` → scheme + `HostIsBlocked`, depth-capped; discharges `O-v6.1-ssrf-per-hop`); global cookie-safe LRU cache keyed URL+hash(exact Cookie) (no cross-user leak; bypass Set-Cookie/private|no-store/Vary/cross-boundary-redirect; ETag/Last-Modified revalidation; 64 MiB LRU cap; lock-guarded expiry refresh); sniff-and-restrict empty Content-Type; amortized cookie fetch (per-origin TTL + singleflight, nav/Set-Cookie invalidation); ASSET-05 SW = **REJECT** (in-place rewrite optimized). Measured baseline→after (`35-results/`): cross-session redundant-upstream **5→0**, cookie-CDP **5→1/session**. Both legs green (full module, `-race`); pixel-byte-identical (INV-11); UNCOMMITTED. (ASSET-03/04/05)
- [x] **Phase 36: DOM Loading UX & First-Paint** (v6.1, 2026-07-10) - COMPLETE (qa-verified `passed`, `G-36-verify`; 2 info findings tracked: F-QA-36-1 JS-coverage/theoretical concurrent-inflate ordering, F-QA-36-2 no 36-PLAN) — payload-only raw-DEFLATE `dom_snapshot` compression in the DOM producer (`domSnapshotMeta.enc="deflate-raw"` + additive `caps.domDeflate`, client acks via `select_transport{mode:"dom",domDeflate}`, inflates via `DecompressionStream`); **NO envelope/WS compression** (shared `FrameEnvelope`/`writePump` untouched — INV-11, pixel-byte-identical, `git diff --stat` shows zero pixel-path change + pixel smoke `TestTileBrowserPixelCorrectVsWSBinary` PASS both legs); server gates on the per-session negotiated cap (reset on connect) so an **old client (no ack) still works uncompressed**; 1 KiB threshold + never-inflate-the-wire guard. Loading state + **reveal-on-first-non-blank** (blank-then-pop gone) in the trusted client (UI-02); F-32-reconnect/F-32-iframe-flood fixes intact (reconnect PASS, blank=false, reSnapshots=1, 0 errors under compression). Measured baseline→after (`36-results/`, deterministic loopback-valid): **wire-byte ratio article 0.241 (−76%), heavy-app 0.064 (−94%)**, decErr=0 (independently reproduced; loopback first-paint latency confirmed noise via sign-flip); server-CPU delta ≈0. UNCOMMITTED. (LOAD-01/02/03)
- [x] **Phase 37: Clipboard in DOM Mode** (v6.1, 2026-07-10) - COMPLETE (qa-verified `passed`, `G-37-verify`, spike-first; +regression-lock gap-closed F-QA-37-1/F-QA-37-2) — **spike-first CONFIRMED** (real Chromium: the trusted parent programmatically selects + reads inert-mirror text via `caretRangeFromPoint`+`Range`+`getSelection` with NO layer relaxed, byte-exact incl. `café 中文 🚀`; Ctrl/Cmd-C→`writeText` after the CDP clipboard grant). **CLIP-05 copy-out** = client-side programmatic selection driven by the overlay's pointer gestures + Ctrl/Cmd-C→`navigator.clipboard.writeText`, gated on `caps.dom` (**either isolation**, no server buffer); overlay/`inert`/capture-suppress + sandbox (no `allow-scripts`) UNTOUCHED (UI-02/INPUT-02). **CLIP-06 paste-in** reuses the v5.0 `isTrusted` mechanism UNCHANGED (transport-agnostic `clipboard_paste`→`ClipboardPaste`; `internal/session/clipboard.go` NOT forked) — the only client fix was arming `clipboardEnabled` in the DOM rung of `handleCaps` (`F-37-domcaps-early-return-gap`, regression-locked); gated on `ClipboardEffective`, E2E under `--isolation process`, INERT under default `shared`. **CLIP-07** LF/UTF-8/256 KiB normalize both ways + empty=no-op + caps-advertised no-op. ADDITIVE-ONLY (INV-11): only `web/{client,dom-client}.js` + a new DOM clipboard E2E + docs; no Go production change, pixel path byte-identical (pixel clipboard E2E + `TestTileBrowserPixelCorrectVsWSBinary` PASS both legs). UNCOMMITTED. (CLIP-05/06/07)
- [x] **Phase 38: Stream Robustness & ADDITIVE-ONLY Re-verification** (v6.1, closes, 2026-07-10) - COMPLETE (engineer build span; independent qa gate pending) — REL-03/04/05 HARDENED + regression-locked as AUTOMATED requireChromium `-p 1` tests (`internal/server/dom_robustness_test.go`) against a LOCAL heavy corpus fixture (`reconnect-iframe-heavy.html`): **reconnect** re-syncs non-blank across 3 cycles with no session/browser accumulation; **top-frame-only** holds (8/8 sub-frames injected, 0 recording, `SnapshotEvents=1`); **storm** degrades gracefully (cap-16 mailbox holds, heap~10MB, no wedge); **drift** self-heals via a BOUNDED (debounced+capped) `dom_resnapshot`→`dom.Resync` recovery (15 throws→1 request→1 re-snapshot) atop the tuned 5s REL-01 cadence + fnv64a dedup. **INV-11** ADDITIVE-ONLY re-verify: pixel smoke (`TestTileBrowserPixelCorrectVsWSBinary`) + both build legs + FULL suite BOTH legs green; INPUT-02/ASSET-02/UI-02 preserved on the new paths (cited tests). bbc.com = manual smoke. INV-09 stays deferred (D6.0-1). (REL-03/04/05, INV-11).
- [x] **Phase 39: Hybrid Fallback & Coexistence** (v7.0, 2026-07-11) - COMPLETE (qa-verified `G-39-verify: passed`; both legs GREEN, browser E2E confirmed ran) — server-side NO-GO detector (`internal/dom/detect.go`: CDP `DOMSnapshot` node-count divergence pierces declarative+imperative closed shadow DOM [F3; divergence 200 vs GO 0] + element scan for canvas/WebGL/`<video>`/viewport-dominant cross-origin iframe); F2-safe mid-session DOM→pixel swap (stop-outgoing-first + composed teardown, no producer leak, no reconnect — `internal/server/hybrid_fallback.go`); signal-agnostic boolean `contentGate` hysteresis (own `DomFallbackDwell`, latch, nav-only rearm; `video_mode.go` UNTOUCHED); fail-safe + textContent-only affordance; 0 false-pos/0 false-neg, hand-off ~2s. INV-11 held (pixel smoke PASS both legs). Decision-backed residuals: closed-shadow <40 nodes, cross-origin <50% viewport, one-way swap. Finding `F-39-hijack-nil-url` (low, pre-existing pixel-path nil-deref → routed to Phase-41 INV-10). (HYBRID-01/02/03)
- [x] **Phase 40: DoS Hardening & Latent Fixes** (v7.0, 2026-07-11) - COMPLETE (qa-verified `G-40-verify: passed`; both legs GREEN, E2E ran) — DOS-01: 8 MiB constant cap both tiers (server bounds uncompressed group before deflate → drop + flag → Phase-39 `swapDomToPixel` [reason snapshot-too-large]; client `inflateRaw` cumulative-byte abort); Wikipedia 3.6 MB passes, 64 MiB bomb aborted, 13.5 MiB→pixel (F6). DOS-02: per-connection lock-free NON-BLOCKING token-bucket (`DomResnapshotBurst`=8, drop-not-sleep) gating `dom_resnapshot`→`dom.Resync`; flood bounded, readLoop never wedges (F7). FIX-01: `Manager.CloseAll` before `mgr.Shutdown` (real-Chromium process reap==0). FIX-02: real composition-event IME UAT round-trips. FIX-03: typed REJECT of SW `/proxy` (`D-40-fix03`; not INV-10-cleared, no measured win; reaffirms D-35-5). INV-11 held (pixel smoke PASS both legs; no pixel-transport file touched; `main.go` = FIX-01 entrypoint exception). (DOS-01/02, FIX-01/02/03)
- [x] **Phase 41: Reconstruction Attack-Surface Security Review & Mitigations** (v7.0, 2026-07-11) - COMPLETE (qa-verified `G-41-verify: passed`; both legs GREEN, no unmitigated HIGH/CRITICAL) — INDEPENDENT INV-10 review (19-row enumeration): 2 HIGH exfil vectors MITIGATED (F-41-1 CSS-exfil, F-41-2 `<object data>` beacon) via a load-bearing DOM-only CSP (`web/browser.html`) + producer sanitization (`dom.go walkRewrite`), proven NON-VACUOUS (clientHits 1→0; independent clean-room confirmed sandbox-alone does NOT block passive beacons, CSP does). F-41-3 MED mitigated; F-41-4..8 low/info accepted (scoped). Fail-safe structural (mitigation-fail → `swapDomToPixel`); UI-02 re-proven; GO/HYBRID fidelity intact. F-39-hijack-nil-url FIXED (minimal nil guard, INV-11-clean, pixel smoke both legs). Residual F-QA-41-1 (low, non-blocking): commit a CSP-off regression-lock. (INV-10)
- [x] **Phase 42: Full Invariant Re-verification & Leak Audit** (v7.0, 2026-07-11) - COMPLETE (qa-verified `G-42-verify: passed`; **INV-09 GREEN** — discharges `O-v7.0-inv09-before-merge`, unblocks the Phase-43 merge) — full v1–v6 invariant suite re-verified with the DOM tier present, BOTH legs (0 FAIL/0 SKIP; server 189s cgo / 178s nocgo): 9-invariant table all PASS (single-writer `-race`, SSRF incl `/proxy`+per-hop, quarantine, isolation+cross-session, UI-01/UI-02, persistence, clipboard, INV-11 pixel byte-identity). Six-trigger leak matrix CLEAN — every DOM-tier goroutine reaped (rrweb injection, `bindingCalled` pump, resnapshot ticker via `s.stopStream`; Phase-39 detector via `s.cancel` ctx-child; Phase-40 limiter is a readLoop local, no goroutine). SPEC §20 no regression (default stays ws-binary; DOM opt-in + fallback green). Pixel smoke PASS both legs. Residual F-QA-42-1 (low, non-blocking): no DOM-named reap test (property holds structurally+empirically). (INV-09)
- [ ] **Phase 43: Merge to `main` & Graduation** (v7.0, closes) - gated on INV-09 green: commit branch + resolve 6 `.planning/*.md` conflicts take-branch (code auto-clean — F1); reconcile the package-wide throwaway/EXPERIMENTAL framing + typed plumbing decision (F5); DOM fail-safe on mitigation failure + docs/flag maturity (F10); merge branch→`main` (co-driver); post-merge both legs + pixel smoke green (MERGE-01)

## Phase Details

<details>
<summary>✅ v1.0 POC (Phases 1–7) — SHIPPED 2026-07-05</summary>

Full per-phase detail is in each `phases/0N-*/0N-CONTEXT.md` + git history; audit in `MILESTONE-AUDIT.md`.

- **Phase 1 — Transport & Session Skeleton** (SESS-01, SESS-03, UI-01, CFG-01, CFG-02, OBS-01): HTTP + WS single-writer + session registry + thin client + config + slog. ✓
- **Phase 2 — Per-Session Browser Lifecycle** (SESS-02, SESS-05, SESS-07): Rod launch, isolated ephemeral profiles, kill+cleanup, `/debug`. ✓
- **Phase 3 — Navigation & SSRF Safety** (NAV-01..04, SEC-01): URL normalize + scheme allow-list + browser-path SSRF guard (adversarially proven). ✓
- **Phase 4 — Rendering Pipeline** (STREAM-01..03): CDP screencast, frame-ack, FPS cap, latest-wins backpressure, canvas render. ✓
- **Phase 5 — Input** (INPUT-01..06): mouse/keyboard/resize via raw CDP, 1:1 coords, non-US insert_text, Ctrl+L intercept. ✓
- **Phase 6 — Downloads** (DL-01..03): Browser-domain quarantine/block, metadata-only notify, no auto-forward. ✓
- **Phase 7 — Cleanup Reliability & Hardening** (SESS-04, SESS-06): sweeper (idle/absolute/grace), orphan sweep, ctx-bound goroutines, leak audit. ✓

</details>

### ✅ v2.0 Streaming Performance & WebRTC (Phases 8–14) — SHIPPED 2026-07-06

**Milestone goal:** cut streaming latency/bandwidth/CPU on a measured, incremental path (binary WS transport + codec tuning) then land a coexisting **WebRTC** high-performance path (WS binary retained as the always-available fallback). Measure-first; cgo acceptable; WebRTC = server-side JPEG→VP8 transcode (CDP emits jpeg/png only; pion is transport-only). An independent roadmap red-team pre-mortem is folded into the success criteria below.

#### Phase 8: Performance Instrumentation & Baseline
**Goal**: The current base64 render path is fully instrumented and a fixed, repeatable, network-honest workload captures a committed baseline that every later change is measured against — plus the reusable artifacts and published budget the WebRTC gate needs.
**Depends on**: Phase 7 (v1.0 complete)
**Requirements**: PERF-01, PERF-02, PERF-03, PERF-04, PERF-05
**Success Criteria** (what must be TRUE):
  1. A session emits per-stage metrics (capture→encode→marshal→send timing, encoded frame size, **server JSON-marshal/base64 CPU**, aggregate bandwidth) via structured logs and/or an endpoint (config-toggled); produced-vs-delivered FPS + latest-wins drop count are reported per session.
  2. A documented fixed workload produces a **committed baseline** — glass-to-glass latency, bandwidth, server encode/marshal CPU **and client decode CPU**, drops — with <10% run-to-run variance after warm-up trim, reported as p50/p95.
  3. Glass-to-glass latency is measured end-to-end via a **reusable latency-capture hook** (server seq/timestamp in frame metadata + client rAF), designed so the WebRTC path can drive it later.
  4. The harness supports `tc netem` and labels each metric localhost-valid (CPU/latency) vs network-dependent (bandwidth).
  5. Phase 8 emits the **reusable gate artifacts**: a committed JPEG-frame corpus from the workload, a standalone CPU-ms/frame helper (warm-up trim + percentiles) decoupled from the live stream, and a **published go/adjust CPU budget** (target CPU-ms/frame + concurrent-WebRTC-session count).
**Plans**: 3 plans

Plans:
- [x] 08-01: `internal/metrics` per-stage instrumentation (timing, size, server marshal/base64 CPU, bandwidth, FPS/drop) + log/endpoint surface + config toggle
- [x] 08-02: client latency hook (seq echo, rAF) + frame-metadata latency fields + `tc netem`-aware harness + metric localhost-vs-network labeling
- [x] 08-03: fixed-workload runner + captured/committed baseline (p50/p95, variance gate) + JPEG-frame corpus + CPU-ms/frame helper + published gate budget

#### Phase 9: Binary Frame Transport (Option B)
**Goal**: Frames ship as SPEC §11 Option B over the single-writer WS via a new `stream.Sink` seam and a forward-compatible capability handshake; the client decodes off-main-thread; measured bandwidth/CPU beats the frozen Phase-8 baseline; WS binary becomes the always-available fallback.
**Depends on**: Phase 8
**Requirements**: XPORT-01, XPORT-02, XPORT-03, XPORT-04, XPORT-05
**Success Criteria** (what must be TRUE):
  1. With `transport=ws-binary`, frames arrive as a `frame_meta` control message (carrying `seq` + server timestamp) + a `MessageBinary` JPEG payload; the canvas renders pixel-identically to base64, and the PERF-04 latency measurement survives the wire-format change.
  2. The client decodes via `createImageBitmap(Blob)`→`drawImage` off the main thread; no base64 in the hot path.
  3. Measured vs the **frozen Phase-8 baseline** (same workload), ws-binary reduces per-frame bytes (~33%) and the named CPU (client decode + server JSON-marshal/base64); numbers recorded.
  4. The single writer serializes all writes: the frame mailbox carries a `{meta, payload}` pair emitted back-to-back in ONE `writePump` select case (`MessageText` then `MessageBinary`, no interleave), latest-wins drops the **pair atomically** (seq matches); `SetReadLimit(1<<20)` preserved on the accept path + any Go measurement client (a >32 KiB frame survives E2E); `-race` clean.
  5. The server advertises a `caps` control message on connect (`binary`/`base64` now, `webrtc:false`); the client selects the wire format; transport mode (`auto`/`ws-binary`/`ws-base64`) is config/CLI-selectable; `ws-base64` still works; the seam extends to WebRTC **without a protocol change** (WS-wire-format ⟂ transport-family).
**Plans**: 3 plans

Plans:
- [x] 09-01: `stream.Sink` + `WSBinarySink` + `writePump` `{meta,payload}` pair (single-writer, atomic drop) + `frame_meta` schema (seq/ts) + `SetReadLimit` preservation
- [x] 09-02: `caps` handshake + transport-mode config/CLI + `ws-base64` fallback path
- [x] 09-03: client binary decode path (`createImageBitmap`) + measured comparison vs the frozen baseline

#### Phase 10: Codec Tuning
**Goal**: Codec/quality/FPS configurable; a measured JPEG-vs-WebP comparison (WebP via cgo libwebp, isolated behind a build tag) yields a documented, defensible default; the CGO_ENABLED=0 WS/JPEG fallback build stays intact.
**Depends on**: Phase 8 (metrics), Phase 9 (binary path)
**Requirements**: CODEC-01, CODEC-02, CODEC-03
**Success Criteria** (what must be TRUE):
  1. Codec (`jpeg`/`webp`), quality, and FPS cap are settable via config + CLI and take effect.
  2. A measured comparison on the fixed workload reports bandwidth (via `netem`), encode CPU, and a semi-objective quality proxy (SSIM/PSNR at matched bitrate) for JPEG vs WebP; the chosen default is documented with evidence; if the default codec/quality changes, a **new baseline record is re-captured and committed**.
  3. cgo (libwebp) is isolated behind a build tag; the default build enables it and a `CGO_ENABLED=0` build still compiles and streams the WS/JPEG fallback; the C-toolchain/libwebp requirement is documented.
**Plans**: 2 plans

Plans:
- [x] 10-01: codec abstraction (jpeg passthrough + webp via cgo, build-tag isolated) + quality/FPS knobs + `CGO_ENABLED=0` fallback-build check
- [x] 10-02: measured JPEG-vs-WebP comparison (SSIM/PSNR + encoded-size + encode CPU) + documented default (jpeg kept; webp opt-in) + no baseline re-capture (default unchanged)

#### Phase 11: WebRTC Feasibility Gate
**Goal**: Prove (or bound) the JPEG→VP8 transcode CPU cost against the Phase-8 budget *before* committing the WebRTC build — a clean decision deliverable that parameterizes Phases 12–13 and never strands a half-built phase.
**Depends on**: Phase 8 (gate artifacts + published budget)
**Requirements**: RTC-01
**Success Criteria** (what must be TRUE):
  1. Using the Phase-8 JPEG corpus + CPU-ms/frame helper, per-session JPEG→I420→VP8 transcode cost is measured (p50/p95 CPU-ms/frame) against the published go/adjust budget.
  2. A recorded **go/adjust decision** (typed `gate_result`) + a per-session CPU ceiling + a target concurrent-WebRTC-session cap — the values Phases 12–13 build to. *"Adjust" tunes the ceiling/cap; it never cancels WebRTC delivery (locked).*
**Plans**: 1 plan

Plans:
- [x] 11-01: transcode-cost microbench (decode→I420→VP8 via cgo libvpx on the corpus) + go/adjust decision (GO) + CPU ceiling + concurrent-session cap recorded

#### Phase 12: WebRTC Server Transcode & Lifecycle
**Goal**: The server produces a live per-session VP8 track from the screencast source (transcode + timing + keepalive + RTCP keyframes), enforces the concurrent-session cap, and tears down leak-free — verified without a browser client (loopback).
**Depends on**: Phase 11 (GO + budget), Phase 9 (`stream.Sink`)
**Requirements**: RTC-02, RTC-03
**Success Criteria** (what must be TRUE):
  1. The server transcodes CDP JPEG → I420 → VP8 (cgo libvpx) with wall-clock `media.Sample.Duration` and an **idle keepalive** (a static page stays live), feeds pion `WriteSample` gated on connection state, and handles RTCP keyframes (MediaEngine advertises `nack/pli` + `ccm/fir`; initial keyframe on connect; a forced PLI answered on the next still) — proven via a **no-client loopback** (a pion receiver decodes VP8, including on a static page).
  2. The measured ceiling is **enforced** as a runtime config cap (max concurrent WebRTC sessions); an over-cap session is shed to WS-binary.
  3. PeerConnection + encoder + RTCP-reader goroutines tear down leak-free on every session-end trigger (idle/absolute/grace/disconnect/explicit/**crash→Close→stopWebRTC**); goroutine/process baseline restored (pprof/pgrep), `-race` clean.
**Plans**: 2 plans

Plans:
- [x] 12-01: `internal/webrtc` — per-session PeerConnection + VP8 track + JPEG→I420→VP8 transcode + wall-clock Duration + idle keepalive + RTCP keyframe handling + `WebRTCSink`; no-client loopback verification
- [x] 12-02: session lifecycle (`stopWebRTC` between `cancel` and `launched.Stop`) + enforced concurrent-session cap (shed to WS-binary) + leak audit across triggers

#### Phase 13: WebRTC Signaling, Negotiation & Client
**Goal**: The client negotiates and renders the WebRTC VP8 stream (coexisting with the WS fallback) over the existing WS signaling, with config knobs and a falsifiable latency measurement.
**Depends on**: Phase 12 (server track + lifecycle)
**Requirements**: RTC-04, RTC-05
**Success Criteria** (what must be TRUE):
  1. SDP offer/answer + ICE ride the **existing** WS control channel (no second socket); the `caps` handshake flips `webrtc:true` and a Connected-gated sink switch selects WS-binary vs WebRTC (no new protocol vs Phase 9).
  2. The client renders the VP8 track (`RTCPeerConnection` `ontrack` → `<video>`), **coexisting** with and **falling back** to the WS binary path if WebRTC fails to connect.
  3. WebRTC enable/disable + encoder params (bitrate, keyframe interval) are settable via config + CLI and take effect.
  4. WebRTC glass-to-glass latency is measured against the PERF-04 hook (RTP-timestamp→rAF or webrtc-internals `inbound-rtp` jitterBufferDelay/framesDecoded), compared to the frozen baseline + prior shipped default — the low-latency claim is **falsifiable**.
**Plans**: 2 plans

Plans:
- [x] 13-01: WS signaling (offer/answer/ice control messages) + `caps` `webrtc:true` + Connected-gated sink switch + config/CLI knobs
- [x] 13-02: client `RTCPeerConnection`/`ontrack`/`<video>` + fallback-to-WS + WebRTC latency measurement + comparison

#### Phase 14: Invariant Re-verification & Leak Audit
**Goal**: Prove every v1.0 safety invariant survived the transport rework and no resource leaks across transports/triggers; no MVP regression.
**Depends on**: Phases 9, 10, 12, 13
**Requirements**: INV-01, INV-02
**Success Criteria** (what must be TRUE):
  1. v1.0 invariants re-verified against the reworked code: single-writer WS (`-race`), no remote HTML in the client DOM (UI-01), download quarantine (DL), SSRF guard (SEC-01), `SetReadLimit(1<<20)` preserved; the `CGO_ENABLED=0` fallback build compiles + streams WS/JPEG.
  2. A leak audit (pprof + pgrep) after many sessions per transport (base64, ws-binary, WebRTC) shows goroutine + process + PeerConnection counts return to baseline across all six teardown triggers, explicitly including Chromium **crash → Manager.Close → stopWebRTC**.
  3. No regression in the v1.0 MVP acceptance criteria (SPEC §20) under any transport mode.
**Plans**: 1 plan

Plans:
- [x] 14-01: invariant re-verification suite (across transports) + six-trigger leak matrix (incl. crash path) + `CGO_ENABLED=0` fallback-build check + SPEC §20 regression pass

### ✅ v3.0 Session Persistence via Isolated Contexts (Phases 15–20) — SHIPPED 2026-07-07

**Milestone goal:** Give each session a clean isolated browser context, and persist per-user browser state (cookies + per-origin localStorage) to an **encrypted SQLite** store keyed by an opaque **restore token**, so a returning user's session is restored — **persistence off by default** (no key → the ephemeral POC posture is unchanged). Locked: identity = restore-token (no accounts); storage = SQLite (pure-Go) + app-level AES-256-GCM (fresh nonce per record, key out-of-band); breadth = cookies + per-origin localStorage; Rod error-returning API. The v1.0/v2.0 safety invariants MUST survive the rework. **An independent roadmap red-team pre-mortem (2026-07-06) is folded into the requirements + success criteria below** (2 BLOCKER + 9 MAJOR + 3 MINOR — origin-tracking, all-origin capture APIs, the graceful-capture discriminator, restore/kiosk sequencing, the 16→16/17 split, nonce-per-record, off-by-default posture, and the Phase-15 net-new criterion).

**Premise note (resolve in discuss-phase 15):** GlassGate already isolates each session (own Chromium process + ephemeral `--user-data-dir`, deleted on `Manager.Close`) — so per-session isolation + wipe **already exist**. Phase 15's net-new is **origin-tracking + a capture/restore hook seam** and an explicit **incognito-vs-keep-profiles decision** (process-per-session + a context = overhead; shared-browser + N contexts = a real change to crash blast radius + per-`Launched` re-wiring). The net-new milestone value is the persistence (Phases 16–19).

#### Phase 15: Isolated Contexts & Origin Tracking
**Goal**: Apply a **dual-mode** per-session isolation mechanism — config-selectable `browser.isolation` = **`shared`** (default: one long-lived Chromium process + one incognito `BrowserContext` per session, resource-efficient) or **`process`** (one dedicated Chromium process per session with its own ephemeral profile, the v1.0/v2.0 model, stronger crash isolation). Add **origin-tracking** (record every top-level origin the session visits, via the per-page SSRF `HijackRouter`) as the precondition for per-origin capture/restore, expose the capture/restore hook seam, make the download-quarantine per-context in shared mode, and regression-check the existing wipe + lifecycle guarantees under **both** modes. *(Isolation fork resolved 2026-07-06 by the co-driver: support both, default shared, to save server resources; shared-mode crash blast radius is a documented residual risk mitigated by v3.0 persistence — see Phase 19 / PSEC-03.)*
**Depends on**: Phase 14 (v2.0 complete)
**Requirements**: ISO-01, ISO-02, ISO-03, ISO-04
**Success Criteria** (what must be TRUE):
  1. **[net-new]** A config knob `browser.isolation` selects `shared` (default) or `process`; shared mode boots one Chromium process and mints one incognito `BrowserContext` (+ one page) per session via the error-returning API; process mode is the unchanged dedicated-process path. Both wire the same per-page SSRF guard, viewport, screencast, and per-session download quarantine.
  2. **[net-new]** The session records every top-level origin it navigates to into a `Session` field (via the per-page SSRF `HijackRouter`); a test asserts the visited-origins list after a multi-origin navigation. Identical in both modes.
  3. **[net-new]** A capture/restore hook seam is present on the session's (context-scoped) browser handle for Phase 16.
  4. **[correctness/security]** In shared mode the download quarantine is **per-context** — `SetDownloadBehavior` is `BrowserContextID`-scoped and download events route only to the owning session; session A never observes session B's downloads or files.
  5. **[regression]** Two concurrent sessions share no cookies/localStorage/cache under **both** modes; ending a session fully wipes its state (shared → context disposed, `getBrowserContexts` count drops, no residual in-memory storage; process → dir removed, process dead) across all six triggers — verified, not assumed.
  6. `Manager.Create` still registers only on successful launch; `Manager.Close` stays idempotent + leak-free; `Manager.Shutdown` tears down the shared process (shared mode); the `LaunchFunc` seam still runs the registry lifecycle without a real Chromium; `-race` clean.
**Plans**: 3 plans

Plans:
- [x] 15-01: dual-mode isolation (`browser.isolation` config + CLI flag, validated) — shared-browser bootstrap (`browser.Shared`: process boot + incognito-context-per-session mint + dispose-context teardown) + Manager wiring (mode-selected launch + `Shutdown` closes shared process) + per-context download quarantine (BrowserContextID-scoped behavior + owning-session event routing); process mode unchanged; error-returning API
- [x] 15-02: origin-tracking `Session` visited-origins field via the per-page SSRF `HijackRouter` (Document-type requests) + capture/restore hook seam on the context-scoped browser handle; multi-origin nav test — both modes
- [x] 15-03: cross-session isolation + six-trigger wipe regression (arch-conditional: shared→context-dispose/`getBrowserContexts`; process→dir/PID) under both modes + `Manager.Create`/`Close`/`Shutdown`/`LaunchFunc` guarantees + `-race` + `CGO_ENABLED=0` builds

#### Phase 16: State Capture & Restore Mechanics
**Goal**: Build the correct capture + restore mechanics against a controlled local fixture — all-origin cookies via `Browser.GetCookies` (full `NetworkCookieParam`), per-origin localStorage over the ISO-04 origin list, and the cookies-before-nav / navigate-per-origin-before-localStorage restore ordering with the kiosk/SSRF sequencing resolved — isolated from any durable backend.
**Depends on**: Phase 15 (isolated context + origin-tracking + hook seam)
**Requirements**: STATE-01, STATE-03
**Success Criteria** (what must be TRUE):
  1. Capture produces a `BrowserState` = all-origin cookies (`Browser.GetCookies`, full `NetworkCookieParam` incl. `Secure`/`SameSite`/`HttpOnly`/expiry + session cookies) + localStorage for **every** ISO-04-tracked origin (navigate-per-origin and/or `DOMStorage.getDOMStorageItems`), via the error-returning API.
  2. Restore into a fresh session runs **before** the kiosk start-url nav (gating that goroutine), injects cookies before navigation, then per persisted origin navigates→injects localStorage→reloads; SSRF-guard handling for restore navs + blocked-origin behavior are defined; client streaming/input is suppressed until restore completes; the landing page is defined.
  3. Correctness is proven against a **controlled local `httptest` fixture** (auth cookie + localStorage) exercised via a test-injected seam key — no durable store yet.
**Plans**: 2 plans

Plans:
- [x] 16-01: `BrowserState` capture — `Browser.GetCookies` all-origin (full `NetworkCookieParam`) + per-origin localStorage over the ISO-04 origin list (navigate-per-origin)
- [x] 16-02: restore ordering (cookies→per-origin nav→localStorage→reload) + SSRF-honored + proven vs a local httptest fixture (capture→wipe→restore round-trip, cookie + localStorage)

#### Phase 17: Persistence Integration & Lifecycle
**Goal**: Integrate capture/restore into the real session lifecycle — a graceful-only capture hook (via a `Manager.Close` graceful/liveness discriminator, before browser `Stop`, on a non-canceled context), a `s.ctx`-bound periodic-snapshot goroutine, an in-process `Store` seam Phase 18 backs durably, restore-on-create wiring, and an end-to-end functional-equivalence demo.
**Depends on**: Phase 16 (capture/restore mechanics)
**Requirements**: STATE-02, STATE-04
**Success Criteria** (what must be TRUE):
  1. Capture fires on the five graceful triggers only (idle/absolute/grace/disconnect/explicit) — after the graceful decision, before `launched.Stop()`, on a context not derived from the canceled `s.ctx`; a crash does NOT attempt live capture.
  2. A `s.ctx`-bound periodic-snapshot goroutine snapshots at a config interval (canceled by `Close` like every other per-session goroutine); the teardown-vs-snapshot localStorage fidelity difference is documented; a crash loses at most the last snapshot.
  3. Capture/restore go through an in-process `Store` seam (Phase 18 backs it durably); restore-on-create is wired; a restored session is **functionally equivalent** against the controlled local fixture (the falsifiable acceptance gate).
**Plans**: 2 plans

Plans:
- [x] 17-01: `Manager.Close` graceful/liveness discriminator + pre-`Stop` capture on a non-canceled ctx + `s.ctx`-bound periodic-snapshot goroutine + in-process `Store` seam
- [x] 17-02: restore-on-create wiring + E2E functional-equivalence demo vs the local fixture

#### Phase 18: Encrypted Persistent Store (SQLite + AES-GCM)
**Goal**: Back the `Store` seam with a durable pure-Go SQLite store — AES-256-GCM at rest with a fresh nonce per record (key out-of-band, off by default), keyed by an opaque restore token with a client-facing issue/present flow, bounded retention — preceded by a lightweight crypto/security-design note so the crypto is shaped before it is coded.
**Depends on**: Phase 17 (`Store` seam + BrowserState lifecycle)
**Requirements**: STORE-01, STORE-02, STORE-03, PSEC-01, PSEC-02
**Success Criteria** (what must be TRUE):
  1. A lightweight **crypto/security-design note** (nonce-per-record, key-never-with-ciphertext, token entropy, retention window) is authored **before** the store is coded.
  2. State persists to a pure-Go SQLite DB (config/CLI path, created on first use), keyed by an opaque restore token (server issues + client presents; documented transport); an absent/unknown token yields a clean session; state survives a server restart; schema documented.
  3. The blob is AES-256-GCM-encrypted with a fresh random 96-bit nonce per encryption (`crypto/rand`, stored with the ciphertext) before insert; the DB alone leaks nothing; a missing/invalid key **fails closed = persistence off** (the default posture) — never a plaintext write.
  4. Retention is bounded (configurable TTL purge + documented cap); the `CGO_ENABLED=0` build still compiles + streams.
**Plans**: 3 plans

Plans:
- [x] 18-01: crypto/security-design note (nonce, key handling, token entropy, retention) — precondition
- [x] 18-02: pure-Go SQLite `Store` impl + schema (token→nonce+ciphertext, timestamps) + config/CLI path + off-by-default + `CGO_ENABLED=0` check; AES-256-GCM (nonce-per-record) + out-of-band key + fail-closed
- [x] 18-03: restore-token issue/present flow (transport; unknown→clean session) + retention (TTL purge + cap)

#### Phase 19: Persistence Threat Model & Hardening
**Goal**: Treat the store as the credential store it is — a threat model headlining the POC posture inversion, the co-located-key limitation, bearer-token theft, and nonce management; plus adversarial verification that credentials never reach the client or logs, a token reads only its own state, and the key fail-closed holds.
**Depends on**: Phase 18 (encrypted store)
**Requirements**: PSEC-03, PSEC-04
**Success Criteria** (what must be TRUE):
  1. A threat model documents assets, trust boundaries, at-rest/in-memory posture, and residual risks — explicitly the posture inversion (durable credential store vs SPEC §4/§8 ephemeral), co-located key (defends DB/backup theft, not host compromise), restore-token transport + bearer-theft = full multi-site hijack, and nonce management — tied to SPEC §4/§7/§22.
  2. Adversarial tests prove persisted credentials never appear in any client-bound message or log line, and a wrong/forged restore token cannot read another token's state.
  3. Token entropy/format resists guessing; the fail-closed key behavior (missing/invalid → persistence off) is exercised.
**Plans**: 2 plans

Plans:
- [x] 19-01: persistence threat model doc (posture inversion, co-located key, bearer-theft, nonce, residual risks)
- [x] 19-02: adversarial verification (no client/log credential leak; forged-token scoping; token entropy; fail-closed key) + M1-hash-PK hardening (hash(token) PK)

#### Phase 20: Invariant Re-verification & Leak Audit
**Goal**: Prove every v1.0 + v2.0 safety invariant survived the incognito/persistence rework and that isolated sessions with capture/restore leak nothing across all triggers — no MVP regression.
**Depends on**: Phases 15, 16, 17, 18, 19
**Requirements**: INV-03, INV-04
**Success Criteria** (what must be TRUE):
  1. v1.0+v2.0 invariants re-verified under **both** the isolated-context path and the save/restore path: single-writer WS (`-race`), no remote HTML in the client DOM (UI-01), download quarantine (DL), SSRF (SEC-01), `SetReadLimit(1<<20)`, WebRTC coexistence + WS fallback; both build legs compile + stream.
  2. A leak audit (pprof + pgrep) after many isolated sessions with capture/restore shows goroutine (incl. the named periodic-snapshot goroutine), Chromium-process, and DB-handle counts return to baseline across all six triggers (incl. crash); the browser-context metric is defined per the Phase-15 architecture choice.
  3. No regression in the SPEC §20 MVP acceptance criteria.
**Plans**: 1 plan

Plans:
- [x] 20-01: invariant re-verification (both paths, both build legs, `-race`) + six-trigger leak matrix (named snapshot goroutine + DB handles + context metric per arch) + SPEC §20 regression pass

### 🚧 v4.0 Adaptive Tile Streaming (KasmVNC-inspired) (Phases 21–26) — PLANNED

**Milestone goal:** Add a new **coexisting adaptive tile transport** — content-classified, dirty-rectangle tile encoding — as the primary path for document/desktop content, reserving VP8/WebRTC for detected video. The durable wins are **crisp text** (a per-tile ≤256-colour lossless/lossy classifier) and **no-freeze** (independent tile updates with a bounded-staleness refresh — no VP8-style keyframe dependency); the bandwidth win is **conditional** (real only on partial-repaint frames — CDP already change-gates whole frames) and is made explicitly falsifiable, never assumed. Pure-Go → ships in BOTH build legs. Measure-first: a throwaway gate (incl. encode CPU) must GO before build. Coexisting-transport discipline: tile is a negotiated tier; the ws-binary / ws-base64 / WebRTC paths stay. **An independent roadmap red-team pre-mortem (2026-07-07) is folded into the requirements + success criteria below** (3 BLOCKER + 6 MAJOR + 4 MINOR — near-lossless capture, encode-CPU gate, bounded-staleness refresh, per-attach baseline, value-prop reframe, and the P24 split — all folded).

**Root cause (UAT-confirmed):** VP8-always-on is the wrong tool for text (lossy DCT smears edges; inter-frame prediction freezes on a lost keyframe). See `docs/UAT-SESSION-2026-07-07.md` + `docs/BACKLOG.md` (source-verified KasmVNC parameters).

#### Phase 21: Tile-Transport Measurement Gate
**Goal**: Quantify the real headroom — clarity, bandwidth, AND CPU — on GlassGate's own content before building anything; a numeric GO/NO-GO that parameterizes Phases 22-26 and never strands a half-built phase (Phase-11 precedent).
**Depends on**: Phase 20 (v3.0 complete)
**Requirements**: MEAS-01, MEAS-02
**Success Criteria** (what must be TRUE):
  1. A throwaway harness captures consecutive CDP frames (bbc.com) in **four** regimes — idle / scroll / navigate / **partial-repaint** — under **near-lossless capture** (CAP-01 approach), tiles them (256×256, parameterized), hashes each, and reports per regime: % tiles changed/frame, the ≤256-colour vs >256-colour split, and changed-tile encoded bytes as a fraction of the full-frame JPEG. The colour-threshold (256) and tile-size are validated against real content (a text-tile >256 result reads as "capture must be near-lossless," not "tune the threshold").
  2. The harness measures full-frame decode + per-tile hash + changed-tile (re)encode CPU-ms/frame (p50/p95), stdlib PNG vs JPEG, via `perf/cpumsframe`, against the committed Phase-11 per-session CPU ceiling.
  3. A recorded numeric **GO/NO-GO `gate_result`**: GO requires the colour-split favours lossless text under near-lossless capture, the partial-repaint changed-tile bytes win, AND p95 encode+decode+hash CPU ≤ the Phase-11 ceiling. "Adjust" tunes tile-size/threshold/encoder; "NO-GO" re-scopes or stops. *(Thresholds pinned at plan-time against the committed baseline.)*
**Plans**: 1 plan

Plans:
- [ ] 21-01: throwaway tile-measurement harness (4 regimes, near-lossless capture, 256×256 tiles + hash) → change-rate + colour-split + changed-tile-bytes + decode/hash/encode CPU (PNG vs JPEG) + numeric GO/NO-GO gate_result

#### Phase 22: Tile Sink Core
**Goal**: A pure-Go dirty-tile `FrameSink` — near-lossless capture, decode→tile→hash→diff→classify→encode only changed tiles, bounded per-session dedup cache — verified server-side against the Phase-21 corpus (no client yet; the Phase-12 loopback precedent).
**Depends on**: Phase 21 (GO + validated params), Phase 9 (`FrameSink` seam), Phase 10 (codec seam)
**Requirements**: CAP-01, TILE-01, TILE-02, TILE-03, TILE-04
**Success Criteria** (what must be TRUE):
  1. When the tile transport is active the screencast captures at near-lossless quality (CDP `png` or JPEG q≈95–100); capture format is coupled to the active transport (WS-binary unchanged); the extra in-process decode cost is within the Phase-21 budget.
  2. Given two successive frames the Sink emits exactly the tiles whose content changed (unit-proven on synthetic + Phase-21-corpus frames); the diff **baseline is per-sink-instance, reset on construction** (an empty baseline ⇒ all tiles dirty = a full-tile frame); the Sink implements `keyframeForcer`. Tile hash is ≥64-bit (`hash/fnv`) with an adversarial collision test.
  3. Classification: a ≤256-colour tile encodes lossless (stdlib `image/png`, byte-identical decode); a >256-colour tile encodes lossy (stdlib `image/jpeg`, or cgo WebP) — early-exit colour count at 256, on the near-lossless pixels.
  4. A **per-session** content-addressed dedup cache reuses encoded bytes on recurring tile content and is memory-bounded (documented cap/eviction), proven not to grow unbounded over a long frame sequence.
  5. The tile encode path is a new decoded-image→bytes path (NOT `codec.Transform`); both `cgo` and `CGO_ENABLED=0` builds compile + run it (pure-Go png/jpeg; optional cgo webp behind a build tag); `-race` clean.
**Plans**: 3 plans

Plans:
- [ ] 22-01: near-lossless capture wiring (transport-coupled) + decode + tiling + ≥64-bit hash + per-attach diff baseline + `keyframeForcer` + changed-tile emit; server-side verification vs the P21 corpus
- [ ] 22-02: content classifier (≤256-colour early-exit) + pure-Go decoded-image encoders (png lossless / jpeg lossy, both legs) + optional cgo-webp tile path behind a build tag + `CGO_ENABLED=0` check
- [ ] 22-03: per-session bounded dedup cache (hash→bytes, LRU cap) + unbounded-growth guard test

#### Phase 23: Wire Format, Client Compositor & Negotiation
**Goal**: The tile transport works end-to-end in a real browser — per-frame N-tile envelope, canvas partial-redraw compositor, `caps` negotiation, and the bounded-staleness periodic refresh — the first phase a user can SEE tile-streamed browsing.
**Depends on**: Phase 22 (tile Sink core)
**Requirements**: WIRE-01, WIRE-02, WIRE-03, WIRE-04, WIRE-05
**Success Criteria** (what must be TRUE):
  1. One `FrameEnvelope` per frame carries N tile updates — `Meta` = a JSON manifest of tile rects + per-tile offset/length; `Payload` = the length-framed concatenation of tile blobs — fitting the current mailbox shape with no seam/pump change; latest-wins drops a whole frame's tiles atomically. `SetReadLimit(1<<20)` preserved.
  2. `web/client.js` composites each decoded tile onto the canvas at its offset (partial redraws); a full browse session renders pixel-correctly vs the ws-binary path; unchanged regions untouched; the canvas is pinned to server frame dims 1:1 and a resize forces a full-tile frame. UI-01 holds (images only).
  3. `caps` advertises the tile tier; the client selects it; transport mode config/CLI-selectable; the fallback chain tile→ws-binary→ws-base64 works; a forced fallback still streams; a fresh/reconnected client's first frame is always a full-tile frame (per-attach baseline + `keyframeForcer`).
  4. The Sink emits a full-tile refresh every N frames / T seconds (config-tunable) resetting the baseline; under `netem` loss/slowdown that forces mailbox drops, the canvas provably reconciles to pixel-correct within the refresh interval (the falsifiable no-freeze gate); a stale intermediate frame never permanently corrupts the canvas.
**Plans**: 3 plans

Plans:
- [ ] 23-01: per-frame N-tile binary envelope (manifest meta + concatenated payload, atomic drop, SetReadLimit preserved) + server-side pack
- [ ] 23-02: client canvas partial-redraw compositor (pinned dims, per-tile decode, resize→full refresh) + `caps` tile-tier negotiation + config/CLI transport mode + fallback chain
- [ ] 23-03: periodic full-tile refresh + per-attach baseline/keyframeForcer wiring + `netem`-forced-drop convergence test (no-freeze)

#### Phase 24: Adaptive Video-Mode Switch
**Goal**: Hold up across content types — detect real video and hand off to VP8/WebRTC, reverting on settle, without flapping and without assuming WebRTC is always available.
**Depends on**: Phase 23 (working tile transport), Phase 13 (WebRTC path)
**Requirements**: ADAPT-01
**Success Criteria** (what must be TRUE):
  1. Sustained near-cap production over a large changed-tile area (real video playback) triggers a hand-off to WebRTC/VP8; motion settling reverts to tile mode; hysteresis (enter/exit time+area thresholds) prevents flapping — demonstrated on a video-playback page vs a static document, reusing `internal/metrics` produced-FPS + the changed-tile-area signal.
  2. On `webrtc.ErrAtCapacity` (concurrent cap full) the session stays on tile (degraded video, documented) — no failure, no flap; the state machine treats "WebRTC unavailable" as a stable state.
**Plans**: 1 plan

Plans:
- [ ] 24-01: motion detector (produced-FPS + changed-tile-area) + hysteresis state machine + tile↔WebRTC hand-off/revert + ErrAtCapacity stay-on-tile

#### Phase 25: Measured Comparison & Default-Transport Decision
**Goal**: Decide, on measured evidence, whether tile becomes the default path — the milestone's central falsifiable claim.
**Depends on**: Phases 23, 24
**Requirements**: PERF-06, PERF-07
**Success Criteria** (what must be TRUE):
  1. On the `docs/benches.md` methodology, tile vs ws-binary vs WebRTC are measured across the four regimes: bytes (netem; tile-vs-WebRTC reported honestly), server encode+hash CPU, worst-case client decode+composite CPU (navigate/all-tiles), text SSIM, glass-to-glass nav latency, and the no-freeze drop-convergence test; committed baseline record.
  2. A documented default-transport decision (`gate_result`/`decision`) with explicit numeric criteria (SSIM ≥ ws-binary by ≥ε, partial-repaint bytes win ≥Z%, convergence under ≥W% loss, within the CPU ceiling → default; else selectable non-default tier); if the default changes, a new baseline is captured and committed.
**Plans**: 2 plans

Plans:
- [ ] 25-01: measured comparison harness (tile/ws-binary/WebRTC × 4 regimes) → bytes/CPU/SSIM/nav-latency/drop-convergence, committed baseline
- [ ] 25-02: numeric default-transport decision (gate_result) + baseline re-capture if the default changes

#### Phase 26: Invariant Re-verification & Leak Audit
**Goal**: Prove every v1/v2/v3 safety invariant survived the tile rework and the tile transport leaks nothing across all triggers — no MVP regression.
**Depends on**: Phases 22, 23, 24, 25
**Requirements**: INV-05, INV-06
**Success Criteria** (what must be TRUE):
  1. v1.0+v2.0+v3.0 invariants re-verified under the tile path (single-writer WS `-race`, UI-01, DL quarantine, SSRF, `SetReadLimit`, WebRTC coexistence + WS fallback, session isolation + encrypted persistence); both build legs compile + stream.
  2. A leak audit (pprof + pgrep) after many tile-transport sessions: goroutine + Chromium-process + DB-handle + the per-session dedup cache (bounded) + per-attach diff baseline (cleared) return to baseline / stay bounded across all six teardown triggers (incl. crash); SPEC §20 no regression.
**Plans**: 1 plan

Plans:
- [ ] 26-01: invariant re-verification (tile path, both legs, `-race`) + six-trigger leak matrix (dedup cache bounded + baseline cleared) + SPEC §20 regression pass

### 🚧 v5.0 Transparent Clipboard Sync (Phases 27–30) — PLANNED

**Milestone goal:** Add **transparent, bidirectional, plain-text clipboard sync** so copy/paste through GlassGate is indistinguishable from a native web page — GlassGate is an **access gateway**, so clipboard is expected user-intent data flow, gated only by the web platform's own rules (user gesture + secure context), never invented friction. The mechanism is **pure-CDP / pure-Go** (grant `Browser.setPermission` once per session context + seed via `Runtime.evaluate`(`navigator.clipboard.writeText`) + a REAL Ctrl+V via `Input.dispatchKeyEvent` for paste; an injected per-session `copy`/`cut` hook via `Page.addScriptToEvaluateOnNewDocument`+`page.Expose` for copy) — no OS clipboard binary, ships in BOTH build legs. It rides the existing seams (`controlMessage` read loop, single-writer `session.Send` pump, `internal/input`) as a purely additive control-message pair (no protocol bump). Rich-HTML/image clipboard and DLP/content policy are explicit future work; the pastejacking residual is a conscious, documented, minimized (text/plain, capped, logged) accepted risk. An independent roadmap red-team pre-mortem is folded into the success criteria below.

**Mechanism largely retired — ONE open verification (folded, red-team B2):** the paste/copy mechanism is **empirically validated** against headless Chromium 149.0.7827.196 (`.planning/research/STACK.md`) — but only for a **single** browser context. The load-bearing assumption the probe never exercised: whether **shared-mode** incognito `BrowserContext`s (the DEFAULT — N contexts in one Chromium process) have **independent clipboard buffers** (headless's async-clipboard store may be a single per-process `ui::Clipboard`, which would let session B `readText()` session A's seeded paste — an INV-07 leak). So there is NO full measurement-spike phase, but **P27 carries a mandatory pre-build buffer-isolation gate (CLIP-04)** before the seed path ships; a process-global result triggers a design fork (confine clipboard to `process` isolation / clear+re-seed per paste / partition) resolved in discuss-phase-27.

**Independent roadmap red-team folded (2026-07-09):** verdict needs-rework → all findings folded below (2 BLOCKER: Ctrl+V double-dispatch B1, shared-mode buffer isolation B2; 4 MAJOR: `writeText` copy-buttons M1, dedicated-Ctrl+V shape M2, one-shot echo guard M3, empty-no-op-at-P28 M4; 4 MINOR). See `gate_result G-v5.0-roadmap-redteam` in `REQUIREMENTS.md`.

#### Phase 27: Clipboard Channel + Local→Remote Paste
**Goal**: The first vertical slice a user can SEE — pasting local text into the isolated site fires the site's OWN paste handler; the additive control-message pair, payload bound, and config toggle land with it. (Foundation is only meaningful with a consumer, so it ships with paste.)
**Depends on**: Phase 26 (v4.0 complete); Phase 5 (`internal/input` CDP dispatch); the WS control loop (`controlMessage`/`readLoop`/`writePump`).
**Requirements**: CLIP-01, CLIP-02, CLIP-03, CLIP-04, PASTE-01, PASTE-02
**Success Criteria** (what must be TRUE):
  1. An additive control-message pair rides the forward-compatible envelope — `clipboard_paste{text}` (client→server) decoded in `readLoop`, `clipboard_content{text}` (server→client) pushed via `session.Send`; unknown-type tolerance preserved (no protocol bump); C→S dispatched inline (never writes the socket), S→C serialized through the single write pump — the single-writer invariant (#1) holds under `-race`. The `caps` handshake advertises a `clipboard` capability flag (additive), and the client gates ALL local-clipboard access on it — a clipboard-disabled server ⇒ the client never touches `navigator.clipboard` (folded MINOR-3).
  2. A `clipboard.enabled` config/CLI knob, **default true**: disabled ⇒ no permission grant, no hook, no clipboard message honored (v1–v4 no-clipboard posture unchanged). No per-transfer UI in either state.
  3. `web/client.js` captures the paste gesture, reads the local clipboard (`readText()`) on that gesture, sends `clipboard_paste{text}` — event-driven only (no polling); asserts `isSecureContext` + `navigator.clipboard` at init and degrades **loudly** (logged). **`clipboard_paste` is the SOLE paste driver (folded BLOCKER-1):** when clipboard is enabled the keydown handler SUPPRESSES the forwarded `key_down` for the paste combo (Ctrl/Cmd+V) so the only Ctrl+V the page sees is the server's post-seed dispatch — but it MUST NOT suppress Ctrl+**C** (the copy direction relies on the forwarded Ctrl+C firing the server-side `copy` event).
  4. On `clipboard_paste`, `Session.ClipboardPaste(text)` (mirror of `Session.Input`, nil-/closed-page-safe, never touches the socket) grants clipboard-read+write once via `Browser.setPermission` scoped to the session's `BrowserContextID`, seeds via `Runtime.evaluate`→`writeText`, then dispatches a **dedicated Ctrl+V (folded MAJOR-2)** — `WindowsVirtualKeyCode=0x56`, `Code="KeyV"`, **NO `Text`** on the ctrl-modified keydown, Control-down → V-down (+ keyups) — NOT the printable-key `KeyDown` path (which sets `Text`+VK=0 and inserts a literal 'v', not a paste). The paste relies on the user's prior forwarded focus gesture, so the E2E clicks-to-focus the target editable first (folded MINOR-4). Verified: one client Ctrl+V ⇒ exactly ONE page `paste` event (`isTrusted:true`) with the seeded text, on a paste-intercepting target (contenteditable / SPA), not just a plain `<input>`; `Input.insertText` = documented editable-field fallback.
  5. A hard payload cap (pinned at plan-time, ≤ `SetReadLimit(1<<20)`) is enforced client-side before send so an oversize paste never trips the uplink read limit / drops the socket; over-cap truncates/drops with a log, never wedges. Both build legs (`go build` + `CGO_ENABLED=0 go build`) compile + run the path (pure-CDP).
  6. **Shared-mode clipboard-buffer isolation gate (CLIP-04, pre-build, folded BLOCKER-2):** before the seed path ships, empirically confirm two incognito `BrowserContext`s in one shared-mode process have INDEPENDENT clipboard buffers (grant+seed ctxA; ctxB with its own grant cannot `readText` A's value). GO ⇒ proceed; process-global ⇒ the design fork above, resolved in discuss-phase-27.
**Plans**: 3 plans

Plans:
- [ ] 27-01: channel foundation — `clipboard_paste`/`clipboard_content` control-message pair + `Session.ClipboardPaste` seam + `clipboard.enabled` config (default on) + `clipboard` caps flag + payload bound; single-writer preserved; both legs; seam verification
- [ ] 27-02: shared-mode clipboard-buffer isolation verification gate (two-context probe: seed ctxA, assert ctxB with its own grant cannot `readText` it) → GO / design-fork; settles whether the seed path is safe under the DEFAULT isolation before it ships
- [ ] 27-03: client paste capture + SOLE-paste-driver (suppress forwarded Ctrl/Cmd+V only, NEVER Ctrl+C) + secure-context assert + caps-gated; server per-context permission grant + seed + DEDICATED Ctrl+V (VK 0x56, no Text) + click-to-focus; requireChromium E2E — one Ctrl+V ⇒ exactly one page `paste` with seeded text (contenteditable/SPA)

#### Phase 28: Remote→Local Copy
**Goal**: The second direction — text copied inside the isolated page reaches the user's LOCAL OS clipboard, via a per-session in-page copy/cut hook; the first phase a user can copy OUT of the gateway.
**Depends on**: Phase 27 (the clipboard channel + config + bound)
**Requirements**: COPY-01, COPY-02
**Success Criteria** (what must be TRUE):
  1. A per-session / per-`BrowserContext` capture-phase `copy`/`cut` hook (`Page.addScriptToEvaluateOnNewDocument` + a go-rod `page.Expose` binding) reads the selection — `getSelection().toString()` for DOM, `activeElement.value[selectionStart..selectionEnd]` for `<input>`/`<textarea>` — AND ALSO intercepts page-initiated `navigator.clipboard.writeText()`/`ClipboardItem` text (wrap the original, call it, forward the string), since modern "Copy" buttons call `writeText` directly and fire NO copy event (folded MAJOR-1). Each pushes one `clipboard_content{text}` via `session.Send` (single writer). The server-side SEED (PASTE-02) also calls `writeText`, so that self-trigger MUST be tagged for NORM-02 suppression. An empty/whitespace-only selection/writeText is a **no-op — never push `""`** (folded MAJOR-4, pulled forward). No `readText` polling; hook + binding session-scoped.
  2. On `clipboard_content`, `web/client.js` writes the text to the local OS clipboard via `navigator.clipboard.writeText()`; a not-focused rejection queues the last value and retries on the next `focus`/`visibilitychange` (never a silent drop); the text is treated as an opaque string written via `writeText` **only** — never `innerHTML`/DOM (UI-01 holds).
  3. Verified end-to-end (requireChromium) in its **automatable** form (folded MINOR-2): the client's own `navigator.clipboard.readText()` returns the byte-exact copied text (the E2E "client" is headless Chromium — an in-process buffer, not a desktop OS clipboard); a separate **manual UAT** step confirms the true desktop-OS-clipboard leg (paste into a native app). Both build legs.
**Plans**: 2 plans

Plans:
- [x] 28-01: per-session copy/cut hook + `writeText`/`ClipboardItem` interception (self-seed tagged for NORM-02) + selection extraction (DOM + text-field) + empty/whitespace no-op + `session.Send` push of `clipboard_content`
- [x] 28-02: client `clipboard_content` → `writeText` + retry-on-focus queue + UI-01 opaque-string; automatable E2E (client `readText` byte-exact) + manual-UAT note for the desktop-OS-clipboard leg

#### Phase 29: Bidirectional Hardening — Normalization & Echo Suppression
**Goal**: With BOTH directions live, make the channel robust — fuller text normalization + a correctly-scoped self-echo guard. (These traps are latent until both directions run; the empty-clipboard no-op already landed in P28.)
**Depends on**: Phases 27, 28 (both directions live)
**Requirements**: NORM-01, NORM-02
**Success Criteria** (what must be TRUE):
  1. Fuller normalization: canonical **LF** on the wire (no CRLF doubling across the Windows-client/Linux-Chromium boundary), **UTF-8 rune-safe** end-to-end (truncate on rune boundaries, never byte-slice), NUL/control chars handled defensively — multi-line Windows text + emoji/CJK round-trip byte-exact both ways. (The empty-clipboard no-op landed in P28.)
  2. **Correctly-scoped self-echo guard (folded MAJOR-3):** a **one-shot, short-window** guard consumed by the single expected read-back suppresses the write→`readText` self-echo that P28's `writeText` interception introduces (the server seed, or a value the client just wrote to its own clipboard) — it does NOT persistently value-equality-filter, and a user-**gesture**-initiated paste BYPASSES dedup entirely (the gesture proves intent). Regression: a copy of "foo" followed by a deliberate user re-paste of "foo" STILL pastes; no echo storm, no idle-CPU climb.
  3. The CLIP-02 size cap is the truncation point on BOTH directions (the server caps its push explicitly — the browser has no read limit, O26-B); over-cap truncates-with-marker / drops-with-log, never wedges the socket; both build legs.
**Plans**: 2 plans

Plans:
- [x] 29-01: fuller wire normalization (LF / UTF-8-rune-safe / control-char / oversize truncation), both directions, with unicode/CRLF/oversize round-trip tests
- [x] 29-02: one-shot short-window self-echo guard (user-gesture paste bypasses) + regression: copy-then-deliberate-re-paste of the SAME text still pastes; no storm

#### Phase 30: Isolation Regression & Security Gate
**Goal**: Prove every v1–v4 safety invariant survived the clipboard channel and the pastejacking residual is a documented, accepted, minimized risk — no MVP regression. (The milestone-close verification phase, mirroring the v2/v3/v4 close pattern.)
**Depends on**: Phases 27, 28, 29
**Requirements**: INV-07, INV-08
**Success Criteria** (what must be TRUE):
  1. All v1–v4 invariants re-verified with clipboard active: single-writer WS (`-race`), SSRF guard, download quarantine (clipboard proven text-only + size-capped ⇒ not a file-exfil path), **session isolation** — a cross-session test asserts the CLIP-04 clipboard-**buffer** isolation explicitly (buffer partition AND per-context permission-scoping, not merely "A can't read B"), incl. shared-mode incognito contexts — UI-01 (client `writeText`-only), and encrypted persistence unchanged (clipboard never captured/restored, never logged). The leak audit **enumerates the copy-hook `page.Expose`/`EachEvent(bindingCalled)` goroutine + per-session binding by name** (folded MINOR-1, matching the v3/v4 precedent). Both build legs compile + run; SPEC §20 shows no regression.
  2. The security review (`.planning/MILESTONE-SECURITY-REVIEW.md`) records the **pastejacking residual** as a conscious accepted risk: native-equivalent (any real tab can `writeText` on copy), constrained to `text/plain` only, size-capped (CLIP-02), with session-scoped clipboard event logging (direction + size, **NOT** content) as the seam the future DLP milestone attaches to — a documented decision, not a gap; DLP/content policy explicitly deferred.
**Plans**: 1 plan

Plans:
- [x] 30-01: isolation regression suite under clipboard (single-writer/SSRF/DL/session-isolation cross-session-buffer-leak/UI-01/persistence, both legs, `-race`) + copy-hook `bindingCalled` goroutine named in the six-trigger leak matrix + SPEC §20 regression pass + security-review record of the accepted pastejacking residual (text/plain enforcement + logging seam)


<details>
<summary>🚧 v6.0 Semantic DOM Transport — Feasibility POC (Phases 31–33) — GATE-FIRST, ADDITIVE-ONLY</summary>

Research: `.planning/research/v6.0/` (STACK/FEATURES/ARCHITECTURE/PITFALLS/SUMMARY — four researchers, HYBRID-ONLY directional verdict, integration seams re-verified vs real code). Decisions: `PROJECT.md` Key Decisions v6.0 + `REQUIREMENTS.md` `## Records` (D-v6.0-hybrid-expected, D-v6.0-additive-fidelity-first, O-v6.0-feasibility-gate). The pixel path stays the default, main, unchanged line throughout.

- **Phase 31 — DOM-Transport Feasibility Spike & Gate** (GATE-01/01a/02/02a/03; minimal DOM-01/03/04, ASSET-01, INPUT-01, INPUT-02-minimal, REL-01): the keystone. A throwaway-grade, **branch-isolated** end-to-end slice, measured on the SPA corpus against a **pre-registered GO/NO-GO/HYBRID rubric committed BEFORE the run** (GATE-02a — so the gate cannot soft-pass itself, BLOCKER-1), producing a committed **typed** GO/NO-GO/HYBRID-ONLY decision that parameterizes or cancels Phases 32-33. Mirrors the Phase-11 WebRTC gate — never strand a half-built transport; NO-GO is an honest close (spike reverted, nothing stranded).
  - Corpus adds an **anti-instrumentation page + a very-heavy framework app** (rrweb runs in the hostile target realm — a fidelity risk, MAJOR-2); metrics add **interaction+IME latency/echo** (MAJOR-1), **memory ×N under the default shared isolation** (MAJOR-1), and the **P2 ordered-delivery-under-storm signal** — steady-state vs monotonic growth for both the lossy+re-snapshot posture and a minimal bounded-ordered probe, which RESOLVES the REL-02 fork at the gate (MAJOR-4).
  - **ADDITIVE-ONLY guard (GATE-01a, BLOCKER-2):** the slice edits shared pixel-path dispatch (caps struct/advert, transport switch, `stream.Start` call site, `client.js` handleCaps/handleMessage, `config.go` switch), so Phase 31 asserts the DEFAULT pixel path (`ws-binary` + `tile`) still streams unregressed — a pixel smoke test + both legs green — BEFORE the DECISION is recorded (compile-green ≠ behavior-green).
  - Success: the slice mirrors a real page's DOM to the client live (rebuilt in a sandboxed iframe); corpus measurements captured + committed; the **typed** DECISION scores per-content-class GO/NO-GO/HYBRID against the pre-registered rubric; the pixel path is proven unregressed (smoke + both legs).
- **Phase 32 — DOM Producer, Asset Proxy & Reliable Delivery** (DOM-01/02/03/04, ASSET-01/02, INPUT-01/02, REL-01/02; CONTINGENT on P31 GO/HYBRID): productionize `internal/dom` (rrweb-record injection + event forwarding + server-side URL rewrite + periodic re-snapshot), the `/proxy/{session}` route (browser-mediated fetch inside the hijack guard), `caps.Dom`/`"dom"` negotiation, the wire messages, the `web/dom-client.js` sandboxed-iframe rebuild, input targeting + watertight native-interaction suppression, reliable-enough delivery (escalate to `Session.SendDOM()` only if the gate proved re-snapshot insufficient).
  - Success: `--transport dom` gives a faithful live mirror of the **GO-class content named in the decision** (HYBRID/unfaithful classes are knowingly-degraded until Phase 33 adds fallback — MINOR-2) with interaction round-tripping to the server; proxied subresources render; no desync under normal use; both build legs green.
- **Phase 33 — Hybrid Fallback, Coexistence & Invariant Re-verification** (HYBRID-01/02, INV-09/10; CONTINGENT — runs on EVERY non-NO-GO outcome, MAJOR-3, since canvas/video are structural walls so "full-GO with no fallback" is not available): automatic pixel-fallback for DOM-unfaithful content via a **new DOM content-type detector** (identifies canvas/WebGL/`<video>`/cross-origin-iframe/closed-shadow subtrees) that reuses ONLY the v4.0 `videoModeController` hysteresis + server-initiated-handoff plumbing (NOT its pixel motion/changed-area signal — MAJOR-5); coexistence + `caps` negotiation with the pixel default unchanged; full v1–v5 invariant re-verification (both legs, `-race`, six-trigger leak matrix incl. the injection/binding goroutine, SSRF incl. `/proxy`, SPEC §20); the enumerated-deferred reconstruction attack surface written into the milestone security review.
  - Success: canvas/video/cross-origin content falls back to pixels automatically (no blank/garbage mirror); every invariant re-verified green on both legs; the isolation gap documented as accepted-and-deferred.

</details>

### 🚧 v6.1 DOM Transport — Speed, Robustness & Clipboard (Phases 34–38) — PLANNED

**Milestone goal:** Make the v6.0 branch-only DOM transport actually usable for the GO/HYBRID content classes
it won — fast subresource loading, smooth progressive DOM loading/first-paint, working bidirectional clipboard
in DOM mode, robust streaming — driven by observed pain running the real `ssbp --transport dom` binary.
UX-focused + **branch-experimental** (NOT merged to `main`; the merge-gate hardening INV-09/INV-10/HYBRID stays
deferred debt D6.0-1/D6.0-2). ADDITIVE-ONLY; measure-first (LOOPBACK-VALID counters/ratios, not latency);
fidelity-first (isolation preserved, not weakened); both build legs green. **An independent roadmap red-team
(`G-v6.1-roadmap-redteam`, approve-with-folds, 11 findings) is folded into the success criteria below.**

#### Phase 34: DOM-Transport UX/Perf Baseline & Gate
**Goal**: A committed loopback-valid baseline of the DOM-over-WS experience so every later speed/smoothness
claim is measured, with recorded targets for the biggest levers before building.
**Depends on**: v6.0 (Phase 32).
**Requirements**: MEAS-03
**Success Criteria** (what must be TRUE):
  1. `perf/domgate` (extended) captures, per GO/HYBRID class (static-doc, dashboard, wikipedia-article,
     infinite-scroll + a local heavy fixture): glass-to-first-paint; initial-snapshot bytes + wire-byte ratio;
     subresource waterfall (count / bytes / **redundant-fetch count** / **connection-reuse + TLS-handshake
     count**); steady-state bytes + server CPU; reload/reconnect re-render outcome. p50/p95, <10% warmed
     variance on the deterministic signals. Committed.
  2. A live `bbc.com` latency run is captured **separately and labeled network-dependent/qualitative** (NOT a
     variance-bound metric); the clipboard-absent state is recorded as the Phase-37 "before".
  3. A recorded optimization target for the two biggest deterministic levers (redundant-fetch/assets-settled,
     first-paint) — this is optimization, not a feasibility GO/NO-GO.
**Plans**: 1

#### Phase 35: Asset Proxy Speed
**Goal**: Fast subresource loading via connection reuse + a correct, safe cache + amortized cookie fetch —
measured against Phase 34, with the `/proxy` SSRF/egress boundary preserved AND its redirect gap closed.
**Depends on**: Phase 34.
**Requirements**: ASSET-03, ASSET-04, ASSET-05
**Success Criteria** (what must be TRUE):
  1. `/proxy` uses one shared keep-alive `http.Client`/`Transport` (HTTP/2, tuned conns); its `CheckRedirect`
     re-applies the scheme allow-list + `security.HostIsBlocked` on **every** hop (closing the current
     initial-target-only SSRF gap), and a missing/empty upstream Content-Type is handled conservatively.
     Measured connection-reuse / fewer TLS handshakes vs baseline; timeout/size caps intact.
  2. A bounded server-side asset cache keyed on **URL + a hash of the exact Cookie header** (never origin-only)
     eliminates redundant re-fetches (measured count), bypasses on `Set-Cookie`/`Cache-Control: private|no-store`
     /`Vary`, revalidates via ETag/Last-Modified, LRU-caps; the per-asset `page.Cookies()` CDP round-trip is
     amortized with explicit invalidation (short per-origin TTL + invalidate on nav / seen `Set-Cookie`). No
     cross-user leak and no cross-site cookie leak (both re-checked); cookie correctness proven vs a
     **cookie-bearing local fixture**.
  3. The ASSET-05 Service-Worker-vs-rewrite fork is resolved as a typed decision — **pre-registered outcome =
     REJECT for v6.1** (a control-plane-origin SW widens the client surface → deferred INV-10); the in-place
     rewrite is optimized instead. Either way `/proxy` egress stays SSRF/scheme/MIME/size-bounded.
**Plans**: 2–3

#### Phase 36: DOM Loading UX & First-Paint
**Goal**: Make the load feel fast + smooth — payload-only snapshot compression, a loading state, reveal on
first real paint, progressive fill — measured first-paint improvement, no reconnect regression, pixel bytes
untouched.
**Depends on**: Phase 34 (baseline); benefits from Phase 35.
**Requirements**: LOAD-01, LOAD-02, LOAD-03
**Success Criteria** (what must be TRUE):
  1. The initial `dom_snapshot` is compressed **only at the DOM-producer payload layer** (before
     `SendFrameEnvelope`), signaled by a `domSnapshotMeta.enc` field + an additive `caps.domDeflate` flag; the
     client decompresses; **envelope-layer + WS `permessage-deflate` compression are NOT used** (they would
     change the shared pixel-frame wire bytes → INV-11). Measured wire-byte ratio + server-CPU delta on the
     heavy corpus; both build legs; an old client (no `domDeflate`) still works.
  2. The client shows a loading state connect→first-paint and reveals the mirror only on the first non-blank
     snapshot (blank-then-pop gone); F-32-reconnect / F-32-iframe-flood fixes intact (regression check).
  3. Measured **first-paint/reveal** improvement vs the Phase-34 baseline (LOAD-03 owns first-paint;
     assets-settled is ASSET-04's metric — re-baselined after Phase 35 where reported here); progressive fill
     without reflow jank.
**Plans**: 2

#### Phase 37: Clipboard in DOM Mode
**Goal**: Bidirectional clipboard in DOM mode — copy real selectable text out of the mirror + paste local text
into the server's real page — honoring the v5.0 isolation/normalization guardrails. Spike-first (the naive
resolution is physically blocked).
**Depends on**: Phase 32 (DOM tier). Independent of 35/36.
**Requirements**: CLIP-05, CLIP-06, CLIP-07
**Success Criteria** (what must be TRUE):
  1. **Copy-out**: the user selects text in the mirror and it reaches the LOCAL OS clipboard via
     **programmatic selection** — parent JS (allow-same-origin) using `caretRangeFromPoint` + `Range` +
     `getSelection()` inside the inert mirror doc, driven by overlay pointer gestures, + a Ctrl/Cmd-C
     interception calling `navigator.clipboard.writeText`. NOT native selection (the overlay + `inert` +
     capture-suppress block it); the overlay-relaxation path is rejected (regresses INPUT-02). Works under
     EITHER isolation. Proven E2E. A spike plan precedes the build.
  2. **Paste-in**: local clipboard text pastes into the server's REAL page firing the site's own `isTrusted`
     paste (v5.0 seed + dedicated Ctrl+V), wired into `dom-client.js`. E2E proof runs under **`--isolation
     process`** (the `ClipboardEffective = clipboard.enabled && isolation=="process"` gate; the domgate
     default `shared` drops paste); its interaction with D6.0-4 (process-mode orphan-on-exit) is noted.
  3. Guardrails: DOM paste-in is **inert by design under default `shared` isolation**; copy-out (client-side)
     does not touch the server clipboard buffer; LF/UTF-8/256 KiB normalization both ways; no self-echo;
     `caps`-advertised (non-clipboard client no-ops); reconstruction stays inert (UI-02).
**Plans**: 3 (spike + 2 build)

#### Phase 38: Stream Robustness & ADDITIVE-ONLY Re-verification (closes v6.1)
**Goal**: Harden + regression-lock DOM stream robustness and re-verify the ADDITIVE-ONLY + preserve-isolation
guardrail — closing the milestone.
**Depends on**: Phases 35, 36 (hard); Phase 37 (**soft** — the clipboard↔INPUT-02 re-verify only if 37 landed;
REL-03/04/05 + the pixel/build-leg re-verify depend only on 35/36, so a clipboard stall never blocks the close).
**Requirements**: REL-03, REL-04, REL-05, INV-11
**Success Criteria** (what must be TRUE):
  1. An **automated regression against a LOCAL heavy fixture** (in `perf/domgate/corpus`, requireChromium,
     `-p 1`-safe) reproduces + locks the F-32-reconnect + F-32-iframe-flood conditions (prompt re-render, no
     blank/flicker/browser-accumulation); a live `bbc.com` run stays a **manual smoke only** (non-deterministic
     → never an automated-suite dependency).
  2. Heavy/churny stability: bounded client heap/CPU + no flicker under sustained mutation (on the
     REL-02-proven cap-16 drop-oldest control mailbox); a mutation storm degrades gracefully (no crash/wedge);
     REL-01 re-snapshot cadence tuned (adversarial re-snapshot volume bounded); measured `drift=0` sustained on GO/HYBRID.
  3. INV-11 ADDITIVE-ONLY re-verify: pixel smoke (`ws-binary` + `tile`, incl. real-Chromium
     `TestTileBrowserPixelCorrectVsWSBinary`) green; both build legs green; the DOM safety posture preserved on
     the new paths — INPUT-02 (incl. the CLIP-05 selection change), ASSET-02 (incl. the shared-client per-hop
     redirect re-check + cross-user cache-leak prevention), UI-02 (incl. LOAD-01 decompression + CLIP glue).
     Explicit note: the full v1–v5 INV-09 re-verify remains the deferred merge-gate (D6.0-1), NOT done here.
**Plans**: 1–2

## Progress

**Execution Order:** 1 → 2 → 3 → 4 → 5 → 6 → 7 → 8 → 9 → 10 → 11 → 12 → 13 → 14 → 15 → 16 → 17 → 18 → 19 → 20 → 21 → 22 → 23 → 24 → 25 → 26 → 27 → 28 → 29 → 30 → 31 → [32 → 33 contingent on the Phase-31 gate]

| Phase | Milestone | Plans Complete | Status | Completed |
|-------|-----------|----------------|--------|-----------|
| 1. Transport & Session Skeleton | v1.0 | 1/1 | Complete | 2026-07-05 |
| 2. Per-Session Browser Lifecycle | v1.0 | 1/1 | Complete | 2026-07-05 |
| 3. Navigation & SSRF Safety | v1.0 | 1/1 | Complete | 2026-07-05 |
| 4. Rendering Pipeline | v1.0 | 1/1 | Complete | 2026-07-05 |
| 5. Input (Mouse, Keyboard, Resize) | v1.0 | 1/1 | Complete | 2026-07-05 |
| 6. Downloads | v1.0 | 1/1 | Complete | 2026-07-05 |
| 7. Cleanup Reliability & Hardening | v1.0 | 1/1 | Complete | 2026-07-05 |
| 8. Performance Instrumentation & Baseline | v2.0 | 3/3 | Complete | 2026-07-05 |
| 9. Binary Frame Transport (Option B) | v2.0 | 3/3 | Complete | 2026-07-05 |
| 10. Codec Tuning | v2.0 | 2/2 | Complete | 2026-07-06 |
| 11. WebRTC Feasibility Gate | v2.0 | 1/1 | Complete | 2026-07-06 |
| 12. WebRTC Server Transcode & Lifecycle | v2.0 | 2/2 | Complete | 2026-07-06 |
| 13. WebRTC Signaling, Negotiation & Client | v2.0 | 2/2 | Complete | 2026-07-06 |
| 14. Invariant Re-verification & Leak Audit | v2.0 | 1/1 | Complete | 2026-07-06 |
| 15. Isolated Contexts & Origin Tracking | v3.0 | 3/3 | Complete | 2026-07-06 |
| 16. State Capture & Restore Mechanics | v3.0 | 2/2 | Complete | 2026-07-06 |
| 17. Persistence Integration & Lifecycle | v3.0 | 2/2 | Complete | 2026-07-06 |
| 18. Encrypted Persistent Store | v3.0 | 3/3 | Complete | 2026-07-06 |
| 19. Persistence Threat Model & Hardening | v3.0 | 2/2 | Complete | 2026-07-06 |
| 20. Invariant Re-verification & Leak Audit | v3.0 | 1/1 | Complete | 2026-07-07 |
| 21. Tile-Transport Measurement Gate | v4.0 | 0/1 | Planned | - |
| 22. Tile Sink Core | v4.0 | 0/3 | Planned | - |
| 23. Wire Format, Client Compositor & Negotiation | v4.0 | 0/3 | Planned | - |
| 24. Adaptive Video-Mode Switch | v4.0 | 0/1 | Planned | - |
| 25. Measured Comparison & Default Decision | v4.0 | 0/2 | Planned | - |
| 26. Invariant Re-verification & Leak Audit | v4.0 | 0/1 | Planned | - |
| 27. Clipboard Channel + Local→Remote Paste | v5.0 | 0/3 | Planned | - |
| 28. Remote→Local Copy | v5.0 | 0/2 | Planned | - |
| 29. Bidirectional Hardening (Normalization & Echo) | v5.0 | 0/2 | Planned | - |
| 30. Isolation Regression & Security Gate | v5.0 | 0/1 | Planned | - |
| 31. DOM-Transport Feasibility Spike & Gate | v6.0 | gate | Complete — HYBRID-ONLY | 2026-07-10 |
| 32. DOM Producer, Asset Proxy & Reliable Delivery | v6.0 | 1/1 | Complete — pass_with_debt | 2026-07-10 |
| 33. Hybrid Fallback, Coexistence & Invariant Re-verification | v6.0 | 0/- | Planned (contingent on P31) | - |
| 34. DOM-Transport UX/Perf Baseline & Gate | v6.1 | 1/1 | Complete — passed | 2026-07-10 |
| 35. Asset Proxy Speed | v6.1 | 0/2–3 | Planned | - |
| 36. DOM Loading UX & First-Paint | v6.1 | 0/2 | Planned | - |
| 37. Clipboard in DOM Mode | v6.1 | 0/3 | Planned | - |
| 38. Stream Robustness & ADDITIVE-ONLY Re-verification | v6.1 | 1/1 | Complete — built (qa pending) | 2026-07-10 |

## Future Optimizations (for discussion — not scheduled)

- **Adaptive frame refresh (content-diff gating).** Only send/refresh a frame when
  it actually differs from the previous one — skip identical/near-identical frames
  to save bandwidth + CPU. *Partially true today, honestly:* (1) CDP
  `startScreencast` emits only on **compositor repaint**, so a genuinely static page
  naturally stops producing frames (source-level change gating — a still page ≈ 1
  frame); (2) the latest-wins mailbox + FPS cap bound throughput but do **not**
  dedupe by content; (3) there is **no explicit inter-frame pixel-diff / "identical
  frame" skip** in GlassGate on the JPEG/WS path; (4) the Phase-12 **VP8** path gets
  this largely for free — inter-frame P-frames encode only the changed regions, so a
  near-static scene already costs few bytes. Possible future work: an explicit
  content-hash/compare skip on the WS/JPEG path, or region-of-change detection to
  cut bytes further. Seeded 2026-07-06 from a co-driver idea; validate the "already
  works this way" parts before building anything.

## Records

```yaml
gate_result:
  record_author: engineer
  accountable_owner: architect
  id: G-v4.0-p21-tile-measurement
  kind: implementation_gate
  gates_subject: phase-21-tile-transport-measurement-gate
  evaluator: perf/cmd/tilebench
  verdict: pass_with_debt
  status: accepted
  remediation_owner: architect
  method:
    - "hermetic pure-Go replay of the committed perf/corpus-tiles/ corpus (4 regimes × 2 near-lossless capture formats — CDP png + jpeg-q95, 1366×768, ≥30 jpeg / ≥16 png frames/regime) — change-rate (FNV-1a diff) + ≤256-colour split (EncodeManagerBPP.cxx early-exit classifier) + changed-tile bytes vs full-frame q70 + decode/hash/encode CPU-ms/frame via perf/cpumsframe; 256×256 primary + 128×128 sensitivity; no browser, no server, no port bind"
    - "CPU ADJUST (marginal, at parity) — primary 256×256 PNG-capture combined p95* = 33.93 ms/frame (worst regime: navigate ≈100%-re-encode; scroll 33.5) is essentially AT the 33.333 ms/frame Phase-11 ceiling (over by 0.6 ms, inside the wall-clock run-to-run variance of ~34–43 ms observed on this busy host). Sustained regimes (idle 20.5, partial 10.0) are comfortably under; the mixed classifier keeps combined ~34 ms where an all-PNG re-encode is 79–117 ms; the 128 tile is measured WORSE (49 ms). The tile path costs ~what the VP8 transcode we already pay costs (thesis holds). Knob: per-session concurrency cap ~3 (raises the derived per-frame ceiling to 44.4 ms) for margin; navigate is an occasional transient in practice, not sustained."
    - "Clarity ADJUST-by-rule / MEETS-INTENT-on-adjudication — text regimes (idle+navigate) under PNG: ≤256 lossless-eligible = 38.9% @256 (below the 50% bar) but 60.3% @128. Adjudication (in the gate .md): the shortfall is PHOTO DENSITY, not a classifier failure — the synthetic KNOWN-text control (partial-repaint) is 94.4% ≤256 @256, navigate's article BODY rows are 53–58% @256 (only the masthead/hero top row drags it to 38.5%), the near-256 tail ~11% (<15%) shows clean separation, and 128's extra ≤256 tiles are 69–89% FLAT solid/sky (splitting photos), only 11–31% text-like. TILE-02 text-clarity MEETS intent at 256×256; the ≤50% bar was calibrated without photo density. Recommendation: keep 256×256 (NOT 128), near-lossless PNG capture. CAP-01 confirmed on the hermetic partial-repaint (identical content): ≤256 is +33 pts higher under PNG than JPEG-q95 — capture must be near-lossless, never tune the 256 threshold."
    - "Bandwidth GO — partial-repaint changed-tile bytes = 3.7% (jpeg) / 2.3% (png) of the full-frame q70 baseline, far under 40%; idle ≈0%, scroll/navigate ≈100–130% as expected (non-gating). The falsifiable localized-repaint bytes claim HOLDS."
    - "Overall ADJUST (no sub-metric NO-GO): the tile transport IS worth building (Phases 22–26). Build to near-lossless PNG capture (CAP-01), 256×256 KasmVNC-default tiles, the mixed stdlib-PNG(≤256)/JPEG-q70(>256) classifier, and a measured per-session concurrency cap of ~3; treat CPU as at-parity with VP8 (navigate transient is the only over-ceiling case)."
  pass_with_debt_details:
    accepted_debt:
      - "ADJUST (not clean GO): CPU at parity — navigate p95 33.93 ms/frame vs the 33.333 ms Phase-11 ceiling (within run-to-run noise); mitigated by a per-session concurrency cap of ~3 (derived per-frame ceiling 44.4 ms)"
      - "clarity ≤256 aggregate 38.9% @256 is below the 50% bar but adjudicated as photo-density (synthetic text control 94%, body rows 53–58%, near-256 tail 11%, 128-recovery 69–89% flat) — TILE-02 meets intent at 256×256; keep 256, do not drop to 128"
    acceptance_basis: "no sub-metric is NO-GO → the tile transport is worth building (Phases 22–26). GO/ADJUST/NO-GO is the phase's human-facing measure-gate vocabulary (perf/tile-measurement-gate.md); ADJUST maps to pass_with_debt in the typed ledger (cf. Phase-11 GO→pass). Validated params Phases 22–26 build to: tile_size=256, colour_threshold=256, encoder=mixed stdlib PNG(≤256)/JPEG-q70(>256) [TILE-04, both legs], capture=near-lossless PNG (CAP-01; jpeg-q95 fallback), recommended concurrent-session cap=3, measured CPU headroom=-0.6 ms/frame"
  evidence_refs:
    - perf/tile-measurement-gate.json
    - perf/tile-measurement-gate.md
    - perf/corpus-tiles/README.md
    - .planning/phases/21-tile-transport-measurement-gate/21-01-SUMMARY.md
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-v4.0-roadmap-redteam
  kind: design_gate
  gates_subject: roadmap-v4.0
  evaluator: V40RoadmapRedTeam (independent pre-mortem subagent)
  verdict: pass
  status: accepted
  method:
    - "independent adversarial pre-mortem of the drafted phases 21-26, grounded in the actual transport code (internal/session, internal/stream, internal/webrtc, internal/codec, web/client.js); verdict sound-with-folds; 3 BLOCKER + 6 MAJOR + 4 MINOR, all folded before approval"
    - "B1 capture is already lossy JPEG q70 (screencast.go) -> PNG re-encode recovers no crispness + JPEG ringing inflates the tile colour count, misrouting text to lossy -> new CAP-01 near-lossless capture + P21 measures colour-split under near-lossless"
    - "B2 P21 measured change-rate/colour-split but NOT encode/decode/hash CPU (the one uncertain cost; seed Q3) -> new MEAS-02 gates p95 encode+decode+hash CPU <= Phase-11 ceiling before build"
    - "B3 diff baseline advances on produce while the latest-wins mailbox drops envelopes invisibly -> dropped deltas never retransmit -> 'no keyframe cannot freeze' false -> new WIRE-05 periodic full-tile refresh + PERF-06 drop-convergence test"
    - "M1 per-session baseline + SetSink reconnect seeding = blank/partial first frame -> baseline per-sink-attach (reset on construct) + keyframeForcer; dedup cache stays per-session (TILE-01/03/INV-06)"
    - "M2 bandwidth over-claimed (CDP already repaint-gates; VP8 P-frames already region-diff) -> reframe value-prop to clarity+no-freeze primary + partial-repaint P21 regime + falsifiable bytes claim (MEAS-01/PERF-06)"
    - "M3 draft P24 bundled dynamic-quality + video-switch -> defer dynamic per-region quality to v4.1; P24 = video-mode switch only (ADAPT-01)"
    - "M4 video hand-off ignored the WebRTC concurrent cap -> ADAPT-01 stays-on-tile on ErrAtCapacity; M5 gates not numeric -> Phase-11-style numeric thresholds (MEAS-02/PERF-07); M6 codec.Transform is whole-frame-[]byte-in + EncodeWebP is cgo-only -> TILE-04 new decoded-image png/jpeg encode path (both legs) + optional cgo webp"
    - "minors: m1 >=64-bit tile hash + collision test (TILE-01); m2 canvas pinned to server dims + resize->full refresh (WIRE-02); m3 PERF-06 measures worst-case client decode fan-out; m4 dedup cache is P22's last plan"
  evidence_refs:
    - agent://V40RoadmapRedTeam
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  author: architect
  id: D-v4.0-transport-default
  subject_ref: config.Streaming.Transport (shipped default)
  statement: >
    tile becomes the shipped DEFAULT transport for document content (config.Defaults +
    configs/ssbp.yaml transport=tile); the Phase-24 adaptive detector hands sustained video
    off to WebRTC/VP8; ws-binary/auto remain available via explicit config (operator escape hatch).
  chosen: >
    tile-as-default for document content (config.Defaults + configs/ssbp.yaml transport=tile),
    with the Phase-24 adaptive WebRTC/VP8 hand-off for detected video and ws-binary/auto retained
    as the explicit escape hatch.
  why: >
    All four PINNED D-05 criteria (fixed in 25-CONTEXT before the numbers were read) passed on the
    25-01 committed + QA-verified baseline (perf/tile-comparison.{json,md}, deterministic, bit-identically
    reproduced): (1) text SSIM tile 0.9997 >= ws-binary 0.9979 (epsilon=0, text-dominant partial-repaint
    frame, 94.4% <=256-colour); (2) partial-repaint bytes tile 9.2 KB vs ws-binary 120 KB = ~92% win
    (>=Z=50%); (3) no-freeze convergence PASS (canvas reconciles within the refresh bound under forced
    drops, TestTileBrowserDropConvergence); (4) server encode+hash CPU tile p95 max 17.8 ms <= the 33.333
    ms/frame Phase-11 ceiling at the recommended concurrency cap 3. Honest residuals weighed by the co-driver:
    tile LOSES bytes on high-motion (scroll +18%, navigate +27% vs ws-binary; ~2.5x vs VP8) — mitigated by
    the Phase-24 hand-off but transient scroll may not trip video-mode; server CPU is under-ceiling but not
    cheaper than ws-binary. Ratified by the co-driver (2026-07-08) as a product posture change. Evidence:
    perf/tile-comparison.{json,md}, 25-01-SUMMARY.md, 25-VERIFICATION.md.
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: tile ships selectable non-default coexisting tier (D-07); ws-binary/auto stays default
      reason: >
        the conservative fallback was offered but NOT chosen — all four pinned criteria passed, so the
        measure-first rule earns tile-as-default; the co-driver accepted the high-motion byte residual as
        mitigated by the adaptive WebRTC hand-off.
  required_postcondition:
    - "config.Defaults().Streaming.Transport == tile AND configs/ssbp.yaml transport is tile"
    - "explicit --transport auto|ws-binary|ws-base64 + YAML overrides still work (escape hatch)"
    - "operator/config docs state tile-as-default; perf/tile-comparison.{json,md} is the committed tile-default measure-first baseline anchor"
    - "both build legs + both test legs green after the flip"
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-v3.0-roadmap-redteam
  kind: design_gate
  gates_subject: roadmap-v3.0
  evaluator: V3RoadmapRedTeam (independent pre-mortem subagent)
  verdict: pass
  status: accepted
  method:
    - "independent adversarial pre-mortem of the drafted phases 15-19 (5), grounded in the actual lifecycle code (internal/browser, internal/session, internal/server); verdict sound-with-folds; restructured to 15-20 (6) after the fold"
    - "2 BLOCKER + 9 MAJOR + 3 MINOR findings, all folded before approval"
    - "B1 'every visited origin' had no producer -> new ISO-04 (hook the SSRF HijackRouter) in Phase 15; B2 page.Cookies/page.Eval are current-origin-only -> STATE-01 names Browser.GetCookies (all-origin) + per-origin localStorage (navigate-per-origin + DOMStorage)"
    - "M1 Manager.Close has no trigger + cancels ctx before browser kill -> STATE-02 graceful/liveness discriminator, capture pre-Stop on a non-canceled ctx; M2 restore races the kiosk start-url goroutine + SSRF guard -> STATE-03 sequencing/gating; M3 Phase 16 was two phases -> split into 16 (mechanics) + 17 (integration)"
    - "M4 threat model too late -> crypto-design note precedes the store phase; M5 unspecified GCM nonce -> PSEC-01 fresh-nonce-per-record; M6 POC posture inversion + co-located key -> persistence OFF by default + PSEC-03 headlines inversion/co-located-key/bearer-theft; M7/M8 Phase 15 re-asserted existing guarantees -> net-new origin-tracking + mechanism decision + arch-conditional INV-04 context metric"
    - "minors: STATE-04 pinned to a controlled httptest fixture; full NetworkCookieParam cookie round-trip; ctx-bound snapshot goroutine named in the Phase-20 leak matrix"
  evidence_refs:
    - agent://V3RoadmapRedTeam
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-v2.0-roadmap-redteam
  kind: design_gate
  gates_subject: roadmap-v2.0
  evaluator: anvil-roadmap-red-team
  verdict: pass
  status: accepted
  method:
    - "independent adversarial pre-mortem of the phases 8-12 draft"
    - "2 BLOCKER + 11 MAJOR + 5 MINOR findings, all folded before approval"
    - "B1 WebRTC latency measurability -> RTC-05; B2 enforced CPU cap -> RTC-03; M1 WebRTC split into phases 11/12/13; baseline gaps (decode CPU, tc netem, moving baseline) -> PERF-01/03/05; framing+caps seam -> XPORT-04/05; static-page keepalive+RTCP -> RTC-02; cgo build-tag fallback -> CODEC-03/INV-01"
  evidence_refs:
    - agent://RoadmapRedTeam
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-11-webrtc-feasibility
  kind: implementation_gate
  gates_subject: phase-11-jpeg-to-vp8-transcode
  evaluator: perf/cmd/vp8bench
  verdict: pass
  status: accepted
  method:
    - "real cgo libvpx VP8 transcode (jpeg.Decode->I420->VP8, single-thread) over the committed 48-frame 1366x768 corpus via perf/cpumsframe (warm-up trim + p50/p95)"
    - "metric jpeg_to_vp8_cpu_ms_per_frame_p95_streaming = 26.203 ms/frame, under the 33.333 ms/frame ceiling (keyframe upper-bound p95 29.22) — GO"
    - "recorded per-session CPU ceiling 33.333 ms/frame + concurrent-session cap 4; Phases 12-13 build to these (adjust only tunes them, never cancels WebRTC)"
    - "achievable ~5 concurrent sessions @15fps >= target 4"
  evidence_refs:
    - perf/vp8-transcode-gate.json
    - .planning/phases/11-webrtc-feasibility-gate/11-01-SUMMARY.md
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-v6.0-roadmap-redteam
  kind: design_gate
  gates_subject: roadmap-v6.0
  evaluator: independent-roadmap-red-team (task subagent)
  verdict: approve-with-folds
  status: accepted
  method:
    - "independent adversarial pre-mortem of the phases 31-33 draft (code-grounded, seams verified)"
    - "2 BLOCKER + 5 MAJOR + 3 MINOR — ALL folded into REQUIREMENTS + ROADMAP before co-driver approval"
    - "B1 pre-registered per-class rubric -> GATE-02a; B2 pixel no-regression in-gate + branch-isolated spike -> GATE-01/01a; M1 interaction/IME + memory-xN metrics -> GATE-02; M2 adversarial+heavy corpus + rrweb-robustness -> GATE-02; M3 decision->phase table, Phase 33 on every non-NO-GO -> GATE-03; M4 P2 signal in-gate + REL-02 fork resolved at gate; M5 new DOM content-type detector (not v4.0 motion) -> HYBRID-01; MINOR-1 typed records; MINOR-2 Phase-32 GO-class scope; MINOR-3 INPUT-02 minimal-in-gate"
  evidence_refs:
    - .planning/research/v6.0/ROADMAP-REDTEAM.md
    - agent://V6RoadmapRedTeam
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-v6.1-roadmap-redteam
  kind: design_gate
  gates_subject: roadmap-v6.1
  evaluator: independent-roadmap-red-team (task subagent V61RoadmapRedTeam)
  verdict: approve-with-folds
  status: accepted
  method:
    - "independent adversarial pre-mortem of the phases 34-38 draft, code-grounded against proxy.go/dom.go/dom-client.js/websocket.go"
    - "11 findings (9 MAJOR + 1 MINOR + 1 INFO) ALL folded into REQUIREMENTS + ROADMAP before co-driver approval"
    - "F1/F11 clipboard: programmatic selection (caretRangeFromPoint) not native (overlay+inert+suppress block it), spike-first; paste-in needs --isolation process -> CLIP-05/06/07 + Phase 37"
    - "F2/F3 cache cross-user leak + cookie freshness: key on exact Cookie header, bypass Set-Cookie/private/Vary, explicit invalidation, cookie-bearing fixture -> ASSET-04"
    - "F4 redirect-SSRF: shared client CheckRedirect re-checks scheme+HostIsBlocked per hop -> ASSET-03/INV-11"
    - "F5/F6 measurability: loopback-valid counters/ratios not latency; split assets-settled(35)/first-paint(36) -> MEAS-03/ASSET-03/LOAD"
    - "F7 REL-03 automated regression on a LOCAL fixture (bbc.com manual smoke); F8 SW pre-register REJECT (deferred INV-10); F9 payload-only compression; F10 Phase-38 soft dep on 37"
  evidence_refs:
    - agent://V61RoadmapRedTeam
    - local://v6.1-roadmap-draft.md
```

### 🚧 v7.0 DOM-Tier Merge-Gate Hardening (Phases 39–43) — PLANNED

**Milestone goal:** Close every prerequisite that gates merging the branch-experimental DOM transport tier into `main`, so it graduates to a first-class **opt-in** (`--transport dom`) main-line coexisting transport — lifting the ADDITIVE-ONLY / branch-only constraint held since v6.0. `ws-binary` stays the default; the pixel path stays byte-identical (INV-11 re-verified on `main`). An independent roadmap red-team (`G-v7.0-roadmap-redteam`, approve-with-folds, 10 findings) is folded into the requirements + success criteria below. Corrected merge ground-truth (red-team F1, verified): `main`=590be32 (v6.0 POC close), diverged at `72ac7cb`; the code merge auto-resolves clean but yields 6 `.planning/*.md` conflicts (take-branch); NOT a fast-forward; branch work must be committed first.

#### Phase 39: Hybrid Fallback & Coexistence
**Goal**: A DOM-mode session automatically + transparently falls back to the pixel transport on a NO-GO content class, and DOM/pixel coexist under one negotiation — the correctness precondition for exposing the DOM tier on `main` (a user opening a canvas/video/DRM page in DOM mode must get a working page, not a broken mirror).
**Depends on**: Phase 38 (v6.1 complete)
**Requirements**: HYBRID-01, HYBRID-02, HYBRID-03
**Success Criteria** (what must be TRUE):
  1. A server-side detector classifies the live page: canvas/WebGL, `<video>`, cross-origin iframe, closed shadow DOM → NO-GO. Detection uses the SERVER's renderer-level CDP access — a `DOMSnapshot.captureSnapshot` flattened-node-count vs rrweb-serialized-node-count divergence (the `DriftCheck` mechanism in `dom.go`) — NOT solely an in-page `attachShadow` hook (which provably misses declarative `<template shadowrootmode="closed">`, red-team F3). The residual detectability gap is documented.
  2. On a NO-GO classification the session swaps DOM→pixel mid-session without a dropped session or manual reconnect: the swap invokes the OUTGOING producer's stop BEFORE starting the incoming one and does NOT route both teardowns through `Session.SetStreamStop`'s single overwriting slot (`session.go` L356–372 — else the DOM producer's rrweb binding/script/ticker leaks + two producers share one mailbox, red-team F2); the client is told over the single-writer WS to switch surface (Replayer→canvas re-init is net-new). A GO/HYBRID page is NEVER demoted (no false-positive fallback) — fail-safe: a suspected-but-unclassifiable blind subtree → pixel fallback + a user-visible affordance, never a silent hole.
  3. The hand-off is hysteresis-guarded by the signal-agnostic core EXTRACTED from `videoModeController` (enter-dwell + latch + no-flap) driven by a BOOLEAN content-class signal + its own dwell knob — NOT `videoModeController`'s `(fps,area)` observe or the `video_mode_*` config (red-team F8); revert (pixel→DOM) is re-evaluated on navigation only (NO-GO content is sticky). Proven by a standalone unit test on synthetic BOOLEAN detection sequences.
  4. The hand-off cost + false-positive/negative rate are MEASURED on the `perf/domgate` GO/HYBRID/NO-GO corpus (loopback-valid); a canvas/video fixture demonstrably falls back, a text/article fixture demonstrably does not.
  5. ADDITIVE-ONLY intact: pixel path byte-identical; both build legs green; `-race` clean.
**Plans**: ~2-3

#### Phase 40: DoS Hardening & Latent Fixes
**Goal**: Close the two v6.1 merge-gate MEDIUM DoS levers and the small latent DOM-tier debts, so the surface the security review (Phase 41) audits is the final one.
**Depends on**: Phase 38 (independent of Phase 39; sequenced after)
**Requirements**: DOS-01, DOS-02, FIX-01, FIX-02, FIX-03
**Success Criteria** (what must be TRUE):
  1. DOS-01: server snapshot build + client `DecompressionStream` output are bounded by a CONCRETE cap ≥ the measured Wikipedia 3.6 MB baseline + margin (~8 MB); a legitimate large snapshot (Wikipedia) still passes while a synthetic compression-bomb (inflates ≫ cap) is rejected without unbounded heap; over-cap degrades to the HYBRID-01 pixel fallback, not a bare error (red-team F6).
  2. DOS-02: a per-session NON-BLOCKING rate-limiter guards the `dom_resnapshot`→`dom.Resync` readLoop path (`websocket.go` ~L621) — over-budget SKIPS/drops the Resync + debug-logs, NEVER blocks/sleeps the readLoop (input/control latency unaffected under flood, red-team F7); proven by a flood test asserting bounded `dom.Resync` invocations (extends `TestDOMDriftRecoveryBounded`).
  3. FIX-01: `cmd/ssbp/main.go` closes live sessions around `mgr.Shutdown()`; no orphaned Chromium under `--isolation process` on exit (process-count check).
  4. FIX-02: a synthetic composition-event browser UAT proves IME `compositionend`→`insert_text` round-trips in DOM mode.
  5. FIX-03: a typed decision (adopt / reject) on Service-Worker `/proxy` interception vs `rewriteAssetURLs`, grounded against the INV-10 control-plane-surface concern.
  6. Both build legs green; `-race` clean; ADDITIVE-ONLY intact.
**Plans**: ~2

#### Phase 41: Reconstruction Attack-Surface Security Review & Mitigations (INV-10)
**Goal**: The independent milestone security review v6.0/v6.1 deferred — enumerate, test, and MITIGATE the DOM reconstruction attack surface so the tier is safe to expose on `main`. Security-engineer span (threat-modeler → security-auditor).
**Depends on**: Phase 39 + Phase 40 (reviews the FINAL surface, incl. hybrid fallback + DoS bounds)
**Requirements**: INV-10
**Success Criteria** (what must be TRUE):
  1. The reconstruction attack surface is enumerated from `31-SUMMARY.md` P7 (CSS-exfil, auto-fetch beacons, handler attrs, `javascript:`/`data:`, `<meta refresh>`, `<form action>`, SVG active content, mXSS, `/proxy` egress) PLUS the Phase-39 detector's injected probes as new injected surface (can a hostile page evade the detector — hide a canvas to force-stay-DOM — or weaponize it — force-flap DOM↔pixel, subvert the shadow probe? red-team F9); each vector tested against the live reconstruction.
  2. Real mitigations land for any vector not already neutralized by the no-`allow-scripts` sandbox: DOM sanitization at the producer and/or a CSP on the reconstruction iframe and/or `/proxy`-origin allow-listing; mitigations FAIL-SAFE (unavailable/errors → refuse DOM, fall back to pixel).
  3. Findings route UP to the architect by severity; NO unmitigated HIGH/CRITICAL survives to merge; MEDIUM/low tracked with a typed disposition.
  4. The mitigations do not regress GO/HYBRID fidelity (a sanitized page still reconstructs faithfully), re-checked on the corpus.
  5. UI-02 preserved and RE-PROVEN (no client-side target JS executes); both build legs green.
**Plans**: ~2 (threat-model/enumerate → mitigate)

#### Phase 42: Full Invariant Re-verification & Leak Audit (INV-09)
**Goal**: The verify GATE — re-verify the ENTIRE v1–v6 invariant suite with the DOM tier present + hardened, so INV-09 is GREEN before the irreversible graduation. Decoupled from the merge (red-team F4) so a late leak blocks only the merge, not the milestone close.
**Depends on**: Phases 39, 40, 41
**Requirements**: INV-09
**Success Criteria** (what must be TRUE):
  1. The full v1–v6 invariant suite re-verified with the DOM tier present + reachable: single-writer WS (`-race`), SSRF (incl. `/proxy`+per-hop redirect), download quarantine, session isolation + cross-session leak, UI-01/UI-02, persistence, clipboard, ADDITIVE-ONLY pixel byte-identity (INV-11) — BOTH build legs, SPEC §20 no regression.
  2. The six-trigger leak matrix re-run INCLUDING every DOM-tier goroutine (rrweb injection, `bindingCalled` pump, resnapshot ticker, the Phase-39 hybrid detector, the Phase-40 limiter) — counts return to baseline across all six teardown triggers incl. crash.
  3. `G-42-verify` (or the INV-09 gate) records GREEN; discharges `O-v7.0-inv09-before-merge`; the milestone cannot merge (Phase 43) until this passes.
**Plans**: ~2

#### Phase 43: Merge to `main` & Graduation (MERGE-01, closes v7.0)
**Goal**: Graduate the hardened DOM tier to `main` as an opt-in coexisting transport — the milestone keystone. Gated on INV-09 GREEN (Phase 42). The `git merge` itself is a co-driver button-press; this phase delivers the merge-readiness proof + the resolution recipe + docs + the milestone close.
**Depends on**: Phase 42 (INV-09 green)
**Requirements**: MERGE-01
**Success Criteria** (what must be TRUE):
  1. Merge recipe proven (red-team F1): the outstanding branch work is committed; the 6 `.planning/*.md` content conflicts resolve take-branch; the CODE merge auto-resolves clean (`main`=590be32 carries no code since the `72ac7cb` fork); NOT a fast-forward.
  2. Package-wide "throwaway/experimental" framing reconciled to shipped status (red-team F5): the `internal/dom/dom.go` header; a TYPED decision on the measurement plumbing (`Stats`/`statsRegistry`/`RegisterStats`/`StatsFor`/`DriftCheck` + `perf/domgate`) — retain-as-diagnostics or remove; the per-symbol "throwaway" comments + the `websocket.go`/`config.go` "EXPERIMENTAL Phase-31" tags + the REL-01 "open measured question" framing.
  3. DOM fails safe on `main` (red-team F10): an unavailable/erroring INV-10 mitigation at session start → refuse DOM + fall back to pixel; the `--transport dom` flag help + `docs/ARCHITECTURE.md` state the newly-graduated status + known gaps (closed-shadow-DOM residual, hybrid fallback). Opt-in flag is the default-safety guard (no extra enable-flag).
  4. Pixel path default + byte-identical (INV-11) verified on a merge-preview of `main`; both legs build+pass; the branch is merged into `main` (co-driver); post-merge both legs green on `main` + pixel smoke (`TestTileBrowserPixelCorrectVsWSBinary`) PASS.
  5. Milestone close: security review disposition (Phase-41 output), archaeologist docs refresh, MILESTONE-AUDIT.
**Plans**: ~1-2
