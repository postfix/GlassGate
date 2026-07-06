---
phase: close
name: v3.0 Session Persistence via Isolated Contexts — Security Review
author: architect
responsible: architect
artifact_kind: security-report
status: locked
verdict: pass
milestone: v3.0
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/phases/15-isolated-contexts-origin-tracking/15-VERIFICATION.md
  - .planning/phases/16-state-capture-restore-mechanics/16-VERIFICATION.md
  - .planning/phases/17-persistence-integration-lifecycle/17-VERIFICATION.md
  - .planning/phases/18-encrypted-persistent-store/18-VERIFICATION.md
  - .planning/phases/19-persistence-threat-model-hardening/19-VERIFICATION.md
  - .planning/phases/20-invariant-reverification-leak-audit/20-VERIFICATION.md
  - docs/persistence-threat-model.md
  - SPEC.md
---

# Milestone Security Review — GlassGate v3.0 Session Persistence via Isolated Contexts

**Verdict: PASS.** Five independent reviews across phases 15–19 (one per phase,
`code-reviewer`/security-focused role) plus a sixth cross-cutting milestone-close
review of the full v3.0 diff found **6 findings at HIGH/MEDIUM severity total —
every one fixed and regression-tested in-milestone.** Zero HIGH or MEDIUM findings
survive to close. This is a materially stronger posture than v1.0/v2.0's
pass_with_debt: v3.0 introduces a **credential-bearing durable store** (a new,
higher-stakes attack surface than transport/rendering), and the review discipline
matched that stakes level — no security defect in the new credential store
shipped as accepted debt.

## Findings fixed in-milestone (0 carried as open blockers)

| ID | Sev | Phase | Finding | Fix |
|---|---|---|---|---|
| MED-1 | MEDIUM | 15 | Shared-mode sub-frame downloads bypassed `MaxFileSizeMB` (disk-fill DoS in the new default mode) | Orphan size-cap fallback in `downloadRouter`; regression `TestDownloadRouterOrphanSizeCapEnforced` |
| F1 | HIGH | 17 | Unbounded `page.Eval` in capture/restore could hang the **synchronous** sweeper (stopping ALL session reaping) + leak the Chromium process — realistic given GlassGate renders attacker-influenced pages | Bounded Evals (`evalTimeout`) + bounded capture/restore navigations (`captureNavTimeout`) + a total time budget (`captureBudget`) across origins |
| F2 | MEDIUM | 17 | A logout (empty captured state) was never persisted — `captureOnClose`/`snapshotLoop` skipped `Save` on empty, leaving prior credentials in the store to be resurrected on the next restore | Unconditional `Save` on successful graceful capture (even empty); `snapshotLoop` merges instead of replacing (never drops other-origin data). Regression `TestPersistenceLogoutClearsStore` |
| F3 | LOW | 17 | A late in-flight partial snapshot could clobber the complete teardown capture (fidelity-asymmetric last-write-wins; latent risk widens once Phase 18 adds disk I/O) | `snapshotLoop` re-checks `s.ctx.Done()` before `Save`, so the teardown capture is always the authoritative last write |
| H1 | HIGH | 18 | **Session fixation**: an unknown presented restore token was ADOPTED as the session's key instead of a fresh one minted — an attacker fixing a victim's `ggrt` cookie to a known value would have the victim's later-captured credentials persisted under an attacker-known, replayable token | `CreateWithToken` adopts a presented token ONLY when `Store.Load` returns real prior state; otherwise mints fresh (`newRestoreToken`). Regression `TestRestoreTokenNotAdoptedOnUnknown` |
| M1 | MEDIUM | 18 (hardened 19) | Restore tokens stored **plaintext** as the SQLite primary key — a local reader of the DB file could lift replayable bearer tokens and restore a victim's full session against the *live* server without the encryption key | PK changed to `hash(token)` (SHA-256 hex); the raw token is never persisted (remains the GCM AAD only). `TestAdversarialHashPKNoReplay` + `TestAdversarialHashPKSchemaInvariant` |
| P19-S1 | MEDIUM | 19 | No schema-migration path for the Phase-18→19 PK rename — a pre-existing DB would break every query on upgrade (availability gap, not a crypto defect: stale rows were still encrypted+fail-closed) | `PRAGMA user_version` check; a stale schema is detected + dropped/recreated on open |

