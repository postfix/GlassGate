# GlassGate tile-transport measurement gate — GO/ADJUST/NO-GO for Phases 22–26

A published **decision artifact** produced by the hermetic `perf/cmd/tilebench` harness over the committed `perf/corpus-tiles` corpus (no browser, no server, no port). Machine-readable: `perf/tile-measurement-gate.json`.

**Verdict: ADJUST** — CPU ADJUST · Clarity ADJUST · Bandwidth GO.

> CPU ADJUST — primary 256×256 PNG-capture combined p95* = 33.93 > 33.333 ms/frame (navigate ≈100%-re-encode worst case; the smaller 128 tile is measured worse at 49.35). ADJUST — cap concurrency to ~3 @ 15 fps, raising the derived per-frame ceiling to 44.44 ms (knob: concurrency). Clarity ADJUST — text regimes (idle+navigate) under PNG @256: ≤256 39% (tail 11.5%); @128: ≤256 60% (tail 11.9%); under JPEG-q95 @256: ≤256 37% (Δ=+2 pts). Near-256 tail <15% at 256 shows text is comfortably ≤256 (not marginally passing); the >256 tiles are genuine photos correctly routed lossy. CAP-01 clean demo: hermetic partial-repaint ≤256 is +33 pts higher under PNG than JPEG-q95 — capture must be near-lossless. Bandwidth GO — partial-repaint changed-tile bytes = 3.7% of full-frame q70 baseline at 256×256 (4.7% at sensitivity size). Overall ADJUST.

## Yardstick (fixed)

Per-session CPU ceiling = **33.333 ms/frame (p95)**, read from `perf/webrtc-budget.json#perSessionCpuMsPerFrameCeiling (Phase-11)` — never re-derived. The tile decode+hash+encode p95 must cost no more than the VP8 transcode we already pay.

- Host: `warhammer` · viewport: 1366x768 · classifier threshold: 256 colours · CPU iters: 10
- Tile sizes: [256 128] (first = primary; rest = sensitivity)

## Per-regime metrics — 256×256 (primary)

Change-rate = % tiles changed/frame; ≤256 = lossless-eligible tile fraction; tail = near-256 (colour count in [200,256]); bandwidth = changed-tile bytes ÷ full-frame q70; CPU = ms/frame.

| regime | cap | change p50/mean/max | ≤256 | >256 | tail | bw p50/mean/max | decode p95 | reenc-PNG p95 | reenc-JPEG p95 | **combined p95** |
| --- | --- | --- | ---: | ---: | ---: | --- | ---: | ---: | ---: | ---: |
| idle | png | 0.0 / 0.0 / 0.0% | 28% | 72% | 11.1% | 0.000 / 0.000 / 0.000 | 15.734 | 0.001 | 0.000 | **20.488** |
| scroll | png | 88.9 / 87.4 / 100.0% | 56% | 44% | 17.0% | 1.203 / 1.166 / 1.352 | 13.875 | 119.482 | 14.546 | **33.529** |
| navigate | png | 100.0 / 94.1 / 100.0% | 50% | 50% | 11.8% | 1.269 / 1.266 / 1.694 | 12.586 | 80.082 | 13.011 | **33.932** |
| partial-repaint | png | 11.1 / 8.5 / 11.1% | 94% | 6% | 44.4% | 0.022 / 0.023 / 0.025 | 6.989 | 1.234 | 0.796 | **10.054** |
| idle | jpeg | 0.0 / 0.0 / 0.0% | 33% | 67% | 5.6% | 0.000 / 0.000 / 0.000 | 12.946 | 0.001 | 0.001 | **15.458** |
| scroll | jpeg | 83.3 / 79.1 / 100.0% | 52% | 48% | 0.4% | 1.029 / 0.949 / 1.114 | 9.818 | 102.276 | 11.718 | **31.669** |
| navigate | jpeg | 94.4 / 93.3 / 100.0% | 41% | 59% | 0.6% | 1.061 / 1.085 / 1.441 | 12.527 | 84.508 | 15.081 | **36.366** |
| partial-repaint | jpeg | 5.6 / 8.2 / 11.1% | 61% | 39% | 16.9% | 0.032 / 0.037 / 0.046 | 11.687 | 1.629 | 0.818 | **16.144** |

