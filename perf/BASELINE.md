# GlassGate Phase-8 baseline — base64-jpeg-over-ws

Frozen baseline of the CURRENT base64-JPEG-over-WebSocket render path. Every
v2.0 change is measured against this. Machine-diffable source of truth:
`perf/baseline-08-base64.json`.

- **Captured:** 2026-07-05T21:18:27Z
- **Host:** AMD Ryzen 9 7950X3D 16-Core Processor, linux/amd64, 32 logical CPUs
- **Workload:** `perf/workload/animation.html` — hermetic deterministic rAF animation (scrolling gradient + sweeping block + advancing frame counter); content is a pure function of the frame counter, no external network
- **Encode:** JPEG quality 70, cap 15 fps, viewport 1366x768
- **Runs:** 3 × 10s steady-state window, warm-up trim 10%

## Reproducibility (variance gate)

**PASS** — gate over all 10 localhost-valid metrics (threshold 10% relative, or
sub-0.5ms absolute for ms metrics). Largest raw relative spread: 42.86% on `clientDecodeMs`.

**Floor-limited** (pass via the absolute floor — high relative % but µs/sub-ms
absolute spread, see each metric's `p50Runs`): clientDecodeMs, glassToGlassMs.

> A metric passes when its relative run-to-run spread is <10% OR (for ms wall-time/CPU metrics) its absolute p50 range is <0.5ms — the loopback timer-resolution floor on this host. Sub-floor spreads are timer noise (µs-to-sub-ms, auditable in each metric's p50Runs) and are negligible against the ms-scale JPEG->VP8 change this baseline measures (PITFALLS Pitfall 4).

## localhost_valid (CPU / latency / size — meaningful on loopback)

| metric | p50 | p95 | run-to-run spread |
|---|---|---|---|
| client decode+draw | 0.467 ms | 0.633 ms | 42.86% |
| glass-to-glass latency | 1.300 ms | 1.833 ms | 15.40% |
| server json.Marshal (base64) | 0.024 ms | 0.041 ms | 9.54% |
| server socket write | 0.041 ms | 0.054 ms | 9.59% |
| raw JPEG size | 16535.667 bytes | 17906.733 bytes | 0.11% |
| wire size (base64+JSON) | 22146.000 bytes | 23974.367 bytes | 0.11% |
| encode CPU-ms/frame (corpus) | 0.017 ms | 0.025 ms | 2.77% |

| rate/count | mean | run-to-run spread |
|---|---|---|
| produced fps (compositor) | 60.09 fps | 0.00% |
| delivered fps | 13.19 fps | 2.86% |
| dropped frames (window) | 469.33 frames | 0.64% |

## network_dependent (only honest over a real link)

- **Bandwidth:** 292364 bytes/s mean (2.72% spread) — **UNSHAPED loopback**.
- **netem:** applied=false (reason: not root)

> ⚠️ **tc-absent caveat:** `tc`/netem is unavailable on this host (unprivileged,
> no `tc` binary), so the bandwidth above is the encode+send rate on loopback,
> **NOT** link capacity. To capture a network-honest bandwidth number, re-run
> under netem as root, e.g.:
>
> ```
> tc qdisc add dev lo root netem
> ```
> ```
> tc qdisc del dev lo root netem
> ```

## Corpus

48 representative JPEG frames under `perf/corpus/` (sample frame 1366x768, 15379 bytes).
See `perf/corpus/README.md` for provenance and `perf/webrtc-budget.md` for the
Phase-11 go/adjust CPU budget derived from this baseline.
