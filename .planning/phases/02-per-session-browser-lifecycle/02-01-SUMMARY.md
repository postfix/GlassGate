---
phase: "02"
plan: "01"
name: "Per-Session Browser Lifecycle"
author: engineer
responsible: engineer
artifact_kind: summary
status: locked
parent_artifacts:
  - .planning/phases/02-per-session-browser-lifecycle/02-01-PLAN.md
---

# Phase 2 Summary — Per-Session Browser Lifecycle

## Delivered

Each session owns an isolated Chromium launched via Rod; `Close` kills the process
tree and deletes the ephemeral dirs; an absolute-timeout auto-closes; `/debug/*`
endpoints list and kill. Verified against **real headless Chromium**.

**New/changed:**
- `internal/browser/launcher.go` — `Launched{Browser,Page,ControlURL,PID,ProfileDir,DownloadDir,Stop}`; `Launch()` via `launcher.New().Bin().UserDataDir().Headless().Leakless(true).Set(no-first-run/no-default-browser-check/disable-dev-shm-usage/window-size)`, sandbox ON unless `cfg.Browser.NoSandbox`, `rod.New().ControlURL(u).NoDefaultDevice().Connect()`, `about:blank`, group-kill+`Cleanup` teardown, cleans dirs + reaps process on every launch-failure path (never returns a half-built browser).
- `internal/browser/viewport.go` — pins `EmulationSetDeviceMetricsOverride` from cfg.
- `internal/session/session.go` — real fields: `ProfileDir/DownloadDir/Browser/Page` + unexported `launched`/`timer`.
- `internal/session/manager.go` — `LaunchFunc` DI seam (`SetLauncher`); `Create() (*Session,error)` launches under `{RootDir}/{id}/{profile,downloads}`, cleans up + does NOT register on failure, arms absolute-timeout `AfterFunc` under the lock; idempotent nil-safe `Close` (timer → kill process tree (waits exit) → `RemoveAll` → deregister), logs `browser_started`/`browser_killed`/`profile_deleted`/`session_closed`.
- `internal/server/routes.go` — `GET /debug/sessions`, `POST /debug/kill/{session_id}`; `/session/new` handles Create errors (500).
- `internal/config/config.go` — `BrowserConfig.NoSandbox` + `--no-sandbox` dev flag.
- Tests: `manager_integration_test.go` (real headless Chromium, skip-if-absent, time-bounded); transport/registry tests inject a fake launcher so they never spawn a browser.

## Requirements: SESS-02, SESS-05, SESS-07 — delivered.

## Notes
- **Leakless ON** (orphan reaper), **sandbox ON by default** (Pitfall 1 & SPEC §8). `--headless=new` works on this host; headful (`DISPLAY=:0`/Xvfb) also available.
- Deferred to Phase 7 (as planned): full idle/disconnect-grace timers + startup orphan sweep. Only absolute-timeout + kill/delete here.
