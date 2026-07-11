---
author: architect
responsible: architect
emitted_at: 2026-07-10T19:10:00.000Z
phase: 34
plan: 34-PLAN
artifact_kind: plan
milestone: v6.1
status: active
parent_artifacts:
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-CONTEXT.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-CONTEXT.md
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-VERIFICATION.md
requirements: [MEAS-03]
---

# Phase 34 — PLAN (DOM-Transport UX/Perf Baseline & Gate)

**MEASURE-ONLY.** Extend the existing `perf/domgate` harness (do NOT rebuild it) to capture + produce a
committed **loopback-valid** baseline of the DOM-over-WS experience per GO/HYBRID class, so Phases 35/36 score
their wins baseline→after. Discharges `O-v6.1-baseline-gate`. No producer/proxy/pixel *behavior* change — the
only source edits are near-zero-cost measurement instrumentation, a new local fixture, and harness report
fields. Branch `anvil/phase-31-dom-transport-feasibility-gate`; ADDITIVE-ONLY.

Three build slices — **Wave 1** parallel (disjoint files): 34-01 (fixture) ∥ 34-02 (`/proxy` counters);
**Wave 2** 34-03 (harness surfacing + probes + variance) depends on 34-02's exported symbol. **Wave 3** the
architect runs the harness serially + authors the baseline. **OOM rule (carried):** Wave-1/2 agents run
`go build` both legs + `go vet` + NON-browser unit tests ONLY; every `requireChromium` / `domgate` run is
serialized by the architect in Wave 3 (kill Chromium after; verify `pgrep -fc chromium` == 0).

## Grounded anchors (verified against HEAD this session)

- `internal/server/proxy.go:76` `handleProxyAsset` — captures `sess, ok := s.mgr.Get(sid)` (`:78`); builds a
  **fresh** `client := &http.Client{Timeout: proxyFetchTimeout}` **per request** (`:153`) → zero connection
  reuse at baseline; egress bounds = scheme allow-list (`:99`) + `HostIsBlocked` (`:108`) + MIME allow-list
  (`:165`) + `proxyMaxBytes`/`io.LimitReader` (`:180`). No counters today.
- `internal/config/config.go:212` `MetricsConfig{Enabled bool}` — prod default **false** (`:345`); the harness
  sets `cfg.Metrics.Enabled = true` (`perf/domgate/measure.go:33`). This is the gate that keeps prod `/proxy`
  byte-identical.
- `internal/dom/dom.go:323` `statsRegistry sync.Map` + `:329 StatsFor(sid)` + `:326 RegisterStats` + `:92 type
  Stats{SnapshotBytes,MutationBytes,…}` — the per-sid registry pattern to MIRROR for the proxy counters.
  `:355 rewriteAssetURLs` rewrites **absolute** `http(s)` URLs only (`:356 bytes.Contains(ev,"http")`) → the
  article fixture's subresources MUST be absolute to flow through `/proxy`.
- `perf/domgate/report.go:23 ClassResult` — ALREADY has `FirstPaintMs` (`:31`, tab-open→render),
  `InitialSnapshotBytes` (`:30`), `WireBytesProduced/Delivered` (`:47`).
- `perf/domgate/measure_extra.go:16 measureClass` — `tOpen := time.Now()` (`:29`, AFTER `mgr.Create()` `:24`);
  `res.FirstPaintMs = time.Since(tOpen)` (`:40`); reads `dom.StatsFor(sess.ID)` byte deltas (`:54/68`).
- `perf/domgate/measure.go:122 domStats{ConnectAtMs,FirstSnapshotAtMs,RebuiltAtMs,…}`; `:135 readDomStats`.
- `web/dom-client.js:26 stats{connectAtMs,firstSnapshotAtMs,rebuiltAtMs,…}` (`connectAtMs` = `performance.now`
  at `start()`; `firstSnapshotAtMs` set on first snapshot `:263`); `:38 window.__ggDomStats`. Mirror is
  overlay-covered + `inert` + capture-phase-suppressed (`:157-163`) → native selection/clipboard blocked
  (the CLIP "before").
