---
author: architect
responsible: architect
emitted_at: 2026-07-06T18:00:00.000Z
phase: 15
plan: "15-01"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/15-isolated-contexts-origin-tracking/15-01-PLAN.md
subsystem: browser/isolation
tags: [ISO-01, ISO-02, ISO-03, ISO-04, shared-context, origin-tracking]
completed: 2026-07-06
---

# Summary 15-01: Dual-mode isolation mechanism

**Requirements:** ISO-01, ISO-03 (partial). **Status:** implemented + smoke-verified with real Chromium.

## What was built
- **Config knob** (`internal/config/config.go`): `BrowserConfig.Isolation` (`yaml:"isolation"`),
  default `"shared"` in `Defaults()`, validated in `Load` (`{shared,process}`, else load error),
  `--isolation` CLI flag. Precedence default→YAML→flag, same fail-loud discipline as `transport`.
- **Shared-browser bootstrap** (`internal/browser/shared.go`, NEW): `Shared` owns ONE long-lived
  Chromium process (lazy boot on first session; same launcher flags as `Launch`; Leakless; sandbox
  unless disabled; a clean shared `--user-data-dir` — removed on boot to avoid a stale SingletonLock).
  `NewSession(downloadDir)` → `root.Incognito()` (own `BrowserContextID`) → `about:blank` page →
  viewport + per-page SSRF guard + per-context downloads; returns a `*Launched` whose `stop` closes
  the page + disposes the incognito context (`incog.Close()` → `TargetDisposeBrowserContext`) and
  does **NOT** kill the process. `Close()` closes the browser + Leakless-kills the process + removes
  the shared profile (wired to `Manager.Shutdown`).
- **Per-context download quarantine** (`internal/browser/downloads.go` + `shared.go`):
  `downloadBehaviorCtx(cfg, dir, ctxID)` scopes `SetDownloadBehavior` to the incognito context;
  a shared `downloadRouter` (one connection-wide pump) routes `DownloadWillBegin`/`Progress` to the
  owning session's `download.Manager` by main-frame ownership (`byFrame` on WillBegin, `byGUID` for
  Progress). Unmapped frames drop safely (the file still quarantines via the context-scoped behavior).
  Process mode keeps the unchanged `wireDownloads` path.
- **Manager wiring** (`internal/session/manager.go`): `Manager.shared *browser.Shared`; `New`
  selects `m.launch` by `cfg.Browser.Isolation` (shared → closure over `m.shared.NewSession`);
  `Shutdown` closes `m.shared`. `LaunchFunc` signature unchanged → `SetLauncher(fakeLauncher)` and the
  entire existing registry/lifecycle/leak test surface preserved (m.shared stays nil in those tests).

## Verification (evidence)
- `go build ./...` and `CGO_ENABLED=0 go build ./...` both compile.
- `go test -race -p 1 ./internal/config/... ./internal/session/... ./internal/browser/...` green.
- The two process-mode integration tests (distinct pids/dirs, process-dead-after-Close) were pinned
  to `browser.isolation="process"` (they assert process-per-session guarantees, unchanged in that mode).
- **New shared-mode smoke** (`internal/session/shared_isolation_test.go`,
  `TestSharedIsolationContextsAndTeardown`, real Chromium): PASS — 2 sessions share ONE pid, get
  DISTINCT incognito `BrowserContextID`s, `getBrowserContexts`==2; `Close(s1)` disposes s1's context
  (count→1) while the process + s2 survive; `Shutdown` kills the process, 0 orphan procs.

## Deviations / notes
- Shared mode has no per-session on-disk profile dir (`Session.ProfileDir == ""`) — incognito storage
  is in-memory, disposed with the context. The shared `--user-data-dir` holds only non-session disk
  artifacts (GPU/shader cache); this + crash blast radius (one process crash = all sessions) are
  residual risks routed to the Phase-19 threat model (PSEC-03), per the co-driver-accepted fork.

*Phase: 15-isolated-contexts-origin-tracking*
