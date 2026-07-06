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
- 🚧 **v3.0 Session Persistence via Isolated Contexts** — Phases 15–20 (planned)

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

## Progress

**Execution Order:** 1 → 2 → 3 → 4 → 5 → 6 → 7 → 8 → 9 → 10 → 11 → 12 → 13 → 14 → 15 → 16 → 17 → 18 → 19 → 20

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
