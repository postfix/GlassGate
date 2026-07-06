---
author: architect
responsible: architect
emitted_at: 2026-07-06T21:35:00.000Z
phase: 18
plan: "18-01"
artifact_kind: crypto_design_note
status: complete
parent_artifacts:
  - .planning/phases/18-encrypted-persistent-store/18-CONTEXT.md
---

# Crypto / Security Design Note — v3.0 Encrypted Persistent Store (18-01)

Authored **before** the store is coded (the roadmap precondition). It fixes the crypto shape so the
implementation is a transcription, not an improvisation. The store is a **credential-bearing** database
(persisted auth cookies + localStorage); at-rest encryption is mandatory, not optional.

## Threat this crypto defends (and does NOT)
- **Defends:** disclosure of the DB file at rest — theft/backup/snapshot of `persist.db` WITHOUT the key
  yields no cookies or localStorage (ciphertext + nonce only).
- **Does NOT defend:** host compromise (an attacker who can read the key source — env/file — or process
  memory can decrypt). The key is **co-located** on the single-host appliance; off-host/KMS key management
  is deferred (documented residual risk, Phase-19 threat model / SPEC §22).

## Cipher
- **AES-256-GCM** (Go stdlib `crypto/aes` + `crypto/cipher`), an AEAD: confidentiality **and** integrity.
  A tampered or truncated blob fails `Open` — the store returns the error, never partial/plaintext.
- **Key:** 32 bytes (AES-256). Supplied **out-of-band**; never hard-coded, never written to the DB, never logged.

## Nonce (PSEC-01)
- **96-bit (12-byte)** GCM standard nonce, **freshly generated per encryption** from `crypto/rand`
  (re-generated on every graceful teardown capture AND every periodic snapshot Save — every `Save` call).
- Stored **alongside** the ciphertext: the persisted `blob = nonce(12) || GCM_ciphertext_with_tag`. The nonce
  is not secret; its only requirement is uniqueness per (key, message), which `crypto/rand` per-record satisfies
  (GCM nonce-reuse is catastrophic — a fresh random nonce per record avoids it; the ~2^96 space makes random
  collision negligible for this store's write volume).

## AAD binding (row-swap resistance)
- The **restore token** is passed as GCM **additional authenticated data (AAD)**. The AAD is authenticated but
  not encrypted, so a ciphertext is cryptographically **bound to its token/row**: copying token B's blob into
  token A's row makes A's decrypt fail authentication. Prevents a DB-writer from swapping states between tokens.

## Key handling + fail-closed (PSEC-02)
- **Source (out-of-band):** env `GLASSGATE_PERSIST_KEY` (32 bytes, hex or base64) OR a key file
  (`Persistence.KeyFile`, mode-checked). Resolution order: env, then file.
- **No source → persistence OFF** (no store constructed): the default v1/v2 ephemeral posture (SPEC §4/§8),
  unchanged. Persistence is strictly opt-in.
- **Source present but invalid** (wrong length after decode, unreadable file) → **fail-closed**: persistence
  DISABLED with a clear error log. **Never** a plaintext write, **never** a silent weak-key fallback, and (per
  the locked decision) **not** a fatal server crash — the server runs ephemeral.
- **Key rotation (stated approach, not automated):** deploy a new key → existing rows (encrypted under the old
  key) fail-closed on Load (decrypt error → treated as unknown → clean session); new Saves use the new key.
  A migration tool (decrypt-old/re-encrypt-new) is future work. Documented so operators know the behavior.

## Token entropy/format (PSEC-04 precondition)
- The restore token is a **bearer credential** (whoever presents it restores that state → full multi-site
  session hijack; headlined in the Phase-19 threat model). It MUST resist guessing: **256 bits from
  `crypto/rand`, base64url-encoded**. No timestamp/monotonic component (unlike a ULID) — pure CSPRNG.

## Retention (STORE-03)
- **TTL:** rows whose `updated_at` is older than `Persistence.TTL` are purged (opportunistically on each Save).
- **Cap:** at most `Persistence.MaxStates` rows; on insert over the cap, evict the oldest by `updated_at`.
- Bounds the credential store so it cannot grow without limit (a smaller attack surface + disk bound).

## At-rest / in-memory posture
- **At rest:** only `nonce || ciphertext` + timestamps + the token (the token is the lookup key; it is a
  bearer credential the client also holds, so storing it as the PK is inherent — its secrecy is the client's).
- **In memory:** the decrypted `BrowserState` exists only transiently during capture/restore; it is never sent
  to the client (server-side only, per the isolation invariant) and never logged (values excluded from all logs).
- **DB file:** created mode 0600 (owner-only), under the configured path.

## SPEC ties
- SPEC §4/§8 (ephemeral-by-design) — this INVERTS that posture when enabled; headlined as PSEC-03 in Phase 19.
- SPEC §7/§22 (production hardening / future work) — co-located key + off-host KMS deferral.
