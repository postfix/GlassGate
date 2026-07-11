---
author: engineer
responsible: engineer
emitted_at: 2026-07-10T23:30:00.000Z
phase: 35
artifact_kind: summary
milestone: v6.1
status: complete
requirements: [ASSET-03, ASSET-04, ASSET-05]
discharges: [O-v6.1-ssrf-per-hop]
parent_artifacts:
  - .planning/phases/35-asset-proxy-speed/35-PLAN.md
  - .planning/phases/35-asset-proxy-speed/35-CONTEXT.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md
---

# Phase 35: Asset Proxy Speed — SUMMARY

Made the DOM-transport `/proxy` egress fast, correct, and safe: a shared keep-alive client with a per-hop
redirect SSRF re-check, a global cookie-safe LRU asset cache, an amortized cookie fetch, and conservative
empty-Content-Type handling — the ASSET-02 egress boundary preserved and its redirect gap CLOSED. Scored
baseline→after on deterministic loopback-valid COUNTS. ADDITIVE-ONLY / branch-experimental (INV-11): only the
DOM-transport `/proxy` path changed; every pixel path is byte-for-byte unchanged. UNCOMMITTED (co-driver
drives commits).

## What was built (each locked decision honored)

- **D-35-1 (ASSET-03 shared client + per-hop redirect SSRF).** `internal/server/proxy_client.go`: one shared
  `*http.Client` built in `New` over a cloned+tuned `http.DefaultTransport` (`MaxIdleConnsPerHost=8`,
  `MaxIdleConns=100`, `IdleConnTimeout=90s`, `ForceAttemptHTTP2`) with NO `Client.Timeout`. Its
  `CheckRedirect` (`proxyCheckRedirect`) re-applies the scheme allow-list + `security.HostIsBlocked` on EVERY
  hop (honoring `AllowPrivateTargets` exactly like the initial check) and caps depth at 5. `handleProxyAsset`
  now uses this client; the per-request budget moved to `context.WithTimeout(r.Context(), proxyFetchTimeout)`;
  the `io.LimitReader(…, proxyMaxBytes)` cap is intact. **Discharges `O-v6.1-ssrf-per-hop`.**
- **D-35-3 (ASSET-03 sniff-and-restrict empty CT).** A missing/empty upstream `Content-Type` is buffered
  (≤512 B), `http.DetectContentType`-sniffed, and relayed ONLY if it resolves to a positively-identified
  passive image type (`sniffAllowed` rejects the `application/octet-stream` unknown fallback); else 415 before
  any body copy. The buffered prefix is prepended via `io.MultiReader` (no bytes lost), still under
  `proxyMaxBytes`. A present-but-disallowed CT still 415s.
- **D-35-2 (ASSET-04 global cookie-safe LRU cache).** `internal/server/asset_cache.go`: process-wide LRU on
  `*Server`, key = URL + `sha256(exact Cookie header)`. Bypass floor (never store): upstream `Set-Cookie`,
  `Cache-Control: private|no-store`, `Vary`, cross-boundary redirect. Store only if also fresh (`max-age`/
  `s-maxage`) OR revalidatable (ETag/Last-Modified); a fresh hit serves with no round-trip, a stale hit with a
  validator does a conditional GET (304 → serve stored). Bounded LRU byte cap (`cfg.AssetProxy.CacheMaxBytes`,
  default 64 MiB) evicting LRU.
- **D-35-4 (ASSET-04 cookie amortization).** `internal/server/proxy_cookies.go`: per-(session, origin)
  cookie-header cache, TTL 2 s + a navigation-generation proxy (`len(VisitedOrigins())`) + Set-Cookie
  invalidation, PLUS singleflight coalescing so a page's CONCURRENT subresource burst collapses to ONE
  `page.Cookies()` CDP round-trip. Nil `sess.Page` (fake session) skips the step without panic.
- **D-35-5 / G-35-asset05-fork (ASSET-05).** Service-Worker interceptor stays REJECTED for v6.1 (already
  resolved); no SW code authored — the in-place server-side rewrite is optimized. Reaffirmed in
  `docs/ARCHITECTURE.md`.
- **D-35-6 (cookie-correctness fixture).** Deterministic cookie-bearing tests (below), `-p 1`-safe,
  `requireChromium` only where a real cookie jar is needed.
- **D-35-7 (measurement).** `proxyStats` gained `CookieCDPCalls` / `CacheHits` / `CacheMisses`;
  `perf/domgate` gained a cross-session warm-cache probe (`-only warmcache`) with a baseline (cache off) vs
  after (cache on) arm; `35-results/` written.
