---
gsd_state_version: 1.0
status: milestone_complete
stopped_at: v2.0 Streaming Performance & WebRTC SHIPPED (2026-07-06) — WebRTC primary + WS fallback; all 20 requirements verified; security pass_with_debt; MILESTONE-AUDIT verdict COMPLETE. Next: v3.0 Session Persistence intake/decomposition.
last_updated: "2026-07-06T14:15:00.000Z"
last_activity: "2026-07-06 - v2.0 CLOSED: Phase 14 invariant re-verification + six-trigger leak matrix green (both build legs, -race); security review (2 findings fixed in-milestone, 3 accepted SPEC §22 debt); docs/ refreshed; MILESTONE-AUDIT + MILESTONES + PROJECT + REQUIREMENTS updated."
progress:
  total_phases: 7
  completed_phases: 7
  total_plans: 14
  completed_plans: 14
  percent: 100
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-05)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's code, storage, and downloads stay entirely inside server-side Chromium — the local endpoint only sees rendered pixels and sends input.
**Current focus:** Between milestones — v2.0 Streaming Performance & WebRTC SHIPPED (phases 8–14). Next target: v3.0 Session Persistence (seeded, not decomposed).

## Current Position

Milestone: v2.0 — SHIPPED + closed 2026-07-06 (all 7 phases 8–14 complete + verified)
Status: WebRTC ships end-to-end (primary + WS fallback) — proven in a real browser + a Go-pion-over-WS E2E; v1.0 invariants re-verified across the rework (both build legs, `-race`); security `pass_with_debt`; docs refreshed.
Last activity: 2026-07-06 - v2.0 closed

Total Phases (v2.0): 7 (phases 8–14) — all complete

Progress: [██████████] 100% (7/7 v2.0 phases)

## ▶ Next Up

**v3.0 Session Persistence via Isolated Contexts** (seeded, not decomposed). Run
milestone intake → decomposition → red-team (`/anvil-new-milestone`, or discuss
first). Security-relevant: a credential-bearing store (persisted cookies +
localStorage) that needs an identity/auth story. Seed:
`.planning/research/v3.0-session-persistence-seed.md`.

### Phase 11 gate result (parameterizes 12–13)
- **GO.** Measured JPEG→VP8 transcode: streaming p50 18.0 / **p95 26.2 ms/frame** (keyframe upper bound p95 29.2) — under the 33.33 ms/frame ceiling. `internal/vp8` (cgo libvpx 1.15.0) + `perf/cmd/vp8bench` + `perf/vp8-transcode-gate.json`. Per-session ceiling 33.33 ms/frame; concurrent-session cap 4.

### Carried advisories
- F8/F9: client-decode CPU sits at the browser timer floor; clean measured transport wins are server-side. Non-blocking.
- **F10 (Phase 10):** WebP transcode ~44 ms/frame → `--codec webp` is an opt-in (cgo builds), NOT the default. Default stays `jpeg` (0-cost passthrough + cgo-free-fallback safety). See `perf/codec-comparison.md`.
- **F11 (Phase 11):** the VP8 gate's VP8 byte sizes (~14.8 KB/frame) are CONSERVATIVE — the corpus is a busy *animated* page so P-frames carry large residuals; a static/typical page yields far smaller P-frames. The CPU gate (the actual metric) passed with headroom regardless.
- **GAP #1 CLOSED (2026-07-06):** VP8 perceptual quality is now measured — a 3-way JPEG/WebP/VP8 matched-bitrate quality+size+CPU table (`perf/codec-comparison.{json,md}`) backed by a new cgo VP8 decoder in `internal/vp8`. VP8 @2000k = best luma fidelity of the three at the incumbent bitrate. GAP #2 (glass-to-glass latency) stays deferred to Phase 13 (needs a live WebRTC client). See RESUME.md.

## Shipped Milestones

