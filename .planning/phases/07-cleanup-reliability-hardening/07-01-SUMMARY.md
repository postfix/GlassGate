---
phase: "07"
plan: "01"
name: "Cleanup Reliability & Hardening"
author: engineer
responsible: engineer
artifact_kind: summary
status: locked
parent_artifacts:
  - .planning/phases/07-cleanup-reliability-hardening/07-01-PLAN.md
---

# Phase 7 Summary — Cleanup Reliability & Hardening

## Delivered

Full idle/absolute/disconnect-grace timeouts via a single sweeper goroutine, startup
orphan sweep, per-session lifecycle context binding every per-session goroutine,
grace-cancel-on-reconnect, idempotent teardown under concurrent triggers, and a
goroutine-leak audit.

**New/changed:**
- `internal/session/session.go` — `ctx context.Context` + `cancel context.CancelFunc` (set in `newSession`, cancelled in `Close`) + `Context()` accessor; `graceDeadline time.Time` + `GraceDeadline()`/`SetGraceDeadline()`/`ClearGraceDeadline()` (guarded by `mu`).
- `internal/session/manager.go` — `sweeper` goroutine (started in `New`, stopped via `Shutdown`) reaping idle/absolute/grace-expired sessions every `sweepInterval` (5s default, `SetSweepInterval` for tests); `StartupSweep()` removes stale `s_*` session dirs not in the registry (logs `orphan_sweep`); `Shutdown()` idempotent; removed the Phase-2 per-session `AfterFunc` (the sweeper covers absolute); `Close` cancels the session context (stops all per-session goroutines).
- `internal/server/websocket.go` — `handleWS` uses `sess.Context()` (not `context.Background()`); on connect clears `graceDeadline` (reconnect-resume); on disconnect arms `graceDeadline` (sweeper closes after grace; no immediate `Close`); rejects a closed/gone session.
- `cmd/ssbp/main.go` — calls `mgr.StartupSweep()` after `New`; `defer mgr.Shutdown()`.
- `internal/session/phase7_test.go` — idle/absolute/grace-expiry, grace-cancel-on-reconnect, orphan sweep, goroutine-leak (20 cycles, ±2), concurrent-close (8 goroutines, no panic), Shutdown idempotent.

## Requirements: SESS-04, SESS-06 — delivered.

## Evidence
- Idle timeout closes (0.06s); absolute timeout closes (existing test, sweeper-based); grace expiry closes (0.08s); grace-cancel-on-reconnect survives (0.12s); orphan sweep removes stale `s_` dir; 20 create/close cycles → goroutine delta ≤2; 8 concurrent Close → no panic (`-race` clean); Shutdown idempotent.

## Note
A first engineer agent was cancelled mid-implementation (it landed the production code but struggled with the read tool on test files). The architect wrote the clean test file and fixed two test-shape issues (`config.Duration` type, realistic `s_<ULID>` stale-dir name for `isSessionID`).