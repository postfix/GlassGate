---
author: architect
responsible: architect
artifact_kind: summary
phase: 34
milestone: v6.1
status: complete
emitted_at: 2026-07-10T20:25:00.000Z
requirements: [MEAS-03]
parent_artifacts:
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-PLAN.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md
---

# Phase 34 — SUMMARY (DOM-Transport UX/Perf Baseline & Gate)

**MEASURE-ONLY.** Extended `perf/domgate` (not rebuilt) + a new local article fixture + gated `/proxy`
waterfall counters, then ran the harness serially and committed a loopback-valid baseline. No producer/proxy/
pixel behavior changed. All work UNCOMMITTED (co-driver drives commits).

## Waves executed
- **Wave 1 (parallel):** 34-01 article fixture + 5 proxied assets; 34-02 gated `/proxy` waterfall counters + test.
- **Wave 2:** 34-03 harness surfacing (first-paint instants, waterfall fields, N-trial p50/p95 variance,
  reconnect + clipboard-before probes, bbc arm, summary).
- **Wave 3 (architect):** integration + serial Chromium run (`-trials 5`) → `34-results/` + `34-BASELINE.md`.
- **Mid-flight fix (architect):** the reconnect probe inherited `harnessConfig`'s `DisconnectGrace=0`, which
  tears the session down synchronously on the reload's WS drop (`websocket.go` legacy branch) → false
  `fail/blank`. Fixed: `measureReconnect` now runs its rig at the production-default 30s grace
  (`startRigGrace`). Steady-state probes keep grace=0 (no browser accumulation). Re-ran → reconnect PASS.

## key-files
**created**
- `perf/domgate/corpus/article.html` — realistic HYBRID article (33 `<p>`, 11 headings, inline `<style>`,
  fixture shim), 6 `%ASSET_BASE%` subresources (1 css + 5 png).
- `perf/domgate/corpus/assets/{style.css,a..e.png}` — 1×1 PNGs → 5 distinct `/proxy` URLs.
- `internal/server/proxy_metrics.go` — per-sid `proxyStats` registry (atomic counters), `ProxyStatsFor` /
  `RegisterProxyStats`, `markURL` redundant-detection. Measurement-only, active only under `Metrics.Enabled`.
- `internal/server/proxy_metrics_test.go` — gated-path + prod-off (`ProxyStatsFor==nil`) assertions, nil-Page
  fake session.
- `.planning/phases/34-.../34-BASELINE.md` + `34-results/` (domgate-results.json, domgate-summary.txt, 5 PNGs).

**modified**
- `perf/domgate/fixtures.go` — `%ASSET_BASE%` → `http://<r.Host>` substitution for `article.html` only;
  signatures unchanged.
- `internal/server/proxy.go` — instrumentation inside `handleProxyAsset`, ALL gated on `s.cfg.Metrics.Enabled`
  (prod byte-identical); egress bounds unmoved.
- `perf/domgate/{report.go,measure.go,measure_extra.go,main.go}` — report structs, first-paint/waterfall
  capture, N-trial aggregation, `measureReconnect`/`measureClipboardAbsent`, `-trials`/`-bbc` flags,
  `startRigGrace`, extended `summary()`.

## must_haves — evidence

