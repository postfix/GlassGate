---
author: architect
responsible: architect
emitted_at: 2026-07-06T22:30:00.000Z
phase: 18
plan: "18-01"
artifact_kind: crypto_design_note
status: complete
parent_artifacts:
  - .planning/phases/18-encrypted-persistent-store/18-CONTEXT.md
subsystem: persistence/store
tags: [STORE-01, STORE-02, STORE-03, PSEC-01, PSEC-02, sqlite, aes-gcm]
completed: 2026-07-06
---

# Summary 18-01: Crypto/security-design note

**Requirement:** the roadmap precondition (crypto shaped before coded). **Status:** complete (authored before 18-02).

`18-01-CRYPTO-DESIGN.md`: AES-256-GCM (32-byte key), fresh 96-bit `crypto/rand` nonce per record (stored with
ciphertext), **token bound as GCM AAD** (row-swap resistance), key out-of-band (env `GLASSGATE_PERSIST_KEY` /
key file) + fail-closed (missing→off, invalid→disabled, never plaintext), 256-bit `crypto/rand` token, retention
(TTL + cap), at-rest/in-memory posture, residual risks (co-located key, bearer-token replay) tied to SPEC §4/§22.

## Verification
- The note fixed the shape; 18-02 transcribed it; the independent review (agent://P18Review) confirmed the core
  AEAD + key fail-closed handling is correct, and the Tester suite (agent://P18StoreTests) verified every
  crypto property (round-trip, AAD-binding, fresh-nonce, tamper-detection, no-plaintext-at-rest, wrong-key
  fail-closed, key-length rejection).

*Phase: 18-encrypted-persistent-store*
