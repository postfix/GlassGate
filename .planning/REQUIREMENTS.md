---
author: architect
responsible: architect
emitted_at: 2026-07-05T20:30:00.000Z
phase: null
artifact_kind: requirements
parent_artifacts:
  - .planning/PROJECT.md
  - .planning/research/SUMMARY.md
  - .planning/research/PITFALLS.md
  - SPEC.md
status: locked
---

# Requirements: GlassGate v2.0 (Streaming Performance & WebRTC)

Derived from the v2.0 milestone scope (confirmed), `research/SUMMARY.md`, and an
independent roadmap red-team pre-mortem (folded 2026-07-05). v1.0 (POC)
requirements are validated and archived in git history; see `MILESTONES.md`.
REQ-IDs continue v1.0's category scheme with new categories.

**Milestone invariants (apply to every requirement):**
- **Measure-first, stable reference:** no performance claim ships without a
  comparison against the *frozen Phase-8 base64 baseline* AND the *immediately-prior
  shipped default*; bandwidth claims cite a `tc netem` run (localhost cannot validate
  bandwidth), reported as p50/p95 with <10% run-to-run variance.
- **Invariant preservation:** the v1.0 safety invariants MUST survive the transport
  rework (re-verified, not assumed).

## v2.0 Requirements

### Performance Instrumentation & Baseline (PERF)

- [x] **PERF-01**: Server instruments per-stage streaming metrics per session — frame capture→encode→marshal→send timing, encoded frame size, **server-side JSON-marshal/base64 CPU**, and per-frame/aggregate bandwidth — surfaced via structured logs and/or a metrics endpoint, behind a config toggle.
- [x] **PERF-02**: Server tracks produced-vs-delivered FPS and latest-wins frame-drop count per session.
- [x] **PERF-03**: A fixed, repeatable workload + documented procedure captures a committed **baseline** of the current base64 path — glass-to-glass latency, bandwidth, **server encode/marshal CPU AND client decode CPU**, frame-drop — with <10% run-to-run variance after warm-up trim, reported as p50/p95.
- [x] **PERF-04**: Glass-to-glass (motion-to-photon) latency is measurable via a reusable **latency-capture hook** — server stamps seq/timestamp into frame metadata and the client reports render-time latency (rAF); the hook is driven by the WS path now and is designed so the WebRTC path (RTP-timestamp→rAF or webrtc-internals inbound-rtp) can drive it later.
- [x] **PERF-05**: Measurement is rigorous and network-honest — the harness supports `tc netem` (delay/loss/rate), labels each metric localhost-valid (CPU/latency) vs network-dependent (bandwidth), and emits the **reusable gate artifacts** the WebRTC feasibility gate needs: a committed corpus of representative JPEG frames from the fixed workload, a standalone CPU-ms/frame measurement helper (warm-up trim + percentiles) decoupled from the live stream, and a **published go/adjust CPU budget** (target CPU-ms/frame + target concurrent-WebRTC-session count).

### Binary Frame Transport — SPEC §11 Option B (XPORT)

- [x] **XPORT-01**: Frames are sent as Option B — a `frame_meta` JSON control message (carrying `seq` + server timestamp so PERF-04 survives the wire-format change) immediately followed by a binary (`MessageBinary`) JPEG payload — replacing base64-in-JSON.
- [x] **XPORT-02**: The client decodes binary frames off the main thread (`createImageBitmap(Blob)` → `drawImage`) and renders pixel-identically to the base64 path.
- [x] **XPORT-03**: The binary transport measurably reduces per-frame bytes (~33% base64 overhead) and names the CPU it cuts (client decode + server JSON-marshal/base64) versus the frozen Phase-8 baseline; numbers recorded.
- [x] **XPORT-04**: The single-writer WS discipline is preserved — the frame mailbox carries a `{meta, payload}` pair written back-to-back within ONE writePump select case (`MessageText` meta then `MessageBinary` payload, no other write interleaved), latest-wins drops the **pair atomically** (seq matches), and `SetReadLimit(1<<20)` is preserved on the reworked accept path and any Go measurement client (a >32 KiB frame survives end-to-end); `-race` clean.
- [x] **XPORT-05**: The transport is negotiated via a forward-compatible **capability handshake** — the server advertises a `caps` control message on connect (`binary`/`base64` now, `webrtc:false` until Phase 13), the client selects the wire format, transport mode (`auto`/`ws-binary`/`ws-base64`) is config/CLI-selectable, `ws-base64` remains a working fallback, and the seam extends to WebRTC **without a protocol change** (WS-wire-format and transport-family are orthogonal axes).

### Codec Tuning (CODEC)

- [x] **CODEC-01**: Frame codec, quality, and FPS cap are configurable (config file + CLI) and take effect; defaults are fixed/configurable only (adaptive quality is out of scope).
- [x] **CODEC-02**: A measured JPEG-vs-WebP comparison on the fixed workload (bandwidth via netem, encode CPU, and a semi-objective quality proxy — SSIM/PSNR at matched bitrate — WebP via cgo libwebp) informs a defensible default; the decision + evidence are documented, and if the default codec/quality changes, a **new baseline record is re-captured and committed**.
- [x] **CODEC-03**: cgo (libwebp, and libvpx from Phase 12) is isolated behind build tags — the default build enables it, and a `CGO_ENABLED=0` build still compiles and streams the WS/JPEG fallback path (no silent whole-build cgo flip); the C-toolchain + libvpx/libwebp requirement is documented.

