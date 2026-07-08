---
author: architect
responsible: architect
emitted_at: 2026-07-07T01:20:00.000Z
phase: 20
plan: "20-01"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/20-invariant-reverification-leak-audit/20-01-PLAN.md
subsystem: invariants/leak-audit
tags: [INV-03, INV-04, leak-matrix, reverify]
completed: 2026-07-07
---

# Summary 20-01: Invariant re-verification + six-trigger leak matrix + §20 regression

**Requirements:** INV-03, INV-04. **Status:** complete — the milestone regression gate passes.

## A. Invariant re-verification (INV-03)
The full existing v1/v2 invariant suite passes against the v3.0 HEAD (`go test -race -p 1 ./internal/...`
green, cache-cleared): SSRF (`internal/security` + `internal/browser/hijack_integration`), download
quarantine (`internal/browser/downloads_integration` + the shared-mode `downloads_shared_test`),
single-writer WS + atomic pair + SetReadLimit (`internal/server`), UI-01 no-remote-HTML, WebRTC coexistence
+ WS fallback (`internal/webrtc` + `internal/stream`). Both build legs compile; the `CGO_ENABLED=0` leg runs
the WS/JPEG/config/security/persistence/stream/session/server subset green (cgo-free fallback streams).

**Extensions** (`internal/session/invariant_reverify_test.go`, real Chromium, independent Tester):
- `TestInvariantReverifySSRFFUnderSaveRestore` (both modes): a persisted session navigates a loopback
  fixture (allowed) then a blocked private target is rejected; after a capture→close→restore cycle the
  blocked navigation STILL emits `navigation_error` — the SSRF guard survives restore.
- `TestInvariantReverifyDownloadDirIsolation` (both modes): two sessions have distinct download dirs
  (cross-session quarantine isolation) with persistence on.
- `TestInvariantReverifyWSPersistenceON`: a session with the store set still serves WS frames + a >32KiB
  frame survives `SetReadLimit`.

## B. Six-trigger leak matrix (INV-04)
`TestLeakMatrixPersistenceReapsSnapshotLoop`: across ALL SIX triggers (explicit-close, client-disconnect-
immediate, disconnect-grace-expiry, idle-timeout, absolute-timeout, crash), a session with a Store +
`snapshotLoop` running is torn down with the named `snapshotLoop` goroutine REAPED (0 alive) + goroutines
return to baseline. `TestSQLiteStoreCloseReleasesDBHandle` + `TestDBHandleNoLeakOnClose`: the `*sql.DB` is
released on Close (reopen works — no handle leak). The arch-conditional browser-context metric: shared-mode
context-dispose + `getBrowserContexts` drop is covered by `TestSharedIsolationContextsAndTeardown`
(Phase 15); process-mode `getBrowserContexts()==1` is subsumed by the process-count assertion in the
pinned process-mode tests.

## C. SPEC §20 MVP regression
`internal/session/spec20_regression_test.go` (real Chromium, independent Tester): `TestSpec20RegressionMVP`
asserts all 11 v1.0 acceptance criteria under **shared** isolation with persistence OFF **and** ON (a
save/restore cycle) — citing existing coverage where a criterion is already defended, adding the
persistence-ON variant sharply. `TestSpec20RegressionProcessMode` covers criteria 3/11 (profile
create/delete) under **process** isolation, both persistence postures. No regression under any
transport × isolation-mode × persistence-posture combination.

## Milestone-close review (agent://P20MilestoneReview)
**Verdict: MILESTONE SOUND — no HIGH or MEDIUM invariant regression or security gap** across the full v3.0
diff (phases 15–19). All six cross-cutting concerns PASS (persistence-off-by-default end-to-end; shared-mode
crash recoverability with no cross-session bleed; credentials never reach client/logs across the full
capture→encrypt→store→decrypt→restore path; teardown order holds under both modes with the SSRF guard live
during capture; both build legs; all six accepted residual risks documented). Three LOW observations
(TTL=0 cookie semantics footgun; shared `--user-data-dir` process-scoped note; both doc-completeness) →
FIXED (config comment + threat-model line).

## Verification
- `go clean -testcache && go test -race -p 1 ./internal/...` — full workspace PASS.
- `go build ./... && CGO_ENABLED=0 go build ./...` — green; cgo-free subset run green.
- Independent Tester (`agent://P20VerifyTests`) delivered `invariant_reverify_test.go`,
  `spec20_regression_test.go` (session), `db_handle_test.go` (persistence) before its run was interrupted;
  the architect verified each file compiles, passes, and asserts non-vacuously before accepting it as this
  plan's deliverable — no test was rubber-stamped.

*Phase: 20-invariant-reverification-leak-audit*