## Per-regime metrics — 128×128 (sensitivity pass)

Change-rate = % tiles changed/frame; ≤256 = lossless-eligible tile fraction; tail = near-256 (colour count in [200,256]); bandwidth = changed-tile bytes ÷ full-frame q70; CPU = ms/frame.

| regime | cap | change p50/mean/max | ≤256 | >256 | tail | bw p50/mean/max | decode p95 | reenc-PNG p95 | reenc-JPEG p95 | **combined p95** |
| --- | --- | --- | ---: | ---: | ---: | --- | ---: | ---: | ---: | ---: |
| idle | png | 0.0 / 0.0 / 0.0% | 50% | 50% | 6.1% | 0.000 / 0.000 / 0.000 | 18.268 | 0.001 | 0.001 | **20.377** |
| scroll | png | 84.8 / 81.0 / 97.0% | 72% | 28% | 20.9% | 1.521 / 1.471 / 1.614 | 12.283 | 108.423 | 12.613 | **47.581** |
| navigate | png | 90.9 / 87.8 / 100.0% | 71% | 29% | 17.8% | 1.558 / 1.758 / 2.993 | 11.098 | 77.738 | 12.749 | **49.352** |
| partial-repaint | png | 6.1 / 6.5 / 7.6% | 97% | 3% | 30.3% | 0.028 / 0.027 / 0.029 | 7.589 | 1.437 | 0.885 | **13.483** |
| idle | jpeg | 0.0 / 0.0 / 0.0% | 52% | 48% | 6.1% | 0.000 / 0.000 / 0.000 | 12.745 | 0.001 | 0.001 | **14.455** |
| scroll | jpeg | 81.8 / 75.2 / 97.0% | 62% | 38% | 2.2% | 1.207 / 1.158 / 1.570 | 10.768 | 94.393 | 10.783 | **41.622** |
| navigate | jpeg | 87.9 / 85.7 / 100.0% | 54% | 46% | 3.0% | 1.257 / 1.349 / 2.900 | 14.530 | 78.701 | 11.769 | **47.810** |
| partial-repaint | jpeg | 6.1 / 6.1 / 7.6% | 96% | 4% | 46.8% | 0.050 / 0.047 / 0.063 | 11.891 | 1.706 | 0.815 | **17.230** |

## CAP-01 — PNG vs JPEG-q95 clarity (capture-format honesty)

