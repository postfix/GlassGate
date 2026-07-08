---
author: architect
responsible: architect
emitted_at: 2026-07-06T22:33:00.000Z
phase: 18
plan: "18-03"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/18-encrypted-persistent-store/18-03-PLAN.md
subsystem: persistence/store
tags: [STORE-01, STORE-02, STORE-03, PSEC-01, PSEC-02, sqlite, aes-gcm]
completed: 2026-07-06
---

# Summary 18-03: Restore-token issue/present flow + retention

**Requirements:** STORE-02, STORE-03. **Status:** implemented + verified.

- **Token (STORE-02):** `newRestoreToken()` (manager.go) = `"rt_" + base64url(32 crypto/rand bytes)`
  (256-bit, PSEC-04). `internal/server/routes.go` `handleSessionNew` reads the presented token from the `ggrt`
  cookie → `CreateWithToken(presented)`; issues `sess.RestoreToken()` back as the `ggrt` cookie (HttpOnly,
  SameSite=Lax, Secure=cfg.Persistence.CookieSecure, MaxAge=TTL) when persistence is on. Unknown/absent → clean
  session + a fresh minted token (H1 defense).
- **Retention (STORE-03):** `SQLiteStore.enforceRetention` on each Save — TTL purge (`updated_at < now-ttl`) +
  cap (keep newest `MaxStates`, rowid DESC tiebreaker for same-second determinism). Bounds the credential store.

## Verification
- `TestNewRestoreTokenFormat` + `TestNewRestoreTokenUniqueness` (1000 unique, base64url→32B). PASS.
- `TestSQLiteStoreRetentionTTL` + `TestSQLiteStoreRetentionCap` (newest maxStates survive, oldest evicted). PASS.
- The P17 E2E (`TestPersistenceCreateCloseRestoreEquivalence`) reworked to mint A's token + present it to B —
  proves the full issue→present→restore round-trip through the cookie-issued token. PASS.

*Phase: 18-encrypted-persistent-store*