- `perf/domgate/fixtures.go:17 startFixtureServer` (http.FileServer over the corpus dir; sets Content-Type by
  extension; `:26 url`). `perf/domgate/main.go:93 classes` list; `:160` live-Wikipedia arm.

---

## Plan 34-01 — Realistic article-class corpus fixture + proxied assets (D-34-1) — Wave 1

**Files:** new `perf/domgate/corpus/article.html`, new `perf/domgate/corpus/assets/{style.css,a.png..e.png}`,
`perf/domgate/fixtures.go`. **No browser test** (fixture-serve correctness is verified in the Wave-3 run).

<task>
<action>
(A) Create `perf/domgate/corpus/article.html`: a realistic Wikipedia-shaped HYBRID article — a `<header>`/nav
bar, a long `<article>` body with ≥30 `<p>` paragraphs interleaved with ≥8 `<h2>`/`<h3>` headings, a `<ul>`,
a `<table>`, and a sidebar — plus a large inline `<style>` block (realistic article CSS heaviness), a
`window.__fixtureReady=true` + `window.__fixtureMutations` shim matching the other corpus pages (grep
`static-doc.html` for the exact shim), and **≥5 absolute-URL subresources so the /proxy waterfall is
non-trivial**: reference each asset as `%ASSET_BASE%/assets/<name>` — e.g.
`<link rel="stylesheet" href="%ASSET_BASE%/assets/style.css">` and five `<img src="%ASSET_BASE%/assets/a.png">`
… `e.png`. `%ASSET_BASE%` is a literal placeholder the fixture server substitutes with its own absolute
loopback base at request time (step C) so the URLs are ABSOLUTE (required — `rewriteAssetURLs` only rewrites
absolute http(s) URLs, dom.go:355) and route through `/proxy`.
(B) Create the referenced assets under `perf/domgate/corpus/assets/`: `style.css` (a few trivial rules, e.g.
`img{max-width:100%} h2{color:#036}`); `a.png`..`e.png` — write each as the canonical 1×1 transparent PNG by
decoding this base64 to bytes:
`iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAAC0lEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==`
(five identical files is fine — distinct filenames give five distinct proxied URLs, which is what the waterfall
counts).
(C) In `perf/domgate/fixtures.go`, wrap the `http.FileServer` handler so a request for `article.html` (only)
reads the file and replaces every `%ASSET_BASE%` with `"http://" + r.Host` before writing it (Content-Type
`text/html`); all other paths fall through to the existing `http.FileServer`. `r.Host` is the ephemeral
loopback authority, so the substituted asset URLs are absolute loopback URLs the DOM producer rewrites to
`/proxy?u=<abs>` and the proxy re-fetches from this same fixture server (loopback, `AllowPrivateTargets=true`).
Keep the existing `startFixtureServer`/`url` signatures unchanged (only the handler wrapping changes).
</action>
<read_first>perf/domgate/corpus/static-doc.html; perf/domgate/corpus/heavy-app.html; perf/domgate/fixtures.go; internal/dom/dom.go:347-400 (rewriteAssetURLs); internal/server/proxy.go:37-59 (mediaTypeAllowed / allow-list)</read_first>
<acceptance_criteria>
- `perf/domgate/corpus/article.html` exists; `grep -c '%ASSET_BASE%/assets/' article.html` ≥ 6 (1 css + 5 img); contains `window.__fixtureReady` and an inline `<style>`; ≥30 `<p>` and ≥8 `<h2`/`<h3` (grep counts).
- `perf/domgate/corpus/assets/` contains `style.css` + `a.png`..`e.png`; each PNG begins with the bytes `\x89PNG` (`file assets/a.png` reports "PNG image data, 1 x 1").
- `perf/domgate/fixtures.go` substitutes `%ASSET_BASE%` with `"http://" + r.Host` for `article.html` only; other paths still served by `http.FileServer`; `startFixtureServer(dir) (*fixtureServer, error)` + `(f *fixtureServer) url(string) string` signatures unchanged (grep-confirm).
- `go build ./... && CGO_ENABLED=0 go build ./...` exit 0; `go vet ./perf/domgate` clean.
</acceptance_criteria>
</task>

---

## Plan 34-02 — Server-side `/proxy` waterfall counters (D-34-2) — Wave 1

