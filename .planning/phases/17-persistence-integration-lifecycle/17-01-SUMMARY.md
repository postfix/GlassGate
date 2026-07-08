---
author: architect
responsible: architect
emitted_at: 2026-07-06T21:00:00.000Z
phase: 17
plan: "17-01"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/17-persistence-integration-lifecycle/17-01-PLAN.md
subsystem: persistence/lifecycle
tags: [STATE-02, STATE-04, snapshot-loop, capture-on-close]
completed: 2026-07-06
---

# Summary 17-01: Store seam + lifecycle capture

**Requirements:** STATE-02. **Status:** implemented + verified (independent E2E + review; F1/F2/F3 folded).

- `internal/persistence/store.go`: `Store{Save/Load}` + `MemStore` (Load returns (nil,nil) for unknown token; Phase 18 backs durable).
- `internal/browser/state.go` `SnapshotLive` (DOMStorage, live no-nav — cookies all-origin + current-origin localStorage; empirically current-origin-only in incognito).
- `internal/config/config.go`: `Sessions.SnapshotInterval` (default 30s).
- `internal/session`: `Session.restoreToken`/`RestoreToken()`; `Manager.store`/`snapshotInterval` + `SetStore`/`SetSnapshotInterval`;
  `snapshotLoop` (s.ctx-bound, named, reaped by Close; **merges** the partial live snapshot onto the prior stored
  state — refreshes cookies + current origin without dropping other origins, F2/F3); `captureOnClose`
  (liveness-probe-gated: alive→`browser.Capture` all-origin + Save UNCONDITIONALLY on success incl. empty=logout, F2;
  crash→skip). Persistence OFF (store nil, default) = no token, no goroutine, no capture (v1/v2 posture).

## Review folds (independent reviewer, agent://P17Review)
- **F1 (HIGH)** unbounded capture/restore Evals could hang → wedge the synchronous sweeper + leak the browser:
  FIXED — bounded Evals (`evalTimeout` 5s), bounded capture/restore navigations (`captureNavTimeout` 8s via
  `navigateWithin`/`reloadWithin`), + a total `captureBudget` (20s) deadline across origins.
- **F2 (MEDIUM)** logout not persisted → stale-credential resurrection: FIXED — captureOnClose Saves the complete
  state unconditionally on success; snapshotLoop merges (never drops origins). Regression test `TestPersistenceLogoutClearsStore`.
- **F3 (LOW)** late partial snapshot could clobber the complete teardown capture (latent for Phase-18 SQLite): FIXED —
  snapshotLoop re-checks `s.ctx.Done()` before Save, so captureOnClose is the authoritative last write.
- **F4 (LOW)** capture re-enters the live guard: benign, no action (reviewer-confirmed safe).

## Verification
- `go build ./... && CGO_ENABLED=0 go build ./...` green; `-race` clean on browser/session/persistence/config/server.

*Phase: 17-persistence-integration-lifecycle*
