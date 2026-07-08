---
author: architect
responsible: architect
emitted_at: 2026-07-06T18:40:00.000Z
phase: 15
plan: "15-03"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/15-isolated-contexts-origin-tracking/15-03-PLAN.md
subsystem: browser/isolation
tags: [ISO-01, ISO-02, ISO-03, ISO-04, shared-context, origin-tracking]
completed: 2026-07-06
---

# Summary 15-03: Isolation & lifecycle regression (both modes)

**Requirements:** ISO-01, ISO-02, ISO-03 (regression). **Status:** complete — independent Tester + reviewer, gaps folded.

## Tests (independent authoring — Tester agent)
- `internal/browser/downloads_shared_test.go` (unit, no Chromium) — the download-quarantine-under-shared
  SECURITY invariant, driving `downloadRouter` directly:
  - `TestDownloadRouterRoutesByFrameNoCrossSessionLeak` — session A never receives B's WillBegin (both directions).
  - `TestDownloadRouterProgressRoutesByGUID` — Progress routes via byGUID to the WillBegin owner; unknown GUID dropped.
  - `TestDownloadRouterUnmappedFrameDropped` — unmapped (sub-frame) frame → no misroute, no byGUID entry.
  - `TestDownloadRouterUnregisterStopsEvents` — a closing session's Manager gets no further events (frame + GUIDs purged).
  - `TestDownloadRouterTerminalProgressPurgesGUID` (completed/canceled) — terminal purges byGUID; late duplicate dropped.
  - `TestDownloadRouterOrphanSizeCapEnforced` — **MED-1 fix**: oversize orphan (sub-frame) download is size-capped;
    under-cap left alone; owned download never takes the orphan path; maxBytes==0 = unlimited.
- `internal/session/shared_cookie_isolation_test.go` (real Chromium, shared) —
  `TestSharedCookieIsolationAcrossContexts`: two incognito contexts with the SAME cookie name but distinct
  per-origin values; each context's jar == exactly its own value (a shared jar would fail). ISO-01 holds.

## Already-passing coverage (15-01/02)
- `TestSharedIsolationContextsAndTeardown` (shared): distinct contexts, dispose-on-Close, process survives, Shutdown kills, 0 orphans.
- `TestBrowserLaunchIsolationAndCleanup` / `TestBrowserCreateCloseCyclesNoOrphans` (pinned to process): v1/v2 guarantees.
- `TestVisitedOriginsRecordedAcrossNavigations` (shared): ISO-04 origin-tracking.
- Existing fake-launcher registry/leak tests (`manager_test.go`, `leak_matrix_test.go`): untouched, green.

## Review folds (independent — reviewer agent; 0 HIGH)
- **MED-1** (sub-frame downloads bypassed MaxFileSizeMB in shared mode): FIXED — orphan size-cap fallback in
  `downloadRouter` (`shared.go`), so the disk-fill control holds at parity with process mode. Per-download client
  NOTIFICATION for the rare sub-frame download remains a documented shared-mode UX limitation (not security).
- **LOW-1** (misleading `profile_dir` log in shared mode): FIXED — `browser_started` now logs `launched.ProfileDir`
  (empty in shared, real in process), consistent with `profile_deleted`.
- **LOW-2** (residual risks): carried to Phase 19 threat model — crash blast radius (PSEC-03) + shared-disk
  quarantine amplification, both accepted per the co-driver-ratified fork.

## Verification (evidence)
- `go build ./... && CGO_ENABLED=0 go build ./...` green.
- `go test -race -p 1 ./internal/browser/... ./internal/session/... ./internal/config/... ./internal/server/...` all PASS.

*Phase: 15-isolated-contexts-origin-tracking*
