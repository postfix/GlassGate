---
author: qa
responsible: qa
artifact_kind: verification
phase: 35
milestone: v6.1
status: passed
independent_qa: passed
emitted_at: 2026-07-10T23:55:00.000Z
requirements: [ASSET-03, ASSET-04, ASSET-05]
discharges: [O-v6.1-ssrf-per-hop]
parent_artifacts:
  - .planning/phases/35-asset-proxy-speed/35-PLAN.md
  - .planning/phases/35-asset-proxy-speed/35-SUMMARY.md
  - .planning/phases/35-asset-proxy-speed/35-CONTEXT.md
---

# Phase 35 — VERIFICATION (qa gate)

**Verdict: `passed`.** Every Phase-35 success criterion is re-derived from the CODE and re-run authoritatively
by qa (not trusted from the SUMMARY). The redirect-SSRF gap is closed per-hop; the cookie-keyed LRU cache is
structurally leak-safe and its bypass/store guards are correct; the cookie CDP round-trip is amortized; the
pixel path is byte-for-byte untouched (INV-11); both build legs are green; and the deterministic baseline→after
measurement reproduces the SUMMARY exactly. Findings are low/trivial and non-blocking (route to architect).

## Success criteria (ROADMAP §Phase 35)

| # | Criterion | Verdict | Evidence (file:line + re-run) |
|---|---|---|---|
| SC1 | Shared keep-alive client; `CheckRedirect` re-applies scheme + `HostIsBlocked` on EVERY hop (closing initial-target-only SSRF); depth-capped; empty CT handled conservatively; timeout/size caps intact | ✅ PASS | `proxy_client.go:78-90` (one shared `*http.Client`, no `Client.Timeout`, cloned+tuned Transport, built once `http.go` `New`); `proxy_client.go:53-70` `proxyCheckRedirect` re-checks scheme (`:61`) + `security.HostIsBlocked` (`:65`), honors `AllowPrivateTargets` (`:64`), caps depth at 5 (`:54-56`); handler uses `s.proxyClient.Do` (`proxy.go:225`); budget via `context.WithTimeout(r.Context(), proxyFetchTimeout)` (`proxy.go:190`); `io.LimitReader(…, proxyMaxBytes)` (`proxy.go:260`); sniff-and-restrict empty CT 415-before-body-copy + `io.MultiReader` prefix-preserve (`proxy.go:271-286`, `sniffAllowed` `proxy.go:72-77`). Discharges `O-v6.1-ssrf-per-hop` / red-team F4. |
| SC2 | Bounded server-side cache keyed URL + hash(exact Cookie); bypass on Set-Cookie/private\|no-store/Vary; ETag/Last-Modified revalidation; LRU cap; cookie fetch amortized w/ nav+Set-Cookie invalidation; NO cross-user & NO cross-site leak; proven vs cookie-bearing fixture | ✅ PASS | `asset_cache.go:34-37` key = `url + "\x00" + sha256hex(cookieHeader)` (raw cookie never stored, hash only); `assetCacheDecision` bypass floor `:189-204` (not-200, Set-Cookie, Vary, redirected, private, no-store) + store heuristic `:205-218` (fresh via max-age/s-maxage OR revalidatable via ETag/Last-Modified); fresh hit serves w/o round-trip `proxy.go:171-179`; stale+validator → conditional GET → 304 serve-stored `proxy.go:201-251`; LRU byte-cap `asset_cache.go put/evict :96-124`, default 64 MiB (`config.go` `AssetProxyConfig`); cookie amortization `proxy_cookies.go` (TTL 2s `:31`, navGen=`len(VisitedOrigins())` `:143`, Set-Cookie invalidation `proxy.go:298-300`, singleflight `:98-122`, nil Page → no panic `:136-138`); cross-site scope by Chromium `page.Cookies([url])` `:153-171`. **Proven**: `TestProxyCookieBrowserNoCrossUserLeakAndAmortize` (real jars, user B receives `gated-B` never A's cached `gated-A`, 2 upstream hits) + `TestProxyAssetCacheKeyCookieHash`. |
| SC3 | ASSET-05 SW-vs-rewrite fork resolved = typed REJECT for v6.1; in-place rewrite optimized; `/proxy` egress stays SSRF/scheme/MIME/size-bounded | ✅ PASS | `G-35-asset05-fork` accepted (`35-CONTEXT.md:368-384`), D-35-5. NO service-worker code authored (full changed/untracked set has no SW file — see INV-11 blast radius); `docs/ARCHITECTURE.md` reaffirms REJECT (deferred INV-10). Egress bounds preserved AND hardened (per-hop redirect, sniff-and-restrict), never loosened (`proxy.go:123-143` scheme+HostIsBlocked initial check unmoved). |

## INV-11 — ADDITIVE-ONLY / pixel-byte-identity

**Verdict: ✅ PASS.** `git diff --stat` + untracked set: changed files are ONLY `.planning/*`,
`docs/ARCHITECTURE.md`, `internal/config/config.go`, `internal/server/{proxy,proxy_client,asset_cache,
proxy_cookies,proxy_metrics,http}.go` + tests (`proxy_cache_test.go`, `proxy_redirect_test.go`,
`proxy_cookie_browser_test.go`, `proxy_test.go`), `perf/domgate/{measure_warmcache,main,fixtures,report}.go`
(+ benign `ssbp`). **No pixel-path file touched** — grep-confirmed zero changes under `internal/stream`,
`internal/session`, `internal/webrtc`, `internal/tile`, `internal/vp8`, `internal/codec`, `web/client.js`.
`/proxy` is DOM-transport-only (inert on pixel sessions), so pixel wire bytes cannot change by construction.
The real-Chromium pixel smoke `TestTileBrowserPixelCorrectVsWSBinary` (`internal/server/tile_integration_test.go:307`)
PASSED on BOTH build legs. `proxy_metrics_test.go` UNCHANGED and green — the "pool already shared" premise is not
regressed (a no-signal response is never cached, so `TestProxyMetricsWaterfall` still records 2 upstream fetches).

## Measurement reproduced (D-35-7)

`go run ./perf/domgate -only warmcache -out /tmp/p35-qa-verify` — ONE serial run, chromium reaped to 0 after:

```
cacheEnabled=false s1: req=5 up=5 cookieCDP=5 | s2(cross-session): req=5 up=5 hits=0 cookieCDP=5
cacheEnabled=true  s1: req=5 up=5 cookieCDP=1 | s2(cross-session): req=5 up=0 hits=5 cookieCDP=1
```

Reproduces the SUMMARY / `35-results/domgate-results.json` **exactly**: cross-session redundant-upstream
**5 → 0**; cookie-CDP round-trips **5 → 1 per session**. `measurement_reproduced = true`.

## Authoritative regression gate (qa re-ran, serial, both legs, FULL module)

| Command | Result |
|---|---|
| `go test -race -p 1 ./...` (cgo, full module) | ✅ EXIT=0, 211s — all 20 test packages `ok` |
| `go test -race -p 1 -count=1 ./internal/server/... ./internal/config/... ./internal/security/...` (fresh, uncached) | ✅ EXIT=0 — server 107.150s (incl. all browser tests) |
| `go test -race -p 1 -count=1 -v -run '<Phase-35 tests>' ./internal/server/` | ✅ all PASS; `TestProxyCookieBrowserNoCrossUserLeakAndAmortize` RAN 31.35s (requireChromium, NOT skipped); zero `-race` violations |
| `CGO_ENABLED=0 go test -p 1 -count=1 ./...` (nocgo, full module) | ✅ EXIT=0, 211s — all packages `ok`, server 104.135s |
| `anvil-cc debt query` | ✅ `raw_debt=0 normalized=0` |
| `gofmt -l <changed .go>` / `go vet ./internal/... ./perf/domgate/...` | ✅ clean / exit 0 |

Host safety: `pgrep -fc chromium == 0` confirmed before start and re-confirmed `== 0` after every browser run
(`pkill -9 -f chromium`). All legs run `-p 1`; no parallel browser runs.

## Adversarial test-quality assessment

- **Cross-user leak (strongest):** `TestProxyCookieBrowserNoCrossUserLeakAndAmortize` is a genuine contract
  test — the `/gated` fixture echoes the request cookie into a **cacheable** (`max-age=300`, no Set-Cookie)
  image body, so user A's bytes ARE stored; user B (different cookie → different key) must MISS and receive
  `gated-B`. A URL-only or origin-only key bug serves A's `gated-A` to B and fails `body != "gated-B"` +
  `hits == 2`. Amortization is co-asserted (`CookieCDPCalls == 1`, `CacheHits == 1` over 2 fetches).
- **Sniff-and-restrict:** `TestProxyAssetSniffAndRestrict` explicitly asserts empty-CT `html`/`js`/`text`/
  `unknown_binary` → **415** and `png`/`gif`/`jpeg` → 200 with the **sniffed** CT and a **byte-intact** body
  (MultiReader prefix preserved). Helper `upstreamOrigin` sets `Header["Content-Type"] = nil` to genuinely
  suppress Go's auto-sniff, so the empty-CT branch is really exercised.
- **Cache decision:** `TestAssetCacheDecision` is a full table (maxage/etag/lastmod → store; no-signals/
  set_cookie/private/no_store/vary/redirected/not-200 → no-store; + expiry). A missing bypass rule fails it.
- **Redirect SSRF:** `TestProxyCheckRedirectBlocksSSRF` unit-blocks metadata/loopback/private hosts + ftp scheme
  + over-depth + honors AllowPrivateTargets; e2e `TestProxyAssetRedirect{SchemeBlocked,DepthCapped,AllowedFollows}`
  drive real `CheckRedirect → 502` (scheme + depth) and an allowed same-host redirect → 200+body.
- **LRU / cookie logic / coalescing:** recency-promotion eviction, TTL/navGen/invalidate, and 10-goroutine
  singleflight → 1 fetch are each defended by a targeted assertion.

Verdict: the tests defend the REAL contracts; a plausible bug in each guarded behavior fails a specific
assertion. One coverage observation (non-blocking) below.

## Findings (low/trivial, non-blocking → architect)

- **F-35-QA-revalidate-race (LOW, latent, non-blocking):** on the 304 path the handler mutates
  `revalidate.expiresAt` (`proxy.go:244`) on a `*assetEntry` shared with the cache WITHOUT holding
  `assetCache.mu`, while other goroutines may read `e.fresh()`/`e.expiresAt` (`proxy.go:172`,
  `asset_cache.go:50`) or write it concurrently for the same key. Latent data race on the `expiresAt`
  freshness marker only. NOT exercised by the suite (all `-race -p 1` runs clean — revalidation is serial in
  tests). No security/correctness impact: the raced field is a `time.Time`; body is immutable and the key is
  fixed, so worst case is a benign extra revalidation/fetch — never a cross-user leak or wrong-body serve. Does
  NOT violate any Phase-35 criterion. Suggest hardening (refresh expiry via a cache method under the mutex).
- **F-35-QA-metrics-comment-stale (TRIVIAL, doc-only):** `proxy_metrics_test.go:60-64` comment still says
  "the handler's per-request `&http.Client{}`", now stale (handler uses the shared `s.proxyClient`). Assertions
  remain valid (`dials+reused == fetches`, `dials >= 1`). No behavior impact.
- **Observation (not a gap):** the e2e redirect tests drive a blocked *scheme* and *depth loop* through
  `CheckRedirect`; a blocked *host* redirect is covered only at the unit level (`TestProxyCheckRedirectBlocksSSRF`).
  Coverage is sound by transitivity (unit: blocked-host → error; e2e: error → 502) and an e2e blocked-host
  redirect is structurally hard against a loopback httptest fixture (reaching loopback needs
  `AllowPrivateTargets=true`, which also un-blocks the redirect target). Acceptable decomposition.

## Reproduce
`go run ./perf/domgate -only warmcache -out .planning/phases/35-asset-proxy-speed/35-results`
(serial; `pkill -9 -f chromium` after; verify `pgrep -fc chromium == 0`).

*Verified 2026-07-10 (qa). Work uncommitted — co-driver drives commits.*

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G-35-verify
  kind: phase_verification
  gates_subject: phase-35-asset-proxy-speed
  evaluator: qa
  verdict: pass
  status: accepted
  method:
    - "qa re-derived all 3 success criteria + INV-11 from the CODE (proxy_client.go / asset_cache.go / proxy_cookies.go / proxy.go), not the SUMMARY prose"
    - "SC1: proxyCheckRedirect re-applies scheme+HostIsBlocked per hop + depth cap 5 + AllowPrivateTargets honored (proxy_client.go:53-70); shared client, ctx budget, LimitReader intact; sniff-and-restrict 415-before-copy"
    - "SC2: assetCacheKey=URL+sha256(exact Cookie) (no raw cookie stored); assetCacheDecision full bypass floor + fresh-or-revalidatable store; cookie amortization TTL+navGen+Set-Cookie invalidation+singleflight, nil Page safe"
    - "SC3: G-35-asset05-fork REJECT accepted; no SW code authored; /proxy egress bounds preserved+hardened"
    - "INV-11: git diff blast radius = only DOM-transport/proxy + config + perf/domgate + docs + tests (+benign ssbp); NO pixel-path file; pixel smoke TestTileBrowserPixelCorrectVsWSBinary PASS both legs"
    - "authoritative gate re-run by qa: cgo `go test -race -p 1 ./...` EXIT=0 (211s) + nocgo `CGO_ENABLED=0 go test -p 1 ./...` EXIT=0 (211s), full module, serial, chromium reaped to 0"
    - "measurement reproduced exactly: cross-session redundant-upstream 5->0, cookie-CDP 5->1/session"
    - "anvil-cc debt query clean (raw_debt=0); gofmt/vet clean"
  evidence_refs:
    - E-35-warmcache
    - E-35-tests
  note: >
    Independent qa gate accepts the phase. Two non-blocking findings routed to the architect
    (F-35-QA-revalidate-race latent/benign; F-35-QA-metrics-comment-stale doc-only). Neither
    violates a Phase-35 success criterion or INV-11.
```

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F-35-QA-revalidate-race
  subject_ref: internal/server/proxy.go
  kind: concurrency
  statement: >
    On the 304 conditional-revalidation path the handler mutates revalidate.expiresAt (proxy.go:244) on a
    *assetEntry that is the SAME pointer held by the process-wide asset cache, WITHOUT holding assetCache.mu,
    while concurrent requests for the same key may read e.fresh()/e.expiresAt (proxy.go:172, asset_cache.go:50)
    or write expiresAt for the same entry. This is a latent data race on the expiresAt freshness marker. It is
    NOT tripped by the current suite (every `go test -race -p 1` run passed clean — tests revalidate serially).
    Impact is benign: the raced field is a time.Time; the entry body is immutable and the key is fixed, so the
    worst case is a spurious extra revalidation/fetch, never a cross-user leak or a wrong-body serve. Does not
    violate any Phase-35 success criterion.
  severity: low
  status: open
  suggested_fix: >
    Refresh freshness through an assetCache method that takes c.mu (e.g. cache.refreshExpiry(key, exp)) or store
    a fresh copy on revalidation, so all reads/writes of expiresAt are mutex-guarded.
```

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F-35-QA-metrics-comment-stale
  subject_ref: internal/server/proxy_metrics_test.go
  kind: doc
  statement: >
    proxy_metrics_test.go:60-64 still describes "the handler's per-request &http.Client{}" with a nil Transport,
    but Phase 35 replaced that with the shared s.proxyClient built in New. The comment is stale; the test's
    assertions (ConnDials+ConnReused==UpstreamFetches, ConnDials>=1) remain valid and PASS. No behavior impact.
  severity: trivial
  status: open
```