- **D-35-P2 (config knob).** `internal/config/config.go` `AssetProxyConfig{CacheEnabled(default true),
  CacheMaxBytes(64 MiB)}` gates the ASSET-04 optimizations for a controlled A/B; the ASSET-03 hardening is
  unconditional.

## Baseline → after (deterministic, loopback-valid — `35-results/`)

Cross-session warm-cache probe on the `article` fixture (5 `/proxy` subresources), two sessions on one server:

| arm | session-2 cross-session redundant upstream | session-2 cache hits | cookie-CDP calls / session |
|---|---|---|---|
| **baseline** (cache off) | **5** (re-fetches all) | 0 | **5** |
| **after** (cache on) | **0** | 5 | **1** |

- **Cross-session redundant-upstream: 5 → 0** (the 34-BASELINE §6 warm-cache lever).
- **Cookie CDP round-trips: 5 → 1 per session** (the 34-BASELINE §6 cookie lever; the initial concurrent
  subresource burst is coalesced by singleflight).
- Connection reuse was already saturated (34-BASELINE §3), tracked as no-regression — not a Phase-35 target.

## INV-11 — pixel-byte-identity evidence

- Changed files are ONLY: `internal/server/{proxy.go,proxy_client.go,asset_cache.go,proxy_cookies.go,
  proxy_metrics.go,http.go}`, `internal/config/config.go`, `perf/domgate/*`, `docs/ARCHITECTURE.md`, and test
  files. NO pixel-path `stream.Sink` / `session` / `webrtc` / tile code touched (`git diff --stat`). `/proxy`
  is DOM-transport-only (inert on pixel sessions), so the pixel wire bytes cannot change by construction.
- The full `internal/server` suite — including the real-Chromium pixel smoke
  `TestTileBrowserPixelCorrectVsWSBinary` and the ws-binary/tile/webrtc transport tests — passed on BOTH build
  legs. INPUT-02 / UI-02 posture untouched; ASSET-02 egress boundary preserved and hardened (per-hop redirect,
  sniff-and-restrict), not loosened.

## Tests (each defends a real contract; a plausible bug fails it)

- `proxy_redirect_test.go`: `proxyCheckRedirect` blocks metadata/loopback/private hosts + disallowed schemes +
  over-depth, honors `AllowPrivateTargets`; end-to-end a 302→`ftp://` and a redirect loop → 502, an allowed
  same-host redirect → 200 (per-hop SSRF, F4 / `O-v6.1-ssrf-per-hop`).
- `proxy_cache_test.go`: cookie-hashed cache key (no-cross-user-leak at the key level); LRU eviction +
  recency; `assetCacheDecision` bypass floor + store heuristic; sniff-and-restrict (image relayed w/ sniffed
  CT + byte-intact body, html/js/text/unknown-binary 415); fresh-hit serves without re-fetch; bypass-on-
  Set-Cookie; stale+validator revalidation to 304; cookie-cache TTL/navGen/invalidate; singleflight coalescing.
- `proxy_cookie_browser_test.go` (`requireChromium`): real per-session cookie jars — user B never receives
  user A's cached cookie-bearing bytes (no cross-user leak, D-35-2); the cookie CDP round-trip is amortized
  (2 fetches → 1 CDP call, 2nd a fresh cache hit).
- `proxy_test.go`: `missing_ct` case updated to the new sniff-and-restrict contract.
- `proxy_metrics_test.go`: UNCHANGED and green — the "pool already shared" premise NOT regressed (a response
  with no max-age/validator is never served from cache, so two identical fetches stay 2 upstream fetches).

## Verification (scoped commands only)

- `go build ./...` AND `CGO_ENABLED=0 go build ./...` — both succeed.
- `gofmt -l` on changed files — clean; `go vet ./internal/... ./perf/...` — clean.
- cgo: `go test -race -p 1 ./internal/server/... ./internal/security/... ./internal/config/...` — PASS
  (server 107.6 s incl. all browser tests, `-p 1` serial).
- nocgo: `CGO_ENABLED=0 go test -p 1 ./internal/server/... ./internal/security/... ./internal/config/...` —
  PASS (server 104.8 s).
- domgate `-only warmcache` written to `35-results/` (`domgate-results.json` + `domgate-summary.txt`); browser
  run serial; `pgrep -fc chromium` == 0 after every browser run.

## Records

