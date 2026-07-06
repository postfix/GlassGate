---
gsd_state_version: 1.0
status: shipped
stopped_at: "v3.0 Session Persistence via Isolated Contexts SHIPPED 2026-07-07 — all 6 phases (15-20) complete + verified, all 18 requirements met, security PASS (0 HIGH/MEDIUM surviving; 6 findings fixed in-milestone), MILESTONE-AUDIT verdict COMPLETE. Autonomous run finished. Between milestones."
last_updated: "2026-07-07T01:15:00.000Z"
last_activity: "2026-07-07 - v3.0 milestone closed (autonomous run)"
progress:
  total_phases: 20
  completed_phases: 20
  total_plans: 15
  completed_plans: 15
  percent: 100
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-07)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's code, storage, and downloads stay entirely inside server-side Chromium — the local endpoint only sees rendered pixels and sends input.
**Current focus:** Between milestones. v3.0 shipped; no active milestone.

## Current Position

Milestone: none active. v1.0, v2.0, v3.0 all SHIPPED.
Status: Autonomous run (anvil-autonomous) complete for v3.0 phases 15→20 + milestone close.
Last activity: 2026-07-07 — v3.0 milestone closed.

## ▶ Next Up

No active milestone. Start the next one with `/anvil-new-milestone` (or `anvil-new-project`
conventions) when the next increment is scoped. Candidates from v3.0's deferred/future work
(SPEC §22, `docs/persistence-threat-model.md`): off-host/KMS key management, real
authentication/accounts, sessionStorage/IndexedDB persistence, restore-token management UI,
token binding (client IP/UA/device).

## v3.0 Summary (SHIPPED 2026-07-07)

Dual-mode session isolation (`browser.isolation`: `shared` default / `process`) + encrypted,
opt-in session persistence (cookies + per-origin localStorage via an AES-256-GCM SQLite
store, keyed by a 256-bit restore token). Persistence OFF by default. 6 phases (15-20), 18
requirements, 6 security findings fixed in-milestone (0 surviving). See `MILESTONES.md`,
`MILESTONE-AUDIT.md`, `MILESTONE-SECURITY-REVIEW.md`, `docs/persistence-threat-model.md`.

**Design fork (resolved by co-driver):** dual-mode isolation, default shared (overriding the
seed's incognito-only intent), for resource efficiency — documented residual: shared-mode
crash blast radius, mitigated by persistence.

## Shipped Milestones
- **v1.0 POC** — SHIPPED 2026-07-05 (phases 1–7).
- **v2.0 Streaming Performance & WebRTC** — SHIPPED 2026-07-06 (phases 8–14).
- **v3.0 Session Persistence via Isolated Contexts** — SHIPPED 2026-07-07 (phases 15–20).

## Session Continuity
Last session: 2026-07-07. Autonomous run (anvil-autonomous) completed all remaining v3.0
phases + milestone close in one continuous session.