**Files:** new `internal/server/proxy_metrics.go`, `internal/server/proxy.go` (gated instrumentation only),
new `internal/server/proxy_metrics_test.go`. **Non-browser unit test.**

<task>
<action>
(A) New `internal/server/proxy_metrics.go`: define
`type proxyStats struct { Requests, UpstreamFetches, RedundantFetches, ConnDials, ConnReused, TLSHandshakes,
BytesRelayed atomic.Uint64; mu sync.Mutex; seen map[string]bool }` and a package-level
`var proxyStatsRegistry sync.Map // map[string]*proxyStats`, mirroring `dom.statsRegistry`. Add:
`func RegisterProxyStats(sid string, s *proxyStats)`, `func ProxyStatsFor(sid string) *proxyStats` (nil if
none — harness plumbing), a lazy `func proxyStatsGetOrCreate(sid string) *proxyStats` (LoadOrStore), and a
method `func (p *proxyStats) markURL(u string) (redundant bool)` that locks `mu`, lazily makes `seen`, returns
true + does NOT re-insert if `u` already present (a redundant re-fetch of the same upstream URL), else inserts
and returns false. Export `ProxyStatsFor` + `RegisterProxyStats` (the harness in `perf/domgate` reads them via
`server.ProxyStatsFor`); everything else is unexported. Doc-comment the file: "measurement-only /proxy
subresource-waterfall counters (MEAS-03); active only under cfg.Metrics.Enabled; instrumentation adds no egress
behavior. TLS-handshake count is a real-connection dial/handshake count — on the loopback corpus it is 0 (http),
so it is a dial-count PROXY there and the honest TLS evidence is the qualitative bbc.com run."
(B) In `internal/server/proxy.go` `handleProxyAsset`, add instrumentation **gated on `s.cfg.Metrics.Enabled`**
so production (`Enabled=false`) is byte-for-byte unchanged:
  1. After `sess, ok` and the `u` parse succeed, when metrics on: `ps := proxyStatsGetOrCreate(sid);
     ps.Requests.Add(1); redundant := ps.markURL(target.String()); if redundant { ps.RedundantFetches.Add(1) }`.
  2. Attach an `httptrace.ClientTrace` to the request context BEFORE `client.Do` (only when metrics on):
     `GotConn: func(i httptrace.GotConnInfo){ if i.Reused { ps.ConnReused.Add(1) } else { ps.ConnDials.Add(1) } }`,
     `TLSHandshakeDone: func(tls.ConnectionState, error){ ps.TLSHandshakes.Add(1) }`. Wrap via
     `req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))`. `ps.UpstreamFetches.Add(1)` right
     before `client.Do`.
  3. Count relayed bytes from the existing `io.Copy` return: capture `n, err := io.Copy(w, io.LimitReader(...))`
     and, when metrics on, `ps.BytesRelayed.Add(uint64(n))`.
The scheme allow-list, `HostIsBlocked`, cookie attach, MIME allow-list, `proxyMaxBytes`, and `proxyFetchTimeout`
are UNCHANGED — do not move, reorder, or alter any of them. Add the `net/http/httptrace` + `crypto/tls` imports.
</action>
<read_first>internal/server/proxy.go:76-183 (whole handler); internal/dom/dom.go:322-346 (statsRegistry/StatsFor/RegisterStats pattern); internal/config/config.go:208-214 (MetricsConfig)</read_first>
<acceptance_criteria>
- `internal/server/proxy_metrics.go` defines `proxyStats`, `proxyStatsRegistry`, exported `ProxyStatsFor`/`RegisterProxyStats`, `proxyStatsGetOrCreate`, and `markURL` (redundant-detecting).
- `handleProxyAsset` guards ALL new counter/trace code behind `if s.cfg.Metrics.Enabled` — grep-confirm the httptrace + `ps.` increments are inside a `Metrics.Enabled` branch; the egress checks (`slices.Contains(allowed`, `HostIsBlocked`, `mediaTypeAllowed`, `io.LimitReader(resp.Body, proxyMaxBytes`) are present and unmoved.
- New `internal/server/proxy_metrics_test.go` (httptest upstream, `Metrics.Enabled=true`, `AllowPrivateTargets=true`): (a) two fetches of the SAME `u` → `Requests==2`, `RedundantFetches==1`, `UpstreamFetches==2`; (b) `ConnDials>=1` and `ConnReused` observed non-negative (fresh-client baseline → reuse 0 is acceptable and asserted `==0`); (c) `BytesRelayed>0` on an allowed image; (d) with `Metrics.Enabled=false` a fetch leaves `ProxyStatsFor(sid)==nil` (prod path untouched). Uses a nil-Page/fake session so the cookie step is skipped without panic.
- Existing `internal/server/proxy_test.go` still passes unchanged (egress behavior intact).
- `go build ./... && CGO_ENABLED=0 go build ./...` exit 0; `go vet ./internal/server` clean; `go test ./internal/server -run 'TestProxy|TestProxyMetrics'` passes (non-browser).
</acceptance_criteria>
</task>

