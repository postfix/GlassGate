---
author: architect
responsible: architect
emitted_at: 2026-07-06T20:00:00.000Z
phase: 17
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/16-state-capture-restore-mechanics/16-VERIFICATION.md
  - SPEC.md
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 17: Persistence Integration & Lifecycle — Context

**Gathered:** 2026-07-06 (in-band, autonomous run). Requirements **STATE-02, STATE-04**. Wires the
Phase-16 Capture/Restore into the real session lifecycle behind an in-process `Store` seam (Phase 18
backs it durably). No design fork.

<domain>
## Phase Boundary

Integrate capture/restore into `Manager` lifecycle, gated on a configured `Store` (nil = persistence OFF
= the default ephemeral POC posture, unchanged). Prove functional equivalence E2E against the fixture.

### Grounded facts (verified)
- **`Manager.Close(id)` has no reason enum** — it can't tell graceful from crash. So the discriminator is a
  **liveness probe** (a short-timeout CDP call on the page): alive → graceful → capture; probe fails → crash
  → skip. This maps the "capture on graceful triggers only, never on crash" requirement without a trigger enum.
- **Teardown order** (`manager.go` Close): CAS → `s.cancel()` → StopWebRTC → stopStream → stopDownloads →
  `launched.Stop()` → RemoveAll → deregister. The **SSRF guard survives `s.cancel()`** (it is stopped only in
  `launched.stop`, verified), and the **rod page's context is browser-rooted, not `s.ctx`** — so a capture
  inserted AFTER stopDownloads and BEFORE `launched.Stop()` runs on a live browser + live guard, on a context
  NOT derived from the canceled `s.ctx` (STATE-02's exact requirement).
- **Session created at `GET /session/new` → `mgr.Create()`**, BEFORE the WS connect + kiosk nav
  (`websocket.go:130`). So **restore run synchronously inside Create (before the session is registered/usable)
  needs NO kiosk-goroutine/stream gating**: the client can't interact mid-restore, and the later kiosk nav
  just sets the landing page while the restored cookies+localStorage persist in the context (STATE-03's gating
  contract is satisfied by making restore atomic w.r.t. session usability).
- **DOMStorage fidelity (empirically verified, `TestSnapshotLiveMultiOriginProbe`):**
  `DOMStorage.getDOMStorageItems` in an incognito context returns only the **current** origin's localStorage,
  not non-current origins. So the live snapshot = **cookies (all-origin) + current-origin localStorage**; the
  graceful teardown capture (navigate-per-origin, `browser.Capture`) gets **all** origins. This IS the STATE-02
  fidelity difference — documented, not a defect.

### In scope (2 plans)

1. **17-01 — `Store` seam + lifecycle capture** (`internal/persistence` + `internal/browser` + `internal/session`):
   - `persistence.Store{ Save(token, *BrowserState) error; Load(token) (*BrowserState, error) }` + in-memory
     `MemStore` (Phase 18 backs it durably). `Load` returns (nil,nil) for unknown token (STORE-02).
   - `browser.SnapshotLive(b, page, origins, log)` (DONE): live, no-nav — cookies + current-origin localStorage
     via DOMStorage.
   - `Manager`: `store persistence.Store` (nil = OFF), `SetStore`, `snapshotInterval` (config + setter). A
     session gets a `restoreToken` (minted for a new session, adopted on restore). **Persistence OFF unless a
     store is set** → no token, no snapshot goroutine, no teardown capture (default posture preserved).
   - **Graceful/liveness capture in `Close`**: after stopDownloads, before `launched.Stop()`, if store set +
     token + liveness probe passes → `browser.Capture` (all-origin) → `store.Save`. Crash (probe fails) → skip.
   - **Periodic snapshot goroutine** (named `snapshotLoop`, `s.ctx`-bound, canceled by Close like every
     per-session goroutine): every `snapshotInterval`, `SnapshotLive` → `store.Save`. Started in Create when
     the store is set.

2. **17-02 — Restore-on-create + E2E**:
   - `Manager.CreateWithToken(token)` (Create = CreateWithToken("")): mint the session; if store set + token
     present + `store.Load(token)` returns state → `browser.Restore` BEFORE registering/returning the session
     (atomic w.r.t. usability). Unknown/absent token → clean new session with a freshly-minted token.
   - **E2E functional-equivalence demo** (the STATE-04 gate, MemStore): create A with a token → navigate to the
     fixture (auth cookie + localStorage) → capture-on-close saves under A's token → create B with the SAME
     token → restore → B is functionally equivalent (fixture renders "authed", localStorage present).

### Out of scope (later phases)
- The durable/encrypted SQLite store + AES-GCM + out-of-band key + fail-closed (Phase 18). The client-facing
  restore-token ISSUE/PRESENT transport + entropy/format + retention (Phase 18, STORE-02/03) — Phase 17 uses a
  minimal minted token + a test-injected token for the E2E (STATE-04 "test-injected seam key"). Threat model +
  adversarial verification (Phase 19).

## The bar (hard)
- Capture fires on graceful teardown (liveness-gated), before `launched.Stop()`, on a non-`s.ctx` context; a
  simulated crash (dead page) does NOT capture.
- A named `s.ctx`-bound snapshot goroutine snapshots at the interval and is canceled by Close (no leak).
- Restore-on-create round-trips into a fresh session; the E2E functional-equivalence gate passes (MemStore).
- Persistence OFF (no store) = zero behavior change from v1/v2 (no token, no goroutine, no capture); `-race`
  clean; both build legs compile; existing fake-launcher lifecycle/leak tests stay green.
</domain>

<decisions>
## Implementation Decisions
- **D17-1 — liveness probe = the graceful/crash discriminator.** No reason enum threaded through the 6 triggers;
  a short-timeout `page.Info()` (or equivalent) at capture time decides capture-vs-skip. Simple + robust.
- **D17-2 — restore INSIDE Create (synchronous, pre-registration).** Makes restore atomic w.r.t. session
  usability, so STATE-03's "suppress streaming/input until restore completes" is satisfied WITHOUT touching the
  server's kiosk goroutine or the stream start (all happen after Create returns).
- **D17-3 — persistence gated on a configured Store; OFF by default.** Store nil → the exact v1/v2 ephemeral
  path (no token, no goroutine, no capture). Preserves the locked "persistence OFF by default" posture.
- **D17-4 — snapshot = cookies (all-origin) + current-origin localStorage** (DOMStorage, empirically current-only);
  teardown capture = navigate-per-origin (all origins). Documented fidelity difference (STATE-02). Crash loses at
  most the last snapshot's delta.
- **D17-5 — token minted here is minimal** (a ULID); the opaque-bearer entropy/format + client transport +
  retention are Phase 18 (STORE-02/03). Phase 17 proves the lifecycle mechanism with a test-injected token.
</decisions>

<canonical_refs>
- `internal/session/manager.go` — Create/Close/New + the teardown ordering; the six-trigger convergence point.
- `internal/session/session.go` — add `restoreToken` + the snapshot goroutine lifecycle (s.ctx-bound).
- `internal/browser/state.go` — `Capture` (teardown), `SnapshotLive` (periodic), `Restore` (create).
- `internal/persistence/store.go` — `Store` + `MemStore`.
- `internal/config/config.go` — snapshot interval (Sessions section).
- Empirical: `internal/session/snapshot_probe_test.go` (DOMStorage current-origin-only finding).
</canonical_refs>

---

*Phase: 17-persistence-integration-lifecycle*
