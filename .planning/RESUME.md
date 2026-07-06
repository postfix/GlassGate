---
author: architect
responsible: architect
artifact_kind: resume_handoff
status: active
emitted_at: 2026-07-06T14:20:00.000Z
parent_artifacts:
  - .planning/STATE.md
  - .planning/MILESTONE-AUDIT.md
  - .planning/ROADMAP.md
  - perf/BENCHMARKS.md
---

# RESUME — GlassGate (context handoff)

Read this first after a context clear. Authoritative state: `.planning/STATE.md`.

## Where we are

**Between milestones.** **v2.0 Streaming Performance & WebRTC is SHIPPED + closed
(2026-07-06)** — all 7 phases (8–14) complete + verified, all 20 requirements met,
security `pass_with_debt`, `MILESTONE-AUDIT.md` verdict COMPLETE. v1.0 POC shipped
2026-07-05.

What v2.0 delivered: a **coexisting WebRTC VP8 pipeline** (high-perf primary when
negotiated) + the **WS transport** (base64/binary) as the always-available fallback,
on a measure-first path (binary transport + codec tuning). Proven end-to-end in a
real browser; v1.0 safety invariants re-verified across the rework.

- Full suite green: `go test -race -p 1 ./...` on BOTH cgo and `CGO_ENABLED=0` legs.
  Run tests serialized (`-p 1`) — a busy machine OOMs with many parallel browser tests.
- Toolchain: Go 1.26, cgo (cc/gcc/pkg-config), libwebp 1.5.0, libvpx 1.15.0,
  pion/webrtc/v4 v4.2.16. Chromium at `/usr/bin/chromium`.
- The tracked `ssbp` binary is intentionally left dirty (build artifact).

## Key facts / conventions (so you don't rediscover)

- **Transport seam:** `session.FrameSink` (WSBase64Sink / WSBinarySink /
  `webrtc.Sink`); the active sink swaps atomically at connect + on WebRTC connect
  (revert on close). WebRTC = server-side JPEG→VP8 (pion is transport-only).
- **cgo isolation:** all cgo behind `//go:build cgo` + `!cgo` stubs, so the
  `CGO_ENABLED=0` WS/JPEG fallback stays shippable (WebRTC/WebP unavailable there).
- **WebRTC lifecycle:** per-session Conn; `sess.StopWebRTC()` on disconnect + at
  `Manager.Close` (between cancel and browser-kill); enforced concurrent cap (4).
- Perf numbers: `perf/BENCHMARKS.md`. Security debt: `MILESTONE-SECURITY-REVIEW.md`.

## THE TASK ON RESUME: start v3.0

**v3.0 Session Persistence via Isolated Contexts** is the next target — **seeded,
not yet decomposed.** Run milestone intake → decomposition → red-team
(`/anvil-new-milestone`, or discuss first). It is **security-relevant**: a
credential-bearing store (persisted cookies + per-origin localStorage) that needs an
identity/auth story (sessions are anonymous ULIDs today). Full design seed + the
co-driver's draft (Save/LoadFullSession) + open questions:
`.planning/research/v3.0-session-persistence-seed.md`.

## Carried debt (SPEC §22 future work)
- v1.0: SSRF rebinding TOCTOU · WS Origin check disabled · `/debug` profile_dir.
- v2.0: WebRTC ICE local-IP disclosure + UDP egress (needs SettingEngine IP filter /
  mDNS / per-session netns) · PLI-flood rate limiting · no live Chromium-crash watcher
  (sweeper reaps) · rigorous `tc netem` cross-transport wall-clock glass-to-glass.
