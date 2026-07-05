---
gsd_state_version: 1.0
status: planning
stopped_at: Milestone v2.0 roadmap created (7 phases, 8–14) and approved — ready for Phase 8 planning.
last_updated: "2026-07-05T20:40:00.000Z"
last_activity: "2026-07-05 - v2.0 ROADMAP approved (phases 8–14; red-team folded)"
progress:
  total_phases: 7
  completed_phases: 0
  total_plans: 0
  completed_plans: 0
  percent: 0
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-05)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's code, storage, and downloads stay entirely inside server-side Chromium — the local endpoint only sees rendered pixels and sends input.
**Current focus:** Milestone v2.0 — Streaming Performance & WebRTC (roadmap approved; next: Phase 8)

## Current Position

Phase: 8 of 14 — Not started (next up)
Plan: -
Status: Roadmap approved — ready to discuss/plan Phase 8
Last activity: 2026-07-05 - v2.0 ROADMAP approved (phases 8–14)

Total Phases (v2.0): 7 (phases 8–14)
Completed Phases (v2.0): 0

Progress: [░░░░░░░░░░] 0% (0/7 v2.0 phases)

## ▶ Next Up

**Phase 8: Performance Instrumentation & Baseline** — build the measurement yardstick + WebRTC gate artifacts. Run `/anvil-discuss-phase 8` (or `/anvil-plan-phase 8`).

## Shipped Milestones

- **v1.0 POC** — SHIPPED 2026-07-05, phases 1–7, all 28 v1 requirements verified, security `pass_with_debt`. See `MILESTONES.md`.

## Accumulated Context

### Decisions

Decisions are logged in PROJECT.md Key Decisions table. Affecting current (v2.0) work:

- v1.0: Stack locked — Go 1.26 + Rod v0.116.2 + coder/websocket v1.8.15 + yaml.v3 + oklog/ulid/v2; stdlib flag + slog.
- v1.0: Rendering = CDP screencast → JPEG (quality 60–75, FPS cap, latest-wins backpressure); wire format = Option A (JSON + base64) over a single-writer WS.
- v1.0: SSRF enforced in the browser request path (Rod hijack); rebinding TOCTOU is accepted debt (SPEC §22).
- **v2.0 LOCKED:** WebRTC **coexists** with the WS/screencast path — WebRTC primary when negotiated, WS binary (Option B) is the always-available fallback. Client negotiates path; server supports both.
- **v2.0 LOCKED:** Measure-first — every perf change ships with a baseline→after comparison on the same metrics.
- **v2.0 LOCKED (2026-07-05, user):** cgo is acceptable — the VP8/H264 encoder (libvpx/openh264) and WebP (libwebp) cgo deps are NOT a deploy blocker. Codec choice is a pure encode-CPU-vs-bandwidth/quality tradeoff; no pure-Go-static-binary constraint.
- v2.0 (research-verified): pion/webrtc v4.2.16 is transport-only (ships no encoder); CDP `startScreencast` emits jpeg/png only → WebRTC = server-side JPEG→VP8 transcode. Bridge is GO on correctness; the only real gate is per-session CPU. See `research/SUMMARY.md`.

### Pending Todos

None yet.

### Blockers/Concerns (v2.0)

- **WebRTC per-session CPU budget (the one real gate — UNMEASURED):** the JPEG→I420→VP8 transcode is per-frame CPU the v1.0 passthrough never paid. Resolved by the Phase 8 instrumentation harness + a Phase 11 CPU-cost feasibility spike gate BEFORE the full WebRTC build. On single-host hardware the win may only materialize on a real (non-localhost) network — validate bandwidth with `tc netem`.
- **Invariant preservation:** the transport rework touches the single-writer WS (`internal/server/websocket.go`) and the frame loop (`internal/stream/screencast.go`), and adds per-session PeerConnection/encoder/RTCP-reader goroutines; the single-writer, no-client-DOM-HTML, download-quarantine, and SSRF invariants — plus `SetReadLimit(1<<20)` (commit 17dbe0c) — must be re-verified, not assumed. Dedicated Phase 12.
- **pion gotchas (plan-time):** `WriteSample` silently no-ops before negotiation; keyframes need RTCP PLI handling (drain `rtpSender.Read`). See `research/PITFALLS.md`.

## Session Continuity

Last session: 2026-07-05
Stopped at: Milestone v2.0 opened — defining requirements next.
Resume file: None
