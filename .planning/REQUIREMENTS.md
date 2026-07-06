---
author: architect
responsible: architect
emitted_at: 2026-07-06T15:40:00.000Z
phase: null
artifact_kind: requirements
parent_artifacts:
  - .planning/PROJECT.md
  - .planning/research/v3.0-session-persistence-seed.md
  - SPEC.md
status: locked
---

# Requirements: GlassGate v3.0 (Session Persistence via Isolated Contexts)

Derived from the confirmed v3.0 milestone scope, the co-driver's locked decisions
(2026-07-06), `research/v3.0-session-persistence-seed.md`, and an **independent roadmap
red-team pre-mortem folded 2026-07-06** (verdict: sound-with-folds; 2 BLOCKER + 9 MAJOR + 3
MINOR grounded in the actual lifecycle code — all folded below). v1.0 (POC) and v2.0 are
validated and archived in git history; see `MILESTONES.md`. REQ-IDs use fresh categories
(ISO / STATE / STORE / PSEC) and continue the `INV` series (INV-03/04) from v2.0.

**Locked decisions (apply to the whole milestone):**
- **Identity = restore-token, no accounts.** Persistence is keyed by an opaque bearer
  token; no login/user accounts. Real auth stays SPEC §22 future work.
- **Storage = SQLite (pure-Go driver) + app-level AES-256-GCM.** Encryption key supplied
  out-of-band; the store is credential-bearing so encryption is mandatory.
- **Breadth = cookies + per-origin localStorage.** sessionStorage + IndexedDB deferred.
- **Rod error-returning API** (no `Must*`), matching `internal/browser`.
- **Persistence is OFF by default** (folded from red-team M6). No encryption key configured
  → no persistence → the v1.0/v2.0 ephemeral POC posture (SPEC §4/§8) is preserved unchanged.
  Persistence is strictly opt-in; enabling it is a deliberate, documented posture change.

**Milestone invariants (apply to every requirement):**
- **Isolation & invariant preservation.** The v1.0 + v2.0 safety invariants MUST survive the
  incognito/persistence rework — **re-verified, not assumed**: single-writer WS (`-race`),
  no remote-page HTML in the client DOM (UI-01), download quarantine (DL), SSRF guard
  (SEC-01), `SetReadLimit(1<<20)`, and WebRTC coexistence + WS fallback.
- **Credential-store discipline.** Persisted cookies + localStorage are credential-bearing;
  **never** written to disk in cleartext, **never** exposed to the client, **never** logged.
- **cgo-free fallback preserved.** Persistence uses pure-Go crypto (AES-GCM, stdlib) and a
  pure-Go SQLite driver, so the `CGO_ENABLED=0` build stays shippable (v2.0 CODEC-03/INV-01
  not regressed).

> **Premise note (resolve in discuss-phase 15).** GlassGate already runs **one isolated
> Chromium process per session** with its own ephemeral `--user-data-dir`, deleted on
> `Manager.Close` (idempotent; six teardown triggers). Per-session isolation + wipe-on-close
> **already exist**. The v3.0 "isolated incognito context" is therefore a **mechanism**
> choice, **not** a new isolation guarantee — and there is a real architecture fork
> (process-per-session + a context inside each = pure overhead, vs one shared browser + N
> contexts = a genuine change that alters crash blast radius and re-wires the per-`Launched`
> SSRF/downloads/screencast/WebRTC). Phase 15 must **decide** this and deliver a **net-new,
> falsifiable** contribution (origin-tracking + a capture/restore hook seam), not a
> re-assertion of guarantees that already pass. The net-new milestone value is the persistence.

## v3.0 Requirements

### Isolated Contexts & Origin Tracking (ISO)

- [ ] **ISO-01** *(dual-mode; fork resolved 2026-07-06 — co-driver: support both, default shared)*:
  Each session's browser state lives in an **isolated context** — its own cookie jar, no shared
  history/cache/storage with any other session — via a **config-selectable** mechanism
  `browser.isolation`: **`shared`** (default; one long-lived Chromium process + one incognito
  `BrowserContext` per session, resource-efficient) or **`process`** (one dedicated Chromium
  process per session with its own ephemeral `--user-data-dir`, the v1.0/v2.0 model, stronger
  crash isolation). Uses the error-returning Rod API, integrated into the browser launch seam /
  `Manager.Create`. In shared mode the **download quarantine is per-`BrowserContext`** (behavior
  `BrowserContextID`-scoped + download events routed only to the owning session) so session A
  never observes session B's downloads — a correctness/security precondition of sharing a process.
- [ ] **ISO-02**: Ending a session **fully wipes** its context — no cookies, localStorage,
  cache, or profile data survive — across **all six** teardown triggers (idle, absolute,
  disconnect-grace, disconnect, explicit close, crash), verified with no residual, **arch-conditional
  by mode**: `process` → the ephemeral dir is removed and the process is dead; `shared` → the
  incognito context is disposed (`getBrowserContexts` count drops) and no residual in-memory
  cookies/localStorage remain (incognito storage is memory-backed, never written to the shared
  on-disk profile). This is a **regression check** of an existing guarantee re-expressed for both modes.