Two LOW documentation/config-completeness notes from the milestone-close review
(TTL=0 cookie-semantics footgun; the shared `--user-data-dir`'s process-scoped
nature not spelled out) were also fixed (a config comment + a threat-model line).

## Controls verified sound (adversarially, not just by inspection)

- **Encryption at rest**: AES-256-GCM, a fresh 96-bit `crypto/rand` nonce per
  record (verified distinct across repeated Saves of the same token), the
  restore token bound as GCM AAD (a ciphertext copied into another token's row
  fails to authenticate — proven, not assumed).
- **No plaintext ever hits disk**: the raw DB file bytes were scanned and do not
  contain persisted cookie/localStorage values, nor the raw restore token (only
  its SHA-256 hash).
- **Fail-closed key handling**: no key source → persistence OFF (verified
  end-to-end: no store, no token, no goroutine, no DB file created); a
  configured-but-invalid key source → persistence disabled with a log, never a
  plaintext write, never a crash.
- **No client/log credential leak**: a real-Chromium adversarial test seeded a
  canary cookie + localStorage value and scanned every outbound WS message and
  every log line across a full create→capture→restore→close lifecycle — the
  canary never appeared (non-vacuous: the fixture's own oracle confirmed the
  canary WAS present in the browser state under test).
- **Forged/unknown token scoping**: a random, forged, or unknown token always
  Loads as `(nil, nil)` — never another session's state; `CreateWithToken` on
  such a token yields a fresh mint + a clean session (the session-fixation
  defense, H1, holds under direct adversarial pressure).
- **Token entropy**: 256-bit `crypto/rand`, base64url; 1000 generated tokens
  showed zero collisions.
- **SSRF guard survives the rework**: the per-page guard is installed
  identically in both isolation modes; capture/restore navigations are
  guard-checked (a persisted origin that now resolves private is rejected, not
  bypassed); the `onNavigate` origin-tracking hook fires only AFTER the block
  check, so a blocked origin is never recorded.
- **Cross-session isolation in shared mode**: distinct incognito
  `BrowserContext`s per session (cookie-jar isolation proven with same-name,
  different-value cookies across two live contexts); per-context download
  quarantine (`BrowserContextID`-scoped behavior + frame-routed events; a
  cross-session download-event leak was the sharpest hypothesized risk of
  sharing one Chromium process — proven NOT to occur, in both directions).
- **Teardown ordering**: `captureOnClose` runs after per-session goroutines stop
  but before the browser is killed/context disposed, on the page's
  browser-rooted context (never the already-canceled `s.ctx`); the SSRF guard
  is still live during capture (stopped only inside `launched.Stop`, which runs
  after). The `snapshotLoop` goroutine is deterministically reaped across all
  six teardown triggers, including crash.

## Accepted residual risk (documented, not a defect)

- **Co-located encryption key** — defends DB-file/backup theft; does NOT defend
  host compromise (an attacker with key-source or process-memory read
  decrypts). Off-host/KMS key management is explicit SPEC §22 future work, not
  a v3.0 gap.
- **Bearer-token theft = full multi-site hijack if the live cookie is stolen** —
  the token is unbound (no IP/UA/device binding). `HttpOnly` closes the XSS-read
  vector; hash-PK (M1) closes the DB-file-replay vector; `Secure` (config-gated,
  default OFF for the http-localhost POC) closes the network-intercept vector
  in production when enabled. The residual is a genuinely stolen live cookie
  (e.g., a shared client machine) — inherent to any bearer-token design without
  real authentication (SPEC §22).
- **Shared-mode crash blast radius** — a co-driver-directed, resource-motivated
  design choice (Phase 15): one Chromium process serves all sessions in the
  default `shared` mode, so a process crash affects every live session at once.
  Mitigated (not eliminated) by persistence itself: a crashed session restores
  from its last snapshot. `process` mode (config-selectable) preserves
  1-crash-=-1-session isolation for operators who prioritize it over resource
  efficiency.

## Conclusion

v3.0 introduces GlassGate's first durable credential store, and every
security-relevant phase received an independent adversarial review with a
falsifiable test suite, not a self-certifying pass. All HIGH/MEDIUM findings
were fixed before phase close; none is carried as milestone-close debt. The
credential store's controls (encryption, key handling, token scoping, no-leak,
fail-closed) hold under adversarial testing, not merely by code inspection. The
milestone is **safe to ship** on the stated, documented POC posture (SPEC §4/§7)
with persistence as an explicit, off-by-default operator opt-in.