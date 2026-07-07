# GlassGate Phase-21 tile-transport measurement corpus

Near-lossless CDP screencast frames captured from four regimes, committed for the
Phase-21 Tile-Transport Measurement Gate. The hermetic replay harness
(`perf/cmd/tilebench`) reads these frames and computes, per regime × capture
format, the change-rate / ≤256-colour split / changed-tile-bytes / decode-hash-
encode CPU metrics against `perf/webrtc-budget.json` — no browser or server
needed. **Phase 22 verifies its Tile `FrameSink` against this exact corpus.**

The capture tool (`perf/cmd/tilecapture`) is a **throwaway one-shot spike** (NOT
run in CI); this corpus is the durable artifact it produced.

## Provenance

- **Host:** `warhammer` (AMD Ryzen 9 7950X3D 16-Core Processor)
- **Chromium:** `/usr/bin/chromium` (v149.0.7827.196)
- **Viewport:** 1366×768 device pixels (device-scale-factor 1, mobile off)
- **Captured:** 2026-07-07T16:47:59Z
- **Capture path:** Rod-driven headless Chromium, `Page.startScreencast`
  (`{format:"png"}` and `{format:"jpeg", quality:95}`), every `Page.screencastFrame`
  ACKed FIRST (research/PITFALLS Pitfall 2) then written to disk. The page is
  driven directly via Rod (`page.Navigate`/`page.Eval`), NOT through the session
  SSRF-guarded navigate path, so the loopback partial-repaint workload resolves.
- **Invocation:**
  `go run ./perf/cmd/tilecapture -out perf/corpus-tiles -jpeg-frames 30 -png-frames 16 -jpeg-quality 95`
- **Total size:** ~42 MB (≤ ~80 MB budget)

## Regimes & source content

| Regime | Source | What was driven |
| --- | --- | --- |
| `idle` | bbc.com article (below) | Article loaded and held static; an invisible compositor-only rAF nudge keeps screencast emitting frames of the *same* pixels (honest ≈0% change). |
| `scroll` | same bbc.com article | An injected rAF auto-scroll advances `scrollY` every frame, wrapping at the bottom → continuous distinct scrolled frames. |
| `navigate` | two bbc.com articles | Alternating **top-level** navigations between article 1 and article 2, cycling scroll offsets, sampling one settled frame per navigation → each consecutive frame is ≈100% different (the CPU worst case: ≈100% tiles re-encoded). |
| `partial-repaint` | `perf/workload/partial-repaint.html` | Hermetic, deterministic (content = pure function of a frame counter). Static header + two-column body text everywhere; only a small top-right ticker/cursor box (~2 tiles at 256×256) changes each frame. Served on an ephemeral `127.0.0.1:0` loopback port (never `:8080`). |

**bbc.com articles (reachable, http 200 on capture day):**
- Article 1 (idle/scroll, first article of navigate): `https://www.bbc.com/news/articles/cly85qjg45no`
- Article 2 (second article of navigate): `https://www.bbc.com/news/articles/c9d227e5zj6o`

> **Deviation note (resolved, plan-amended):** Plan 21-01 step 1(d) named
> `perf/workload/animation.html` for the partial-repaint regime, but that file is
> a **full-viewport** repaint (a scrolling gradient + sweeping block that repaints
> every pixel each frame — see its own README), so it would report ≈100% tiles
> changed and structurally falsify the partial-repaint bandwidth claim. Per
> REQUIREMENTS **MEAS-01** ("a small animated region: cursor/spinner/ticker") a
> new hermetic `perf/workload/partial-repaint.html` was authored (approved by the
> lead as a plan amendment); `animation.html` is left untouched.

## Per-regime / per-format frame counts + first-frame size

| Regime | Format | Frames | First-frame bytes |
| --- | --- | ---: | ---: |
| idle | png | 16 | 603,502 |
| idle | jpeg (q95) | 30 | 156,746 |
| scroll | png | 16 | 503,914 |
| scroll | jpeg (q95) | 30 | 171,834 |
| navigate | png | 16 | 536,223 |
| navigate | jpeg (q95) | 30 | 154,878 |
| partial-repaint | png | 16 | 119,337 |
| partial-repaint | jpeg (q95) | 30 | 197,142 |

The jpeg-q95 set is ≥30 frames/regime (stable p50/p95 percentile driver); the png
set is ≥16 frames/regime (the colour-split sensitivity demonstration) to keep the
total corpus within the size budget. Layout:
`perf/corpus-tiles/<regime>/<format>/frame-NNN.{png,jpg}`. Machine-readable
provenance: `perf/corpus-tiles/provenance.json`.
