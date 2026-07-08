---
author: architect
responsible: architect
emitted_at: 2026-07-06T22:32:00.000Z
phase: 18
plan: "18-02"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/18-encrypted-persistent-store/18-02-PLAN.md
subsystem: persistence/store
tags: [STORE-01, STORE-02, STORE-03, PSEC-01, PSEC-02, sqlite, aes-gcm]
completed: 2026-07-06
---

# Summary 18-02: Encrypted pure-Go SQLite store + key handling + fail-closed

**Requirements:** STORE-01, PSEC-01, PSEC-02. **Status:** implemented + verified (independent suite + review).

- `internal/persistence/sqlite.go` `SQLiteStore` (implements `Store`): `modernc.org/sqlite` (pure-Go, cgo-free);
  schema `states(token PK, blob, created_at, updated_at)`; WAL + busy_timeout; **single connection** (M2 — the
  per-connection pragma applies to every query). Save: AES-256-GCM seal (fresh 96-bit `crypto/rand` nonce per
  record, token as AAD, `blob=nonce||ct`) + upsert. Load: split+Open (AAD=token) + unmarshal; unknown→(nil,nil);
  decrypt failure→error (never plaintext/partial). File perms: parent 0700, DB+WAL/SHM 0600 (M1 hardening).
  Non-32-byte key rejected.
- `internal/persistence/key.go` `ResolveKey(keyFile)`: env `GLASSGATE_PERSIST_KEY` (hex/base64 32B) precedence
  over keyFile; no source→(nil,nil)=OFF; invalid→(nil,err) fail-closed.
- `internal/config/config.go`: `Persistence{DBPath,KeyFile,TTL,MaxStates,CookieSecure}`. `cmd/ssbp/main.go`:
  resolve key → build store → `mgr.SetStore` + Close on shutdown; invalid key/store-open → fail-closed (log,
  run ephemeral). `CGO_ENABLED=0 go build ./...` green (pure-Go driver verified).

## Review folds (agent://P18Review; core AEAD correct)
- **H1 (HIGH, session fixation)** unknown presented token adopted instead of minted → FIXED in CreateWithToken
  (adopt only when Load returns real state; else mint fresh) + `TestRestoreTokenNotAdoptedOnUnknown`.
- **M2 (MEDIUM)** per-connection pragma in a pool → FIXED (SetMaxOpenConns(1)).
- **M3 (MEDIUM)** retention tie-eviction nondeterminism → FIXED (rowid DESC tiebreaker).
- **M1-file-perms (MEDIUM part)** DB mode/`/tmp` → FIXED (0700 parent + 0600 DB/sidecars).
- **M1-hash-PK (MEDIUM part)** plaintext-token PK + replay → ROUTED to Phase 19 (threat-model hardening; the
  Tester's direct-SQL tests inspect the schema, so the hash-PK lands with the hardening phase). Tracked finding.
- **M4 (MEDIUM)** cookie Secure → FIXED (`Persistence.CookieSecure`, config-gated, default false for the
  http-localhost POC, documented for production-behind-TLS; Phase-19 threat model asserts production use).

## Verification
- 24/24 independent tests PASS (agent://P18StoreTests): round-trip, unknown, persistence-across-reopen, wrong-key,
  tamper, AAD-binding, fresh-nonce, no-plaintext-in-DB, non-32B-key, TTL, cap, all key-resolution modes, token
  format + uniqueness. + `TestRestoreTokenNotAdoptedOnUnknown` (H1) + the P17 E2E reworked.
- `go test -race -p 1 ./internal/{browser,session,persistence,config,server}/...` PASS; both build legs green.

*Phase: 18-encrypted-persistent-store*
