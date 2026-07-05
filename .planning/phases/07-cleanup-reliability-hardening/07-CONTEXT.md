---
phase: "07"
name: "Cleanup Reliability & Hardening"
created: 2026-07-05
author: architect
responsible: architect
artifact_kind: context
status: locked
phase_type: implementation
hard_bar: false
security_relevant: false
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/research/PITFALLS.md
  - SPEC.md
---

# Phase 7: Cleanup Reliability & Hardening - Context

**Goal:** Every session-termination path reliably kills Chromium and deletes its
directories; stale sessions are swept on startup; teardown is idempotent and leak-free
under all triggers.

**Contract (Hoare):**
`{P: full resource set exists (browser, profile+download dirs, WS, screencast subscription, download watchers, guard router) — Phases 2-6}` →
`{Q: all six termination triggers (idle timeout, absolute timeout, disconnect-grace expiry, explicit close, Chromium crash, client disconnect) kill the process + delete dirs; disconnect-grace keeps the browser alive briefly and cancels on reconnect (refresh survives); startup orphan sweep removes stale session dirs + stray Chromium; after many short sessions goroutine + process counts return to baseline; teardown is race-free (-race clean, no double-close panic).}`

**Requirements delivered:** SESS-04, SESS-06.

## Decisions

- **Replace the Phase-2 basic absolute timer with the full timeout suite (`internal/session`):**
  - **Idle timeout** (`cfg.Sessions.IdleTimeout`, default 10m): reset on every input/nav activity (`sess.Touch()` already exists); fires `Close` if no activity for the window.
  - **Absolute timeout** (`cfg.Sessions.AbsoluteTimeout`, default 60m): hard cap regardless of activity (keep the existing `AfterFunc`).
  - **Disconnect grace** (`cfg.Sessions.DisconnectGrace`, default 30s): on WS disconnect, start a grace timer; if the client reconnects within the window, cancel the timer and resume; else `Close`. This makes a browser-tab refresh survive.
- **Implementation:** one `time.Timer` (or AfterFunc) per concern, stored on the session; an `activity` channel or a `lastActivity` + periodic sweeper goroutine for idle. A single sweeper goroutine (every ~5s) checking all sessions for idle/absolute expiry is simpler than per-session reset-on-activity timers and avoids timer churn — pick the sweeper (document it). Disconnect-grace needs a per-session grace-deadline field set on disconnect + checked by the sweeper, with a reconnect hook in `handleWS` that clears it.
- **Startup orphan sweep (`internal/session` or `cmd/ssbp`):** on `Manager.New` (or server startup), `os.ReadDir(cfg.Sessions.RootDir)`; for each stale `{id}` dir not in the registry, `os.RemoveAll` it + `pkill`/reap any Chromium whose `--user-data-dir` points at it (or rely on Leakless having already reaped — but the dir may linger). Log `orphan_sweep`. SPEC §19 step 9.
- **Idempotent teardown (already Phase 2):** `Close` uses `Closed.CompareAndSwap`; ensure ALL six triggers route through `Close` (no direct kill/delete elsewhere). Verify no double-close panic under concurrent triggers.
- **Goroutine-leak audit:** every per-session goroutine (WS read loop, write pump, screencast EachEvent, download EachEvent, guard router, sweeper) must exit when the session context cancels. Bound them to a per-session `context.Context` cancelled in `Close`. Verify with `runtime.NumGoroutine()` before/after N sessions in a test.
- **Reconnect:** `handleWS` on connect checks if the session exists and is in grace; if so, clears the grace deadline (resume). If the session is already closed, reject the WS (the page should get a `closed` status).

## Discretion Areas
- Sweeper interval (5s is fine for a POC).
- Whether idle uses a sweeper or a reset-on-activity AfterFunc (sweeper is simpler — pick it).
- Orphan Chromium reap mechanism (Leakless may suffice for processes; dirs need the sweep).

## Deferred Ideas
- Production-grade per-session netns / cgroup cleanup → SPEC §22 future.

## Verification (QA, real Chromium headless)
- `go build/vet/test -race` clean; browser tests skip-if-absent + time-bounded.
- **All-six-triggers test:** for each trigger (idle, absolute, grace-expiry, explicit close, crash, disconnect), assert the process is killed + dirs deleted + session deregistered. Use short timeouts in tests (e.g. 1s) to keep bounded.
- **Grace-cancel-on-reconnect:** disconnect → reconnect within grace → session survives (browser still alive).
- **Startup orphan sweep:** pre-create a stale session dir under the root; `Manager.New` (or startup) removes it.
- **Goroutine leak:** N create/close cycles → `runtime.NumGoroutine()` returns to baseline (± a few).
- **Race:** concurrent close from multiple triggers → `-race` clean, no double-close panic.