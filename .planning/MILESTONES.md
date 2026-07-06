---
author: architect
responsible: architect
emitted_at: 2026-07-05T20:00:00.000Z
phase: null
artifact_kind: milestones
parent_artifacts:
  - .planning/MILESTONE-AUDIT.md
  - .planning/MILESTONE-SECURITY-REVIEW.md
  - .planning/ROADMAP.md
status: locked
---

# Milestones: GlassGate

Ledger of shipped milestones. Newest last. See `MILESTONE-AUDIT.md` /
`MILESTONE-SECURITY-REVIEW.md` for the most recent close.

## v1.0 POC — Server-Side Browser Gateway — SHIPPED 2026-07-05

**Goal:** Prove the interaction model — a JS-heavy site runs entirely inside
server-side Chromium (Go/Rod/CDP); the local browser is a thin terminal that
receives rendered JPEG frames over a WebSocket and forwards input back. Target
code, storage, and downloads never touch the client.

**Phases (7, all verified):**

1. Transport & Session Skeleton — HTTP + WS single-writer + session registry + thin client + config + slog.
2. Per-Session Browser Lifecycle — Rod launch, isolated ephemeral profiles, kill+cleanup, `/debug` endpoints.
3. Navigation & SSRF Safety — URL normalize + scheme allow-list + browser-path SSRF guard (adversarially proven).
4. Rendering Pipeline — CDP screencast, mandatory frame-ack, FPS cap, latest-wins backpressure, canvas render.
5. Input — mouse/keyboard/resize via raw CDP, 1:1 coords, non-US insert_text, Ctrl+L intercept.
6. Downloads — Browser-domain quarantine/block, metadata-only client notify, no auto-forward.
7. Cleanup Reliability & Hardening — sweeper (idle/absolute/grace), orphan sweep, ctx-bound goroutines, leak audit.

**Requirements:** 28 v1 requirements, 100% mapped (each to exactly one phase), all verified.

**Verdict:** COMPLETE (all 11 SPEC §20 MVP acceptance criteria verified against the code).

**Security:** `pass_with_debt` — 1 accepted medium (SSRF rebinding TOCTOU), 2 accepted low
(WS Origin check disabled, `/debug` exposes `profile_dir`). All documented as
localhost/trusted-network POC posture (SPEC §4, §7); production hardening is SPEC §22.

**Stack:** Go 1.26 · `go-rod/rod` v0.116.2 · `coder/websocket` v1.8.15 · `oklog/ulid/v2` v2.1.1 · `yaml.v3` · stdlib `flag` + `slog`.

**Accepted debt carried forward (SPEC §22 future work):**
1. SSRF rebinding TOCTOU (medium) — resolve-and-dial proxy or per-session netns.
2. WS Origin check (low) — enforce when a deployment surface is defined.
3. `/debug` `profile_dir` exposure (low) — omit or gate behind auth when deployed.
4. Binary frame transport (Option B) — perf upgrade over base64 → **scheduled in v2.0**.
5. Clipboard sync — SPEC §2/§21/§22.
6. Production hardening — container/microVM isolation, auth, DLP, malware scan, WebRTC, audio, upload, crash recovery, clustering.

**Post-close increments (committed after audit):** kiosk mode (`GET /` → session, `--start-url`),
client physical-resolution + DPR rendering, browser-window CSS viewport mirroring. These
hardened usability toward an appliance shape; they do not change the v1.0 verdict.

## v2.0 Streaming Performance & WebRTC — SHIPPED 2026-07-06

**Goal:** Cut streaming latency/bandwidth/CPU on a measured, incremental path
(binary WS transport + codec tuning), then land a coexisting **WebRTC** VP8 media
pipeline as the high-performance primary — with the WS transport retained as the
always-available fallback.

**Phases (7, all verified — 8–14):**

8. Performance Instrumentation & Baseline — `internal/metrics` + frozen base64 baseline + WebRTC CPU budget + PERF-04 latency hook.
9. Binary Frame Transport (Option B) — `stream.Sink` seam + `WSBinarySink` + `caps` handshake; ~33% fewer wire bytes; the permanent fallback.
10. Codec Tuning — `internal/codec` jpeg/webp (cgo libwebp, build-tag); measured default = jpeg (webp opt-in).
11. WebRTC Feasibility Gate — JPEG→VP8 transcode measured GO (p95 26.2 ≤ 33.33 CPU-ms/frame); ceiling + cap 4.
12. WebRTC Server Transcode & Lifecycle — `internal/webrtc` per-session pion VP8 track + transcode + keepalive + RTCP + enforced cap + `stopWebRTC`; loopback-decode + leak proven.
13. WebRTC Signaling, Negotiation & Client — server-offer SDP/ICE over the existing WS + Connected-gated sink swap + browser `<video>` + WS fallback + CLI knobs + falsifiable latency (GAP #2).
14. Invariant Re-verification & Leak Audit — v1.0 invariants re-verified (-race, both build legs); six-trigger WebRTC leak matrix; no SPEC §20 regression.

**Requirements:** 20 v2.0 requirements (PERF-01..05, XPORT-01..05, CODEC-01..03, RTC-01..05, INV-01..02), 100% mapped + verified.

**Verdict:** COMPLETE (`MILESTONE-AUDIT.md`) — WebRTC ships end-to-end (real-browser
`<video>` renders live VP8; `--webrtc=false` falls back to the WS canvas), proven by
an in-process pion loopback, a Go-pion-client-over-WS E2E, and a real headless-Chromium
smoke. Both build legs green; `-race` clean.

**Performance (measure-first, `perf/BENCHMARKS.md`):** binary WS ~33% fewer wire bytes;
JPEG→VP8 transcode p95 26.2 ms/frame (< 33.33 budget); WebRTC receiver jitter-buffer
latency ~9 ms/frame @13fps (localhost). Default codec jpeg (webp opt-in).

**Security:** `pass_with_debt` (`MILESTONE-SECURITY-REVIEW.md`) — no blocker; 2 findings
fixed in-milestone (unbounded pre-answer ICE buffer; reconnect Conn-orphan/cap leak),
1 clarified (`--webrtc` help), 3 accepted as SPEC §22 prod hardening (ICE local-IP
disclosure, ICE UDP egress, PLI keyframe amplification).

**Stack added:** `pion/webrtc/v4` v4.2.16 (pure Go) · cgo `libvpx` (VP8) + `libwebp`
(WebP), build-tag isolated so the `CGO_ENABLED=0` WS/JPEG fallback stays shippable.

**Accepted debt carried forward (SPEC §22):** v1.0 debt (SSRF rebinding TOCTOU, WS
Origin check, `/debug` exposure) unchanged · WebRTC ICE local-IP disclosure + UDP
egress (needs SettingEngine IP filter / mDNS / per-session netns) · PLI-flood rate
limiting · no live Chromium-crash watcher (sweeper reaps) · rigorous `tc netem`
cross-transport wall-clock glass-to-glass (shared-clock harness).
