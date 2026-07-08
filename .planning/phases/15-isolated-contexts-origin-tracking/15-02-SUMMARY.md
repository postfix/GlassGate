---
author: architect
responsible: architect
emitted_at: 2026-07-06T18:08:00.000Z
phase: 15
plan: "15-02"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/15-isolated-contexts-origin-tracking/15-02-PLAN.md
subsystem: browser/isolation
tags: [ISO-01, ISO-02, ISO-03, ISO-04, shared-context, origin-tracking]
completed: 2026-07-06
---

# Summary 15-02: Origin-tracking + capture/restore hook seam

**Requirements:** ISO-04, ISO-01 (seam). **Status:** implemented + gate-tested with real Chromium.

## What was built
- `internal/browser/origins.go` (NEW): `OriginTracker` (Record/List, deduped + first-seen order;
  `originOf` extracts `scheme://host` for http/https).
- `internal/browser/hijack.go`: `InstallGuard`/`installGuard` gained `onNavigate func(reqURL string)`,
  invoked on ALLOWED Document (`IsNavigation()`) requests — after the SSRF block check, so a blocked
  origin is never recorded. The SSRF boundary is otherwise unchanged.
- `internal/browser/launcher.go`: `Launched.Origins *OriginTracker`; process-mode `Launch` creates
  the tracker and passes `origins.Record`.
- `internal/browser/shared.go`: `Shared.NewSession` wires the tracker identically (per-page guard).
- `internal/session/session.go`: `Session.VisitedOrigins() []string` reads `launched.Origins`.
- The Phase-16 capture/restore seam is confirmed present: `Session.Browser` is the context-scoped
  handle whose `GetCookies()`/`SetCookies()` are BrowserContextID-scoped (all-origin, both modes),
  plus `Session.VisitedOrigins()` for per-origin localStorage.

## Verification (evidence)
- `go build ./... && CGO_ENABLED=0 go build ./...` green; `go vet ./internal/browser/ ./internal/session/` clean.
- **Gate** (`internal/session/origin_tracking_test.go`, `TestVisitedOriginsRecordedAcrossNavigations`,
  real Chromium, shared mode): PASS — navigating A, A(again), B, C records `[A, B, C]` (deduped, ordered).
- The updated hijack test caller (`installGuard(page, check, onBlock, nil)`) + full browser/session
  suites remain green.

*Phase: 15-isolated-contexts-origin-tracking*
