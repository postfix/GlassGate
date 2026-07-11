---
author: engineer
responsible: engineer
emitted_at: 2026-07-10T22:00:00.000Z
phase: 35
artifact_kind: plan
milestone: v6.1
status: active
phase_type: implementation
hard_bar: true
security_relevant: true
parent_artifacts:
  - .planning/phases/35-asset-proxy-speed/35-CONTEXT.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md
---

# Phase 35: Asset Proxy Speed — PLAN

Executable translation of the locked CONTEXT (D-35-1..7 + `G-35-asset05-fork`). Optimizes the DOM-transport
`/proxy` egress (`internal/server/proxy.go handleProxyAsset`) for speed + correctness + SSRF safety, scored
baseline→after against `34-BASELINE.md` on deterministic loopback-valid COUNTS (not latency). ADDITIVE-ONLY,
branch-experimental (INV-11): `/proxy` is DOM-transport-only (inert on pixel sessions), so no pixel byte
changes by construction. Every change lands in `internal/server/*`, `internal/config/config.go` (one knob),
`perf/domgate/*`, `docs/ARCHITECTURE.md`, and test files only. Uncommitted (co-driver drives commits).

## Map to the 3 ROADMAP Success Criteria

- **SC1 (ASSET-03):** shared keep-alive `http.Client`/`Transport` + `CheckRedirect` re-applying scheme +
  `security.HostIsBlocked` on every hop (closes the initial-target-only SSRF gap) + conservative empty
  Content-Type → **Steps 2, 3**.
- **SC2 (ASSET-04):** bounded server-side cache keyed on exact Cookie header (no cross-user leak; bypass on
  Set-Cookie/private/no-store/Vary; ETag/Last-Modified revalidation; LRU byte-cap) + amortized cookie fetch +
  cookie-bearing fixture; measured by cross-session redundant-fetch count eliminated → **Steps 4, 5, 6, 7**.
- **SC3 (ASSET-05):** SW-vs-rewrite fork = **REJECT for v6.1** (`G-35-asset05-fork`, already resolved); the
  in-place rewrite is optimized. `/proxy` egress stays SSRF/scheme/MIME/size-bounded → honored throughout;
  no SW code authored (Step 8 doc reaffirms).

## Ordered steps

### Step 2 — ASSET-03 shared client + per-hop redirect SSRF (D-35-1)
- `internal/server/proxy_client.go` (new): `newProxyClient(cfg)` returns a shared `*http.Client` (no
  `Client.Timeout`) over a tuned Transport = `http.DefaultTransport` clone with `MaxIdleConnsPerHost` raised
  (8), `MaxIdleConns` 100, `IdleConnTimeout` 90 s, `ForceAttemptHTTP2` true (HTTP/1.1 keep-alive + HTTP/2).
  `CheckRedirect` = `proxyCheckRedirect(cfg, …)`: re-applies scheme allow-list + `HostIsBlocked` (honoring
  `AllowPrivateTargets` exactly like the initial check) per hop, caps depth at `proxyMaxRedirects` (5).
- `http.go`: build the client ONCE in `New`, store `Server.proxyClient`.
- `proxy.go`: replace the per-request `&http.Client{Timeout:…}` with `s.proxyClient`; preserve the per-request
  budget via `context.WithTimeout(r.Context(), proxyFetchTimeout)`; keep the `io.LimitReader(…, proxyMaxBytes)`.
- **Acceptance:** unit test `proxyCheckRedirect` blocks a metadata/private host (AllowPrivateTargets=false),
  allows it (=true), blocks a disallowed scheme, blocks over-depth; integration (loopback, real client): a
  302→`ftp://` redirect → 502, a redirect loop → 502 (depth cap), a single same-origin redirect to an allowed
  image → 200. `proxy_metrics_test.go` unchanged-green (pool-already-shared premise intact).

### Step 3 — ASSET-03 sniff-and-restrict empty Content-Type (D-35-3)
- `proxy.go`: replace the empty-CT relay. When upstream CT is missing/empty: buffer ≤512 B prefix, run
  `http.DetectContentType`, `mime.ParseMediaType` the result, relay only if `sniffAllowed(sniffed)` — a
  positively-identified passive media type (NOT the `application/octet-stream` "unknown" fallback, which is
  the rejected octet-stream-relay alternative) — setting the sniffed CT; else **415 before any body copy**.
  Prepend the buffered prefix via `io.MultiReader`, still under `proxyMaxBytes`. Present-but-disallowed CT
  still 415s (unchanged).