---

## Plan 34-03 — Harness signal surfacing: first-paint, wire-ratio, waterfall, N-trial variance, reconnect + clipboard-before, bbc.com arm (D-34-2/3/4, MEAS-03 variance) — Wave 2 (depends_on 34-02)

**Files:** `perf/domgate/report.go`, `perf/domgate/measure.go`, `perf/domgate/measure_extra.go`,
`perf/domgate/main.go`. **No browser test here** (compile + vet; all runs are Wave 3).

<task>
<action>
(A) First-paint instants (D-34-3) — in `report.go` `ClassResult`, add:
`FirstPaintConnectMs float64` (WS-connect→first non-blank snapshot; the **headline** LOAD-03 metric),
`RebuildConnectMs float64` (WS-connect→rrweb reveal), `FirstPaintCreateMs float64` (session-create→first render,
server-render-inclusive). In `measure_extra.go` `measureClass`: add `tCreate := time.Now()` immediately BEFORE
`rig.mgr.Create()`; after render set `res.FirstPaintCreateMs = float64(time.Since(tCreate).Milliseconds())`;
for `transport=="dom"` read `ds := readDomStats(page)` and set `res.FirstPaintConnectMs = ds.FirstSnapshotAtMs -
ds.ConnectAtMs` and `res.RebuildConnectMs = ds.RebuiltAtMs - ds.ConnectAtMs` (guard: if `ConnectAtMs==0` leave 0
+ a Note). Keep the existing `FirstPaintMs` (tab-open→render) as-is.
(B) Subresource-waterfall fields (D-34-2) — in `ClassResult` add `ProxyRequests, ProxyUpstreamFetches,
ProxyRedundantFetches, ProxyConnDials, ProxyConnReused, ProxyTLSHandshakes, ProxyBytesRelayed uint64`. In
`measureClass` (dom only), snapshot `server.ProxyStatsFor(sess.ID)` at the SAME two instants the byte deltas are
read (before-warmup `p0` and end-of-window `p1`), and record the deltas into these fields (nil-safe: if
`ProxyStatsFor` is nil, leave 0 + a Note). Add the `internal/server` import.
(C) Wire-byte ratio — do NOT store a ratio field in `ClassResult` (dom & tile are separate entries); instead add
a helper in `report.go` `func (r *Report) wireByteRatios() map[string]float64` that pairs `Baseline` dom vs tile
entries per class and returns `domSteadyBytes / tileSteadyBytes` (and a separate snapshot-vs-tile ratio),
surfaced in `summary()` + the baseline doc.
(D) N-trial p50/p95 + variance (MEAS-03) — add a `-trials N` flag to `main.go` (default 5). Add
`type BaselineClass struct { Class string; Dom, Tile SignalStats }` and
`type SignalStats struct { FirstPaintConnectMs, ServerBrowserCPUMs, WireBytesProduced, InitialSnapshotBytes,
ProxyUpstreamFetches, ProxyRedundantFetches Percentile }` where
`type Percentile struct { P50, P95, Min, Max, CVPct float64; N int; VarianceOK bool }`
(`CVPct` = 100·stddev/mean; `VarianceOK` = `CVPct < 10` OR the signal is integer-exact across trials, i.e.
Min==Max). Add a small `func percentiles([]float64) Percentile` helper (reuse an existing percentile/sort helper
if `main.go`/`measure*.go` already has one — grep first). For the FIVE GO/HYBRID baseline classes only
(`baselineClasses = []string{"static-doc","dashboard","article","infinite-scroll","heavy-app"}`), run
`measureClass` N times per transport, aggregate the deterministic signals into `BaselineClass`, and append to a
new `Report.Baseline []BaselineClass`. Byte/count signals are exact-by-construction (Min==Max → VarianceOK
true); the latency/CPU signals carry the real CV. Keep the existing single-shot `Classes` sweep (full corpus
incl. canvas/video/storm/anti-instrument) UNCHANGED for context.
(E) Reconnect outcome (D-34-4) — add `func measureReconnect(chromium string, br *rod.Browser, url, transport
string) ReconnectResult` to `measure_extra.go`: start a rig+session+client, wait render, capture `snap0 :=
readDomStats(page).SnapshotsApplied` and `pr0 := server.ProxyStatsFor(sid)` redundant-fetch count, then
`page.MustReload()` (or re-`Navigate` to the same `/browser/{id}`) to drive the F-32-reconnect path, wait for
re-render (poll mirror non-blank / `SnapshotsApplied > snap0`, 30 s), and record
`ReconnectResult{Transport, Outcome ("pass"|"fail"), Blank bool, ReSnapshots uint64 (snap1-snap0),
ReconnectRedundantFetches uint64 (pr1-pr0 redundant), AddEventErrors uint64, Notes}`. `Outcome=="pass"` iff the
mirror re-rendered non-blank AND `AddEventErrors` did not spike AND `ReSnapshots>=1` (the F-32-reconnect fix).
(F) Clipboard-absent "before" (D-34-4) — add `func measureClipboardAbsent(chromium string, br *rod.Browser,
url string) ClipboardBeforeResult`: dom session; assert the structural "before": `caps.clipboard` is false in
dom/shared mode (read via the client), `window.__ggDomClient` exposes no copy/paste/writeText method, and a
best-effort copy gesture (Ctrl+C on the overlay) leaves the client clipboard unpopulated (wrap
`navigator.clipboard.readText()` in try/catch; if permission-blocked in headless, fall back to the structural
assertion and Note it). Record `ClipboardBeforeResult{CopyOutWorks:false, PasteInWorks:false, Method:"structural"
|"behavioral", Notes}` — the honest Phase-37 baseline.
(G) bbc.com qualitative arm — in `main.go`, alongside the existing `-wikipedia` live arm, add a `-bbc` bool
flag (default true) that runs `measureClass(...,"bbc-live","https://www.bbc.com","dom",...)`, appends it to
`report.Classes`, and takes an acceptance screenshot. Both live arms are recorded in `Classes` and must be
clearly LABELED network-dependent/qualitative (a `res.Notes` entry `"LIVE/qualitative: network-dependent, NOT
variance-bound"` for any class whose name ends `-live`); they are EXCLUDED from `Report.Baseline` and the
variance gate.
(H) Report structs + summary — add `Baseline []BaselineClass`, `Reconnects []ReconnectResult`,
`ClipboardBefore ClipboardBeforeResult` to `Report`; wire `measureReconnect` (dom + tile on `article.html`) +
`measureClipboardAbsent` (on `article.html`) into `main.go`; extend `report.go` `summary()` to print the
Baseline p50/p95 + CV%/VarianceOK per signal, the wire-byte ratios, the waterfall counts, the reconnect
outcomes, and the clipboard-before line.
</action>
<read_first>perf/domgate/report.go (whole); perf/domgate/measure.go:120-219 (domStats/readDomStats/waitClientRendered); perf/domgate/measure_extra.go:14-99 (measureClass); perf/domgate/main.go:31-229 (run flow + printClass + sortedKeys); internal/server/proxy_metrics.go (from 34-02)</read_first>
<acceptance_criteria>
- `ClassResult` has `FirstPaintConnectMs`, `RebuildConnectMs`, `FirstPaintCreateMs`, and the seven `Proxy*` fields; `measureClass` populates them (dom) nil-safe.
- `Report` has `Baseline []BaselineClass`, `Reconnects []ReconnectResult`, `ClipboardBefore`; `BaselineClass`/`SignalStats`/`Percentile` defined with `CVPct` + `VarianceOK`.
- `main.go` has `-trials` (default 5), `-bbc` (default true); runs the 5 `baselineClasses` × {dom,tile} × N trials into `Report.Baseline`; the full-corpus single-shot `Classes` sweep is unchanged; any `*-live` class carries the network-dependent Note and is excluded from Baseline.
- `measureReconnect` + `measureClipboardAbsent` exist with the fields above; wired into `main.go`; `ReconnectResult.Outcome` and `ClipboardBeforeResult.CopyOutWorks/PasteInWorks` are set.
- `report.go summary()` prints Baseline p50/p95 + CVPct + VarianceOK, wire-byte ratios, waterfall counts, reconnect outcome, clipboard-before.
- `go build ./... && CGO_ENABLED=0 go build ./...` exit 0; `go vet ./perf/domgate` clean. (No `go run` here — Wave 3.)
</acceptance_criteria>
</task>

