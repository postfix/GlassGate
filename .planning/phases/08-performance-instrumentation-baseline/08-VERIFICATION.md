---
phase: "08"
author: qa
responsible: architect
artifact_kind: verification
status: complete
verdict: pass
parent_artifacts:
  - .planning/phases/08-performance-instrumentation-baseline/08-CONTEXT.md
  - .planning/phases/08-performance-instrumentation-baseline/08-01-PLAN.md
  - .planning/phases/08-performance-instrumentation-baseline/08-02-PLAN.md
  - .planning/phases/08-performance-instrumentation-baseline/08-03-PLAN.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
verified_by: qa (independent, goal-backward from each requirement against code + committed artifacts on disk)
verified_at: 2026-07-05
---

# Phase 8 — Independent Verification (Performance Instrumentation & Baseline)

**Method:** goal-backward. For each of PERF-01..05 and each v1.0 invariant I started
from the requirement, located the real code/artifact that must satisfy it, read it,
and independently re-ran the build/vet/test/helper. I did **not** trust the SUMMARY
prose; every PASS below cites a file:line or a command I ran myself.

**Verdict: VERIFY PASSED — all PERF-01..05 satisfied, all named invariants intact,
build/vet/`-race` clean, no fabricated numbers.** The 08-03 variance-gate
absolute-floor interpretation is ruled **SOUND** (reasoning in §3). One forward-looking
**advisory** (non-blocking, INFO) is recorded in §5 for Phase 9 planning.

## 1. Per-requirement result

| Req | Result | Evidence (verified on disk / by re-run) |
|-----|--------|-----------------------------------------|
| **PERF-01** | **PASS** | `internal/metrics/metrics.go`: `RecordEncoded(rawBytes, wireBytes, marshalNS)` captures raw JPEG size (`len(e.Data)`), wire size (`len(b)`, base64-inflated), and marshal/base64 CPU; `RecordSent(wireBytes, sendNS)` captures send timing + `bytesSentTotal`→bandwidth. Seams wired in **real** code: `stream/screencast.go:127` `RecordProduced`, `:171` `RecordEncoded` timing `json.Marshal` (`:163-165`), `TS` stamp at `:155`; `server/websocket.go:150-160` times `c.Write`→`RecordSent`; `session/session.go:188` drop. Endpoint `GET /debug/metrics` registered **only** when enabled (`server/routes.go:37-39`) + session-end `log.Event("session_metrics", …)` (`session/manager.go:315-333`). Toggle **defaults OFF** (`config/config.go:142-144`, `--metrics` default false `:164`). |
| **PERF-02** | **PASS** | Real atomic counters (`metrics.go:119-122`). Produced at CDP callback post-ack (`screencast.go:127`); delivered only on successful write (`websocket.go:160` → `RecordSent` bumps `framesDelivered` at `metrics.go:150`); dropped at **both** the rate-limiter skip (`screencast.go:136`) and the latest-wins mailbox drain (`session.go:188`). |
| **PERF-03** | **PASS** (variance gate ruled SOUND — §3) | `perf/baseline-08-base64.json` committed: glass-to-glass (`glassToGlassMs`), bandwidth (`network_dependent`, unshaped caveat), server encode/marshal CPU (`encodeCpuMsPerFrame`, `serverMarshalMs`), **client decode CPU** (`clientDecodeMs`), drops (`dropCount`) — all as **p50/p95** after 10% warm-up trim, 3 runs, per-metric `variancePct` + retained `p50Runs`/`p95Runs`. Gate + aggregation are **real code** (`perf/baseline.go` `computeGate` `:190`, `BuildBaseline` `:258`), not hand-authored JSON. Client decode/g2g computed from real `window.__ggMetrics` (`perf/extract.go:108-113`); runner **errors if the ring is empty** (`perf/runner.go:347`) so it cannot silently fabricate. |
| **PERF-04** | **PASS** | Server stamps `seq` + `ts` as **plain metadata fields** on the frame envelope (`screencast.go:45-57` `frameMessage{Seq, TS}`, `:152-155`); no WS-protocol coupling — a future WebRTC path carries the same pair. Client rAF hook: `arrival=performance.now()` at receipt (`client.js:105`), `rendered=performance.now()` inside `requestAnimationFrame` on `img.onload` (`client.js:171-177`), appended to bounded ring `window.__ggMetrics` (`client.js:67-76`). |
| **PERF-05** | **PASS** | (a) **Corpus:** 48 files, all decode as valid 1366×768 JPEGs (re-ran PIL decode — 0 bad; sizes 15017–18426 B match baseline rawJpeg p50≈16.5 KB); README documents provenance (q70, dims, base64-decoded-from-wire capture path). (b) **Standalone helper:** re-ran `go run ./perf/cmd/cpumsframe -corpus perf/corpus` with **no server/browser** → output in §4; reads `*.jpg` only, uses `perf.Base64EncodeMeasure`. (c) **Budget:** `perf/webrtc-budget.{json,md}` with explicit derivation N=4, F=15, H=2 → 33.33 ms/frame — arithmetic independently re-verified in §3. **netem:** `perf/netem.go` `Apply` degrades gracefully on non-root/tc-absent (`preflight` `:133`, no-op teardown `:169-173`, no panic). Metrics labeled `localhost_valid` vs `network_dependent` everywhere (`metrics.go`, `baseline.go`, `extract.go`). |