- **Acceptance:** empty-CT PNG/GIF/JPEG/WEBP → 200 + sniffed image/* CT + byte-intact body; empty-CT
  html/js/text → 415; empty-CT unknown-binary (octet-stream sniff) → 415. `proxy_test.go` `missing_ct`
  subcase updated to the new contract.

### Step 4 — ASSET-04 global cookie-safe LRU cache (D-35-2)
- `internal/server/asset_cache.go` (new): process-wide LRU on `*Server` (built in `New`). Key =
  `assetCacheKey(url, cookieHeader)` = `url + "\x00" + sha256hex(cookieHeader)` (public/no-cookie assets share
  one key; per-exact-cookie keys make a cross-user leak structurally impossible). Entry = buffered body (≤
  `proxyMaxBytes`) + CT + ETag + Last-Modified + status + `storedAt` + `expiresAt`. Bounded LRU byte cap
  (`cfg.AssetProxy.CacheMaxBytes`, default 64 MiB) evicting oldest. **Store only if cacheable AND
  revalidatable/fresh** = no `Set-Cookie`, no `Cache-Control: private|no-store`, no `Vary`, no cross-boundary
  redirect, AND (`max-age`>0 OR ETag OR Last-Modified). Serve without revalidation only if fresh (within
  `max-age`); on a stale hit with a validator, conditional GET (If-None-Match / If-Modified-Since) → 304 =
  serve stored (refresh), 200 = replace + serve; else miss → fetch. Honors `cache-correctness-over-hit-rate`:
  ambiguous cacheability/scope ⇒ bypass/revalidate, never a guessed hit.
- `config.go`: `AssetProxyConfig{ CacheEnabled bool; CacheMaxBytes int64 }` (default `true`, 64 MiB). Gates
  the ASSET-04 optimizations (cache + cookie amortization). The ASSET-03 hardening (shared client, per-hop
  redirect, sniff) is UNCONDITIONAL.
- **Acceptance:** cross-user-leak test (requireChromium, cookie-bearing fixture) — user A's cookie-bearing
  asset never served to user B; unit test `assetCacheKey` cookie-hash inclusion; LRU eviction test; fresh-hit
  serves-without-refetch test; stale+validator revalidation test.

### Step 5 — ASSET-04 cookie-fetch amortization (D-35-4)
- `internal/server/proxy_cookies.go` (new): per-`(sessionID, origin)` cookie-header cache on `*Server`, TTL
  2 s, keyed additionally on a navigation-generation proxy (`len(sess.VisitedOrigins())`) so a new-origin
  navigation invalidates immediately; a proxied `Set-Cookie` for the origin invalidates immediately;
  same-origin re-nav is bounded by the TTL. `proxyCookieHeader(sess, target) (header string, cdpCall bool)`:
  nil `sess.Page` (fake session) → `"", false` (no panic); a cache hit → no CDP call; a miss → one
  `sess.Page.Cookies([url])` CDP round-trip, stored.
- `proxy.go`: compute the cookie header via `proxyCookieHeader` BEFORE the cache lookup (the header is part of
  the key); increment `CookieCDPCalls` on a real CDP call (metrics-gated).
- **Acceptance:** pure unit test of the cookie-cache TTL / navGen / invalidate logic; requireChromium test
  proving the amortization (N same-origin fetches → 1 CDP call) + Set-Cookie invalidation (re-fetch after).

### Step 6 — measurement (D-35-7)
- `proxy_metrics.go`: add `CookieCDPCalls`, `CacheHits`, `CacheMisses` (atomic) to `proxyStats` (gated on
  `cfg.Metrics.Enabled`).
- `perf/domgate`: `WarmCacheResult` + `Report.WarmCache`; `measure_warmcache.go` cross-session probe — ONE
  rig (so the global cache is shared), two sessions loading the same `article` fixture SERIALLY; run both arms
  (`AssetProxy.CacheEnabled` false = baseline, true = after). Report cross-session redundant-upstream (session
  2 `UpstreamFetches`) + `CookieCDPCalls` per session + cache hit/miss. Field names consistent with
  `ClassResult` / D-34-2a. `fixtures.go`: serve `/assets/` with `Cache-Control: public, max-age=300` (models a
  real CDN; makes the warm hit a fresh serve, not a revalidation round-trip). `-only warmcache` flag runs just
  the probe (host-safe, serial). Write `35-results/`.
- **Acceptance:** baseline arm session 2 re-fetches all 5 upstream + 5 cookie CDP calls; after arm session 2
  = 0 upstream (5 cache hits) + 1 cookie CDP call/session. Numbers in `35-results/` + cited in SUMMARY.
  Browser run serial; `pgrep -fc chromium` == 0 after.

### Step 7 — cookie-correctness tests (D-35-6)
- Deterministic cookie-bearing local `httptest` fixture (sets cookies + serves cookie-gated subresources)
  proving `-p 1`-safe: (a) no cross-user leak; (b) bypass-on-`Set-Cookie`; (c) cookie freshness (TTL/nav/
  Set-Cookie invalidation); (d) per-hop redirect SSRF; (e) sniff-and-restrict. `requireChromium` only where a
  real page/cookie-jar is genuinely needed (a, c); pure `httptest` for b, d, e + the cache/key/redirect logic.

### Step 8 — docs
- `docs/ARCHITECTURE.md` Experimental DOM Transport "Asset proxy" bullet: shared keep-alive client + per-hop
  redirect re-check + global cookie-safe cache + amortized cookie fetch + sniff-and-restrict; preserve the
  INPUT-02/ASSET-02/UI-02 posture wording; reaffirm ASSET-05 SW = REJECT (deferred INV-10).

### Step 9 — handoff artifacts
- `35-SUMMARY.md` (decisions honored, baseline→after numbers, INV-11 pixel-byte-identity evidence, tests +
  results, typed `evidence`/`finding` records); ROADMAP Phase 35 `[ ]`→`[x]`; `STATE.md` (Current Position +
  `▶ Next Up` → Phase 36). NOT `35-VERIFICATION.md` (qa gate owns it).

## Verification bar (scoped; no project-wide sweep)
- `go build ./...` AND `CGO_ENABLED=0 go build ./...` green; `gofmt -l` clean on changed files;
  `go vet ./internal/... ./perf/...` clean.
- cgo: `go test -race -p 1 ./internal/server/... ./internal/security/... ./internal/config/...` PASS.
  nocgo: `CGO_ENABLED=0 go test -p 1 …` PASS.
- domgate `-only warmcache` writes `35-results/`; `pgrep -fc chromium`==0 after.

## Records

```yaml
decision:
  record_author: engineer
  accountable_owner: engineer
  id: D-35-P1
  subject_ref: internal/server/proxy_client.go
  statement: >
    The shared /proxy http.Client uses no Client.Timeout (shared client) — the per-request fetch budget
    proxyFetchTimeout is preserved via context.WithTimeout(r.Context(), proxyFetchTimeout); the tuned
    Transport clones http.DefaultTransport with MaxIdleConnsPerHost=8 / IdleConnTimeout=90s / ForceAttemptHTTP2.
  author: engineer
  chosen: shared client + per-request context deadline; cloned+tuned DefaultTransport
  why: >
    Client.Timeout is process-wide once the client is shared, so the per-request budget must move to the
    request context; cloning DefaultTransport preserves the already-banked keep-alive pool (34-BASELINE §3)
    while raising per-host idle conns for asset bursts to one CDN.
  status: locked
  dependency_scope: local_only
```

```yaml
decision:
  record_author: engineer
  accountable_owner: engineer
  id: D-35-P2
  subject_ref: internal/config/config.go
  statement: >
    A single AssetProxy.CacheEnabled knob (default true) gates BOTH ASSET-04 optimizations (the LRU asset
    cache AND the per-origin cookie-header amortization) so perf/domgate can measure a controlled
    baseline->after in one run; the ASSET-03 security hardening (shared client, per-hop redirect re-check,
    sniff-and-restrict) is UNCONDITIONAL and never gated.
  author: engineer
  chosen: one AssetProxy.CacheEnabled + AssetProxy.CacheMaxBytes (64 MiB) knob gating the ASSET-04 optimizations
  why: >
    A controlled toggle turns the baseline->after into a measured A/B in a single deterministic domgate run;
    keeping the SSRF/sniff hardening unconditional means a disabled cache never disables a security boundary.
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: always-on with no knob
      reason: no controlled baseline arm -> the cross-session win would be asserted (arithmetic) not measured A/B
```

```yaml
decision:
  record_author: engineer
  accountable_owner: engineer
  id: D-35-P3
  subject_ref: internal/server/asset_cache.go
  statement: >
    A response is stored only when cacheable (no Set-Cookie / Cache-Control private|no-store / Vary / cross-
    boundary redirect) AND revalidatable-or-fresh (max-age>0 OR ETag OR Last-Modified); a fresh entry serves
    without a round-trip, a stale entry with a validator revalidates (304=serve stored), else it is a miss.
  author: engineer
  chosen: cacheable-AND-(fresh-or-validatable) store heuristic + conditional revalidation
  why: >
    Standard HTTP freshness semantics: a response with neither max-age nor a validator can never be safely
    reused, so storing it only pollutes the LRU; this also keeps proxy_metrics_test.go's two-identical-fetch
    waterfall (no Cache-Control, no validator) at 2 upstream fetches (not regressed), while the article
    fixture's max-age assets deliver the cross-session 0-upstream win.
  status: locked
  dependency_scope: local_only
```

```yaml
finding:
  record_author: engineer
  accountable_owner: engineer
  id: F-35-P-navgen
  subject_ref: internal/server/proxy_cookies.go
  kind: constraint
  statement: >
    The cookie-header cache's nav invalidation uses len(sess.VisitedOrigins()) as a navigation-generation
    proxy because INV-11 forbids touching internal/session: a navigation to a NEW origin invalidates
    immediately; a same-origin re-navigation is bounded by the 2 s TTL, and any proxied upstream Set-Cookie
    for the origin invalidates immediately. Staleness is therefore bounded to <= TTL, matching D-35-4.
  severity: low
  status: open
```
