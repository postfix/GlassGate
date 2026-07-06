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
- 🚧 **v2.0 Streaming Performance & WebRTC** — Phases 8–14 (planned)
- 🎯 **v3.0 Session Persistence via Isolated Contexts** — next milestone target (seeded, not yet decomposed)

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

### 🚧 v2.0 Streaming Performance & WebRTC (Phases 8–14)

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

### 🎯 v3.0 Session Persistence via Isolated Contexts (next milestone target — seeded, not yet decomposed)

**Status:** target captured 2026-07-06 from a co-driver directive; **not yet
run through milestone intake / decomposition / red-team.** Full design seed +
the co-driver's draft (Save/LoadFullSession) + open questions:
`.planning/research/v3.0-session-persistence-seed.md`.

**Milestone goal (draft):** Give each session a **Rod incognito / isolated
context** (isolated cookie jar, no shared history, instant full wipe on close —
the clean alternative to manual file deletion) while **persisting per-user
session state** (cookies + per-origin localStorage, ideally other LSO) to a
**database** and **restoring** it when the user returns. Save reads cookies +
`localStorage` before teardown; restore injects cookies, navigates to the origin
FIRST (Chrome refuses `localStorage` on `about:blank`), injects `localStorage`,
then reloads.

**Not yet decided (see seed for full list):** identity/auth to key persistence
to a "user" (sessions are anonymous ULIDs today — likely a prerequisite phase);
storage backend + schema (SQLite default); **per-origin** localStorage capture
(the draft covers one origin only) + sessionStorage/IndexedDB scope; **at-rest
security of a credential-bearing store** (this milestone is security-relevant —
persisted auth cookies are secrets); survival of the v1.0 isolation invariants
(SSRF/UI-01/download/single-writer) under incognito contexts; save-across-all-
six-teardown-triggers (crash gives no live-page save → periodic snapshots?);
error-returning API (not the draft's `Must*`).

**Indicative phases (to be red-teamed):** incognito context per session ·
state capture/restore (cookies + per-origin localStorage) · DB-backed store
(depends on identity/auth) · store security hardening + threat model ·
invariant re-verification + leak audit with incognito contexts.

## Progress

**Execution Order:** 1 → 2 → 3 → 4 → 5 → 6 → 7 → 8 → 9 → 10 → 11 → 12 → 13 → 14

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
  kind: feasibility_gate
  gates_subject: phase-11-jpeg-to-vp8-transcode
  evaluator: perf/cmd/vp8bench
  metric: jpeg_to_vp8_cpu_ms_per_frame_p95_streaming
  measured: 26.203
  ceiling: 33.333
  verdict: go
  status: accepted
  method:
    - "real cgo libvpx VP8 transcode (jpeg.Decode→I420→VP8, single-thread) over the committed 48-frame 1366x768 corpus via perf/cpumsframe (warm-up trim + p50/p95)"
    - "streaming p50=18.03/p95=26.20 ms/frame; keyframe upper-bound p50=18.28/p95=29.22; both under the 33.33 ms/frame ceiling"
    - "achievable ~5 concurrent sessions @15fps >= target 4"
  decision:
    per_session_cpu_ms_per_frame_ceiling: 33.333
    concurrent_session_cap: 4
    note: "Phases 12-13 build to these; adjust would only tune them, never cancel WebRTC (locked). Gate is GO."
  evidence_refs:
    - perf/vp8-transcode-gate.json
    - .planning/phases/11-webrtc-feasibility-gate/11-01-SUMMARY.md
```
