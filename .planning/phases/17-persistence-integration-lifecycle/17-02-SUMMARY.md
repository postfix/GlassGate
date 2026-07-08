---
author: architect
responsible: architect
emitted_at: 2026-07-06T21:02:00.000Z
phase: 17
plan: "17-02"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/17-persistence-integration-lifecycle/17-02-PLAN.md
subsystem: persistence/lifecycle
tags: [STATE-02, STATE-04, snapshot-loop, capture-on-close]
completed: 2026-07-06
---

# Summary 17-02: Restore-on-create + functional-equivalence E2E

**Requirements:** STATE-04. **Status:** implemented + gate PASSED.

- `Manager.CreateWithToken(token)` (Create = CreateWithToken("")): mints/adopts a token; if store set +
  `Load(token)` returns state → `browser.Restore` BEFORE registering the session (atomic w.r.t. usability,
  D17-2 → no kiosk-goroutine/stream gating needed). Unknown/absent token → clean session with a fresh token.

## Verification (evidence, independent Tester agent://P17E2ETest)
- **STATE-04 gate** `TestPersistenceCreateCloseRestoreEquivalence` (real Chromium, MemStore): CreateWithToken(tok)→
  navigate fixture (auth cookie + localStorage)→Close (captureOnClose Saves)→CreateWithToken(tok) restore-on-create →
  B renders `authed:alice` (cookie round-tripped THROUGH the store) AND `localStorage.theme=='dark'`. PASS.
- `TestPersistenceOffByDefault`: no store → no token (`RestoreToken()==""`), no snapshot loop, no capture. PASS.
- `TestSnapshotGoroutineReaped`: s.ctx-bound snapshotLoop reaped on Close (0 loops survive, deterministic) — no leak. PASS.
- `TestPersistenceLogoutClearsStore` (F2 regression): logout+close persists the cleared state; no resurrection. PASS.
- `go test -race -p 1 ./internal/{browser,session,persistence,config,server}/...` all PASS; both build legs green.

*Phase: 17-persistence-integration-lifecycle*