---

## Wave 3 — Architect integration, serial run, committed baseline (MEAS-03, O-v6.1-baseline-gate)

The architect owns ALL Chromium runs (OOM rule). Steps:

1. **Both build legs green + hygiene:** `go build ./... && CGO_ENABLED=0 go build ./...`; `gofmt -l` clean on
   touched files; `go vet ./internal/server ./perf/domgate` clean.
2. **Non-browser tests:** `go test -race -p 1 ./internal/server ./internal/config` (proxy egress + counters +
   config) — must pass, proving the `/proxy` egress behavior is intact (INV-11 preserve subset).
3. **ADDITIVE-ONLY pixel smoke:** `go test -race -p 1 ./internal/server -run 'TestCaps|TestTransport|TestSink'`
   green (pixel-path unregressed; the counters are dom-`/proxy`-only + metrics-gated).
4. **Serial harness run** (kill Chromium after; `pgrep -fc chromium` must return 0):
   `go run ./perf/domgate -out .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-results -trials 5`
   → produces `34-results/domgate-results.json` + `domgate-summary.txt` + mirror screenshots. Confirm the
   `article` class shows `ProxyUpstreamFetches>=5`, `ProxyConnReused==0` (baseline), `ProxyTLSHandshakes==0`
   (loopback), `FirstPaintConnectMs>0`, and every Baseline deterministic byte/count signal `VarianceOK==true`.
   The bbc.com arm is captured + labeled network-dependent/qualitative.