- [ ] **ISO-03**: The isolation rework **preserves the existing lifecycle guarantees** —
  `Manager.Create` still registers a session only on successful launch; `Manager.Close`
  stays idempotent and leak-free (process killed / context disposed, dirs removed);
  `Manager.Shutdown` tears down the shared Chromium process in shared mode; the `LaunchFunc`
  seam still exercises the registry without a real Chromium.
- [ ] **ISO-04** *(folded from red-team B1/M7 — the net-new Phase-15 deliverable)*: The
  session **records every top-level origin it navigates to** into a new `Session` field, by
  hooking the existing SSRF `HijackRouter` (`internal/browser/hijack.go`) or top-level
  navigation events. This visited-origins list is the **precondition** for per-origin
  capture/restore (STATE-01/03); without it "every visited origin" is unbuildable.

### State Capture & Restore (STATE)

- [ ] **STATE-01** *(restated per red-team B2/m2)*: A `BrowserState` value captures **all-origin
  cookies** via the browser-context cookie API (`Browser.GetCookies`/`SetCookies`, full
  `NetworkCookieParam` incl. `Secure`/`SameSite`/`HttpOnly`/expiry — **not** `page.Cookies`,
  which is current-URL-only) and **per-origin localStorage** over the ISO-04 visited-origins
  list — via navigate-per-origin at teardown and/or `DOMStorage.getDOMStorageItems` keyed by
  securityOrigin for live capture. Session cookies (no expiry) are the auth-bearing ones and
  are persisted deliberately.
- [ ] **STATE-02** *(restated per red-team M1/B2/m3)*: State is captured on every **graceful**
  teardown (idle, absolute, grace, disconnect, explicit) — via a **graceful/liveness
  discriminator** on the teardown path, running **after** the graceful decision but **before**
  the browser is stopped, on a context **not derived** from the already-canceled session
  context — and additionally via **periodic snapshots** (config interval, on a `s.ctx`-bound
  goroutine). The doc states the fidelity difference: a teardown capture (user gone) can
  navigate-per-origin for complete localStorage; a live periodic snapshot cannot navigate, so
  per-origin localStorage comes from `DOMStorage`. A crash (no live page) loses at most the
  last snapshot (last-snapshot-wins).
- [ ] **STATE-03** *(restated per red-team M2/m2)*: Restoring a `BrowserState` into a fresh
  session runs **before** the kiosk start-url navigation (gating that fire-and-forget
  goroutine, `internal/server/websocket.go`), injects **cookies before navigation** (full
  `NetworkCookieParam` round-trip), then for **each** persisted origin navigates to that origin
  first (Chrome rejects `localStorage` on `about:blank`), injects that origin's localStorage,
  and reloads — via the error-returning API. It **defines SSRF-guard handling** for restore
  navigations (honor or bypass) + blocked-origin behavior, **suppresses client
  streaming/input until restore completes**, and defines the final landing page.
- [ ] **STATE-04** *(restated per red-team m1/M9)*: A restored session is **functionally
  equivalent** — proven against a **controlled local `httptest` fixture** (sets an auth
  cookie + writes localStorage + renders "logged in as X") as the falsifiable acceptance gate,
  exercised via a **test-injected seam key** (the client-facing restore-token flow is
  STORE-02). A real-site run is a manual smoke, not the gate.

### Persistent Store (STORE)

- [ ] **STORE-01**: Persisted state lives in a **SQLite** database via a **pure-Go driver
  (no cgo)** with a documented schema keyed by restore token; the database path is
  config/CLI-selectable and the DB is created on first use. Persistence is **off unless
  configured** (no key → no store).
- [ ] **STORE-02**: State is keyed by an **opaque restore token** (no user accounts) — the
  server issues a token, the client presents it (documented transport channel) to bind a new
  session to prior persisted state, and an **absent or unknown token yields a clean new
  session** (never an error).
- [ ] **STORE-03**: The store enforces **bounded retention** — a configurable TTL after which
  expired rows are purged and a documented cap on total persisted states — so the credential
  store cannot grow without limit.

### Persistence Security (PSEC)

- [ ] **PSEC-01** *(restated per red-team M5)*: The `BrowserState` blob is **encrypted at
  rest** with AES-256-GCM (Go stdlib) before it is written to the database, using a **fresh
  random 96-bit nonce per encryption** (`crypto/rand`) stored alongside the ciphertext
  (re-encrypted on every graceful teardown and periodic snapshot); never stored in cleartext;
  the DB alone, without the key, discloses no cookies or localStorage.
- [ ] **PSEC-02** *(restated per red-team M6)*: The encryption **key is supplied out-of-band**
  (config/env/file), never hard-coded and never persisted with the ciphertext; a
  **missing/invalid key fails closed = persistence disabled** (the default, ephemeral posture)
  with a clear log — never a plaintext write; a key-rotation approach is stated.