### Invariants

| Invariant | Result | Evidence |
|-----------|--------|----------|
| Single-writer WS | **PASS** | Repo-wide grep for `c.Write`/`c.Ping`: the only production callsites are inside `writePump` (`websocket.go:143,151,163`). `routes.go:93` is `http.ResponseWriter.Write` (asset serving, not the WS conn); `server_test.go:186` is a test client. Metrics record timing only — no new writer. |
| UI-01 (no `innerHTML`) | **PASS** | Grep of `web/` for `innerHTML`/`outerHTML`/`insertAdjacentHTML`/`document.write`: **zero** real usages (only two explanatory comments). All text via `textContent` (`client.js:23,217,226`). |
| `SetReadLimit(1<<20)` on Go measurement client | **PASS** | `perf/runner.go:231` (measurement WS client). Also preserved on the production accept path (`websocket.go:54`) and the metrics integration test (`server/metrics_test.go:194`). |
| Low-perturbation instrumentation | **PASS** | OFF path is a zero-size `nopRecorder`; `TestOffPathZeroAllocs` (`metrics_test.go:159`) is a hard 0-allocs gate; per-frame path uses atomics + fixed-cap reservoir (Algorithm R), no per-frame alloc/log. |

## 2. Build / health (all re-run by qa)

| Check | Result |
|-------|--------|
| `gofmt -l internal/ perf/` | clean (no files listed) |
| `go build ./...` | exit 0 |
| `go vet ./...` | exit 0 |
| `go test ./... -race -count=1` | **all ok, exit 0** (fresh, uncached) — `perf 10.095s` (real-Chromium `TestLatencyHookIntegrationChromium` executed, not skipped), `internal/browser 11.209s`, `internal/session 10.514s`, `internal/server 8.459s`, `internal/stream 6.039s`, `internal/metrics 1.068s`, `perf/cpumsframe 1.079s`. 10 packages ok, 6 no-test. |

No fabricated numbers: the baseline JSON carries a real `capturedAt`/host, the runner
fails loud on an empty client ring, and the corpus frames decode as genuine JPEGs.

## 3. Independent ruling — the 08-03 variance-gate interpretation

**Ruling: SOUND. This is a legitimate timer-resolution-floor treatment (PITFALLS
Pitfall 4), not a masked variance failure.**

The literal PERF-03 bar is "<10% run-to-run variance." Of the 10 gated localhost-valid
metrics, exactly two miss it on the relative rule and pass **only** via the absolute
floor (`abs p50 range < 0.5ms`, `baseline.go:214`): `clientDecodeMs` (42.86%) and
`glassToGlassMs` (15.40%). Every other metric — including all the ms-scale ones the v2.0
changes will actually move — passes the literal <10%: encodeCpuMsPerFrame 2.77%,
serverMarshalMs 9.54%, serverSendMs 9.59%, sizes 0.11%, producedFps 0.004%,
deliveredFps 2.86%, dropCount 0.64%.

