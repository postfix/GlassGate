---
author: architect
responsible: architect
emitted_at: 2026-07-10T21:10:00.000Z
phase: 35
artifact_kind: context
milestone: v6.1
status: active
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: true
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-CONTEXT.md
  - internal/server/proxy.go
---

# Phase 35: Asset Proxy Speed — Context

**Gathered:** 2026-07-10
**Status:** Ready for planning

<domain>
## Phase Boundary

Make the DOM-transport subresource path (`/proxy`, `internal/server/proxy.go` `handleProxyAsset`) **fast,
correct, and safe**: a shared keep-alive `http.Client`, a bounded server-side asset cache, and an amortized
per-asset cookie fetch — while **closing the pre-existing redirect-SSRF gap** and preserving the ASSET-02
egress boundary byte-for-byte in intent (scheme + `security.HostIsBlocked` + MIME allow-list + size/timeout
caps). Satisfies **ASSET-03, ASSET-04, ASSET-05** and discharges the open obligation **`O-v6.1-ssrf-per-hop`**.

**Contract (Hoare frame):**
- **P (assume):** the Phase-32 `/proxy` works on the GO/HYBRID classes; the Phase-34 baseline is committed
  (`34-BASELINE.md` + `34-results/`); connection-reuse is **already saturated** (`&http.Client{}` inherits
  `http.DefaultTransport`'s process-wide pool — wikipedia 57/59, bbc 67/71 reused, §3); the `/proxy` waterfall
  counters (`proxyStats`, gated on `cfg.Metrics.Enabled`) exist server-side (Phase 34, D-34-2).
- **Q (establish):** the redirect-SSRF gap is CLOSED (per-hop scheme + `HostIsBlocked` re-check); a global,
  cookie-safe LRU asset cache drives the **cross-session redundant-upstream count toward 0** (the new
  warm-cache probe) and eliminates the per-asset `page.Cookies()` CDP round-trip; no cross-user and no
  cross-site cookie leak (both re-checked); the win is a measured baseline→after result on deterministic
  loopback-valid counts; `/proxy` egress stays SSRF/scheme/MIME/size-bounded; both build legs green;
  every pixel path byte-for-byte unchanged (INV-11).

**Scope anchor — what the real levers ARE (34-BASELINE §3/§6):** connection *pooling* is already banked, so
ASSET-03's shared client is about the **redirect-SSRF closure + conservative no-Content-Type handling + the
per-request allocation**, NOT a measured pooling win. The measured wins are (a) eliminating the per-asset
cookie CDP round-trip and (b) a server-side cache for the cases client `Cache-Control` does not cover
(cross-session, cold/expired, uncacheable-by-client). Optimization only — no new capabilities.

</domain>

<decisions>
## Implementation Decisions

### Shared keep-alive client + per-hop redirect SSRF re-check (ASSET-03)
- **D-35-1:** Replace the per-request `client := &http.Client{Timeout: proxyFetchTimeout}` with **one shared
  keep-alive `*http.Client`** built once on `*Server` (constructor) over a tuned `*http.Transport` (HTTP/1.1
  keep-alive + HTTP/2, tuned idle/max-conns-per-host). Its **`CheckRedirect` re-applies the scheme allow-list
  + `security.HostIsBlocked` on EVERY hop** and caps redirect depth (closing the current initial-target-only
  gap: `handleProxyAsset` sets no `CheckRedirect`, so `client.Do` follows redirects unchecked → a redirect to
  a metadata/loopback host bypasses SSRF). Per-request budget stays via `Client.Timeout` (per-request) +
  `r.Context()`; the `proxyMaxBytes` `io.LimitReader` cap and `proxyFetchTimeout` are intact. **The pooling
  win is already banked (§3)** — the value here is the SSRF closure + no per-request allocation; measured by
  connection-reuse / TLS-handshake count staying at-or-better than baseline, not a new reuse win.

### Cache scope & key — GLOBAL, keyed on URL + Cookie-header hash (ASSET-04) *(co-driver-chosen fork)*
- **D-35-2:** A **process-wide LRU asset cache on `*Server`**, key = **URL + hash(exact `Cookie` header sent)**.
  Public/no-cookie assets (images/fonts/CSS — the common case) hash their empty Cookie to one shared key →
  the **cross-session warm-cache win** the baseline §6 targets (a 2nd session loading the same page drives
  cross-session redundant-upstream → 0). Cookie-bearing assets key **per exact cookie set** → no cross-user
  leak. **Bypass** (never store) on upstream `Set-Cookie`, `Cache-Control: private|no-store`, or `Vary`;
  **cross-boundary-redirect results are not stored without revalidation** (ties to D-35-1). Conditional
  **ETag/Last-Modified revalidation** on a stale hit. **LRU byte-cap** (bounded, evicts oldest). *Rejected:
  strictly-per-session cache — zero-leak by construction but forgoes the entire cross-session §6 win.*

### No/empty upstream Content-Type — SNIFF-AND-RESTRICT (ASSET-03 / INV-11 conservative handling)
- **D-35-3:** Today the handler **relays an empty Content-Type as-is**. Change to conservative: buffer a
  bounded prefix (≤512 B), run `http.DetectContentType`, and **relay only if the sniff resolves to an allowed
  passive image/font media type** (set the sniffed CT on the response); otherwise **415**. Active/markup
  sniffs (html/js/text) are rejected before any body copy — the reconstructed page never pulls executable or
  document content back. (A present-but-disallowed CT still 415s as today.)

### Cookie-fetch amortization — short per-origin TTL (ASSET-04)
- **D-35-4:** Amortize the per-asset `sess.Page.Cookies([]string{url})` CDP round-trip with a **short per-origin
  cookie cache, TTL ~2–3 s**, **invalidated on navigation AND on any seen upstream `Set-Cookie`**. This kills
  the burst of identical CDP round-trips during one page's subresource load while keeping staleness near-zero
  (a mid-session auth change is picked up within a few seconds / immediately on nav or a `Set-Cookie`). A nil
  `sess.Page` (fake-launched session) still skips the cookie step without panic.

### ASSET-05 Service-Worker-vs-rewrite fork — REJECT for v6.1 *(co-driver-confirmed; typed design gate below)*
- **D-35-5:** **REJECT** a Service-Worker subresource interceptor for v6.1; **optimize the in-place server-side
  URL rewrite** instead. A control-plane-origin SW is a persistent, origin-wide interceptor of `/ws` /
  `/browser` / `/static` / every session's `/proxy` that outlives the session → it **widens the client attack
  surface** = deferred **INV-10** territory (the home for any adopted SW). Either way `/proxy` egress stays
  SSRF/scheme/MIME/size-bounded. Recorded as `gate_result G-35-asset05-fork` below.

### Cookie-correctness verification — deterministic local fixture (ASSET-04)
- **D-35-6:** Prove the no-cross-user-leak + bypass-on-`Set-Cookie` + cookie-freshness paths against a
  **deterministic cookie-bearing local `httptest`/fixture** (sets cookies + serves cookie-gated subresources;
  the loopback corpus has none). Deterministic, `-p 1`-safe, `requireChromium`-guarded where a real page is
  needed. A manual real-origin check may accompany it as labeled qualitative evidence, never as the gate.

### Measurement (baseline→after, loopback-valid) — the new cross-session probe
- **D-35-7:** Extend `perf/domgate` with a **cross-session / warm-cache probe** (a 2nd session loading the same
  `article` fixture) — today it re-fetches all 5 upstream; the target is server-cache drives that
  cross-session redundant-upstream toward 0. Add a **cookie-CDP-call counter** to `proxyStats` (round-trips
  eliminated) + a **cache hit/miss** counter. Scored against `34-BASELINE.md` on deterministic loopback-valid
  counts, NOT wall-clock latency (D-v6.1-measure-first-loopback-valid); `bbc.com` stays a qualitative smoke.

### the agent's Discretion
- LRU cap magnitude (byte + optional entry cap) and default value; whether a config knob (under a new
  `AssetProxy`/`Metrics` field) gates the cache/cap vs an always-on sane default for the DOM `/proxy` path.
- Exact shared `Transport` tuning (`MaxIdleConnsPerHost`, `IdleConnTimeout`, …) vs cloning `DefaultTransport`;
  the redirect-depth cap value; per-request timeout mechanism (`Client.Timeout` vs `context.WithTimeout`).
- Cookie-amortization storage shape (a per-origin cached Cookie-header string vs one whole-jar
  `page.Cookies(nil)` fetch filtered per-origin in Go), as long as the TTL + invalidation contract holds.
- Cache-entry representation (buffered body + relevant headers), revalidation-request shape, and the exact
  `perf/domgate` report field names/wiring (consistent with the `ClassResult` conventions, per D-34-2a).

</decisions>

<disciplines>
## Lenses surfaced for this phase

> **Lenses, not rules.** Each entry is a perspective surfaced for this phase. Downstream agents engage with it:
> adopting, refining, or reasoning past it. Divergence-with-reasoning is a successful interaction.

~~~yaml
disciplines:
  - section: "inline"
    name: "cache-correctness-over-hit-rate"
    scope:
      - "internal/server/proxy.go handleProxyAsset (cache lookup/store, bypass rules, revalidation)"
      - "the URL+Cookie-hash cache key + the per-origin cookie amortization"
    guidance: >
      When a response's cacheability or its per-user scope is AMBIGUOUS, prefer bypass / revalidate over
      storing or serving from cache. The bypass list (Set-Cookie, Cache-Control private|no-store, Vary,
      cross-boundary redirect) is a floor, not a ceiling — a case the list does not enumerate but that
      *could* leak one user's bytes to another, or serve stale content, should fall to a fetch, not a
      guessed hit. Correctness of the served bytes and their user-scope beats the cache hit rate.
    rationale: >
      The whole ASSET-04 design is a series of "don't cache when X" guards protecting a cross-session,
      cross-user shared byte store. A wrong hit is a security/correctness defect (cross-user leak or stale
      auth'd asset), not just a perf miss — and the win the phase is scored on (cross-session redundant-fetch
      count) tempts toward caching aggressively. This lens keeps that pressure from eroding the guards.
    override_signals:
      - "The response is provably public + immutable — a strong ETag or long max-age, no Vary, no Set-Cookie, and no Cookie header was sent — so caching it aggressively (and sharing it cross-session) is correct and the conservative bypass would forgo the entire measured win."
      - "A revalidation round-trip is provably redundant (fresh within max-age with no invalidating signal), so serving the stored entry without re-fetch is both correct and the point of the cache."
~~~

</disciplines>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Requirements & locked decisions (v6.1)
- `.planning/REQUIREMENTS.md` — **ASSET-03** (shared keep-alive client + per-hop `CheckRedirect` SSRF re-check
  + conservative no-CT; measured by conn-reuse/TLS count), **ASSET-04** (cookie-hashed bounded cache + bypass
  rules + ETag revalidation + LRU cap + amortized cookie fetch + cookie-bearing fixture), **ASSET-05**
  (SW-vs-rewrite fork, pre-registered REJECT), **INV-11** (ADDITIVE-ONLY + preserve INPUT-02/ASSET-02/UI-02;
  per-hop redirect re-check + cross-user cache-leak prevention + conservative no-CT explicitly named); the open
  obligation **`O-v6.1-ssrf-per-hop`** this phase discharges; the locked `decision:`
  **D-v6.1-measure-first-loopback-valid** (deterministic loopback counts, NOT latency) and
  **D-v6.1-ux-branch-experimental** (branch-only, merge-gate deferred).
- `.planning/ROADMAP.md` §"Phase 35" — the three Success Criteria; the folded red-team `gate_result`
  **G-v6.1-roadmap-redteam** (F2/F3 cache cross-user leak + cookie freshness → ASSET-04; F4 redirect-SSRF →
  ASSET-03; F5 loopback-valid counters; F8 SW pre-register REJECT).

### The baseline this phase is scored against (measure-first)
- `.planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md` — **§3** (connection-reuse ALREADY
  saturated → pooling is NOT the lever), **§6 Lever 2** (the real Phase-35 targets: eliminate the per-asset
  cookie CDP round-trip + a cross-session/cold/uncacheable-by-client server cache; the new cross-session
  warm-cache probe that today re-fetches all 5 upstream), **§1** (article baseline: 5 `/proxy` upstream, 0
  redundant, 33 209 B snapshot). `34-results/domgate-results.json` is the raw baseline.
- `.planning/phases/34-dom-transport-ux-perf-baseline-gate/34-CONTEXT.md` — D-34-2/D-34-2a (the `proxyStats`
  per-sid registry seam this phase extends; TLS-handshake = loopback dial-count proxy, labeled).

### Code this phase changes / extends
- `internal/server/proxy.go` — `handleProxyAsset` (the exact egress path optimized), `proxyMaxBytes` /
  `proxyFetchTimeout` / `mediaTypeAllowed` / `proxyAllowedMediaTypes` / `proxyAllowedMediaPrefixes` (the
  ASSET-02 bounds to PRESERVE), the `sess.Page.Cookies([]string{url})` round-trip (D-35-4), the
  `&http.Client{Timeout:…}` per-request client (D-35-1), the empty-CT relay (D-35-3).
- `internal/server/proxy_metrics.go` — `proxyStats` (atomic counters + `markURL` dedup) + `ProxyStatsFor` /
  `proxyStatsGetOrCreate` (extend with cookie-CDP-call + cache hit/miss counters, D-35-7).
- `internal/server/http.go` §`type Server struct` (`mux`/`mgr`/`cfg`) + `internal/server/routes.go` :56
  (`GET /proxy/{session_id}` → `handleProxyAsset`) — the shared client + cache become new `Server` fields
  built once in the Server constructor.
- `internal/security/privateip.go` `HostIsBlocked(host) (bool,string)` + `internal/security/urlcheck.go`
  (scheme allow-list) — reused inside `CheckRedirect` (D-35-1).
- `internal/config/config.go` — `SecurityConfig{AllowPrivateTargets,AllowedSchemes}`, `MetricsConfig{Enabled}`;
  the home for any cache cap/toggle knob (discretion).
- `perf/domgate/{main.go,measure.go,measure_extra.go,report.go,fixtures.go,corpus/article.html}` — extend with
  the cross-session/warm-cache probe + report fields (D-35-7); the cookie-bearing fixture may live here or in
  an `internal/server` `httptest` test (D-35-6).
- `docs/ARCHITECTURE.md` §4.3 (`/proxy` option B) + the "Experimental DOM Transport" INPUT-02/ASSET-02/UI-02
  posture the phase must preserve.

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **`proxyStats` + `net/http/httptrace` counters (Phase 34)** — already record dial-vs-reuse, redundant-URL,
  TLS, bytes per sid; `markURL` dedups upstream URLs. Extend for the cookie-CDP-call + cache hit/miss counts.
  NOTE: the **cross-session** redundant-upstream signal (D-35-7) needs dedup ACROSS sessions (the cache is
  global) — a probe-level cross-session count, not the per-sid `seen` set.
- **`security.HostIsBlocked` + the scheme allow-list** — the exact SSRF/scheme checks the initial-target path
  already uses; `CheckRedirect` reuses them per hop (D-35-1).
- **`sess.Page.Cookies([]string{url})`** — origin-scoped by Chromium (no cross-site leak); the CDP round-trip
  amortized by D-35-4; nil `Page` = fake session, skip without panic.
- **`http.DetectContentType`** (stdlib) — the sniff for D-35-3; both build legs (pure-Go).

### Established Patterns
- **Per-sid `sync.Map` stats registry** (`proxyStatsRegistry` / `dom.statsRegistry`) — the counter seam; the
  cache itself is a NEW global structure on `*Server`, not per-sid.
- **Measure-first labeling** — deterministic loopback-valid counts vs network-dependent qualitative
  (`34-BASELINE` conventions); new signals follow it.
- **ADDITIVE-ONLY / branch-experimental** — `/proxy` is DOM-transport-only (inert on pixel sessions,
  `routes.go` comment) → changing it touches no pixel path; INV-11's pixel-byte-identity holds by construction.

### Integration Points
- **Server constructor** (`internal/server`, builds `*Server`) — construct the shared `*http.Client`
  (tuned Transport + `CheckRedirect`) and the LRU asset cache ONCE here; store as `Server` fields.
- **`handleProxyAsset`** — cache lookup (key = URL+Cookie-hash) → on miss: amortized cookie fetch → shared
  client `Do` (per-hop-checked redirects) → sniff/CT gate → bypass-rule check → store (unless bypassed) →
  relay under the size cap; on hit: revalidate if stale (ETag/Last-Modified), else serve.
- **`perf/domgate`** — a 2nd-session warm-cache probe over the `article` fixture (D-35-7).

</code_context>

<specifics>
## Specific Ideas

- Grounded in the co-driver's observed pain running `ssbp --transport dom` (2026-07-10): fresh `http.Client`
  per asset + a per-asset cookie CDP round-trip + no server cache. Phase 35 turns each into a measured
  baseline→after count against `34-BASELINE.md`.
- The redirect-SSRF gap is a **pre-existing** defect the refactor must CLOSE, not inherit (folded red-team F4).
- `bbc.com` remains the co-driver's qualitative reference smoke (never a variance-bound metric).

</specifics>

<deferred>
## Deferred Ideas

- **Service-Worker subresource interception (ASSET-05 / D6.0-5)** — REJECTED for v6.1 (D-35-5); its home is
  the deferred INV-10 reconstruction-attack-surface review.
- **Full v1–v5 invariant re-verification (INV-09)** — deferred merge-gate debt (D6.0-1); Phase 35 verifies
  only the INV-11 ADDITIVE-ONLY + preserve-posture subset for the new paths.
- **Connection-reuse as a "win"** — already banked (34-BASELINE §3); tracked as a no-regression count, not a
  Phase-35 optimization target.
- **`cmd/ssbp/main.go` orphaned-browser-on-exit (D6.0-4)** and **first-paint/snapshot compression (LOAD,
  Phase 36)** — out of this phase's boundary.

*No scope creep surfaced — discussion stayed within the asset-proxy-speed boundary.*

</deferred>

## Records

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-35-2
  subject_ref: internal/server/proxy.go
  statement: >
    The server-side asset cache is a process-wide LRU keyed on URL + a hash of the exact Cookie header sent,
    so public/no-cookie assets share one key (cross-session warm-cache win) while cookie-bearing assets key
    per exact cookie set (no cross-user leak).
  author: architect
  chosen: >
    Global LRU cache on *Server, key = URL + hash(exact Cookie header); bypass (never store) on upstream
    Set-Cookie / Cache-Control private|no-store / Vary; cross-boundary-redirect results not stored without
    revalidation; ETag/Last-Modified conditional revalidation on stale hits; bounded LRU byte-cap.
  why: >
    The baseline §6 cross-session win comes almost entirely from public assets (images/fonts/CSS) that carry
    no cookies; hashing the empty Cookie to one shared key banks that win while the per-exact-cookie key makes
    a cross-user leak structurally impossible. Per-session caching is zero-leak but forgoes the entire win.
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: strictly per-session cache (disposed on teardown)
      reason: zero cross-user leak by construction but no cross-session warm-cache win -> the §6 target goes unmet
  required_postcondition:
    - no cross-user leak (a cookie-bearing asset for user A is never served to user B) and no cross-site cookie leak, both re-checked vs a cookie-bearing local fixture
    - /proxy egress stays SSRF/scheme/MIME/size-bounded; pixel paths byte-for-byte unchanged (INV-11)
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-35-3
  subject_ref: internal/server/proxy.go
  statement: >
    A missing/empty upstream Content-Type is handled conservatively by sniff-and-restrict, not relayed as-is.
  author: architect
  chosen: >
    Buffer a bounded prefix (<=512 B), run http.DetectContentType, and relay only if the sniff resolves to an
    allowed passive image/font media type (set the sniffed CT); otherwise 415 before any body copy.
  why: >
    The current handler relays an empty CT unchecked; ASSET-03/INV-11 require conservative handling so a
    reconstructed page can never be tricked into pulling executable/markup content back through /proxy.
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: reject any empty Content-Type (415)
      reason: breaks legitimate CDN assets that omit Content-Type
    - alternative: default empty CT to application/octet-stream and relay under the size cap
      reason: least conservative; relays unknown content, weakening the ASSET-02 media allow-list intent
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-35-4
  subject_ref: internal/server/proxy.go
  statement: >
    The per-asset page.Cookies() CDP round-trip is amortized by a short per-origin cookie cache.
  author: architect
  chosen: >
    Per-origin cookie-header cache, TTL ~2-3 s, invalidated on navigation and on any seen upstream Set-Cookie;
    nil Page (fake session) still skips the cookie step without panic.
  why: >
    One page's subresource load fires many identical origin-scoped page.Cookies() round-trips; a few-second
    TTL kills the burst while keeping staleness near-zero (nav / Set-Cookie invalidate immediately).
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: ~30 s TTL
      reason: more round-trips saved but a mid-session auth cookie change could serve a stale-cookie subresource for up to ~30 s
    - alternative: no amortization (keep per-asset round-trip)
      reason: leaves the measured cookie-CDP-round-trip lever (baseline §6) unaddressed
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-35-6
  subject_ref: internal/server/proxy_test.go
  statement: >
    Cookie correctness (no cross-user leak, bypass-on-Set-Cookie, freshness) is proven vs a deterministic
    cookie-bearing local fixture, not a manual qualitative check.
  author: architect
  chosen: >
    A deterministic httptest/local fixture that sets cookies + serves cookie-gated subresources; assert
    no-cross-user-leak + bypass-on-Set-Cookie + cookie freshness deterministically (-p 1-safe, requireChromium
    where a real page is needed). A manual real-origin check may accompany it as labeled qualitative evidence.
  why: >
    The loopback corpus has no cookies; a deterministic fixture makes the cookie-safety claim variance-bound
    and re-runnable, matching the measure-first ethos (a manual check is never a gate).
  status: locked
  dependency_scope: local_only
  rejected_alternatives:
    - alternative: manual real-origin check labeled qualitative only
      reason: not deterministic; cannot gate the no-cross-user-leak requirement
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-35-asset05-fork
  kind: design_gate
  gates_subject: ASSET-05 (Service-Worker subresource interception vs in-place URL rewrite)
  evaluator: co-driver (discuss-phase-35, 2026-07-10)
  verdict: pass
  status: accepted
  method:
    - "pre-registered likely outcome (REQUIREMENTS ASSET-05 / red-team F8) = REJECT for v6.1; confirmed at discuss-phase"
    - "a control-plane-origin Service Worker is a persistent origin-wide interceptor of /ws, /browser, /static, and every session's /proxy that outlives the session -> widens the client attack surface = deferred INV-10 territory"
    - "chosen: optimize the in-place server-side URL rewrite; /proxy egress stays SSRF/scheme/MIME/size-bounded"
  evidence_refs:
    - "REQUIREMENTS.md ASSET-05 + G-v6.1-roadmap-redteam F8 (pre-registered REJECT)"
    - "34-CONTEXT.md deferred-note — ASSET-05 fork routed to discuss-phase 35"
```

---

*Phase: 35-asset-proxy-speed*
*Context gathered: 2026-07-10*
