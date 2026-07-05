# Phase 8: Performance Instrumentation & Baseline - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md - this log preserves the alternatives considered.

**Date:** 2026-07-05
**Phase:** 08-performance-instrumentation-baseline
**Areas discussed:** Metrics surface, Fixed workload, Client-side measurement, CPU budget target

---

## Metrics Surface (PERF-01)

| Option        | Description                                                                                  | Selected |
| ------------- | -------------------------------------------------------------------------------------------- | -------- |
| Both          | Config-toggled JSON metrics endpoint (runner scrapes) + per-session summary log on session end | ✓        |
| Endpoint only | GET /debug/metrics JSON snapshot per session; no extra logging                                |          |
| Logs only     | Structured slog records (reuse SPEC §16 Event()); runner parses logs                          |          |

**User's choice:** Both
**Notes:** Endpoint is the automated workload runner's pull target; the session-end log line is the durable record.

---

## Fixed Workload (PERF-03/05)

| Option                  | Description                                                                                            | Selected |
| ----------------------- | ----------------------------------------------------------------------------------------------------- | -------- |
| Local deterministic page | Hermetic scripted-animation page served locally (no external network) → reproducible <10% variance + committed JPEG corpus; netem layered for bandwidth. Real-site documented as secondary. | ✓        |
| Scripted real site      | Recorded interaction against the default start URL (BBC); realistic but network-variable/non-deterministic |          |
| Hybrid                  | Local page for CPU/latency + separate documented real-site run for netem bandwidth                     |          |

**User's choice:** Local deterministic page
**Notes:** Hermetic local page anchors the reproducible committed baseline + corpus; real-site is a documented secondary scenario for realistic-content bandwidth under netem.

---

## Client-Side Measurement (PERF-03/04)

| Option                | Description                                                                                                   | Selected |
| --------------------- | ------------------------------------------------------------------------------------------------------------ | -------- |
| Headless Chromium (Rod) | Drive a real client via Rod (existing dep); read client.js rAF-latency + decode-timing hooks. Pair with a Go WS client for server-side metrics. Scriptable/repeatable. | ✓        |
| Manual browser capture | Run the client in a real browser; export rAF/decode numbers by hand. Least code, not repeatable/CI-able.      |          |
| Go client only        | Simplest, but cannot measure browser decode CPU or true glass-to-glass → would leave PERF-03 client-decode-CPU unmet. |          |

**User's choice:** Headless Chromium (Rod)
**Notes:** Rod is already a dependency (no new dep). Client decode CPU + glass-to-glass need a real browser; the Go WS client covers server-side CPU/bandwidth/FPS/drop.

---

## CPU Budget Target (PERF-05)

| Option      | Description                                                                                             | Selected |
| ----------- | ------------------------------------------------------------------------------------------------------ | -------- |
| 4 sessions  | Conservative POC target on the 16-core box; generous per-session headroom for JPEG→VP8 → comfortable 'go' likely | ✓        |
| 8 sessions  | Moderate ambition; tighter per-session CPU-ms/frame ceiling — more demanding gate                       |          |
| 2 sessions  | Minimal; maximal headroom, easiest gate, least ambitious                                                |          |

**User's choice:** 4 sessions
**Notes:** Target concurrent-WebRTC-session count = 4; the per-session CPU-ms/frame ceiling is derived from this + a CPU-utilization headroom. Recorded as decision D8-cpu-budget-concurrency; the achievability of the transcode within headroom is assumption A8-1 (expires at Phase 11).

## the agent's Discretion

- New `internal/metrics` package (08-01).
- Exact metrics endpoint path + JSON schema.
- Warm-up trim window + percentile algorithm (in the CPU-ms/frame helper).
- Baseline JSON schema + repo location under `perf/`.
- CPU-utilization headroom fraction used to derive the ms/frame ceiling.

## Deferred Ideas

- Adaptive bitrate / dynamic quality-FPS (out of scope this milestone).
- Actual binary transport / codec tuning / WebRTC transcode (later phases).
- Prometheus/OpenTelemetry export (over-engineered for a localhost POC).