5. **Author `34-BASELINE.md`:** the committed baseline table (per GO/HYBRID class: FirstPaintConnectMs p50/p95,
   InitialSnapshotBytes + wire-byte ratio vs tile, waterfall count/bytes/redundant/reuse/TLS, steady bytes +
   ServerBrowserCPUMs p50/p95, reconnect outcome + reconnect-redundant-fetch count); the clipboard-absent
   before (CopyOutWorks=false / PasteInWorks=false); the labeled bbc.com qualitative note; and the **RECORDED
   OPTIMIZATION TARGETS** for the two biggest deterministic levers — (i) `article` reconnect-redundant-fetch
   count → **ASSET (Phase 35)** target: cache eliminates it (target ≈0 on warm cache); (ii) `article`
   FirstPaintConnectMs p50 → **LOAD (Phase 36)** target: X% reduction via payload compression + progressive
   reveal. Emit an `evidence` record (kind benchmark) + a `gate_result`/note discharging `O-v6.1-baseline-gate`.
6. **Author `34-SUMMARY.md`** (per-criterion evidence vs the must_haves below) + **`34-VERIFICATION.md`**
   (architect verdict; offer an independent qa re-run). Update ROADMAP (Phase 34 → done) + STATE.
7. **Leave everything UNCOMMITTED** — the co-driver drives commits (project convention). `perf/domgate`
   binary + `log/`/`rod*` strays are never committed.

---

## must_haves (goal-backward verification)

