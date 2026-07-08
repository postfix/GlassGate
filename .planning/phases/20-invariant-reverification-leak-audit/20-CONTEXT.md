---
author: architect
responsible: architect
emitted_at: 2026-07-07T00:00:00.000Z
phase: 20
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/19-persistence-threat-model-hardening/19-VERIFICATION.md
  - SPEC.md
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 20: Invariant Re-verification & Leak Audit — Context

**Gathered:** 2026-07-07 (in-band, autonomous run). Requirements **INV-03, INV-04**. The final v3.0 phase:
prove every v1.0+v2.0 safety invariant survived the isolation/persistence rework, across BOTH isolation modes
AND the save/restore path, and that isolated sessions with capture/restore leak nothing across all six
triggers — no MVP regression. No design fork.

<domain>
## Phase Boundary

This phase VERIFIES; it builds/extends test + audit machinery, not features. It is the milestone's regression
gate before close, mirroring the v2.0 Phase-14 pattern — extended for the persistence surface.

### Grounded facts (verified across phases 15–19)
- **Invariants to re-verify (INV-03):** single-writer WS (`-race`), no remote HTML in the client DOM (UI-01),
  download quarantine (DL), SSRF guard (SEC-01), `SetReadLimit(1<<20)`, WebRTC coexistence + WS fallback.
  Plus the v3.0-specific: **both build legs** (cgo + `CGO_ENABLED=0`) compile + stream; **both isolation modes**
  (shared default + process) + the **save/restore path**.
- **Six-trigger leak matrix (INV-04):** the canonical triggers are in `internal/session/leak_matrix_test.go`
  (explicit-close, client-disconnect-immediate, disconnect-grace-expiry, idle-timeout, absolute-timeout,
  crash). The Phase-17 `snapshotLoop` goroutine is `s.ctx`-bound (reaped by Close) — it must return to
  baseline across all six triggers, alongside the goroutine + Chromium-process + DB-handle counts.
- **Arch-conditional browser-context metric (INV-04):** process mode → assert `getBrowserContexts()==1` per
  process (subsumed by the process count); shared mode → count via `Target.getBrowserContexts` and baseline it.
- **Persistence leak surface:** `SQLiteStore` holds one `*sql.DB` (closed at Shutdown); `snapshotLoop` +
  `captureOnClose` Save at teardown; the `s.ctx`-bound goroutine must be reaped.

### In scope (1 plan)

1. **20-01 — Invariant re-verification + six-trigger leak matrix + §20 regression.** Delegated to the Tester
   (authoritative) + an independent reviewer. Three deliverables:
   - **A. Invariant re-verification suite (INV-03), under both modes + the save/restore path:** re-run the
     v1/v2 invariant suites (SSRF `internal/security` + `internal/browser/hijack_integration`; download
     quarantine `internal/browser/downloads_integration`; single-writer WS + atomic pair + SetReadLimit
     `internal/server`; UI-01 no-remote-HTML) against HEAD. ADD: a save/restore-path variant (a session with
     persistence ON that captures + restores, then re-asserts each invariant) and a shared-mode + a
     process-mode variant. Both build legs compile + a `CGO_ENABLED=0` smoke streams WS/JPEG (WebRTC/WebP
     unavailable).
   - **B. Six-trigger leak matrix (INV-04), under both modes:** after N sessions with capture/restore, the
     goroutine count (incl. the named `snapshotLoop`) + Chromium-process count + DB-handle count return to
     baseline across all six triggers (incl. crash). In-process (fake launcher + `runtime.NumGoroutine` +
     a `snapshotLoop` stack-frame scan + `sql.DB.Stats().OpenConnections` for the DB handle) for reliability;
     a real-browser pprof/pgrep pass (cgo, skip w/o Chromium) confirms Chromium reclamation for a smaller N.
     The browser-context metric per the Phase-15 arch: process → `getBrowserContexts()==1`; shared → count
     via `Target.getBrowserContexts`, baselined + dropped to 0 after all sessions close.
   - **C. SPEC §20 MVP regression:** the 11 v1.0 acceptance criteria still pass under each transport mode
     (auto/ws-binary/ws-base64 + webrtc when enabled), with persistence OFF (the default) AND ON (save/restore).

### Out of scope
- Any new feature. Threat-model updates beyond carrying Phase 19's residual risks into the close audit.
- Off-host/KMS, real auth, token binding (SPEC §22 future work, documented in the Phase-19 threat model).

## The bar (hard)
- Every INV-03 invariant has a passing assertion tied to HEAD, under both modes + the save/restore path; `-race`
  clean on the affected packages; both build legs compile + the cgo-free leg streams WS/JPEG.
- The six-trigger leak matrix returns to baseline for goroutines (incl. `snapshotLoop`), Chromium processes,
  and DB handles, under both modes; the arch-conditional browser-context metric holds.
- No SPEC §20 regression under any transport × persistence (off/on).
- A typed `gate_result` (pass) recorded in 20-VERIFICATION; a typed `finding` for any residual that surfaces.

*Phase: 20-invariant-reverification-leak-audit*
