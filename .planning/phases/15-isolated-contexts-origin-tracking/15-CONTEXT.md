---
author: architect
responsible: architect
emitted_at: 2026-07-06T17:00:00.000Z
phase: 15
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/v3.0-session-persistence-seed.md
  - SPEC.md
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: true
---

# Phase 15: Isolated Contexts & Origin Tracking — Context

**Gathered:** 2026-07-06 (in-band, autonomous run). First v3.0 phase. Requirements
**ISO-01, ISO-02, ISO-03, ISO-04**. The **isolation-mechanism design fork was resolved
by the co-driver** (see Records): support **both** modes, **default `shared`**, to save
server resources.

<domain>
## Phase Boundary

This phase applies the per-session **isolation mechanism** and lays the two
Phase-16 preconditions (origin-tracking + a capture/restore hook seam). The net-new
milestone value (persistence) is Phases 16–19; here we make isolation dual-mode and
add the seams, **without regressing any v1.0/v2.0 invariant**.

### Grounded starting point (verified against HEAD)
- **No incognito today.** `browser.Launch` (`internal/browser/launcher.go:57`) boots
  **one dedicated Chromium process per session** via `launcher.New().UserDataDir(profileDir)`
  (`:71-79`), connects the **default** browser context (`BrowserContextID==""`), opens one
  `about:blank` page (`:114`), installs the **per-page** SSRF guard (`hijack.go:39`,
  `page.HijackRequests("*")`), wires Browser-domain downloads (`downloads.go:45`), and builds
  a `stop` closure that **force-kills the whole process group** (`:161-185`, `l.Kill()`+`l.Cleanup()`).
- **1:1:1** Session ↔ `*rod.Browser` ↔ `*rod.Page` (`session.go:88-92`, `manager.go:206-208`).
- **Teardown order** (`manager.go:256-343`): `Closed` CAS → `s.cancel()` → `StopWebRTC` →
  `stopStream` → `stopDownloads` → `launched.Stop()` → `RemoveAll(sessionDir)` → deregister.
  `Manager.Close(id)` takes **no reason enum** — it cannot tell graceful from crash (Phase-17 gap).
- **Already context-safe** (survive the switch unchanged): SSRF hijack, viewport, screencast
  (`page.EachEvent` filters by `page.SessionID`), WebRTC (fully decoupled, byte-plumbing, one
  process-global `webrtc.Manager`/`Gate`).
- **NOT context-safe → must be re-plumbed for shared mode:** downloads. `downloadBehavior`
  (`downloads.go:18`) omits `BrowserContextID`; the event subscription is `b.EachEvent(...)`
  (`downloads.go:59`) with an **empty session filter** → receives **all** contexts' download
  events. Under a shared process this leaks session B's downloads into session A's `download.Manager`
  — a **download-quarantine invariant violation**. `BrowserSetDownloadBehavior` DOES accept a
  `BrowserContextID` (vendor lib/proto/browser.go), and `BrowserDownloadWillBegin`/`Progress`
  carry a `FrameID` (no context id) → route events to the owning session by frame ownership.

### In scope (three plans)

1. **15-01 — Dual-mode isolation mechanism.**
   - **Config:** add `BrowserConfig.Isolation string` (`yaml:"isolation"`), default `"shared"`,
     values `{shared, process}`, validated at `config.Load` (like `Streaming.Transport`), plus a
     `--isolation` CLI flag.
   - **Shared bootstrap** (`browser.Shared`): a handle owning ONE long-lived Chromium process
     (own `--user-data-dir`, Leakless, sandbox flags) booted lazily on first session (or eager in
     `New` — decide in plan). `NewSession(downloadDir)` mints `shared.Browser.Incognito()` →
     incognito `*rod.Browser` (non-empty `BrowserContextID`) → one `about:blank` page → viewport +
     per-page SSRF guard + per-context downloads, returning a `*Launched` whose `stop` = `page.Close()`
     + incognito-`browser.Close()` (rod routes this to `TargetDisposeBrowserContext`, NOT `BrowserClose`)
     — **no process kill**. `Shared.Close()` kills the process (Leakless), called from `Manager.Shutdown`.
   - **Process mode:** `browser.Launch` unchanged (the v1/v2 dedicated-process path).
   - **Manager wiring:** `New` selects `m.launch` by `cfg.Browser.Isolation` (shared → closure over
     `m.shared.NewSession`; process → `browser.Launch`); `Manager.Shutdown` closes `m.shared` if set.
     `LaunchFunc` signature **unchanged** so `SetLauncher(fakeLauncher)` and every existing test keep working.
   - **Per-context downloads:** `SetDownloadBehavior` `BrowserContextID`-scoped; a shared download-event
     pump routes each `DownloadWillBegin`/`Progress` to the owning session's `download.Manager` by
     frame ownership; unmapped events dropped safely (file still quarantines to the correct per-context
     dir). Session A never sees session B's events/files.