### WebRTC — Feasibility Gate (RTC · Phase 11)

- [x] **RTC-01**: A feasibility spike measures per-session JPEG→VP8 transcode cost (CPU-ms/frame, via the PERF-05 helper + JPEG corpus) against the PERF-05 published budget and records a **go/adjust decision** plus a per-session CPU ceiling and a target concurrent-WebRTC-session cap. *"Adjust" tunes the ceiling/cap; it never cancels WebRTC delivery (locked).*

### WebRTC — Server Transcode & Lifecycle (RTC · Phase 12)

- [x] **RTC-02**: The server transcodes CDP JPEG stills → I420 → VP8 (cgo libvpx) with **wall-clock `media.Sample.Duration`** and an **idle keepalive** (repeat the last encoded frame on a timer so a static page stays live), feeds pion `WriteSample` gated on connection state, and handles RTCP keyframes (MediaEngine advertises `nack/pli` + `ccm/fir`; initial keyframe on connect; a forced PLI is answered on the next still) — verified via a **no-client loopback**.
- [x] **RTC-03**: The measured ceiling is **enforced** as a runtime config cap (max concurrent WebRTC sessions) that sheds overflow sessions to WS-binary at negotiation; the per-session PeerConnection, encoder, and RTCP-reader goroutines tear down leak-free on every session-end trigger (idle/absolute/grace/disconnect/explicit/**crash→Close→stopWebRTC**), mirroring the v1.0 lifecycle.

### WebRTC — Signaling, Negotiation & Client (RTC · Phase 13)

- [x] **RTC-04**: SDP offer/answer and ICE candidates ride the **existing** WebSocket control channel (no second socket); capability negotiation (built on the XPORT-05 `caps` seam — flip `webrtc:true`, add the Connected-gated sink switch, no new protocol) selects WS-binary vs WebRTC; WebRTC enable/disable and encoder params (bitrate, keyframe interval) are set via config file + CLI and take effect.
- [x] **RTC-05**: The client renders the VP8 track (`RTCPeerConnection` `ontrack` → `<video>`), **coexisting** with and falling back to the WS binary path; WebRTC glass-to-glass latency is measured against the PERF-04 hook (RTP-timestamp→rAF or webrtc-internals `inbound-rtp` jitterBufferDelay/framesDecoded) so the flagship low-latency claim is falsifiable.

### Invariant Re-verification & Leak Audit (INV · Phase 14)

- [x] **INV-01**: The v1.0 invariants are re-verified to survive the rework — single-writer WS (`-race`), no remote-page HTML in the client DOM (UI-01), download quarantine (DL), SSRF guard (SEC-01), the `SetReadLimit(1<<20)` large-frame fix (commit 17dbe0c) — and the `CGO_ENABLED=0` fallback build still compiles and streams the WS/JPEG path.
- [x] **INV-02**: A leak audit (pprof + pgrep) after many sessions per transport (base64, ws-binary, WebRTC) confirms goroutine, process, and PeerConnection counts return to baseline across all six teardown triggers — explicitly including a Chromium **crash → Manager.Close → stopWebRTC** — with no regression in the v1.0 MVP acceptance criteria (SPEC §20) under any transport mode.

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
- All v1.0 out-of-scope items remain out of scope (auth, container/microVM isolation, DLP, audio, upload, clustering, etc. — SPEC §3, §22).

> Note: the pure-Go-static-binary *constraint* is dropped (cgo is acceptable — user decision), but cgo is isolated behind build tags (CODEC-03) so the WS/JPEG fallback stays cgo-free and shippable.

## Traceability

Requirement → phase mapping (from `.planning/ROADMAP.md`). Every v2.0 requirement maps to exactly one phase.

| REQ-ID | Phase |
| ------ | ----- |
| PERF-01 | Phase 8 — Performance Instrumentation & Baseline |
| PERF-02 | Phase 8 — Performance Instrumentation & Baseline |
| PERF-03 | Phase 8 — Performance Instrumentation & Baseline |
| PERF-04 | Phase 8 — Performance Instrumentation & Baseline |
| PERF-05 | Phase 8 — Performance Instrumentation & Baseline |
| XPORT-01 | Phase 9 — Binary Frame Transport (Option B) |
| XPORT-02 | Phase 9 — Binary Frame Transport (Option B) |
| XPORT-03 | Phase 9 — Binary Frame Transport (Option B) |
| XPORT-04 | Phase 9 — Binary Frame Transport (Option B) |
| XPORT-05 | Phase 9 — Binary Frame Transport (Option B) |
| CODEC-01 | Phase 10 — Codec Tuning |
| CODEC-02 | Phase 10 — Codec Tuning |
| CODEC-03 | Phase 10 — Codec Tuning |
| RTC-01 | Phase 11 — WebRTC Feasibility Gate |
| RTC-02 | Phase 12 — WebRTC Server Transcode & Lifecycle |
| RTC-03 | Phase 12 — WebRTC Server Transcode & Lifecycle |
| RTC-04 | Phase 13 — WebRTC Signaling, Negotiation & Client |
| RTC-05 | Phase 13 — WebRTC Signaling, Negotiation & Client |
| INV-01 | Phase 14 — Invariant Re-verification & Leak Audit |
| INV-02 | Phase 14 — Invariant Re-verification & Leak Audit |