**Truths (constraints):**
- ✅ **`/proxy` prod byte-identical** — all new counters/httptrace/BytesRelayed inside `if s.cfg.Metrics.Enabled`;
  `ps` nil on the prod path. Independent code-review verdict "correct" (diffed HEAD's `handleProxyAsset`);
  `TestProxyMetricsDisabledLeavesNoStats` PASS (`ProxyStatsFor==nil` when metrics off). Egress bounds
  (scheme allow-list, `HostIsBlocked`, MIME allow-list, `proxyMaxBytes`/timeout) present + unmoved
  (`TestProxyAsset*` all PASS).
- ✅ **No pixel-path change (ADDITIVE-ONLY / INV-11)** — pixel smoke `TestCaps*`/`TestSink*` PASS; counters are
  dom-`/proxy`-only + metrics-gated.
- ✅ **Both build legs** — `go build ./...` and `CGO_ENABLED=0 go build ./...` exit 0. No new cgo.
- ✅ **Test conventions** — `go test -race -p 1 ./internal/config ./internal/server -run 'TestProxy|TestProxyMetrics|TestCaps|TestTransport|TestSink'` PASS; all Chromium serialized in Wave 3; 0 `domgate` strays after (`pgrep` clean).
- ✅ **Measure-only** — no DOM producer/snapshot/mutation/rrweb behavior change; the only edits are gated
  instrumentation, a fixture, harness report fields, and the reconnect-probe grace override (harness-only).

**Goal-backward criteria:**
1. ✅ **Per-class capture** — first-paint (WS-connect + create-relative), snapshot bytes + wire-ratio,
   waterfall (count/bytes/redundant/reuse/TLS), steady bytes + CPU, reconnect outcome — all in `34-BASELINE.md`
   §1–4 for static-doc/dashboard/article/infinite-scroll/heavy-app. [MEAS-03/SC1]
2. ✅ **Deterministic p50/p95 + variance gate** — `initialSnapshotBytes`, `wireBytesProduced`,
   `proxyUpstreamFetches`, `proxyRedundantFetches`: `VarianceOK=true` every class × transport (exact
   cv=0%/Min==Max for the static-content + count signals; the dynamic classes' steady-byte signals vary ≤0.9%,
   inside the 10% gate). (Latency/CPU are non-deterministic and NOT gated; their CV is elevated by a concurrent
   host scan — disclosed.) [SC1]
3. ✅ **Live bbc/wikipedia labeled qualitative** (`-live` Note, excluded from Baseline/variance gate);
   clipboard-absent before recorded (`copyOut=false,pasteIn=false,structural`). [SC2]
4. ✅ **Optimization targets** — `34-BASELINE.md` §6: (1) snapshot bytes → LOAD/Phase-36 compression;
   (2) `/proxy` per-subresource overhead + server cache → ASSET/Phase-35 (connection-reuse shown already
   saturated → NOT the lever). `O-v6.1-baseline-gate` discharged (`G-34-baseline-gate`). [SC3/obligation]
5. ✅ **Realistic loopback fixture, ≥5 proxied subresources** — article: 5 `/proxy` upstream fetches
   (deterministic; the css is rrweb-inlined server-side). [D-34-1]
6. ✅ **Results on disk, commit-ready** — `34-results/` (json + summary + 5 mirror screenshots) +
   `34-BASELINE.md`. [O-v6.1-baseline-gate]

## Findings folded into the baseline (not gaps)
- **Connection reuse already saturated** — `/proxy`'s nil-`Transport` client shares `http.DefaultTransport`'s
  keep-alive pool (live: 57/59, 67/71 reused). Re-scopes Phase-35 away from pooling.
- **Reconnect-redundant = 0** — `Cache-Control: private, max-age=60` lets the client HTTP-cache absorb an
  immediate reload; the server-cache lever applies to cross-session / cache-cold / cookie'd assets (Phase-35
  re-baselines that signal).

## Residuals (non-blocking, tracked)
- **R34-1 (nit):** `RegisterProxyStats` is unused (mirrors `dom.RegisterStats` symmetry; harmless plumbing).
- **R34-2 (nit, measurement-accuracy):** `Requests`/`markURL` bump before the egress gate → a *rejected*-then-
  legit URL could be mis-scored redundant. Zero egress/security impact; zero impact on the hermetic corpus
  (no rejections). Flagged for Phase-35 awareness.
- **R34-3:** article's full waterfall (dials/reused/TLS) is not surfaced deterministically (only count +
  redundant are variance-bound; reuse/TLS come from the live arms per D-34-2a). Acceptable by decision.

*All work uncommitted. Self-Check: PASSED.*