2. **15-02 — Origin-tracking + capture/restore hook seam.**
   - `Session` gains a `visitedOrigins` field (ordered, de-duped, mutex-guarded) recording every
     **top-level** origin the session navigates to, populated in the per-page SSRF `"*"` handler
     (`hijack.go:40`) filtered to **Document**-type requests (`ctx.Request.Type()`) — one hook,
     identical in both modes (the guard is per-page). Exposed via a getter for Phase 16.
   - A **capture/restore hook seam** on the session's context-scoped browser handle: the `*rod.Browser`
     (context-scoped) + `*rod.Page` are already on `Session`; add the accessor(s) Phase 16 needs
     (all-origin cookie handle + per-origin page) so 16 builds capture/restore without touching 15's
     internals. No capture logic yet — just the seam + the origin list.

3. **15-03 — Isolation & lifecycle regression (BOTH modes).**
   - Cross-session isolation: two concurrent sessions share no cookies/localStorage/cache/downloads,
     under `shared` AND `process`.
   - Six-trigger wipe, **arch-conditional**: `process` → dir removed + process dead; `shared` →
     context disposed (`Target.getBrowserContexts` count drops) + no residual in-memory storage.
   - `Manager.Create` registers only on successful launch; `Close` idempotent + leak-free; `Shutdown`
     kills the shared process; `LaunchFunc` seam runs the registry without Chromium; `-race` clean;
     `CGO_ENABLED=0 go build ./...` still compiles.

### Out of scope (deferred to later phases)
- Any state **capture/restore** logic (Phase 16), lifecycle capture hooks / snapshot goroutine
  (Phase 17), the persistent store / encryption (Phase 18), the threat model (Phase 19), the full
  invariant re-verification + pprof/pgrep leak audit (Phase 20). Phase 15 delivers the **seams**.

## The bar (hard)
- Both modes selectable; `shared` default; both mint an isolated per-session context with the same
  SSRF guard + viewport + screencast + **per-session** download quarantine wired.
- Shared-mode downloads proven **not** to leak across contexts (a test: two contexts, each download
  routes only to its own session; `BrowserContextID`-scoped behavior).
- Visited-origins list correct after a multi-origin navigation (asserted, both modes).
- Cross-session isolation + arch-conditional six-trigger wipe + `Create`/`Close`/`Shutdown`/`LaunchFunc`
  guarantees all have **passing assertions**, `-race` clean, `CGO_ENABLED=0` builds.
</domain>

<decisions>
## Implementation Decisions
- **D15-1 — dual-mode via a mode-selected `LaunchFunc` closure, seam signature unchanged.** The
  Manager picks its `launch` in `New` by `cfg.Browser.Isolation`. Keeps the whole `SetLauncher`/
  `fakeLauncher` test surface intact (minimal blast radius) while both real modes produce a `*Launched`.
- **D15-2 — `Launched.stop` becomes mode-aware.** Process mode kills the process (unchanged); shared
  mode closes the page + disposes the incognito context (rod's `Close()` already branches on
  `BrowserContextID`). The Manager's teardown order and every `SetXStop` seam are unchanged.
