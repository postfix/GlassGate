---
gsd_state_version: 1.0
status: planning
stopped_at: v3.0 Session Persistence via Isolated Contexts STARTED (2026-07-06) — milestone confirmed + decisions locked (restore-token identity; SQLite + app-level AES-256-GCM; cookies + per-origin localStorage; error-returning Rod API). Defining requirements → roadmap.
last_updated: "2026-07-06T15:00:00.000Z"
last_activity: "2026-07-06 - v3.0 started: milestone intake confirmed, scope forks locked; REQUIREMENTS + ROADMAP next."
progress:
  total_phases: 0
  completed_phases: 0
  total_plans: 0
  completed_plans: 0
  percent: 0
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-06)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's code, storage, and downloads stay entirely inside server-side Chromium — the local endpoint only sees rendered pixels and sends input.
**Current focus:** v3.0 Session Persistence via Isolated Contexts — defining requirements + roadmap. Isolated incognito contexts + cookie/per-origin-localStorage capture/restore + encrypted SQLite store keyed by an opaque restore token.

## Current Position

Milestone: v3.0 Session Persistence via Isolated Contexts — STARTED 2026-07-06
Phase: Not started (defining requirements → roadmap)
Status: Milestone intake confirmed; scope decisions locked. Writing REQUIREMENTS.md, then ROADMAP.md (red-team gated).
Last activity: 2026-07-06 - v3.0 intake

## ▶ Next Up

Finish REQUIREMENTS.md + ROADMAP.md (red-team gated), then `/anvil-discuss-phase 15` for the first v3.0 phase.

## Locked Decisions (v3.0)

- **Identity = restore-token, no accounts** — persistence keyed by an opaque bearer token; real auth deferred (SPEC §22); anonymous-POC posture holds.
- **Storage = SQLite (pure-Go driver) + app-level AES-256-GCM** — key out-of-band (config/env); keeps `CGO_ENABLED=0` fallback shippable; encryption mandatory (credential-bearing store).
- **Breadth = cookies + per-origin localStorage**; sessionStorage + IndexedDB deferred.
- **Rod error-returning API** (not `Must*`), matching `internal/browser`.
- **Crash resilience:** save on graceful teardowns + periodic snapshot (last-snapshot-wins).

## Shipped Milestones

- **v1.0 POC** — SHIPPED 2026-07-05, phases 1–7, all 28 v1 requirements verified, security `pass_with_debt`. See `MILESTONES.md`.
- **v2.0 Streaming Performance & WebRTC** — SHIPPED 2026-07-06, phases 8–14, all 20 requirements verified, security `pass_with_debt`. Coexisting WebRTC VP8 (primary) + WS (fallback), measured. See `MILESTONES.md` + `MILESTONE-AUDIT.md`.

## Accumulated Context

### Decisions

Logged in PROJECT.md Key Decisions table. Carried into v3.0:

- **v1.0 stack/posture:** Go 1.26 + Rod v0.116.2 + coder/websocket v1.8.15 + yaml.v3 + oklog/ulid/v2; stdlib `flag` + `slog`. Ephemeral per-session Chromium profile deleted on close. SSRF guard in the browser request path (rebinding TOCTOU accepted debt). Download quarantine default.
- **v2.0:** WebRTC coexists (primary) + WS binary fallback (Option B); measure-first; cgo acceptable but build-tag isolated so `CGO_ENABLED=0` stays shippable; WebRTC = server-side JPEG→VP8 (pion transport-only).
- **v3.0 (locked, above):** restore-token identity; SQLite + app-level AES-256-GCM; cookies + per-origin localStorage; error-returning Rod API.

### Pending Todos

None.

### Blockers/Concerns (v3.0)

- **Incognito migration touches the lifecycle layer** (`internal/browser`, `internal/session`) — the v1.0 isolation invariants (SSRF/SEC-01, download quarantine, single-writer WS, UI-01, `SetReadLimit`) + v2.0 WebRTC coexistence must be re-verified (INV phase), like Phase 14.
- **Per-origin localStorage** — capture/restore must iterate ALL visited origins, not just the current page; restore requires navigate-before-inject (Chrome refuses localStorage on `about:blank`), then reload.
- **Credential-bearing store** — persisted cookies/localStorage are auth-bearing; at-rest encryption + key handling + no-client-exposure + no-logging + retention are mandatory (threat model, PSEC phase).
- **Crash teardown** gives no live page to save from → periodic snapshots (last-snapshot-wins) bound the loss.
- **Pure-Go SQLite** driver (e.g. `modernc.org/sqlite`) to keep the `CGO_ENABLED=0` fallback intact — validate at plan time.

## Session Continuity

Last session: 2026-07-06
Stopped at: v3.0 intake complete — milestone + scope forks confirmed with co-driver; PROJECT.md updated. Next: write REQUIREMENTS.md, draft ROADMAP.md, red-team, commit.
Resume file: .planning/RESUME.md