- **v1.0 POC** — SHIPPED 2026-07-05, phases 1–7, all 28 v1 requirements verified, security `pass_with_debt`. See `MILESTONES.md`.
- **v2.0 Streaming Performance & WebRTC** — SHIPPED 2026-07-06, phases 8–14, all 20 requirements verified, security `pass_with_debt` (2 findings fixed in-milestone). Coexisting WebRTC VP8 (primary) + WS (fallback), measured. See `MILESTONES.md` + `MILESTONE-AUDIT.md`.

## Next Milestone Target

- **v3.0 Session Persistence via Isolated Contexts** — seeded 2026-07-06 (co-driver): Rod incognito/isolated context per session + persist/restore per-user cookies + localStorage to a DB. Seeded, not yet decomposed. See `.planning/research/v3.0-session-persistence-seed.md` + `ROADMAP.md`.

## Accumulated Context

### Decisions

Decisions are logged in PROJECT.md Key Decisions table. Affecting current (v2.0) work:

- v1.0: Stack locked — Go 1.26 + Rod v0.116.2 + coder/websocket v1.8.15 + yaml.v3 + oklog/ulid/v2; stdlib flag + slog.
- v1.0: Rendering = CDP screencast → JPEG (quality 60–75, FPS cap, latest-wins backpressure); wire format = Option A (JSON + base64) over a single-writer WS.
- v1.0: SSRF enforced in the browser request path (Rod hijack); rebinding TOCTOU is accepted debt (SPEC §22).
- **v2.0 LOCKED:** WebRTC **coexists** with the WS/screencast path — WebRTC primary when negotiated, WS binary (Option B) is the always-available fallback.
- **v2.0 LOCKED:** Measure-first — every perf change ships with a baseline→after comparison.
- **v2.0 LOCKED (2026-07-05, user):** cgo is acceptable — libvpx/libwebp/openh264 deps are NOT a deploy blocker.
- **Phase 10 (measured):** frame codec default = `jpeg` (passthrough); `webp` opt-in (cgo). No baseline re-capture. First cgo (libwebp) in `internal/codec`, build-tag isolated.
- **Phase 11 (measured, GO):** JPEG→VP8 transcode fits the budget (streaming p95 26.2 ≤ 33.33 ms/frame). Per-session CPU ceiling = 33.33 ms/frame; concurrent-session cap = 4. WebRTC build greenlit. Second cgo (libvpx) in `internal/vp8`, build-tag isolated. Encoder: realtime CBR, g_threads=1, cpu-used=8 (tunable).
- v2.0 (research-verified): pion/webrtc is transport-only (no encoder); CDP emits jpeg/png → WebRTC = server-side JPEG→VP8. Only real gate was per-session CPU → now measured GO.

### Pending Todos

None.

### Blockers/Concerns (v2.0)

- **RESOLVED — libvpx + the CPU gate.** libvpx-dev installed (1.15.0); Phase 11 measured the transcode = GO. The one real gate is cleared.
- **Phase 12 will add `pion/webrtc`** (transport-only) — new dependency; wire `internal/vp8` output to `WriteSample`.
- **Invariant preservation:** the transport rework + per-session PeerConnection/encoder/RTCP goroutines mean single-writer WS, no-client-DOM-HTML, download-quarantine, SSRF, and `SetReadLimit(1<<20)` must be re-verified (Phase 14) + the `CGO_ENABLED=0` fallback build check.
- **pion gotchas (plan-time):** `WriteSample` silently no-ops before negotiation; keyframes need RTCP PLI handling (drain `rtpSender.Read`). See `research/PITFALLS.md`.

## Session Continuity

Last session: 2026-07-06
Stopped at: Phase 11 complete + GO. Phase 12 (WebRTC server transcode) next — unblocked. v3.0 milestone target + adaptive-frame-refresh idea seeded in ROADMAP.
Resume file: .planning/RESUME.md (read first on resume — bench-gap closure plan + Phase 12 pointer)
