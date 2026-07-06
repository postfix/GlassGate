---
author: architect
responsible: architect
emitted_at: 2026-07-06T22:50:00.000Z
phase: 19
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/18-encrypted-persistent-store/18-VERIFICATION.md
  - SPEC.md
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 19: Persistence Threat Model & Hardening — Context

**Gathered:** 2026-07-06 (in-band, autonomous run). Requirements **PSEC-03, PSEC-04**. Treats the store as the
credential store it is: a threat model + adversarial verification, plus the Phase-18-routed hardening fix
(M1-hash-PK). No design fork.

<domain>
## Phase Boundary

Two deliverables: (1) a **threat-model document** (PSEC-03) and (2) **adversarial verification** (PSEC-04),
which includes the hardening fix routed from Phase 18 (M1-hash-PK: hash the token PK so DB-file theft yields
neither plaintext state nor replayable tokens).

### Grounded inputs (from Phase 18)
- The store: `SQLiteStore` — AES-256-GCM at rest (fresh nonce per record, token as AAD), key out-of-band +
  fail-closed, retention (TTL + cap), `ggrt` cookie transport, 256-bit `crypto/rand` token, session-fixation
  defense (H1 fixed). File perms 0700/0600. Cookie `Secure` config-gated (default false for the http POC).
- The routed finding (F-18-M1-hashpk): tokens stored **plaintext as the PK** → a local DB-file reader lifts
  replayable bearer tokens → restores the victim's full state against the running server (which holds the
  key) — no key required by the attacker. Weakens the at-rest claim.
- Residual risks (already documented): co-located key (defends DB/backup theft, not host compromise);
  bearer-token theft = full multi-site hijack; shared-mode crash blast radius (Phase 15); shared on-disk
  `--user-data-dir` (non-credential artifacts).

### In scope (2 plans)

1. **19-01 — Threat model doc** (PSEC-03): `docs/persistence-threat-model.md` (or under `.planning/`).
   Assets (credential-bearing cookies + localStorage), trust boundaries, at-rest/in-memory posture,
   nonce management, and the residual risks — explicitly:
   - the **POC posture inversion** (a durable credential store vs SPEC §4/§8 ephemeral-by-design);
   - the **co-located-key limitation** (encryption defends DB-file/backup theft, NOT host compromise —
     an attacker with key-source read or process-memory read decrypts);
   - **bearer-token theft = full multi-site hijack** (restore-token transport + replay against the live
     server; M1-hash-PK mitigates DB-file replay; cookie theft over HTTP mitigated by Secure in production);
   - **nonce management** (fresh per record via `crypto/rand`; ~2^32 message bound, far beyond appliance
     write volume; documented);
   - the **M1-hash-PK control** (after the 19-02 fix: DB-file theft yields hashed PKs only — no replayable
     tokens; combined with 0600 perms);
   - tied to SPEC §4/§7/§22 (production hardening / future work: off-host KMS, real auth, token binding).

2. **19-02 — Adversarial verification + M1-hash-PK hardening** (PSEC-04): the falsifiable security gates:
   - **M1-hash-PK fix**: store `hash(token)` (SHA-256, hex) as the PK; lookup hashes the presented token;
     keep the raw token as GCM AAD. DB-file theft now yields neither plaintext state nor replayable tokens.
     (Rework the Tester's direct-SQL tests for the new column.)
   - **No client/log credential leak**: persisted cookies + localStorage NEVER appear in any client-bound WS
     message or any log line (adversarial test: persist a canary cookie/localStorage value, capture every
     outbound WS message + every log line over a session lifecycle, assert the canary is absent).
   - **Forged-token scoping**: a wrong/forged/guessed restore token cannot read another token's state
     (CreateWithToken with a random/forged token → clean session; the M1-hash-PK + GCM-AAD means a token
     that doesn't match a row's hash is unknown). Token entropy: 256-bit `crypto/rand` (already verified
     in Phase 18) — re-assert the entropy bound.
   - **Fail-closed key behavior**: missing/invalid key → persistence OFF (no plaintext write, no crash);
     re-assert (Phase 18's `ResolveKey` tests + main.go wiring cover this; the adversarial test exercises
     the end-to-end path: run the server with a malformed key env → persistence stays off, sessions work
     ephemeral, no DB file created).

### Out of scope (later / deferred)
- Off-host/KMS key management (SPEC §22 future work — documented residual). Real auth replacing the opaque
  token (SPEC §22). Token binding (client IP/UA/device) — documented as a residual hardening option. The
  full v1.0+v2.0 invariant re-verification + pprof/pgrep leak audit is Phase 20 (INV-03/04).

## The bar (hard)
- A threat model documents assets, trust boundaries, at-rest/in-memory posture, nonce management, and the
  four headline residual risks, tied to SPEC §4/§7/§22.
- M1-hash-PK: the DB file contains NO replayable token (hashed PK); a stolen DB file alone cannot restore
  any state against the live server (the running server still needs the raw token, which it gets from the
  client cookie, NOT the DB). Direct-SQL tests reworked for the new schema.
- Adversarial tests prove: no client/log credential leak; forged-token scoping; token entropy; fail-closed.
- `-race` clean; both build legs compile.
</domain>

<decisions>
## Implementation Decisions
- **D19-1 — hash(token) as PK, token stays the AAD.** `SHA-256(hex)` of the presented token is the PK; the
  raw token is still the GCM AAD (so the ciphertext is bound to the token even though only its hash is stored).
  Lookup: `WHERE token_hash = ?` with `sha256(token)`. The DB file yields only hashes (unreplayable) +
  ciphertext (undecryptable without the key).
- **D19-2 — the threat model is the deliverable, not just a review note.** It is a durable doc under `docs/`
  (the archaeologist refreshes `docs/` at milestone close), tied to SPEC sections — so a future contributor
  reads the posture inversion before touching the store.
- **D19-3 — adversarial tests are falsifiable, not restatements.** Each asserts a security property under a
  concrete attack (canary-absence, forged-token-rejection, entropy-bound, fail-closed-no-DB). A property that
  does not hold fails the gate — it is not a "best-effort" check.
</decisions>

<canonical_refs>
- `internal/persistence/sqlite.go` — the M1-hash-PK fix (schema + Save/Load/enforceRetention).
- `internal/persistence/sqlite_test.go` / `key_test.go` — rework the direct-SQL tests for the hashed PK.
- `internal/session/manager.go` (CreateWithToken, newRestoreToken), `internal/server/routes.go` (cookie).
- `cmd/ssbp/main.go` (fail-closed wiring).
- SPEC §4/§7/§22, `.planning/phases/18-encrypted-persistent-store/18-01-CRYPTO-DESIGN.md`.
</canonical_refs>

---

*Phase: 19-persistence-threat-model-hardening*