# Project Research Summary — GlassGate v2.0

**Project:** GlassGate (server-side browser gateway, Go 1.26)
**Milestone:** v2.0 — Streaming Performance & WebRTC
**Researched:** 2026-07-05
**Confidence:** HIGH for library/API surface (pion, coder/websocket, CDP, x/image); MEDIUM for codec-cost / measurement guidance (first-principles + community)

> Detailed docs: `STACK.md`, `FEATURES.md`, `ARCHITECTURE.md`, `PITFALLS.md` (this dir). v1.0 research archived in `v1.0/`.

## Executive Summary

v2.0 turns the v1.0 base64-JPEG-over-WS render path into a **measured, tiered streaming stack**: a performance harness first, then a pure-Go binary WS transport (SPEC §11 Option B) as the always-available baseline/fallback, then codec tuning, then a coexisting **WebRTC** high-performance path. The single hard architectural fact that shapes everything: **CDP `Page.startScreencast` emits JPEG/PNG stills only** (source-verified against the CDP protocol *and* GlassGate's own `screencast.go`, which already uses `PageStartScreencastFormatJpeg`). There is no native CDP→WebRTC/H264 media stream. So a WebRTC track can only be produced by **server-side transcode**: `jpeg.Decode → image.Image → I420 → VP8 encode → media.Sample → TrackLocalStaticSample.WriteSample`.

**`pion/webrtc` v4.2.16 is transport-only — it ships no pixel encoder.** `WriteSample` consumes an *already-encoded* VP8/H264 sample. Every production Go video encoder (`pion/mediadevices/pkg/codec/{vpx,openh264}`) — and every lossy WebP encoder — is **cgo** (libvpx / openh264 / libwebp). **The user has confirmed cgo is acceptable**, which removes the pure-Go-static-binary objection entirely: the codec choice is now a pure engineering tradeoff (encode CPU vs bandwidth/quality), not a build/deploy constraint.

**Architecture verdict: GO** on the WebRTC bridge — correctness is not in doubt (the pion v4 API + a per-session `PeerConnection` with signaling over the existing WS is a well-trodden path). The one real gate is **CPU**: per-session `jpeg-decode + I420 + VP8 encode` is per-frame work the v1.0 JPEG-passthrough never paid, and on single-host hardware the WebRTC "win" may be CPU-negative and only pay off on a real (non-localhost) network. That is precisely why the milestone is **measure-first**: the Phase-8 harness must quantify transcode cost/session and a session ceiling before Phase 11 commits.

## Key Findings

### Recommended Stack (see STACK.md)

- **`github.com/pion/webrtc/v4` v4.2.16** — `NewPeerConnection` + `NewTrackLocalStaticSample(RTPCodecCapability{MimeType: MimeTypeVP8})` + `AddTrack` + `WriteSample(media.Sample{Data,Duration})`. Use `TrackLocalStaticSample` (packetizes whole encoded frames) NOT `TrackLocalStaticRTP`. Signaling (SDP offer/answer + trickle ICE) rides the **existing WS control channel** — no second socket.
- **VP8 encoder via `pion/mediadevices/pkg/codec/vpx` (cgo, libvpx)** — VP8 first (universal, no licensing gate) over H264/openh264. `pion/mediadevices` *capture* side is out of scope; only its codec package is used.
- **`coder/websocket` v1.8.15** — `Conn.Write(ctx, websocket.MessageBinary, p)` for Option B; the `SetReadLimit(1<<20)` from commit `17dbe0c` (default is 32 KiB) MUST survive the rework.
- **Codec:** JPEG stays the default; **WebP is now a legitimate measured option** (cgo `kolesa-team/go-webp` / `chai2010/webp`) — `x/image/webp` is decode-only and pure-Go `nativewebp` is VP8L-lossless-only (wrong for photographic frames).
- **Client:** `RTCPeerConnection` + `ontrack → <video>` for WebRTC; `createImageBitmap(Blob) → drawImage` (off-main-thread decode) for binary frames.
- **What NOT to add:** adaptive bitrate (explicitly out of scope), a DataChannel for input (input stays on the WS — v1.0 works), TURN/STUN infra (localhost/trusted-network → host candidates only), a second WebSocket.

### Expected Features (see FEATURES.md)

**Table stakes:** binary WS transport (removes ~33% base64 inflation + per-frame base64 encode/decode; reuses all existing plumbing); perf instrumentation (bandwidth, delivered-vs-produced FPS, frame-drop, per-stage encode time, glass-to-glass latency).
**Differentiators:** WebRTC video path (coexisting, negotiated, WS-fallback); configurable codec/quality.
**Anti-features (do NOT build):** adaptive quality, input-over-DataChannel, WebRTC-replaces-WS.

### Architecture Approach (see ARCHITECTURE.md)

- **`stream.Sink` interface** — one screencast source (`internal/stream/screencast.go`, currently `sess.SendFrame(b)`) drives EITHER a `WSBinarySink` OR a `WebRTCSink`, selected by client/server **capability negotiation**. WS-binary is the always-live default; WebRTC is an additive upgrade activated on ICE-Connected.
- **Per-session `PeerConnection` in `internal/session`** with a `stopWebRTC` (encoder ctx-cancel + `pc.Close()`) mirroring `stopStream`/`stopDownloads`; `Manager.Close` calls it **between `s.cancel()` and `launched.Stop()`** — preserves v1.0 leak-freedom.
- **Single-writer discipline intact:** Option B interleaves `MessageBinary` frames with `MessageText` control on the same `writePump`; WebRTC media rides pion's own UDP, only SDP/ICE tunnel over the WS (new `readLoop` cases: `webrtc_offer`/`answer`/`ice`).
- New **`internal/webrtc`** package (transcode + peer lifecycle). A `CGO_ENABLED=0` WS/JPEG-only build remains trivially available as a fallback, but is no longer *required*.

### Critical Pitfalls (see PITFALLS.md — top 5 of 10)

1. **Transcode-cost trap** — JPEG→VP8 re-encode is per-frame CPU the v1.0 path never paid; measure CPU-ms/frame + a session ceiling BEFORE adopting, or you ship a CPU regression sold as a win. → Phase 8 harness gates Phase 11.
2. **`WriteSample` silent no-op** — returns `nil` when `packetizer == nil` (before Bind/negotiation); frames written pre-Connected vanish silently. Gate WebRTC feed on connection state while the WS keeps feeding.
3. **pion needs RTCP handling for keyframes** — drain `rtpSender.Read` in a goroutine for PLI/FIR and call encoder `ForceKeyFrame`; advertise nack/pli in the MediaEngine. Missing this = frozen/garbled video after loss.
4. **Measurement validity** — localhost is valid for CPU/latency but NOT bandwidth (use `tc netem` for a real link); need a fixed scripted workload, account for GC/warm-up.
5. **Invariant regression** — the rework touches the single-writer WS + frame loop; re-verify (don't assume) single-writer, no-client-DOM-HTML, download-quarantine, SSRF after it. Preserve `SetReadLimit(1<<20)`.

## Implications for Roadmap

Suggested phase structure (continues v1.0 numbering; v2.0 = **Phases 8–12**):

### Phase 8: Performance Instrumentation & Baseline
**Rationale:** measure-first — everything downstream is judged against this; also builds the CPU-measurement harness that gates the WebRTC decision. Pure Go, low risk, no new deps.
**Delivers:** per-stage timing + bandwidth + FPS(produced vs delivered) + frame-drop instrumentation on the existing base64 path, a fixed repeatable workload, and a captured **baseline**.
**Avoids:** the "faster is a claim not a result" trap.

### Phase 9: Binary Frame Transport (Option B)
**Rationale:** the pure-Go, low-risk, high-certainty win; introduces the `stream.Sink` abstraction WebRTC will reuse; becomes the permanent fallback.
**Delivers:** `frame_meta` JSON control + `MessageBinary` frame on the single writer; client `createImageBitmap(Blob)→drawImage`; measured bandwidth/CPU win vs the Phase-8 baseline.
**Depends on:** Phase 8. **Uses:** `stream.Sink`, `coder/websocket` MessageBinary.

### Phase 10: Codec Tuning (JPEG quality / WebP)
**Rationale:** cheap, contained bandwidth-vs-fidelity win now that cgo/WebP is allowed; measured, not asserted.
**Delivers:** configurable quality/FPS defaults; a measured JPEG-vs-WebP comparison (bandwidth, quality, encode CPU) and a defensible default.
**Depends on:** Phase 8 (metrics), Phase 9 (binary path). **Note:** fixed/configurable only — adaptive is out of scope.

### Phase 11: WebRTC Streaming (coexisting primary)
**Rationale:** the milestone's headline + highest risk; deliberately last so the harness, Sink interface, and fallback all exist first.
**Delivers:** per-session `PeerConnection` (VP8 transcode via cgo libvpx), SDP/ICE over the existing WS, `WebRTCSink`, client/server capability negotiation, RTCP/keyframe handling, leak-free teardown. **Leads with a CPU-cost feasibility spike/gate** against the Phase-8 harness (GO/adjust on the per-session CPU budget) before full build.
**Depends on:** Phase 8 (CPU gate), Phase 9 (Sink interface).

### Phase 12: Invariant Re-verification & Leak Audit
**Rationale:** the rework touched the WS + frame loop + added per-session goroutines/peer connections; the v1.0 safety guarantees must be re-proven, not assumed.
**Delivers:** re-verified single-writer WS, no-client-DOM-HTML, download-quarantine, SSRF; a leak audit covering PeerConnection + encoder + RTCP-reader goroutines under every teardown trigger.
**Depends on:** Phases 9–11.

### Phase Ordering Rationale

- **Instrument → measure → change → re-measure** is the spine: Phase 8 is both the yardstick and the WebRTC CPU gate.
- Option B (9) before WebRTC (11) so the `stream.Sink` seam and the fallback exist before the risky path.
- WebRTC last and self-gated (CPU spike) so a bad CPU result adjusts scope without derailing the shipped wins.

### Research Flags

- **Phase 11 (WebRTC):** highest uncertainty — CPU-cost-per-session on this hardware is UNMEASURED; the feasibility spike resolves it. Plan-time research: pion RTCP/keyframe wiring + `mediadevices/pkg/codec/vpx` encoder config.
- **Phase 10 (WebP):** MEDIUM — needs a real measured comparison to justify (or reject) WebP; don't decide on priors.
- Phases 8, 9, 12: standard patterns, well-grounded — skip deep plan-time research.

## Confidence Assessment

| Area | Confidence | Notes |
| --- | --- | --- |
| Stack | HIGH | pion v4 / coder/websocket / CDP / x/image read from library source + in-repo code |
| Features | HIGH | grounded in GlassGate code + library source |
| Architecture | HIGH (correctness) / MEDIUM (CPU cost) | GO on the bridge; CPU budget unmeasured until Phase 8 |
| Pitfalls | HIGH (API) / MEDIUM (codec-cost/measurement) | first-principles + community for cost guidance |

**Overall: HIGH** on what to build and how to wire it; the single MEDIUM is the WebRTC transcode CPU budget, deliberately resolved by the Phase-8 harness gating Phase 11.

### Gaps to Address

- WebRTC per-session CPU budget & session ceiling → Phase 8 harness + Phase 11 spike gate.
- WebP net benefit vs JPEG → Phase 10 measured comparison.
- Real-network (non-localhost) bandwidth validation → `tc netem` in the Phase 8 harness where bandwidth claims are made.

## Sources

### Primary (HIGH)
- `pion/webrtc` v4.2.16 source — `peerconnection.go`, `track_local_static.go`, `pkg/media/media.go`, `examples/play-from-disk` (verbatim API).
- `chromedevtools/devtools-protocol` — `Page.startScreencast` (jpeg/png only).
- `coder/websocket` v1.8.15 — `conn.go` (MessageBinary), `read.go` (SetReadLimit / 32 KiB default).
- `golang.org/x/image/webp` — decode-only (no Encode).
- GlassGate in-repo: `screencast.go`, `websocket.go`, `session/manager.go`, `web/client.js`, commit `17dbe0c`.

### Secondary (MEDIUM)
- `pion/mediadevices` README (cgo codec deps), `kolesa-team/go-webp` / `chai2010/webp` (cgo libwebp), `HugoSmits86/nativewebp` (pure-Go VP8L lossless-only).
- Community/first-principles: transcode-cost guidance, `tc netem` for bandwidth measurement, RTCP/keyframe handling.

---
*Research completed: 2026-07-05*
*Ready for roadmap: yes*
