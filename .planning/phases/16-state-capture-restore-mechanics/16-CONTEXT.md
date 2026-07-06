---
author: architect
responsible: architect
emitted_at: 2026-07-06T19:00:00.000Z
phase: 16
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/15-isolated-contexts-origin-tracking/15-VERIFICATION.md
  - SPEC.md
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 16: State Capture & Restore Mechanics — Context

**Gathered:** 2026-07-06 (in-band, autonomous run). Requirements **STATE-01, STATE-03**. Builds the
correct capture + restore mechanics against a controlled local fixture, isolated from any durable
backend (the `Store` seam is Phase 17; the encrypted SQLite store is Phase 18). No design fork.

<domain>
## Phase Boundary

Build the pure capture/restore mechanics on the Phase-15 seams (`Session.Browser` context-scoped handle,
`Session.VisitedOrigins()`), proven against an `httptest` fixture. NOT integrated into the lifecycle yet
(graceful/liveness hooks + snapshot goroutine + `Store` seam = Phase 17).

### Grounded API (verified against rod@v0.116.2)
- **All-origin cookies (context-scoped):** `Browser.GetCookies() []*proto.NetworkCookie` uses
  `StorageGetCookies{BrowserContextID}` (browser.go:480) — all origins in that context. `SetCookies([]*proto.NetworkCookieParam)`
  uses `StorageSetCookies{BrowserContextID}` (browser.go:489). Capture must **convert** `NetworkCookie` →
  `NetworkCookieParam` preserving Name/Value/Domain/Path/**Secure/SameSite/HTTPOnly/Expires**/Priority/
  SameParty/SourceScheme/SourcePort(*int)/PartitionKey; a `Session` cookie (no expiry) is persisted with
  Expires left unset (NetworkCookieParam = "session cookie if not set").
- **Per-origin localStorage:** `page.Eval(js, args...) (*proto.RuntimeRemoteObject, error)`; `.Value.Unmarshal(&m)`.
  Chrome refuses `localStorage` on `about:blank` → must be on the origin's page first.
- **Navigation (honors SSRF):** `browser.Navigate(page, allowPrivate, url)` normalizes + pre-checks + the
  per-page hijack guard applies → restore navigations HONOR the SSRF guard (a persisted origin that now
  resolves private is blocked — correct). `browser.Reload(page)`.

### In scope (2 plans)

1. **16-01 — Capture** (`internal/browserstate` + `internal/browser/state.go`):
   - `browserstate.BrowserState{ Cookies []*proto.NetworkCookieParam; LocalStorage map[string]map[string]string }`
     (JSON-serializable, credential-bearing; a standalone package so the Phase-18 store imports it WITHOUT
     pulling the full browser/rod surface — only `rod/lib/proto` types).
   - `browser.Capture(b *rod.Browser, page *rod.Page, allowPrivate bool, origins []string) (*BrowserState, error)`:
     read all-origin cookies (convert), then for **each** ISO-04 origin navigate-per-origin + `Eval` read
     localStorage. Error-returning; a per-origin failure is logged + skipped (best-effort), never fatal.

2. **16-02 — Restore + fixture** (`internal/browser/state.go`):
   - `browser.Restore(b *rod.Browser, page *rod.Page, allowPrivate bool, state *BrowserState) error`:
     **(1)** `SetCookies` BEFORE any navigation; **(2)** for each persisted origin: navigate→inject
     localStorage via `Eval`→reload; SSRF-guard honored; a blocked origin is skipped + logged (never fatal).
   - **Falsifiable gate:** a controlled `httptest` fixture that sets an auth cookie + writes localStorage +
     renders "logged in as X". Capture from session A → wipe → Restore into a fresh session B (fresh
     incognito context) → navigate to the fixture → assert it renders "logged in" (cookie + localStorage
     both round-tripped, incl. Secure/SameSite/HttpOnly fidelity).

### Out of scope (later phases)
- Lifecycle capture hooks / graceful-liveness discriminator / snapshot goroutine / `Store` seam / restore-on-create
  (Phase 17). Client-facing restore-token flow + input/stream gating wiring (Phase 17 integrates; STATE-03 here
  DEFINES the ordering + gating contract). Durable/encrypted store (Phase 18).

## The bar (hard)
- Capture produces a `BrowserState` = all-origin cookies (full `NetworkCookieParam`, incl. session cookies) +
  localStorage for every tracked origin, via the error-returning API.
- Restore round-trips it: cookies-before-nav, navigate-per-origin-before-localStorage, reload; SSRF honored;
  the final landing defined. A blocked/failed origin degrades gracefully (skip+log), never aborts the restore.
- The httptest fixture proves functional equivalence (the "logged in as X" gate) with a test-injected state
  (no durable store).
- `-race` clean; both build legs compile (pure-Go — rod + proto are cgo-free).
</domain>

<decisions>
## Implementation Decisions
- **D16-1 — `BrowserState` in a standalone `internal/browserstate` package.** Just the serializable data type
  (imports `rod/lib/proto` for `NetworkCookieParam`, types-only — no Chromium). Keeps the Phase-18 store off the
  heavy browser dependency. Capture/Restore FUNCTIONS live in `internal/browser` (rod-centric, per ARCHITECTURE §2.6).
- **D16-2 — restore HONORS the SSRF guard** (no bypass). A persisted origin was allowed when first visited; on
  restore the guard re-checks it, so a now-private origin is blocked — the safe, consistent choice. Documented.
- **D16-3 — best-effort per-origin.** A localStorage read/inject failure or a blocked origin is logged + skipped,
  never fatal: partial restore beats no session. Cookies are all-or-nothing (one SetCookies call).
- **D16-4 — capture navigates per origin** (teardown-style: the user is gone). The live-snapshot `DOMStorage`
  path is Phase 17 (periodic snapshots can't navigate). Phase 16 uses navigate-per-origin only.
- **D16-5 — final landing = the kiosk start-url** after restore (the session's normal entry), leaving the
  restored cookies/localStorage in place. The gating of the kiosk goroutine is wired in Phase 17.
</decisions>

<canonical_refs>
- `internal/browser` — `state.go` (NEW): Capture/Restore; reuse `Navigate`/`Reload`, the context-scoped `*rod.Browser`.
- `internal/browserstate` (NEW) — the `BrowserState` data type.
- rod: `Browser.GetCookies`/`SetCookies`, `page.Eval`, `proto.NetworkCookie`/`NetworkCookieParam`.
- `.planning/research/v3.0-session-persistence-seed.md` — the draft Save/LoadFullSession (the per-origin +
  navigate-before-localStorage ordering this refines to the error-returning, all-origin, multi-origin form).
- Phase-15 seams: `Session.Browser`, `Session.VisitedOrigins()`.
</canonical_refs>

---

*Phase: 16-state-capture-restore-mechanics*