```yaml
evidence:
  record_author: engineer
  accountable_owner: engineer
  evidence_producer: perf/domgate (-only warmcache)
  commissioned_by: engineer
  id: E-35-warmcache
  subject_ref: .planning/phases/35-asset-proxy-speed/35-results/domgate-results.json
  kind: benchmark
  issuance:
    kind: substrate_issued
  warrant:
    kind: benchmark_measured
    scope:
      - perf/domgate/measure_warmcache.go
      - .planning/phases/35-asset-proxy-speed/35-results/domgate-results.json
    rationale: >
      Cross-session warm-cache probe on the article fixture (5 /proxy subresources), two sessions on one
      in-process server, two arms (AssetProxy.CacheEnabled off=baseline, on=after), deterministic loopback
      COUNTS (not latency, per D-v6.1-measure-first-loopback-valid). Baseline: session-2 cross-session
      redundant upstream=5, cookie-CDP=5/session. After: session-2 upstream=0 (5 cache hits), cookie-CDP=1/
      session. Connection reuse already saturated (34-BASELINE §3, no-regression). Serial browser run;
      chromium reaped to 0 after.
  freshness:
    status: fresh
    checked_against: HEAD
```

```yaml
evidence:
  record_author: engineer
  accountable_owner: engineer
  evidence_producer: go test
  commissioned_by: engineer
  id: E-35-tests
  subject_ref: internal/server
  kind: test_run
  issuance:
    kind: substrate_issued
  warrant:
    kind: tests_passed
    scope:
      - internal/server
      - internal/security
      - internal/config
    rationale: >
      cgo `go test -race -p 1 ./internal/server/... ./internal/security/... ./internal/config/...` PASS and
      nocgo `CGO_ENABLED=0 go test -p 1 ...` PASS, including the real-Chromium pixel smoke
      TestTileBrowserPixelCorrectVsWSBinary (INV-11), the new per-hop redirect SSRF / cross-user-leak /
      sniff-and-restrict / cache-bypass / cookie-freshness tests, and the unchanged proxy_metrics_test.go
      (pool-already-shared premise intact). gofmt/vet clean; both build legs compile.
  freshness:
    status: fresh
    checked_against: HEAD
```

```yaml
finding:
  record_author: engineer
  accountable_owner: engineer
  id: F-35-cookie-amortization-needs-singleflight
  subject_ref: internal/server/proxy_cookies.go
  kind: implementation_note
  statement: >
    The first probe run showed a TTL-only cookie cache does NOT reduce the initial cookie-CDP count (5), because
    a page loads its subresources CONCURRENTLY — the whole burst misses the TTL cache before any request stores
    it. Adding singleflight coalescing (one leader CDP call, waiters reuse the header) collapsed the burst to 1
    CDP call/session (5 -> 1), which is the measured D-35-4 amortization win; the TTL + navGen + Set-Cookie
    invalidation additionally cover sequential re-loads.
  severity: info
  status: resolved
```

```yaml
finding:
  record_author: engineer
  accountable_owner: engineer
  id: F-35-navgen-bounded-staleness
  subject_ref: internal/server/proxy_cookies.go
  kind: constraint
  statement: >
    INV-11 forbids touching internal/session, so the cookie cache's nav invalidation uses
    len(sess.VisitedOrigins()) as a navigation-generation proxy: a new-origin navigation invalidates
    immediately; a same-origin re-navigation is bounded by the 2 s TTL; any proxied upstream Set-Cookie for the
    origin invalidates immediately. Cookie staleness is therefore bounded to <= TTL, matching D-35-4.
  severity: low
  status: open
```

```yaml
gate_result:
  record_author: engineer
  accountable_owner: engineer
  id: G-35-asset-build
  kind: implementation_gate
  gates_subject: ASSET-03 / ASSET-04 / ASSET-05 (Phase 35 build)
  evaluator: engineer
  verdict: pass
  status: proposed
  method:
    - "shared client + per-hop redirect SSRF re-check + sniff-and-restrict + global cookie-safe LRU cache + amortized cookie fetch implemented; ASSET-05 SW = REJECT reaffirmed"
    - "both build legs compile; gofmt/vet clean; cgo -race -p 1 and nocgo -p 1 server/security/config suites PASS incl. the pixel-identity smoke (INV-11)"
    - "measured baseline->after: cross-session redundant upstream 5->0, cookie-CDP 5->1/session (35-results/)"
  evidence_refs:
    - E-35-warmcache
    - E-35-tests
  note: >
    Proposed, not accepted — the independent qa gate owns 35-VERIFICATION.md and the accept verdict.
```

## Post-verification QA fix-tail (2026-07-10)

