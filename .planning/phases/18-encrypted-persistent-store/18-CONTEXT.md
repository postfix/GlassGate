---
author: architect
responsible: architect
emitted_at: 2026-07-06T21:30:00.000Z
phase: 18
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/17-persistence-integration-lifecycle/17-VERIFICATION.md
  - SPEC.md
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 18: Encrypted Persistent Store (SQLite + AES-GCM) — Context

**Gathered:** 2026-07-06 (in-band, autonomous run). Requirements **STORE-01, STORE-02, STORE-03,
PSEC-01, PSEC-02**. Backs the Phase-17 `persistence.Store` seam with a durable, encrypted, pure-Go
SQLite store — preceded by a crypto/security-design note (18-01, the precondition). No design fork.

<domain>
## Phase Boundary

Replace the in-memory `MemStore` (for real deployments) with a durable, encrypted store, wired at the
composition root ONLY when a key is configured — persistence stays OFF by default (the locked posture).

### Grounded facts
- **Driver:** `modernc.org/sqlite v1.53.0` (pure-Go, cgo-free; `sql.Open("sqlite", path)`) — keeps the
  `CGO_ENABLED=0` fallback shippable (verified fetched). New deps: modernc.org/{sqlite,libc,memory,...}.
- **Store seam (Phase 17):** `persistence.Store{Save(token,*BrowserState) error; Load(token) (*BrowserState, error)}`;
  Load (nil,nil) for unknown → clean session. `Manager.SetStore` wired in `cmd/ssbp/main.go` (composition root:
  `session.New` → `server.New`). Session mints `restoreToken` in `Manager.CreateWithToken`.
- **Server:** `GET /session/new` (`handleSessionNew`) → `mgr.Create()`; the client then WS-connects. Token
  transport hooks here (read a presented token, issue the minted one back).

### In scope (3 plans)

1. **18-01 — Crypto/security-design note** (precondition, doc): AES-256-GCM, fresh 96-bit nonce per record
   (`crypto/rand`), key-never-with-ciphertext + out-of-band, token bound as GCM AAD (row-swap resistance),
   token entropy (256-bit `crypto/rand`), retention (TTL + cap), fail-closed. Authored BEFORE the store is coded.

2. **18-02 — Encrypted SQLite store** (`internal/persistence`): `SQLiteStore` implementing `Store`:
   - Schema `states(token TEXT PRIMARY KEY, blob BLOB NOT NULL, created_at INTEGER, updated_at INTEGER)`;
     `blob = nonce(12) || AES-256-GCM(seal(json(BrowserState), nonce, aad=token))`. DB created on first use;
     path config/CLI-selectable.
   - AES-256-GCM (`crypto/aes` + `crypto/cipher`), fresh nonce per Save (PSEC-01); token as AAD so a
     ciphertext cannot be moved to another token's row. Wrong key / tampered blob → decrypt error (Load
     returns the error, never plaintext).
   - **Key out-of-band + fail-closed (PSEC-02):** key from env `GLASSGATE_PERSIST_KEY` (hex/base64, 32 bytes)
     or a key file; missing → persistence OFF (no store); present-but-invalid → fail-closed (persistence OFF
     + clear log, never a plaintext write). Key never hard-coded, never stored with the ciphertext.
   - Config `Persistence{DBPath, KeyFile, TTL, MaxStates}`; wired in main.go: resolve key → build store →
     `mgr.SetStore` + defer `Close` on shutdown. `CGO_ENABLED=0 go build ./...` still green.

3. **18-03 — Token issue/present flow + retention** (STORE-02, STORE-03):
   - Token: 256-bit `crypto/rand` (base64url), minted in `CreateWithToken` (replaces the ULID). Server issues
     it back to the client (Set-Cookie `ggrt`) and reads a presented token (the `ggrt` cookie) at
     `/session/new` → `CreateWithToken(presented)`. Unknown/absent → clean session + a fresh token.
   - Retention (STORE-03): bounded — TTL purge (rows older than `Persistence.TTL`) + a cap
     (`Persistence.MaxStates`, evict oldest) so the credential store cannot grow without limit.

### Out of scope (later phases)
- The threat model + adversarial verification (no client/log leak, forged-token scoping, token-entropy,
  fail-closed exercised) is Phase 19 (PSEC-03/04) — Phase 18 BUILDS the controls; Phase 19 adversarially
  verifies them. Off-host/KMS key management is deferred (documented residual risk). Key rotation: a stated
  approach (re-encrypt on next Save under a new key; old rows fail-closed) — documented, not automated.

## The bar (hard)
- State persists to a pure-Go SQLite DB (config path, created on first use), keyed by an opaque token;
  survives a process restart; schema documented.
- Blob AES-256-GCM-encrypted with a fresh 96-bit nonce per record (`crypto/rand`); the DB alone (no key)
  discloses nothing; a wrong/tampered blob fails to decrypt (never plaintext).
- Missing/invalid key → persistence OFF (fail-closed), never a plaintext write; key out-of-band.
- Token issue/present flow works; unknown token → clean session. Retention bounded (TTL + cap).
- `CGO_ENABLED=0 go build ./...` compiles; `-race` clean.
</domain>

<decisions>
## Implementation Decisions
- **D18-1 — `blob = nonce || ciphertext`, token as AAD.** Nonce prepended (12B) to the GCM output; the token
  is the GCM additional-authenticated-data so a ciphertext is cryptographically bound to its row (a
  copy-paste of blob into another token's row fails authentication).
- **D18-2 — key resolution is fail-closed + out-of-band.** env `GLASSGATE_PERSIST_KEY` (32B hex or base64) or a
  key file; no source → persistence OFF; a present-but-malformed source → OFF + a loud log (never a fatal
  crash, never a plaintext write). The key is never written to the DB or logged.
- **D18-3 — token = 256-bit `crypto/rand`, base64url** (replaces the Phase-17 ULID placeholder) — resists
  guessing (PSEC-04). Minted in `CreateWithToken`; presented via the `ggrt` cookie.
- **D18-4 — retention on Save** (opportunistic): each Save purges TTL-expired rows + evicts oldest beyond the
  cap. No separate goroutine (bounded, simple; the store is low-write).
- **D18-5 — SQLite pragmas:** `busy_timeout` + WAL for a single-node server; the DB is created 0600 (owner-only,
  credential-bearing). One `*sql.DB` (connection pool) guarded by SQLite's own locking.
</decisions>

<canonical_refs>
- `internal/persistence/store.go` — the `Store` interface (implement `SQLiteStore`); `MemStore` stays for tests.
- `internal/browserstate` — the serialized (then encrypted) type.
- `internal/config/config.go` — `Persistence` config section.
- `cmd/ssbp/main.go` — composition root: resolve key → build store → `mgr.SetStore` + Close on shutdown.
- `internal/server/routes.go` (`handleSessionNew`) — token issue/present (the `ggrt` cookie).
- `internal/session/manager.go` — `CreateWithToken` token minting (→ crypto/rand).
- Go stdlib `crypto/aes`, `crypto/cipher` (GCM), `crypto/rand`; `modernc.org/sqlite`.
</canonical_refs>

---

*Phase: 18-encrypted-persistent-store*
