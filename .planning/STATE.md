---
gsd_state_version: 1.0
status: milestone_active
stopped_at: "Phase 24 complete (Adaptive Video-Mode Switch, ADAPT-01) 2026-07-08 — pure-Go hysteresis videoModeController (internal/server/video_mode.go): recent-window produced-FPS (sink-independent) + delta-only changed-tile-area EWMA feed a two-state {tile,video} machine (enter needs BOTH fps+area for EnterDwell; exit on EITHER for ExitDwell; no flap). onEnter server-initiates the tile->WebRTC hand-off (reuses webrtcSignaler.start; readLoop rejects client webrtc-steal on tile, D-02); onExit reverts + ForceKeyframe; ErrAtCapacity/disabled/no-cgo -> latches unavailable, stays on tile, no storm. Client handleVideoMode toggles canvas<->video (reuses tested Phase-13 display). Both ROADMAP criteria proven (real pion -race negotiation hand-off/revert test + ErrAtCapacity both legs). Metrics-off-by-default correctness fix (live recorder for tile+webrtc). Engineer worker cancelled at 38m near completion; lead finalized gofmt + re-verified both legs + authored SUMMARY. QA verdict pass_with_debt (O24-1: new client glue lacks an executing regression test — tracked for milestone-close). Committed. Next: discuss-phase-25 (Measured Comparison & Default-Transport Decision)."
last_updated: "2026-07-08T02:30:00.000Z"
last_activity: "2026-07-08 - phase 24 Adaptive Video-Mode Switch executed (worker cancelled near done; lead-finalized) + QA pass_with_debt (O24-1 tracked); committed; autonomous run continuing to phase 25"
progress:
  total_phases: 26
  completed_phases: 24
  total_plans: 26
  completed_plans: 23
  percent: 92
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-07)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's code, storage, and downloads stay entirely inside server-side Chromium — the local endpoint only sees rendered pixels and sends input.
**Current focus:** v4.0 Adaptive Tile Streaming (KasmVNC-inspired) — Phase 24 (Adaptive Video-Mode Switch) COMPLETE + QA pass_with_debt; next is Phase 25 (Measured Comparison & Default-Transport Decision).

## Current Position

Milestone: v4.0 Adaptive Tile Streaming (KasmVNC-inspired) — IN PROGRESS (24/26 phases done). v1.0, v2.0, v3.0 SHIPPED.
Status: Phase 24 (Adaptive Video-Mode Switch, ADAPT-01) executed + independently QA-verified pass_with_debt. The tile transport now adaptively hands off to WebRTC/VP8 on detected video (hysteresis, no flap, real pion -race negotiation proof) and stays on tile when WebRTC is unavailable (ErrAtCapacity, stable, no storm). Tracked debt O24-1: the new client display-switch glue (~6 lines) has no executing regression test (server side fully proven; client reuses tested Phase-13 display) — to close before ship.
Last activity: 2026-07-08 — phase 24 complete (QA pass_with_debt); autonomous run continuing to phase 25.

## ▶ Next Up

**Phase 25: Measured Comparison & Default-Transport Decision** — discuss → plan → execute → verify.
The milestone's central falsifiable claim: on the docs/benches.md methodology, measure tile vs ws-binary
vs WebRTC across the four regimes (bytes under netem — tile-vs-WebRTC reported honestly; server encode+hash
CPU; worst-case client decode+composite CPU; text SSIM; glass-to-glass nav latency; no-freeze drop-convergence),
commit a baseline record, then a documented numeric default-transport `decision`/`gate_result` (SSIM ≥ ws-binary
by ≥ε, partial-repaint bytes win ≥Z%, convergence under ≥W% loss, within the CPU ceiling → default; else a
selectable non-default tier). Requirements: PERF-06, PERF-07. NOTE: netem is unavailable on this host
(programmatic drops + honest caveat, per the perf pattern).

**Tracked for milestone-close / audit (non-blocking):**
1. Debt O24-1 (Phase-24 QA): new client video_mode display-switch glue has no executing regression test —
   add a lightweight client-reaction test (inject video_mode:true/false; assert PC-prep + canvas↔video toggle
   + tile-restore via a telemetry flag; no real media) before ship.
2. The per-frame tile envelope's 1 MB fit is proven only at the default 1366×768 viewport (319 KiB); a very
   large resized viewport could exceed the client SetReadLimit(1<<20) on a full-tile frame — verify/bound in Phase 26.
3. Pre-existing repo-wide gofmt-version drift (Go 1.26 re-aligns untouched committed files:
   navigation.go, persistence/*, session/*_test.go) — candidate milestone-close hygiene sweep.

## v4.0 Decomposition Summary (2026-07-07)

New coexisting **adaptive tile transport** (KasmVNC-inspired dirty-tile encoding) plugged into the
`session.FrameSink` seam. Durable wins reframed (red-team M2) to **clarity + no-freeze**; bandwidth
is conditional (CDP already repaint-gates; the win is on partial-repaint frames). Pure-Go → both
build legs. 6 phases: 21 measurement gate → 22 tile Sink core → 23 wire format + client compositor
+ negotiation → 24 video-mode switch → 25 measured comparison + default decision → 26 invariant
re-verification + leak audit. Red-team folds: CAP-01 near-lossless capture (B1), MEAS-02 encode-CPU
gate (B2), WIRE-05 bounded-staleness refresh (B3), per-attach baseline + keyframeForcer (M1),
value-prop reframe (M2), dynamic-quality deferred to v4.1 (M3), WebRTC-cap-aware fallback (M4),
numeric gates (M5), decoded-image tile encoder (M6). See `REQUIREMENTS.md`, `ROADMAP.md`
(gate_result G-v4.0-roadmap-redteam).

## Shipped Milestones
- **v1.0 POC** — SHIPPED 2026-07-05 (phases 1–7).
- **v2.0 Streaming Performance & WebRTC** — SHIPPED 2026-07-06 (phases 8–14).
- **v3.0 Session Persistence via Isolated Contexts** — SHIPPED 2026-07-07 (phases 15–20).

## Session Continuity
Last session: 2026-07-07. Decomposed v4.0 (requirements + roadmap authored in-band; independent
roadmap red-team pre-mortem run + folded). Working tree: v4.0 planning artifacts + the uncommitted
keyframe-fix are all uncommitted (co-driver drives commits).
