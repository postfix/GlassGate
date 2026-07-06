---
author: architect
responsible: architect
emitted_at: 2026-07-05T09:47:11.000Z
phase: null
artifact_kind: project
parent_artifacts:
  - SPEC.md
  - README.md
status: locked
---

# GlassGate

## What This Is

GlassGate is a **proof-of-concept server-side browser gateway** for JS-heavy
websites. The target website runs entirely inside a server-side Chromium
instance controlled by Go via [Rod](https://github.com/go-rod/rod)/CDP. The
local user browser is a **thin terminal**: it receives rendered JPEG frames over
a WebSocket, draws them into a `<canvas>`, and forwards mouse/keyboard/wheel/
resize events back to the server. Target-site JavaScript, cookies, storage,
tracking, and downloads never touch the client.

This is a **demonstration of the interaction model**, not a production security
boundary. It shows the browser lifecycle, the rendering pipeline, input
forwarding, and server-side control over downloads. It runs as a single server
on localhost / a trusted network with anonymous, ephemeral sessions.

## Core Value

**A user browses a JS-heavy site through the thin client and the target site's
executable code, storage, and downloads stay entirely inside server-side
Chromium — the local endpoint only ever sees rendered pixels and sends input.**

If frames stream, input round-trips correctly, and downloads are quarantined
server-side (never auto-reaching the client), the POC has proven its point.

## Milestones: v2.0 SHIPPED · v3.0 next

**v2.0 Streaming Performance & WebRTC — SHIPPED 2026-07-06.** Cut streaming
latency/bandwidth/CPU on a measured, incremental path (binary WS transport + codec
tuning) and landed a **coexisting WebRTC VP8 media pipeline** — the high-performance
primary when negotiated, with the WS transport retained as the always-available
fallback. Proven end-to-end in a real browser. See `MILESTONES.md`,
`MILESTONE-AUDIT.md` (verdict COMPLETE), `MILESTONE-SECURITY-REVIEW.md`
(`pass_with_debt`), and `perf/BENCHMARKS.md`.

**Locked decisions honored (v2.0):** WebRTC coexists (primary negotiated, WS binary
fallback); measure-first (every change baselined); cgo acceptable but build-tag
isolated so the `CGO_ENABLED=0` WS/JPEG fallback stays shippable; WebRTC =
server-side JPEG→VP8 (pion transport-only).

**Next target: v3.0 Session Persistence via Isolated Contexts** — seeded, **not yet
decomposed** (Rod incognito context per session + persist/restore per-user cookies +
per-origin localStorage to a DB). Security-relevant (credential-bearing store; needs
an identity/auth story). See `.planning/research/v3.0-session-persistence-seed.md`.

## Requirements

### Validated

All 28 v1 POC requirements shipped + verified in **v1.0** (2026-07-05); the 11 SPEC
§20 MVP acceptance criteria pass. Sessions & lifecycle, rendering/streaming,
navigation + SSRF safety, input forwarding, server-side download quarantine,
structured logging, and file/CLI config are validated against the code.

All **20 v2.0 requirements** (PERF-01..05, XPORT-01..05, CODEC-01..03, RTC-01..05,
INV-01..02) shipped + verified in **v2.0** (2026-07-06) — see `REQUIREMENTS.md`
traceability + `MILESTONE-AUDIT.md`: perf instrumentation + committed baseline,
binary WS transport (~33% fewer bytes), codec tuning (jpeg default / webp opt-in),
the coexisting WebRTC VP8 pipeline (primary + WS fallback, measured ~9 ms/frame
receive latency), and the v1.0 invariants re-verified across the rework (both build
legs, `-race`).

### Active

None — between milestones. Next: **v3.0 Session Persistence** (seeded, awaiting
intake / decomposition / red-team).

### Out of Scope (POC)

- Authentication / multi-user accounts — anonymous sessions only (SPEC §3, §4)
- Container / microVM isolation, syscall filtering, production sandboxing — server is **not** protected from browser compromise (SPEC §3, §4)
- Enterprise policy engine, DLP, malware scanning of quarantined files (SPEC §3)
- WebRTC video streaming — POC uses CDP screencast (SPEC §3, §22)
- Audio support (SPEC §3)
- File upload passthrough, download release-to-client workflow (SPEC §3, §5)
- Clipboard sync beyond POC scope, persistent user profiles, multi-tab UI (SPEC §3)
- Browser crash recovery, cluster/horizontal scaling, egress routing, abuse/rate controls, admin UI (SPEC §3, §21, §22)
- Mobile touch optimization, censorship-resistance hardening (SPEC §3)

## Key Decisions

| Decision | Rationale | Outcome |
| --- | --- | --- |
| Go + Rod + Chromium/CDP | Spec-prescribed stack; Rod is a mature Go CDP driver; Chromium at `/usr/bin/chromium` | Validated (v1.0) |
| CDP screencast for rendering (not WebRTC) in v1.0 | Simplest path to a working stream loop | Validated (v1.0); WebRTC added in v2.0 as coexisting primary |
| JPEG frames, quality 60–75, 10–20 FPS cap, drop-when-slow | Responsiveness over perfect delivery | Validated (v1.0); codec/quality revisited in v2.0 |
| JSON+base64 frames (Option A) first, binary payload (Option B) as perf upgrade | Option A simplest end-to-end; upgrade once loop works | Validated (v1.0 = Option A); Option B scheduled in v2.0 |
| Ephemeral per-session Chromium profile, deleted on close | No shared cookies/storage/cache; isolation between sessions | Validated (v1.0) |
| Downloads default = QUARANTINE (server-side), never auto-forward | Protects local endpoint from drive-by downloads | Validated (v1.0) |
| SSRF private-IP blocking ON by default; `--allow-private-targets` to override | Prevents the remote browser becoming an SSRF tool | Validated (v1.0); rebinding TOCTOU accepted debt (SPEC §22) |
| Single server, localhost / trusted network, anonymous sessions | POC is not a production security boundary | Validated (v1.0) |
| **v2.0** WebRTC COEXISTS with WS transport (not replace) | WebRTC = high-perf primary; WS binary = robust fallback | Locked (v2.0) |
| **v2.0** Measure-first: baseline→after on every perf change | "Faster" must be a measured result, not a claim | Locked (v2.0) |
| **v2.0** cgo is acceptable (VP8/H264/WebP encoders) | User decision; removes the pure-Go-static-binary constraint | Locked (v2.0) |
| **v2.0** WebRTC = server-side JPEG→VP8 transcode (CDP emits jpeg/png only; pion is transport-only) | Research-verified; correctness GO, gated on per-session CPU | Locked (v2.0) |

## Context

- **Language/toolchain:** Go 1.26.0 (module path `github.com/postfix/GlassGate`).
- **Runtime deps:** Chromium (`/usr/bin/chromium`, also `google-chrome` available); Rod for CDP control; a WebSocket library.
- **Deployment target:** single binary, `127.0.0.1:8080` default, headed or headless Chromium.
- **Authoritative source of truth:** `SPEC.md` — a complete POC spec with a 9-step
  implementation sequence (§19), MVP acceptance criteria (§20), suggested layout
  (§18), and full WebSocket protocol (§11–§13). The roadmap derives from it.
- **Known POC limitations** are accepted up front (SPEC §21): higher latency, no
  audio, non-production screencast, likely keyboard-layout bugs, no server-compromise
  isolation.

## Evolution

This document evolves at phase transitions and milestone boundaries.

**After each phase transition:**
1. Requirements invalidated? → Move to Out of Scope with reason
2. Requirements validated? → Move to Validated with phase reference
3. New requirements emerged? → Add to Active
4. Decisions to log? → Add to Key Decisions
5. "What This Is" still accurate? → Update if drifted

**After each milestone:**
1. Full review of all sections
2. Core Value check — still the right priority?
3. Audit Out of Scope — reasons still valid?
4. Update Context with current state

---
*Last updated: 2026-07-06 — v2.0 Streaming Performance & WebRTC SHIPPED (WebRTC primary + WS fallback); v3.0 Session Persistence is the next (seeded) target.*
