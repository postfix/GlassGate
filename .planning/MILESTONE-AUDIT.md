---
author: architect
responsible: architect
emitted_at: 2026-07-07T01:00:00.000Z
phase: close
artifact_kind: milestone-audit
milestone: v3.0
status: locked
verdict: complete
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/PROJECT.md
  - docs/persistence-threat-model.md
  - .planning/phases/17-persistence-integration-lifecycle/17-VERIFICATION.md
  - .planning/phases/18-encrypted-persistent-store/18-VERIFICATION.md
  - .planning/phases/19-persistence-threat-model-hardening/19-VERIFICATION.md
  - .planning/phases/20-invariant-reverification-leak-audit/20-VERIFICATION.md
---

# Milestone Audit — GlassGate v3.0 Session Persistence via Isolated Contexts

**Verdict: COMPLETE.** The built system matches the milestone's stated intent (as
resolved by the co-driver's design-fork decision). This audit is grounded in a
re-read of the code + `go test -race -p 1 ./internal/...` on both build legs +
the independent milestone-close review (`agent://P20MilestoneReview`) — not the
phase SUMMARYs alone.

## Milestone intent (PROJECT.md) vs. built reality

> "Give every session a clean, isolated browser context, and persist per-user
> browser state (cookies + per-origin localStorage) to a database so a returning
> user's session can be restored — persistence off by default."

- **Isolated browser context** — ✓, but the MECHANISM differs from the original
  seed. The seed specified Rod incognito contexts exclusively. During
  discuss-phase-15 the architect recommended the zero-rewrite option (keep the
  existing ephemeral-profile/process-per-session model); **the co-driver
  overruled this and directed dual-mode support, default `shared`** (one
  Chromium process + N incognito `BrowserContext`s, for resource efficiency),
  with `process` mode retained (config-selectable) for operators who prioritize
  crash isolation. This is a **resolved design fork**, not a deviation — it is
  recorded as a typed `gate_result` in `15-CONTEXT.md`'s Records section and
  reflected in `PROJECT.md`'s Key Decisions table.
- **Persist cookies + per-origin localStorage** — ✓ `browserstate.BrowserState`
  + `browser.Capture`/`Restore`, proven by a controlled httptest fixture
  round-trip (Phase 16) and a full lifecycle E2E through the production
  `Manager` + `Store` seam (Phase 17).
- **Database, restore token, off by default** — ✓ `persistence.SQLiteStore`
  (pure-Go, AES-256-GCM at rest), `Manager.SetStore` wired only when a key is
  configured; with no key the server is byte-for-byte the v1/v2 ephemeral path
  (verified: `TestPersistenceOffByDefault`, and the independent milestone-close
  review confirmed this end-to-end at the composition root).
- **Encrypted, threat-modeled** — ✓ `docs/persistence-threat-model.md` headlines
  the four residual risks (posture inversion, co-located key, bearer-token
  theft, nonce management) tied to SPEC §4/§7/§22; adversarial verification
  (Phase 19) proves no client/log credential leak, forged-token scoping, token
  entropy, and fail-closed key handling.

**Locked decisions honored (as revised):** restore-token identity (no accounts) ✓;
SQLite (pure-Go) + app-level AES-256-GCM ✓; cookies + per-origin localStorage
only ✓; Rod error-returning API ✓; persistence OFF by default ✓; **dual-mode
isolation, default shared** (revised from incognito-only per the co-driver's
fork resolution) ✓.

## Requirement traceability (18 of 18 met)

| Reqs | Phase | Reality (grounded) |
|---|---|---|
| ISO-01..04 | 15 | `browser.isolation` config (shared default/process); `browser.Shared` (incognito-context-per-session) + per-context download quarantine (`downloadRouter`, frame-routed, orphan size-cap); origin-tracking via the per-page SSRF guard's `onNavigate` hook |
| STATE-01, 03 | 16 | `browser.Capture`/`Restore`: all-origin cookies (`Browser.GetCookies`→`NetworkCookieParam`, fidelity-preserving) + per-origin localStorage (navigate-per-origin); SSRF-honored restore ordering |
| STATE-02, 04 | 17 | `captureOnClose` (liveness-probe-gated, pre-`Stop`, non-canceled ctx) + `snapshotLoop` (`s.ctx`-bound, merges onto prior state) + `persistence.Store` seam; restore-on-create atomic pre-registration; functional-equivalence E2E through the store |
| STORE-01..03 | 18 | `persistence.SQLiteStore` (pure-Go `modernc.org/sqlite`) + `ResolveKey` (fail-closed) + `newRestoreToken` (256-bit) + `ggrt` cookie transport + TTL/cap retention |
| PSEC-01, 02 | 18 | AES-256-GCM, fresh nonce/record, token-as-AAD; key out-of-band + fail-closed (missing→off, invalid→disabled, never plaintext) |
| PSEC-03, 04 | 19 | `docs/persistence-threat-model.md`; M1-hash-PK hardening (`hash(token)` PK); adversarial suite (no-leak, forged-token, entropy, fail-closed) all PASS |
| INV-03, 04 | 20 | full v1/v2 invariant suite green against v3.0 HEAD, both build legs; six-trigger leak matrix incl. named `snapshotLoop` + DB-handle no-leak; no SPEC §20 regression |