- [ ] **PSEC-03** *(restated per red-team M6)*: A **threat model** documents the store's assets
  (credential-bearing cookies/localStorage), trust boundaries, at-rest/in-memory posture, and
  residual risks — headlining the **POC posture inversion** (a durable credential store vs the
  SPEC §4/§8 ephemeral-by-design guarantee), the **co-located-key limitation** (encryption
  defends DB-file/backup theft, not host compromise), the **restore-token transport channel +
  bearer-theft = full multi-site hijack**, and **nonce management** as a documented control —
  tied to SPEC §4/§7/§22.
- [ ] **PSEC-04**: The store's boundaries are **adversarially verified** — persisted
  credentials never reach the client and never appear in logs; a restore token grants access
  to **only its own** state (proven with a wrong/forged token); token entropy/format resists
  guessing; and the fail-closed key behavior (PSEC-02) is exercised.

### Invariant Re-verification & Leak Audit (INV)

- [ ] **INV-03**: All v1.0 + v2.0 safety invariants are **re-verified** to survive the
  incognito/persistence rework — single-writer WS (`-race`), no remote HTML in the client DOM
  (UI-01), download quarantine (DL), SSRF guard (SEC-01), `SetReadLimit(1<<20)`, WebRTC
  coexistence + WS fallback — exercised under **both** the isolated-context path and the
  save/restore path; both build legs (default + `CGO_ENABLED=0`) compile and stream.
- [ ] **INV-04** *(restated per red-team M8/m3)*: A **leak audit** (pprof + pgrep) after many
  isolated sessions with capture/restore confirms goroutine (**incl. the named periodic-snapshot
  goroutine**), Chromium-process, and DB-handle counts return to baseline across all six
  teardown triggers (incl. crash), with **no regression** in the SPEC §20 MVP acceptance
  criteria. The **browser-context** metric is defined against the Phase-15 architecture choice:
  process-per-session → assert `getBrowserContexts()==1` per process (else subsumed by the
  process count); shared-browser → count via `Target.getBrowserContexts` and baseline it.

## Future Requirements (Deferred)

- [ ] sessionStorage + IndexedDB (+ Cache API / Service Worker) persistence — true
  local-storage-object breadth (v3.0 does cookies + localStorage only).
- [ ] Real authentication / user accounts replacing the opaque restore token (SPEC §22).
- [ ] Cross-node / shared persistence backend (Postgres/Redis) — v3.0's SQLite store is single-node.
- [ ] Off-host / KMS-managed encryption key (v3.0's key is co-located on the appliance).
- [ ] Restore-token / persisted-state management UI (list, revoke, export/import).
- [ ] SSRF rebinding TOCTOU hardening (v1.0 accepted debt, SPEC §22).

## Out of Scope

- **User accounts / login / real authentication** — v3.0 keys persistence by an opaque
  restore token only; accounts stay SPEC §22 future work.
- **sessionStorage, IndexedDB, Cache API, Service Worker state** — cookies + localStorage only.
- **Multi-node / clustered persistence** — single-node SQLite this milestone.
- **Off-host key management (KMS/HSM)** — the encryption key is co-located on the single-host
  appliance; this is a documented residual risk (PSEC-03), not solved here.
- **Cross-Chromium-major-version state portability shims** — best-effort only.
- **Adaptive/rate-controlled streaming, WebRTC changes** — v2.0 transport is unchanged; v3.0
  must not regress it.
- All v1.0 + v2.0 out-of-scope items remain out of scope (container/microVM isolation, DLP,
  audio, upload passthrough, clustering, admin UI — SPEC §3, §22).

## Traceability

Requirement → phase mapping (from `.planning/ROADMAP.md`). Every v3.0 requirement maps to
exactly one phase.

| REQ-ID | Phase |
| ------ | ----- |
| ISO-01 | Phase 15 — Isolated Contexts & Origin Tracking |
| ISO-02 | Phase 15 — Isolated Contexts & Origin Tracking |
| ISO-03 | Phase 15 — Isolated Contexts & Origin Tracking |
| ISO-04 | Phase 15 — Isolated Contexts & Origin Tracking |
| STATE-01 | Phase 16 — State Capture & Restore Mechanics |
| STATE-03 | Phase 16 — State Capture & Restore Mechanics |
| STATE-02 | Phase 17 — Persistence Integration & Lifecycle |
| STATE-04 | Phase 17 — Persistence Integration & Lifecycle |
| STORE-01 | Phase 18 — Encrypted Persistent Store |
| STORE-02 | Phase 18 — Encrypted Persistent Store |
| STORE-03 | Phase 18 — Encrypted Persistent Store |
| PSEC-01 | Phase 18 — Encrypted Persistent Store |
| PSEC-02 | Phase 18 — Encrypted Persistent Store |
| PSEC-03 | Phase 19 — Persistence Threat Model & Hardening |
| PSEC-04 | Phase 19 — Persistence Threat Model & Hardening |
| INV-03 | Phase 20 — Invariant Re-verification & Leak Audit |
| INV-04 | Phase 20 — Invariant Re-verification & Leak Audit |
