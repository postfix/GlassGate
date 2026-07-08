---
author: architect
responsible: architect
emitted_at: 2026-07-06T23:42:00.000Z
phase: 19
plan: "19-02"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/19-persistence-threat-model-hardening/19-02-PLAN.md
subsystem: persistence/threat-model
tags: [PSEC-03, PSEC-04, threat-model, hash-pk, adversarial]
completed: 2026-07-06
---

# Summary 19-02: Adversarial verification + M1-hash-PK hardening (PSEC-04)

**Requirements:** PSEC-04. **Status:** implemented + adversarial suite PASSED.

## A. M1-hash-PK hardening (internal/persistence/sqlite.go)
- Schema `states(token_hash TEXT PRIMARY KEY, blob, created_at, updated_at)`; `tokenHash(token)=hex(sha256(token))`
  is the PK; the **raw token is never persisted**; it remains the GCM AAD (Seal/Open `[]byte(token)`).
- **Schema migration (P19-S1 fix):** `PRAGMA user_version` check — a pre-Phase-19 DB with a `token` column is
  detected + dropped (stale rows are encrypted under old keys and fail-closed on Load anyway) and recreated
  under the `token_hash` schema; fresh DBs are a no-op. Avoids the silent-break on upgrade.
- DB-file theft now yields hashes (unreplayable) + ciphertext (undecryptable without the key); a stolen DB
  file alone cannot restore any state against the live server.

## B. Adversarial verification (independent Tester, agent://P19AdversarialTests)
- **No client/log credential leak (the falsifiable gate):** a real-Chromium session seeds a canary cookie +
  localStorage; every outbound WS message + every log line over the full lifecycle (create→navigate→close→
  restore→navigate→close) is scanned; the canary NEVER appears (non-vacuous — the canary IS in the browser
  state being scanned). PASS.
- **Forged-token scoping:** a forged/random token Loads (nil,nil), never another's state; CreateWithToken(forged)
  → fresh mint + clean session. PASS.
- **Hash-PK no-replay:** stolen DB file has no raw token (only its sha256 hex) + no plaintext canary; a
  different DB cannot restore T's state. PASS.
- **Token entropy:** 1000 distinct 256-bit tokens, no collision/aliasing. PASS.
- **Fail-closed:** ResolveKey rejects a malformed key; NewSQLiteStore rejects non-32B keys; a valid key still
  opens. PASS.
- **Schema invariant:** no legacy `token` column; `token_hash` present. PASS.
- Reworked direct-SQL suite (rawBlob/tamper/AAD-binding) for `token_hash` (22/22 PASS).

## Review folds (agent://P19Review, 0 HIGH)
- P19-S1 (MEDIUM) schema migration gap → FIXED (user_version check + drop/recreate).
- P19-L1 (LOW) doc sidecar perms → FIXED.

## Verification
- `go test -race -p 1 ./internal/{browser,session,persistence,config,server}/...` — PASS; both build legs green.

*Phase: 19-persistence-threat-model-hardening*
