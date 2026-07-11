# Phase 35: Asset Proxy Speed - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in 35-CONTEXT.md - this log preserves the alternatives considered.

**Date:** 2026-07-10
**Phase:** 35-asset-proxy-speed
**Areas discussed:** Cache scope & key, No-Content-Type handling, Cookie fetch amortization, ASSET-05 SW-vs-rewrite fork, Cookie-correctness verification

---

## Cache scope & key

| Option | Description | Selected |
| --- | --- | --- |
| Global + URL+Cookie-hash | Process-wide LRU on *Server; key = URL + hash(exact Cookie header). Public no-cookie assets share one key -> cross-session warm-cache win (baseline §6); cookie-bearing assets key per exact cookie set -> no cross-user leak. Bypass + LRU byte-cap on top. | ✓ |
| Strictly per-session | Cache on Session, disposed on teardown. Zero cross-user leak by construction, simplest. No cross-session win (§6 target unmet). | |

**User's choice:** Global + URL+Cookie-hash
**Notes:** The cross-session win the baseline §6 explicitly targets comes overwhelmingly from public (no-cookie) assets; hashing the empty Cookie to a shared key banks it while the per-exact-cookie key makes cross-user leak structurally impossible. Requires the guard airtight + LRU byte-cap. -> D-35-2.

---

## No-Content-Type handling

| Option | Description | Selected |
| --- | --- | --- |
| Sniff-and-restrict | Bounded body-prefix + http.DetectContentType; relay only if it resolves to an allowed passive image/font type (set sniffed CT); else 415. | ✓ |
| Reject (415) | Any empty/missing CT -> 415. Safest, may break CT-less CDN assets. | |
| Octet-stream relay | Default empty CT to application/octet-stream, relay under the size cap. Closest to today; least conservative. | |

**User's choice:** Sniff-and-restrict
**Notes:** Current code relays an empty CT unchecked; ASSET-03/INV-11 require conservative handling. Sniff-and-restrict balances safety with not breaking legitimate CT-less CDN assets. -> D-35-3.

---

## Cookie fetch amortization

| Option | Description | Selected |
| --- | --- | --- |
| ~2-3s + invalidate on nav/Set-Cookie | Short per-origin cookie-header TTL; invalidate on navigation and on any seen upstream Set-Cookie. Kills the per-page burst of page.Cookies() round-trips, staleness near-zero. | ✓ |
| ~30s + invalidate on nav/Set-Cookie | Longer TTL saves more round-trips but risks serving a stale cookie for up to ~30s on a mid-session auth change. | |

**User's choice:** ~2-3s + invalidate on nav/Set-Cookie
**Notes:** -> D-35-4.

---

## ASSET-05 SW-vs-rewrite fork

| Option | Description | Selected |
| --- | --- | --- |
| Confirm REJECT | Typed decision = REJECT for v6.1 (control-plane-origin SW widens client surface -> deferred INV-10); optimize in-place URL rewrite. | ✓ |
| Revisit SW adoption | Re-open the fork; evaluate a scoped SW this milestone (needs INV-10 gate + fetch-handler allow-list). Reverses a folded red-team decision. | |

**User's choice:** Confirm REJECT
**Notes:** Confirms the pre-registered outcome (REQUIREMENTS ASSET-05 / red-team F8). Recorded as typed design gate G-35-asset05-fork. -> D-35-5.

---

## Cookie-correctness verification

| Option | Description | Selected |
| --- | --- | --- |
| Deterministic local fixture | Cookie-bearing httptest/local fixture; assert no-cross-user-leak + bypass-on-Set-Cookie + freshness deterministically. Matches measure-first ethos. | ✓ |
| Manual real-origin, qualitative | Manual real-origin check labeled qualitative. Faster, never a variance-bound gate. | |

**User's choice:** Deterministic local fixture
**Notes:** The loopback corpus has no cookies; a deterministic fixture makes the cookie-safety claim re-runnable and gateable. -> D-35-6.

## the agent's Discretion

- LRU cap magnitude + optional config knob; shared Transport tuning + redirect-depth cap; cookie-amortization storage shape; cache-entry representation + revalidation-request shape; perf/domgate report field wiring.

## Deferred Ideas

- ASSET-05 Service-Worker interceptor -> deferred INV-10 (rejected for v6.1).
- Full v1-v5 invariant re-verify (INV-09) -> deferred merge-gate debt D6.0-1.
- Connection-reuse as a win (already banked, baseline §3) -> tracked as no-regression only.
- cmd/ssbp/main.go orphaned-browser-on-exit (D6.0-4); LOAD/first-paint compression (Phase 36).