**Truths (non-negotiable constraints — verify, don't reason past):**
- `/proxy` egress behavior is byte-identical to HEAD when `Metrics.Enabled=false` (prod default); all new
  counters/trace are inside the `Metrics.Enabled` branch. Scheme allow-list + `HostIsBlocked` + MIME allow-list
  + `proxyMaxBytes`/timeout are unmoved and unaltered (ASSET-02 / INV-11 preserve).
- NO pixel-path (`ws-binary`/`tile`/WebRTC/`ws-base64`) or `FrameEnvelope`/`writePump` behavior change; the
  pixel smoke (step 3) is green (ADDITIVE-ONLY / INV-11).
- Both build legs compile: `go build ./...` AND `CGO_ENABLED=0 go build ./...`. No new cgo.
- `go test -race -p 1` conventions honored; browser work serialized; `pgrep -fc chromium == 0` after runs.
- Measure-ONLY: no DOM producer / snapshot / mutation / rrweb behavior change; this phase adds no optimization.

**Goal-backward criteria (what must be TRUE for the phase goal):**
1. `perf/domgate` captures, per GO/HYBRID class (static-doc, dashboard, **article** [new], infinite-scroll,
   heavy-app): glass-to-first-paint (WS-connect headline + create-relative), initial-snapshot bytes + wire-byte
   ratio, subresource waterfall (count/bytes/redundant-fetch/connection-reuse/TLS-handshake), steady bytes +
   server CPU, and reconnect re-render outcome. [MEAS-03 / SC1]
2. The deterministic signals are reported p50/p95 with a variance gate: byte/count signals exact
   (Min==Max→VarianceOK), latency/CPU CV<10% warmed. [SC1]
3. A live `bbc.com` run is captured SEPARATELY and LABELED network-dependent/qualitative (excluded from the
   Baseline/variance gate); the clipboard-absent state (CopyOutWorks=false, PasteInWorks=false) is recorded as
   the Phase-37 "before". [SC2]
4. `34-BASELINE.md` records optimization targets for the two biggest deterministic levers
   (reconnect-redundant-fetch → ASSET/Phase 35; FirstPaintConnectMs → LOAD/Phase 36); `O-v6.1-baseline-gate`
   discharged. [SC3 / obligation]
5. The article fixture is realistic + deterministic + loopback-served with ≥5 subresources routed through
   `/proxy` (so the waterfall is non-trivial). [D-34-1]
6. Results (`34-results/` + `34-BASELINE.md`) are produced on disk, ready for the co-driver to commit
   ("committed baseline" per MEAS-03; commit is the co-driver's action). [O-v6.1-baseline-gate]

## Records

```yaml
handoff:
  record_author: architect
  accountable_owner: architect
  id: H34-1
  from: architect
  to: engineer
  artifact: .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-PLAN.md
  intent: >
    Execute the MEASURE-ONLY DOM-transport UX/perf baseline (MEAS-03): 34-01 article fixture, 34-02 gated
    /proxy waterfall counters, 34-03 harness surfacing + N-trial variance + reconnect/clipboard probes;
    architect runs the harness serially (Wave 3) and authors 34-BASELINE.md.
  status: sent
  required_reads:
    - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-CONTEXT.md
    - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-PLAN.md
  key_decisions:
    - D-34-1 realistic local article.html fixture (deterministic, ≥5 proxied subresources)
    - D-34-2 server-side /proxy waterfall counters, gated on Metrics.Enabled (prod byte-identical)
    - D-34-3 record both first-paint instants (headline = WS-connect→first non-blank)
    - D-34-4 reconnect pass/fail + re-snapshot count; clipboard-before = failed copy/paste assertion
```

```yaml
obligation:
  record_author: architect
  accountable_owner: architect
  id: O-v6.1-baseline-gate
  subject_ref: .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-PLAN.md
  statement: >
    A committed, loopback-valid DOM-transport UX/perf baseline (MEAS-03) MUST exist before the ASSET (35) and
    LOAD (36) speed phases so their wins are scored baseline->after. This PLAN is the discharging work; the
    obligation closes when 34-BASELINE.md + 34-results/ are produced and the co-driver commits them.
  owner: architect
  created_by: architect
  kind: verification
  severity: high
  authority_basis: REQUIREMENTS.md O-v6.1-baseline-gate (open) + ROADMAP O-v6.1-baseline-gate ordering
  status: open
```
