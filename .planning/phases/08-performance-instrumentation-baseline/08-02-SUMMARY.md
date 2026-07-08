---
phase: "08"
plan: "02"
author: engineer
responsible: architect
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/08-performance-instrumentation-baseline/08-02-PLAN.md
subsystem: streaming/metrics
tags: [PERF-01, PERF-02, PERF-03, PERF-04, PERF-05, metrics, baseline]
completed: 2026-07-05
---

# Phase 8 Plan 02 — SUMMARY (latency hook + frame ts + netem + labeling)

**Commit:** `eb5e7d5`. **Verdict:** EXECUTE COMPLETE (architect-verified on disk).

## What was built (PERF-04, netem+labeling half of PERF-05)
- **Server (`internal/stream/screencast.go`):** added `TS int64 \`json:"ts"\`` to
  `frameMessage`, stamped `time.Now().UnixMilli()` at frame build (plain,
  transport-agnostic metadata field; `seq` reused). 08-01 marshal-timing preserved.
- **Client (`web/client.js`):** passive latency hook — `arrival = performance.now()`
  at message receipt; `drawFrame` draws inside `requestAnimationFrame`, records
  `rendered = performance.now()` there; appends `{seq, serverTS, arrival, rendered}`
  to a bounded ring `window.__ggMetrics` (cap 2000, drop-oldest). No new WS message;
  stale-seq drop + canvas resize + **UI-01 (textContent only, no innerHTML)** preserved.
- **`perf/netem.go`:** `Profile{Delay,Loss,Rate}` + `Apply` (loopback
  `tc qdisc … netem`, deferred teardown) with **graceful degradation** on
  tc-absent/non-root (`Applied:false`, reason, `ManualCommands`, no panic).
- **`perf/extract.go`:** `ParseGGMetrics` + `ComputeClientLatency` (decode-proxy +
  glass-to-glass p50/p95, warm-up trim, clock-offset); `HarnessReport` schema
  groups localhost_valid vs network_dependent (+ netem profile).

## Evidence
- `gofmt`/build/vet clean; `go test ./... -race` passes (perf incl. netem
  graceful-degradation test **passes** in this non-root env; extract percentile math).
- Frame JSON carries `seq`+`ts`: `{"type":"frame","seq":42,"ts":1783284248909,…}`.
- Real-Chromium integration: 79 `__ggMetrics` entries, monotonic seq 1..79,
  computed client decode p50=0.500ms / p95=0.600ms.
- netem this env: `{Applied:false, Reason:"not root", ManualCommands:[…]}` (documented, not failed).
- No new WS writer; UI-01 preserved (no innerHTML introduced).

## Deviations
- Added `Profile.UnmarshalJSON` to fix a real ms/ns round-trip bug (in-scope).
- Added `internal/stream/frame_ts_test.go` (browser-free deterministic seq+ts evidence).

*Phase: 08-performance-instrumentation-baseline*