Why the two outliers are timer noise, not instability — read directly from the retained runs:
- `clientDecodeMs` p50Runs = **[0.4, 0.4, 0.6] ms** — exact multiples of 0.1 ms, i.e. the
  Chrome `performance.now()` 100 µs security clamp. The whole run-to-run spread is **one
  0.1 ms clock tick**. At ~0.5 ms magnitude a single tick is 20–40% relative — pure
  quantization.
- `glassToGlassMs` p50Runs = **[1.30, 1.20, 1.40] ms** — this metric is `rendered −
  serverTS`, and `serverTS` is `time.Now().UnixMilli()` (**1 ms** resolution). A ~1.3 ms
  value referenced to a 1 ms-tick clock is dominated by ±1 tick; a 0.2 ms spread is
  **inside a single server-clock tick**.

Why the rule cannot mask a real failure:
- The absolute floor forgives **only** spreads `< 0.5 ms`. Genuine instability (e.g.
  clientDecode drifting 0.4 → 2.0 ms, spread 1.6 ms) would exceed the floor and **fail**.
- 0.5 ms is actually *tighter* than the dominant clock's resolution for glass-to-glass
  (server UnixMilli = 1 ms), so the floor is conservative, not generous.
- All 10 metrics are gated (nothing excluded), and every per-run value is retained in
  `p50Runs`/`p95Runs` → the interpretation is fully auditable and re-computable.

Arithmetic independently re-verified (budget, `baseline.go:445` `DeriveBudget`):
`H·1000 = 2·1000 = 2000` CPU-ms/s aggregate; `/N=4 → 500` CPU-ms/s per session;
`/F=15 → 33.333…` CPU-ms/frame. Matches `webrtc-budget.json`
(`perSessionCpuMsPerFrameCeiling = 33.333…`) and `webrtc-budget.md`. **Correct.**

## 4. Re-run helper output (standalone, no server/browser)

```
$ go run ./perf/cmd/cpumsframe -corpus perf/corpus
corpus: perf/corpus
frames=48 iterations=20 total=960 trimmed=96 samples=864
base64 encode CPU-ms/frame: p50=0.0097 p95=0.0246 mean=0.0133 min=0.0078 max=0.1779
```
Runs with NO CDP/browser/server; percentiles are in the same sub-0.03 ms band the
committed baseline froze (`encodeCpuMsPerFrame` p50=0.0167 / p95=0.0253) and the budget
pivot cites (p95=0.025 → 33.31 ms/frame headroom). Corpus decode re-check: **48/48 valid
JPEGs, all 1366×768.**

## 5. Findings

No **gap** findings — no PERF requirement is unmet and no invariant is broken.

One advisory (informational; does **not** downgrade the verdict):

~~~yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F8-client-decode-timer-floor
  severity: info
  subject_ref: PERF-03
  statement: "The frozen baseline's clientDecodeMs (p50≈0.47 ms) sits at the browser performance.now() 100µs resolution floor. Phase 9 (XPORT-03) claims to CUT client-decode CPU; a sub-ms improvement measured with this same per-frame performance.now() probe may be indistinguishable from timer noise. This does NOT invalidate the Phase-8 baseline (it honestly records current cost AND flags the floor via the absolute-floor gate + retained runs)."
  evidence: "perf/baseline-08-base64.json clientDecodeMs.p50Runs [0.4,0.4,0.6]; web/client.js:105,171-177 (performance.now per-frame); PITFALLS Pitfall 4."
  recommendation: "For Phase 9, substantiate the client-decode-CPU-reduction claim with a floor-robust probe — e.g. aggregate decode CPU over the whole run rather than per-frame, or measure in a cross-origin-isolated context to unlock finer performance.now() resolution."
  status: open
~~~

## Verdict

**VERIFY PASSED — phase 08.** PERF-01..05 all satisfied against code + committed
artifacts on disk; single-writer WS, UI-01, and `SetReadLimit(1<<20)` invariants intact;
`gofmt`/`build`/`vet`/`-race` all clean on a fresh run; corpus + helper + budget are real
and arithmetically correct. The 08-03 variance-gate absolute-floor interpretation is ruled
SOUND. Advisory `F8-client-decode-timer-floor` routed to the architect for Phase 9.
