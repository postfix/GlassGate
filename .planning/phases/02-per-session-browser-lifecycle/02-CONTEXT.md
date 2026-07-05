---
phase: "02"
name: "Per-Session Browser Lifecycle"
created: 2026-07-05
author: architect
responsible: architect
artifact_kind: context
status: locked
phase_type: implementation
hard_bar: false
security_relevant: true
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/research/ARCHITECTURE.md
  - .planning/research/STACK.md
  - .planning/research/PITFALLS.md
---

# Phase 2: Per-Session Browser Lifecycle - Context

**Goal:** Each session owns an independent, isolated Chromium launched via Rod with
an ephemeral profile; a basic timeout kills the process and deletes its directories
so nothing leaks during the rest of development.

**Contract (Hoare):**
`{P: session registry exists (Phase 1), Chromium at cfg.Browser.ChromiumPath}` →
`{Q: session.Create launches a fresh isolated Chromium (own --user-data-dir); two
sessions share no profile; session.Close kills the process and deletes the
profile+download dirs idempotently; a basic absolute timeout auto-closes; a startup
sweep is deferred to Phase 7; /debug/sessions lists and /debug/kill/{id} force-kills.}`

**Requirements delivered:** SESS-02, SESS-05, SESS-07.

## Decisions

- **Rod launch (`internal/browser`):** `launcher.New().Bin(cfg.Browser.ChromiumPath).UserDataDir(profileDir).Headless(cfg.Browser.Headless).Leakless(true).Set("no-first-run").Set("no-default-browser-check").Set("disable-dev-shm-usage").Set("window-size","1366,768")` → `.Launch()` → `rod.New().ControlURL(u).Connect()`; open initial `about:blank` page; set viewport to cfg width/height/scale. **Leakless ON** (reaps Chromium if the Go process dies — Pitfall 1). **Sandbox ON by default**; `--no-sandbox` only behind a dev flag `--no-sandbox` (SPEC §8; do not disable by default).
- **Per-session dirs:** `{cfg.Sessions.RootDir}/{id}/profile` and `{cfg.Sessions.RootDir}/{id}/downloads` (default root `/tmp/ssbp/sessions`). Created on launch, `os.RemoveAll`'d on close.
- **Session struct extension:** add `ProfileDir`, `DownloadDir string`; `Browser *rod.Browser`; `Page *rod.Page`; `launcher *launcher.Launcher` (or control URL); keep the Phase 1 fields. The stub becomes real.
- **Manager.Create:** now launches Chromium (may fail → return error, clean up any partial dirs/process, do NOT register a half-session). Logs `browser_started`. On success registers and starts the timeout timer.
- **Manager.Close (SESS-05):** idempotent via `Closed.CompareAndSwap`; order = stop page/browser → kill Chromium process (Leakless + explicit) → `RemoveAll` profile+download dirs → remove from registry → log `browser_killed` + `profile_deleted` + `session_closed`. Must not panic on a partially-constructed session.
- **Timeouts (basic, this phase):** a per-session absolute-timeout timer (`cfg.Sessions.AbsoluteTimeout`) that calls `Close`. **Full idle + disconnect-grace + startup orphan sweep are Phase 7** — here we only need enough that dev sessions don't accumulate. Keep the timer cancelable on explicit close.
- **Headless/display decision:** the launcher **honors `cfg.Browser.Headless`** (SPEC §17 default `false`). This host has `DISPLAY=:0` + Xvfb, so headful works. For **display-independent verification**, tests/smoke launch with `headless=true` (`--headless=new`, Chromium 149). Documented; not a fork — production display strategy (Xvfb vs new-headless) is an ops choice recorded for Phase 7/deploy.
- **Debug endpoints (SESS-07):** `GET /debug/sessions` → JSON list of `{id, created_at, expires_at, profile_dir}`; `POST /debug/kill/{session_id}` → `Close(id)`, 200/404. Register in `routes.go`.
- **WS ↔ session:** the WS handler now maps to a session that owns a browser; Phase 1's status flow is unchanged. Navigation/screencast/input are later phases.

## Discretion Areas

- Exact launcher flag set beyond the required ones; connection timeout handling.
- Whether to keep a `launcher.Launcher` handle or just the control URL + PID for killing.
- Timer implementation (time.AfterFunc vs a sweeper goroutine) — basic is fine; Phase 7 replaces it.
- Integration-test gating (skip if `chromium` absent; run headless).

## Deferred Ideas

- Full idle/absolute/disconnect-grace timers + startup orphan sweep → Phase 7.
- Cookie-isolation *assertion* needs navigation (Phase 3) — Phase 2 asserts distinct profile dirs + independent processes instead.

## Verification (QA)

- `go build ./...`, `go vet ./...`, `go test ./... -race` clean.
- **Integration smoke (Chromium required, headless):** create 2 sessions → 2 distinct Chromium processes + 2 distinct profile dirs exist; `Close` (or /debug/kill) kills each process and deletes its dirs; after N create/close cycles `pgrep`-equivalent process count returns to baseline (no orphan). Leakless present.
- `/debug/sessions` lists active sessions; `/debug/kill/{id}` kills one (200) and unknown → 404.
- Launch succeeds on this host in headless mode.