## Verification evidence
- `go test -race -p 1 ./internal/...` → ALL packages PASS (cgo leg, full workspace).
- `CGO_ENABLED=0 go build ./...` → green; the WS/JPEG/session/server/persistence/
  stream subset runs green (persistence uses a pure-Go SQLite driver — cgo-free
  either way).
- `TestLeakMatrixPersistenceReapsSnapshotLoop` (all 6 triggers) + `TestSQLiteStoreCloseReleasesDBHandle`.
- `TestPersistenceCreateCloseRestoreEquivalence` (E2E: authed cookie + localStorage
  round-trip through the production Manager + Store).
- `TestAdversarialNoClientLogCredentialLeak` (canary cookie+localStorage never in
  any WS message or log line, non-vacuous) + `TestAdversarialForgedTokenScoping`
  + `TestAdversarialHashPKNoReplay` + `TestRestoreTokenNotAdoptedOnUnknown` (H1).
- Independent milestone-close review (`agent://P20MilestoneReview`, full v3.0
  diff, phases 15–19): **MILESTONE SOUND**, 0 HIGH/MEDIUM.

## Security findings resolved in-milestone (none carried as open blockers)
- **MED-1** (Phase 15): shared-mode sub-frame downloads bypassed `MaxFileSizeMB` →
  fixed with an orphan size-cap fallback in `downloadRouter`.
- **F1 HIGH** (Phase 17): unbounded capture/restore `page.Eval` could hang the
  synchronous sweeper + leak the browser process → fixed with bounded Evals/
  navigations + a total capture/restore time budget.
- **F2 MEDIUM** (Phase 17): a logout (empty captured state) was never persisted,
  risking stale-credential resurrection on restore → fixed (unconditional
  teardown Save + snapshot merge, regression-tested).
- **H1 HIGH** (Phase 18): an unknown presented restore token was ADOPTED instead
  of minted fresh — a session-fixation vulnerability → fixed (mint-on-unknown,
  regression-tested: `TestRestoreTokenNotAdoptedOnUnknown`).
- **M1 MEDIUM** (Phase 18, hardened Phase 19): restore tokens stored plaintext as
  the DB primary key → replayable from a stolen DB file → fixed with
  `hash(token)` as the PK (raw token never persisted; stays the GCM AAD).
- **P19-S1 MEDIUM** (Phase 19): no schema migration for the Phase-18→19 upgrade →
  fixed (`PRAGMA user_version` check, drop/recreate a stale schema).

Every HIGH/MEDIUM finding across the milestone's five independent reviews (P15
through P20) was fixed and regression-tested before phase close — none was
deferred as open technical debt.

## Carried debt / accepted residual risks (documented, non-blocking)
- **Co-located encryption key** — defends DB-file/backup theft, not host
  compromise; off-host/KMS key management is SPEC §22 future work.
- **Bearer-token theft = full multi-site hijack** — the restore token is unbound
  (no IP/UA/device binding); mitigated by `HttpOnly` + hash-PK (DB-file replay
  closed) + config-gated `Secure` (production behind TLS must enable it — off by
  default for the http-localhost POC, documented).
- **Shared-mode crash blast radius** — one Chromium process serves all sessions
  in the default `shared` isolation mode; a process crash takes down every live
  session simultaneously (vs. one in `process` mode). **Mitigated, not
  eliminated**, by persistence: a crashed session's state is restorable from the
  last snapshot/graceful capture; the live delta since the last snapshot is lost
  (last-snapshot-wins). Operators who prioritize crash isolation over resource
  efficiency select `process` mode.
- v1.0 + v2.0 accepted debt (SSRF rebinding TOCTOU, WS origin check, `/debug`
  exposure, WebRTC ICE local-IP disclosure) unchanged — carried forward (SPEC §22).

## Conclusion
v3.0 delivers dual-mode session isolation (shared-by-default for resource
efficiency, process-mode selectable for stronger crash isolation) and encrypted,
opt-in session persistence (cookies + per-origin localStorage, keyed by an opaque
restore token) with the v1.0/v2.0 safety invariants intact and re-verified. All
18 requirements are met; every security finding raised across five independent
reviews was fixed before close; the credential-bearing store is threat-modeled
and adversarially verified. The milestone's core value — a returning user's
session can be restored, without weakening the default ephemeral POC posture for
operators who don't opt in — is realized and proven end-to-end. **v3.0 is ready
to ship.**