The independent qa gate accepted the phase and routed two non-blocking findings to the architect. Both are
closed here as a tightly-scoped fix-tail — only the DOM `/proxy` cache/revalidation path and its tests were
touched (`internal/server/{asset_cache.go,proxy.go,proxy_cache_test.go,proxy_metrics_test.go}`), no pixel-path
code (INV-11 ADDITIVE-ONLY intact), UNCOMMITTED (co-driver drives commits).

- **F-35-QA-revalidate-race → resolved.** `assetCache.get` now returns a per-call COPY of the entry taken under
  `c.mu` (so the freshness read `assetEntry.fresh`/`expiresAt` is off a goroutine-local snapshot), and the 304
  branch routes the expiry refresh through the new lock-guarded `assetCache.refreshExpiry(key, expiresAt)`
  (updates `expiresAt` + bumps LRU recency under `c.mu`) instead of mutating the shared `*assetEntry` directly.
  No cached-entry field is now read or written across goroutines without `c.mu` held.
- **F-35-QA-metrics-comment-stale → resolved.** The `proxy_metrics_test.go` comment justifying why the waterfall
  test does NOT assert `ConnReused==0` was rewritten from the stale per-request-`&http.Client{}` premise to the
  shared keep-alive `s.proxyClient` (D-35-1) mechanism; assertions/intent unchanged.

New `-race` regression `TestProxyAssetCacheConcurrentRevalidateRace` (24 goroutines × 8 iters hammering one
stale-revalidatable key through the store→304 path; pure httptest, no Chromium, `-p 1`-safe) PASSES clean WITH
the guard; with the guard reverted it reports `WARNING: DATA RACE` — write at `proxy.go:247` (the 304 expiry
refresh) vs previous read in `(*assetEntry).fresh()` at `asset_cache.go:50` via the cache lookup at
`proxy.go:172` — proving the test defends the contract. `gofmt -l`/`go vet ./internal/server/...` clean; both
build legs compile; targeted `go test -race -p 1 -run 'TestProxyAsset|TestAssetCache|TestProxyMetrics|
TestProxyCookieCache' ./internal/server/` PASS; `pgrep -fc chromium` == 0 (no browser launched).

```yaml
finding:
  record_author: engineer
  accountable_owner: engineer
  id: F-35-QA-revalidate-race
  subject_ref: internal/server/proxy.go
  kind: concurrency
  statement: >
    RESOLVED. The 304 conditional-revalidation path refreshed the shared *assetEntry.expiresAt
    (revalidate.expiresAt = time.Now().Add(life), proxy.go:244) WITHOUT holding assetCache.mu, while concurrent
    requests for the same key read e.fresh()/e.expiresAt (proxy.go:172, asset_cache.go:50) — an unsynchronized
    field mutation (latent data race on the expiresAt freshness marker; benign in effect since the body is
    immutable and the key fixed, but a real race under -race). Fix: assetCache.get returns a per-call copy taken
    under c.mu, and the 304 branch routes the refresh through the new lock-guarded
    assetCache.refreshExpiry(key, expiresAt) (updates expiresAt + bumps LRU recency under the lock), so every
    read/write of a cached-entry field is c.mu-serialized.
  severity: low
  status: resolved
  resolution: >
    assetCache.get copies the entry under c.mu (returns &copy); new assetCache.refreshExpiry(key, expiresAt)
    updates expiresAt + MoveToFront under c.mu; proxy.go 304 path calls it instead of mutating the returned
    entry. Defended by TestProxyAssetCacheConcurrentRevalidateRace: PASSES with the guard, and `go test -race`
    reports DATA RACE (write proxy.go 304 path vs read assetEntry.fresh at asset_cache.go:50) when reverted.
```

```yaml
finding:
  record_author: engineer
  accountable_owner: engineer
  id: F-35-QA-metrics-comment-stale
  subject_ref: internal/server/proxy_metrics_test.go
  kind: doc
  statement: >
    RESOLVED. The proxy_metrics_test.go comment justifying why the waterfall test does NOT assert ConnReused==0
    cited a stale mechanism — a per-request &http.Client{} with a nil Transport sharing http.DefaultTransport's
    keep-alive pool. Phase 35 replaced that with the shared keep-alive s.proxyClient (D-35-1). The comment prose
    was corrected to the shared-client mechanism; the test's assertions (ConnDials+ConnReused==UpstreamFetches,
    ConnDials>=1) and intent are unchanged.
  severity: trivial
  status: resolved
  resolution: >
    Comment at proxy_metrics_test.go rewritten to describe the shared s.proxyClient connection pool; no
    assertion or test logic changed.
```