- **D15-3 — shared browser is Manager-owned, not a package global.** `m.shared *browser.Shared`,
  built in `New` (shared mode only), torn down in `Shutdown`. No hidden global; tests that inject a
  fake launcher never touch it (stays nil → `Shutdown` no-op).
- **D15-4 — download isolation is a correctness gate, not a nicety.** Shared mode MUST scope behavior
  by `BrowserContextID` and route events by frame ownership. If a materially simpler correct design
  exists, the falsifiable gate is the no-cross-leak test — not the mechanism.
- **D15-5 — origin-tracking hooks the existing per-page SSRF guard**, Document-type only. No new CDP
  subscription (the map confirmed there is no `frameNavigated` hook today; the `"*"` guard is the one
  per-request seam already running). Works identically in both modes.
- **D15-6 — shared-mode on-disk caveat is documented, not fought.** Incognito contexts share the one
  `--user-data-dir`; credential-bearing storage (cookies/localStorage) is memory-backed and disposed
  with the context, but non-session disk artifacts (GPU/shader cache, `Local State`) are process-wide.
  ISO-02 asserts the credential-bearing wipe; the disk-sharing nuance + crash blast radius are residual
  risks routed to the Phase-19 threat model (PSEC-03).
</decisions>

<canonical_refs>
- `internal/browser/launcher.go` — `Launch`, `Launched`, the process/profile/page bootstrap + the
  process-kill `stop` closure to split for shared mode.
- `internal/browser/downloads.go` — `downloadBehavior`/`wireDownloads`: add `BrowserContextID` scoping
  + owning-session event routing.
- `internal/browser/hijack.go` — `installGuard` `"*"` handler (`:40`): the origin-tracking hook point.
- `internal/session/manager.go` — `New`/`Create`/`Close`/`Shutdown`/`LaunchFunc`: mode selection +
  shared-process teardown; the six-trigger convergence point.
- `internal/session/session.go` — `Session` fields (`Browser`/`Page`/`launched`/`ctx`), the
  `SetXStop`/`stopX` seam pattern; add `visitedOrigins` + the Phase-16 hook accessors here.
- `internal/session/leak_matrix_test.go` — canonical six-trigger enumeration + `fakeLauncher` seam
  to extend for the arch-conditional wipe.
- `internal/config/config.go` — `BrowserConfig`, `Defaults`, `Load` (validation): the `isolation` knob.
- `internal/server/websocket.go:130` — the fire-and-forget kiosk `go sess.Navigate(...)` that Phase
  16/17 restore will gate (noted here for the seam, not touched in 15).
- Rod v0.116.2: `Browser.Incognito()`, `Browser.Close()` (branches on `BrowserContextID`),
  `proto.BrowserSetDownloadBehavior.BrowserContextID`, `proto.TargetGetBrowserContexts`.
</canonical_refs>

## Records

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-15-isolation-fork
  kind: design_gate
  gates_subject: phase-15-isolation-mechanism
  evaluator: co-driver (interactive decision, ask tool)
  verdict: pass
  status: accepted
  method:
    - "design fork surfaced with grounded options: (A) keep ephemeral-profile process-per-session; (B) shared browser + N incognito BrowserContexts"
    - "architect recommended A (preserves all invariants, no rewrite); co-driver OVERRULED: support BOTH modes, default SHARED, to save server resources"
    - "resolution: config-selectable browser.isolation = shared (default) | process; shared mode required for resource efficiency, process mode retained for crash isolation"
    - "material risk accepted by co-driver: shared-mode crash blast radius (one process crash = all sessions) — mitigated by v3.0 persistence (restorable) + documented as PSEC-03 residual risk"
    - "grounding: LifecycleMap agent confirmed SSRF/viewport/screencast/WebRTC are already page/target-scoped (no re-plumb); downloads are Browser-wide (MUST be made per-context) — the one correctness gate for shared mode"
  evidence_refs:
    - agent://LifecycleMap
    - internal/browser/launcher.go
    - internal/browser/downloads.go
```

---

*Phase: 15-isolated-contexts-origin-tracking*
