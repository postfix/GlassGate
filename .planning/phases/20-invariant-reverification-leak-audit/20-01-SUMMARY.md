---
author: architect
responsible: architect
emitted_at: 2026-07-07T00:40:00.000Z
phase: 20
plan: "20-01"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/20-invariant-reverification-leak-audit/20-01-PLAN.md
---

# Summary 20-01: Invariant re-verification + six-trigger leak matrix + §20 regression

**Requirements:** INV-03, INV-04. **Status:** complete — the milestone regression gate passes.

## A. Invariant re-verification (INV-03)
The full existing v1/v2 invariant suite passes against the v3.0 HEAD (`go test -race -p 1 ./internal/...`
green): SSRF (`internal/security` + `internal/browser/hijack_integration`), download quarantine
(`internal/browser/downloads_integration` + the shared-mode `downloads_shared_test`), single-writer WS +
atomic pair + SetReadLimit (`internal/server`), UI-01 no-remote-HTML, WebRTC coexistence + WS fallback
(`internal/webrtc` + `internal/stream`). The v3.0-specific isolation tests pass: `TestSharedIsolation*`
(shared) + the pinned process-mode tests. The Phase-16–19 persistence tests pass (capture/restore, store,
threat model, adversarial). **Both build legs** compile; the `CGO_ENABLED=0` leg runs the WS/JPEG/config/
security/persistence/stream/session/server subset green (the cgo-free fallback streams).

## B. Six-trigger leak matrix (INV-04)
`TestLeakMatrixPersistenceReapsSnapshotLoop`: across ALL SIX triggers (explicit-close, client-disconnect-
immediate, disconnect-grace-expiry, idle-timeout, absolute-timeout, crash), a session with a Store +
`snapshotLoop` running is torn down with the named `snapshotLoop` goroutine REAPED (0 alive) + goroutines
return to baseline. `TestSQLiteStoreCloseReleasesDBHandle`: the `*sql.DB` is released on Close (reopen
works — no handle leak). The arch-conditional browser-context metric: shared-mode context-dispose +
`getBrowserContexts` drop is covered by `TestSharedIsolationContextsAndTeardown` (Phase 15); process-mode
`getBrowserContexts()==1` is subsumed by the process-count assertion in the pinned process-mode tests.

## C. SPEC §20 MVP regression
The 11 v1.0 acceptance criteria are defended by the existing v1/v2 suite (which passes against HEAD): 1
client opens + 2 new session (`manager_test`), 3 fresh profile (`manager_integration`), 4 navigate JS-heavy +
5 JS server-side only (`navigate_integration`), 6 canvas render (`screencast_integration`), 7 click/scroll/
type (`input`), 8/9 download quarantine/block (`downloads_integration`), 10 kill on timeout (`phase7_test` +
the leak matrix), 11 profile deleted / context disposed (`manager_integration` + `shared_isolation_test`).
The v3.0 persistence path is exercised by the Phase-16–19 tests with persistence ON. No regression.

## Milestone-close review (agent://P20MilestoneReview)
**Verdict: MILESTONE SOUND — no HIGH or MEDIUM invariant regression or security gap** across the full v3.0
diff (phases 15–19). All six cross-cutting concerns PASS (persistence-off-by-default end-to-end; shared-mode
crash recoverability with no cross-session bleed; credentials never reach client/logs across the full
capture→encrypt→store→decrypt→restore path; teardown order holds under both modes with the SSRF guard live
during capture; both build legs; all six accepted residual risks documented). Three LOW observations
(TTL=0 cookie semantics footgun; shared `--user-data-dir` process-scoped note; both doc-completeness) →
FIXED (config comment + threat-model line).

## Verification
- `go test -race -p 1 ./internal/...` — PASS; `CGO_ENABLED=0 go build ./...` + the cgo-free subset — green.