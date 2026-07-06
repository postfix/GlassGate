# GlassGate v3.0 Persistence — Threat Model

**Status:** v3.0 (Phase 19). Tied to SPEC §4 / §7 / §22. Read this before touching the credential store.
**Scope:** the v3.0 persistence subsystem — `internal/persistence` (SQLiteStore), `internal/session`
(restore-token lifecycle, capture/restore), `internal/server/routes.go` (token cookie transport).

## The posture inversion (headline)

SPEC §4/§8 define GlassGate as **ephemeral-by-design**: a per-session isolated Chromium whose profile is
deleted on close — nothing persists. v3.0 persistence **inverts** that: it durably stores a session's
**credential-bearing** state (auth cookies + per-origin localStorage) in an encrypted SQLite database,
keyed by an opaque **bearer restore token**. This is a deliberate, opt-in posture change: persistence is
**OFF by default** (no key configured → no store → the v1/v2 ephemeral posture is unchanged); enabling it
is a documented operator decision that introduces the risks below.

## Assets
- **At rest (the DB file):** encrypted `BrowserState` blobs (cookies + localStorage) under hashed token PKs.
  Credential-bearing — disclosure = full multi-site session/credential theft.
- **The restore token (bearer credential):** whoever presents it restores that state. 256-bit `crypto/rand`,
  base64url, issued via the `ggrt` HttpOnly cookie. Theft = full multi-site session hijack.
- **The encryption key:** 32 bytes (AES-256), out-of-band (env `GLASSGATE_PERSIST_KEY` or a key file).

## Trust boundaries + controls
| Boundary | Control | Status |
|---|---|---|
| DB file at rest | AES-256-GCM (fresh 96-bit nonce/record, token as AAD); `blob=nonce\|\|ct`; file 0600 (incl. `-wal`/`-shm` sidecars), parent 0700 | ✅ PSEC-01 |
| Token PK at rest | `hash(token)` (SHA-256) PK — the raw token is never persisted; DB-file theft yields hashes only (unreplayable) | ✅ M1-hardened (Phase 19) |
| Key handling | Out-of-band (env/file); missing→OFF, invalid→fail-closed (disabled, never plaintext, never crash); never logged/stored with ciphertext | ✅ PSEC-02 |
| Token transport | `ggrt` cookie HttpOnly + SameSite=Lax; `Secure` config-gated (production-behind-TLS MUST enable) | ⚠️ default off (http POC) |
| Session fixation | Unknown presented token mints a fresh one (never adopts a client-chosen value) | ✅ H1-fixed |
| Client exposure | Persisted state is server-side only; never sent to the client; never logged | ✅ (adversarially verified) |
| Cross-session isolation | Incognito `BrowserContext` per session (shared mode) / dedicated process (process mode) | ✅ Phase 15 |

## Residual risks (accepted, documented; SPEC §22 future work mitigates)
1. **Co-located key.** The key lives on the single-host appliance (env/file). Encryption defends **DB-file /
   backup theft**, NOT host compromise: an attacker who reads the key source or process memory decrypts.
   **Mitigation deferred:** off-host/KMS key management (SPEC §22). This is the core limitation of the
   at-rest control — state it plainly, do not oversell "encrypted at rest" as host-compromise defense.
2. **Bearer-token theft = full multi-site hijack.** The restore token is an unbound bearer credential (no
   client IP/UA/device binding). Stealing it (cookie theft over HTTP, shared client machine, XSS on a
   co-located origin, DB-file read pre-M1) restores the victim's full authenticated state into the
   attacker's browser. **M1-hash-PK** closes the DB-file-replay vector (the DB no longer holds replayable
   tokens); the `Secure` cookie flag (production) closes the HTTP-intercept vector; cookie `HttpOnly` closes
   the XSS-read vector. **Residual:** an attacker who obtains the live cookie (e.g. a shared machine, a
   malicious co-hosted script that exfiltrates cookies via a network request) still hijacks. **Deferred
   mitigation:** real authentication / token binding (SPEC §22).
3. **Shared-mode crash blast radius.** `browser.isolation="shared"` (the co-driver's default for resource
   efficiency) runs one Chromium process for all sessions — one browser-process crash takes down ALL live
   sessions. **Mitigated by persistence:** a crashed session's state is restorable from the last snapshot /
   teardown capture. **Residual:** the live (unsnapshotted) delta is lost (last-snapshot-wins). Process mode
   (selectable) preserves 1-crash=1-session isolation for operators who prioritize it.
   The shared `--user-data-dir` is **process-scoped** (not per-session); incognito contexts provide
   in-memory cookie/localStorage/cache isolation, so no per-session credential data persists to it.
   The dir is removed at `Shared.Close` (server shutdown).
4. **Nonce management.** Fresh 96-bit `crypto/rand` nonce per record. GCM random-nonce safety is ~2^32
   messages/key (NIST SP 800-38D); far beyond this single-node appliance's write volume (periodic snapshots
   + graceful teardowns). **Residual:** none at this scale; a materially higher write rate would need a
   counter-derived nonce. Documented.

## SPEC ties
- **§4/§8** (ephemeral-by-design): this INVERTS it when enabled — the headline risk.
- **§7** (production hardening): the co-located key + bearer-token limitations are the teeth of the
  at-rest/transport controls; off-host KMS + real auth are the deferred mitigations.
- **§22** (future work): off-host/KMS key, real authentication/accounts, token binding, sessionStorage/
  IndexedDB breadth — all explicitly out of v3.0 scope.

## Adversarial verification (PSEC-04, Phase 19-02)
- No client-bound WS message or log line contains persisted credentials (canary test).
- A forged/guessed/wrong token cannot read another token's state (hashed PK + GCM AAD; unknown→clean).
- Token entropy is 256-bit `crypto/rand` (format + uniqueness verified, Phase 18; re-asserted here).
- Fail-closed: a missing/invalid key → persistence OFF (no DB file, no plaintext write, sessions ephemeral).

## Key rotation (stated approach, not automated)
Deploy a new key → existing rows (encrypted under the old key) fail-closed on Load (decrypt error → treated
as unknown → clean session); new Saves use the new key. A decrypt/re-encrypt migration tool is future work.