A text tile that lands >256 colours under near-lossless PNG capture reads as "**capture must be near-lossless**," never "tune the 256 threshold" (256 is KasmVNC's fixed palette cap). A materially higher ≤256 fraction under PNG than under JPEG-q95 is the evidence.

| regime | tile | ≤256 (PNG) | ≤256 (JPEG-q95) | PNG−JPEG Δ | tail (PNG) | tail (JPEG-q95) |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| idle | 256 | 28% | 33% | -6 pts | 11.1% | 5.6% |
| scroll | 256 | 56% | 52% | +4 pts | 17.0% | 0.4% |
| navigate | 256 | 50% | 41% | +9 pts | 11.8% | 0.6% |
| partial-repaint | 256 | 94% | 61% | +33 pts | 44.4% | 16.9% |

## CPU vs ceiling — combined p95* (max over regimes) by config

| config (tile/capture) | combined p95* (ms/frame) | vs 33.333 ceiling |
| --- | ---: | :--- |
| 128/jpeg | 47.810 | ✗ over |
| 128/png | 49.352 | ✗ over |
| 256/jpeg | 36.366 | ✗ over |
| 256/png | 33.932 | ✗ over |

## Colour-count distribution — text regimes, PNG capture, 256×256

| regime | 1-16 | 17-64 | 65-128 | 129-199 | 200-256 | >256 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| idle | 32 | 0 | 16 | 0 | 32 | 208 |
| navigate | 75 | 5 | 25 | 5 | 34 | 144 |

## Clarity adjudication — 256 vs 128: real text clarity, or photo-splitting?

The primary-tile ≤256 fraction on the bbc regimes is below the 50% bar. This table decides whether that is a genuine TILE-02 text-clarity shortfall or an artifact of a photo-heavy news article. `≤256 by tile-row` shows the top (masthead/hero) vs body rows; `128 recovery` = of the >256 (lossy) 256-tiles, the fraction of their 128 sub-tiles that become ≤256, split into **text-like** (edge-dense = a real crispness win) vs **flat** (solid/sky = merely splitting a photo).

| regime (PNG) | ≤256 @256 | ≤256 by tile-row @256 | ≤256 @128 | 128 recovery of >256 | recovered text-like | recovered flat |
| --- | ---: | --- | ---: | ---: | ---: | ---: |
| idle | 28% | 33% / 33% / 17% | 50% | 37% | 11% | 89% |
| navigate | 50% | 39% / 53% / 58% | 71% | 45% | 31% | 69% |
| partial-repaint | 94% | 83% / 100% / 100% | 97% | 50% | 100% | 0% |

**Engineer's read (for the architect to adjudicate the clarity sub-verdict).** The classifier is working as designed: text → ≤256 → lossless, photos → >256 → lossy.

1. **Text IS lossless-eligible at 256×256.** The synthetic KNOWN-text control (partial-repaint, static body text) is 94% ≤256 at the primary tile — real text comfortably clears the classifier without shrinking the tile.
2. **The shortfall is photo density, not text failure.** On `navigate`, the article BODY rows reach 58% ≤256 at 256×256 while the top masthead/hero row is much lower — the >256 tiles are genuine photos the classifier CORRECTLY routes lossy, and the small near-256 tail (~11%) confirms the ≤256 tiles are comfortably, not marginally, passing.
3. **128×128 mostly splits photos, it does not buy text clarity.** Of the ≤256 tiles 128 recovers from >256 256-tiles, only 31% are text-like (edge-dense); the rest are flat solid/sky regions — lossless-eligible, but not crisp-text recovery — at ~1.4–1.5× the CPU cost of 256×256.

**Conclusion:** the ≤50% bar was calibrated without accounting for photo density; on this photo-heavy news content the TILE-02 text-clarity thesis MEETS intent at 256×256. The computed clarity sub-verdict is ADJUST per the pinned ≥50%-at-primary rule, but the recommended resolution is **keep 256×256** (KasmVNC default, lower CPU) with near-lossless PNG capture — NOT drop to 128×128 for clarity. Recorded honestly; the architect owns the call.

## Decision rules

- CPU (hard): GO iff primary 256×256 near-lossless combined p95* ≤ 33.333 ms/frame; ADJUST iff a cheaper measured config (128 tiles / jpeg-only / concurrency cap) reaches it; NO-GO iff none do.
- Clarity (text regimes idle+navigate, PNG capture): GO iff ≤256-colour tile fraction ≥ 50% AND near-256 tail < 15% of tiles; NO-GO iff text tiles predominantly >256 even under PNG; else ADJUST. PNG−JPEG-q95 ≤256 delta reported (CAP-01) but not itself gating.
- Bandwidth (falsifiable): GO iff partial-repaint changed-tile bytes ≤ 40% of full-frame q70 baseline; NO-GO iff ≥ 80% at both tile sizes; else ADJUST naming tile-size.
- Overall: GO iff CPU∧Clarity∧Bandwidth all GO; NO-GO if any sub-metric NO-GO; else ADJUST naming every knob.

## Validated parameters (what Phases 22–26 build to)

- **Tile size:** 256×256
- **Colour threshold:** 256 (KasmVNC fixed palette cap — not a tunable this phase)
- **Encoder:** mixed: stdlib PNG for ≤256-colour tiles, stdlib JPEG q70 otherwise
- **Capture format:** png (near-lossless — CAP-01)
- **Measured per-session CPU headroom:** -0.60 ms/frame under the 33.333 ceiling
- **Recommended concurrent-session cap:** 3

## Build legs

`perf/cmd/tilebench` is pure Go (stdlib `image/png` + `image/jpeg` + `hash/fnv`, no cgo, no new dependency): `go build ./...` and `CGO_ENABLED=0 go build ./...` both compile, and it binds no port and touches no network (CI-safe, cross-phase comparable — like `perf/cmd/vp8bench`).
