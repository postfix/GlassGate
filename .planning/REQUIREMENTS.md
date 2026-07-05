---
author: architect
responsible: architect
emitted_at: 2026-07-05T20:15:00.000Z
phase: null
artifact_kind: requirements
parent_artifacts:
  - .planning/PROJECT.md
  - .planning/research/SUMMARY.md
  - SPEC.md
status: locked
---

# Requirements: GlassGate v2.0 (Streaming Performance & WebRTC)

Derived from the v2.0 milestone scope (confirmed) and `research/SUMMARY.md`.
v1.0 (POC) requirements are validated and archived in git history; see
`MILESTONES.md`. REQ-IDs continue v1.0's category scheme with new categories.

**Milestone invariant (applies to every requirement):** measure-first — no
performance claim ships without a baseline→after comparison on the Phase-8 metrics;
and the v1.0 safety invariants MUST survive the transport rework.

## v2.0 Requirements

### Performance Instrumentation & Baseline (PERF)

- [ ] **PERF-01**: Server instruments per-stage streaming metrics per session — frame capture→send timing, encode time, encoded frame size, and per-frame/aggregate bandwidth — surfaced via structured logs and/or a metrics endpoint.
- [ ] **PERF-02**: Server tracks produced-vs-delivered FPS and latest-wins frame-drop count per session.
- [ ] **PERF-03**: A fixed, repeatable workload + documented procedure captures a **baseline** of the current base64 path (glass-to-glass latency, bandwidth, encode/decode CPU, frame-drop) that every later change is measured against.
- [ ] **PERF-04**: Glass-to-glass (motion-to-photon) latency is measurable — server stamps a timestamp/seq into frame metadata and the client reports render-time latency (rAF timing).

### Binary Frame Transport — SPEC §11 Option B (XPORT)

- [ ] **XPORT-01**: Frames are sent as Option B — a `frame_meta` JSON control message immediately followed by a binary (`MessageBinary`) JPEG payload — replacing base64-in-JSON.
- [ ] **XPORT-02**: The client decodes binary frames off the main thread (`createImageBitmap(Blob)` → `drawImage`) and renders pixel-identically to the base64 path.
- [ ] **XPORT-03**: The binary transport measurably reduces bandwidth (and per-frame encode/decode CPU) versus the Phase-8 baseline.
- [ ] **XPORT-04**: The single-writer WS discipline is preserved (binary frames and JSON control interleaved on the one writer, control-before-frame ordering intact); the WS binary path is the **always-available fallback**, and transport mode (`auto` / `ws-binary` / `ws-base64`) is selectable via config file + CLI.

### Codec Tuning (CODEC)

- [ ] **CODEC-01**: Frame codec, quality, and FPS cap are configurable (config file + CLI); defaults are fixed/configurable only (adaptive quality is out of scope).
- [ ] **CODEC-02**: A measured JPEG-vs-WebP comparison (bandwidth, visual quality, encode CPU — WebP via cgo libwebp) informs a defensible default codec/quality; the decision and evidence are documented.

### WebRTC Streaming (RTC)

- [ ] **RTC-01**: A per-session WebRTC path streams the remote page as a VP8 video track that the client renders (`ontrack` → `<video>`), **coexisting** with the WS path (WebRTC primary when negotiated); WebRTC enable/disable and encoder params (bitrate, keyframe interval) are set via config file + CLI.
- [ ] **RTC-02**: SDP offer/answer and ICE candidates are exchanged over the **existing** WebSocket control channel (no second socket); client and server negotiate WS-binary vs WebRTC by capability.
- [ ] **RTC-03**: The server transcodes CDP JPEG stills → VP8 (jpeg-decode → I420 → VP8 encode via cgo libvpx) and feeds pion `WriteSample`, handling RTCP keyframe requests (PLI/FIR) and gating the feed on connection state.
- [ ] **RTC-04**: A CPU-cost feasibility spike measures per-session transcode cost against the Phase-8 harness and **gates** the full WebRTC build — a documented go/adjust decision plus a per-session CPU ceiling.
- [ ] **RTC-05**: The WebRTC PeerConnection, encoder, and RTCP-reader goroutines are torn down leak-free on every session-end trigger (idle/absolute/grace/disconnect/explicit/crash), mirroring the v1.0 lifecycle.

### Invariant Re-verification & Leak Audit (INV)

- [ ] **INV-01**: The v1.0 invariants are re-verified to survive the rework — single-writer WS, no remote-page HTML in the client DOM (UI-01), download quarantine (DL), SSRF guard (SEC-01), and the `SetReadLimit(1<<20)` large-frame fix (commit 17dbe0c).
- [ ] **INV-02**: A leak audit confirms no orphaned Chromium, goroutine, PeerConnection, or encoder/RTCP-reader leaks across all teardown triggers, extending the v1.0 leak audit to the new v2.0 resources.

## Future Requirements (Deferred)

- [ ] Adaptive bitrate / dynamic quality-FPS under network/backpressure feedback (explicitly out of this milestone).
- [ ] Input-over-DataChannel (input stays on the WS in v2.0; the v1.0 path works).
- [ ] H264/AV1 codecs and simulcast (VP8-first this milestone).
- [ ] Clipboard sync; download release-to-client (SPEC §21/§22 — carried from v1.0).
- [ ] SSRF rebinding TOCTOU hardening (v1.0 accepted debt, SPEC §22).

## Out of Scope

- **Adaptive/rate-controlled quality** — fixed/configurable only this milestone.
- **A second WebSocket or separate signaling server** — signaling rides the existing WS.
- **TURN/STUN infrastructure** — localhost/trusted-network → host ICE candidates only.
- **WebRTC replacing the WS path** — coexist only; WS binary is the permanent fallback.
- **Pure-Go-static-binary constraint** — dropped; cgo (libvpx/openh264/libwebp) is acceptable (user decision).
- All v1.0 out-of-scope items remain out of scope (auth, container/microVM isolation, DLP, audio, upload, clustering, etc. — SPEC §3, §22).

## Traceability

Requirement → phase mapping (from `.planning/ROADMAP.md`). Every v2.0 requirement maps to exactly one phase.

| REQ-ID | Phase |
| ------ | ----- |
| PERF-01 | Phase 8 — Performance Instrumentation & Baseline |
| PERF-02 | Phase 8 — Performance Instrumentation & Baseline |
| PERF-03 | Phase 8 — Performance Instrumentation & Baseline |
| PERF-04 | Phase 8 — Performance Instrumentation & Baseline |
| XPORT-01 | Phase 9 — Binary Frame Transport (Option B) |
| XPORT-02 | Phase 9 — Binary Frame Transport (Option B) |
| XPORT-03 | Phase 9 — Binary Frame Transport (Option B) |
| XPORT-04 | Phase 9 — Binary Frame Transport (Option B) |
| CODEC-01 | Phase 10 — Codec Tuning |
| CODEC-02 | Phase 10 — Codec Tuning |
| RTC-01 | Phase 11 — WebRTC Streaming |
| RTC-02 | Phase 11 — WebRTC Streaming |
| RTC-03 | Phase 11 — WebRTC Streaming |
| RTC-04 | Phase 11 — WebRTC Streaming |
| RTC-05 | Phase 11 — WebRTC Streaming |
| INV-01 | Phase 12 — Invariant Re-verification & Leak Audit |
| INV-02 | Phase 12 — Invariant Re-verification & Leak Audit |
