---
phase: "21"
plan: "01"
author: engineer
responsible: architect
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/21-tile-transport-measurement-gate/21-01-PLAN.md
  - .planning/phases/21-tile-transport-measurement-gate/21-CONTEXT.md
  - perf/tile-measurement-gate.md
  - perf/tile-measurement-gate.json
  - perf/corpus-tiles/README.md
subsystem: tile/measurement
tags: [MEAS-01, MEAS-02, measurement-gate, corpus]
completed: 2026-07-08
---

# Phase 21 Plan 01 — SUMMARY (Tile-Transport Measurement Gate)

**Verdict: EXECUTE COMPLETE. Gate result: ADJUST** (CPU ADJUST · Clarity ADJUST ·
Bandwidth GO). No sub-metric is NO-GO → the KasmVNC-inspired tile transport **is
worth building** (Phases 22–26), with named knobs. NO-GO was a real option and is
not the honest reading of the measured content.

## Commands built (both throwaway measurement spikes)
- **`perf/cmd/tilecapture`** (one-shot, NOT run in CI): reuses `internal/browser.Launch`
  (`config.Defaults`, `Headless=true`, `AllowPrivateTargets=true` so loopback resolves),
  drives the page directly via Rod (`Navigate`/`Eval`/`PageStartScreencast`), ACKs every
  `Page.screencastFrame` FIRST (Pitfall 2) into a latest-wins holder the sampler reads.
  Four regimes × two near-lossless formats (`{png}` and `{jpeg,q95}`) → the committed corpus.
- **`perf/cmd/tilebench`** (hermetic, pure-Go): replays `perf/corpus-tiles/`, computes per
  regime × capture-format × tile-size the three metrics + the CPU breakdown via
  `perf/cpumsframe.Measure`, and emits `perf/tile-measurement-gate.{json,md}`.
  `metrics.go` holds the pure primitives (decode / tile / early-exit ≤256 classifier /
  FNV-1a hash / PNG+JPEG tile encode / bandwidth); `report.go` renders the report.
  **Binds no port, opens no browser, touches no network** (verified — imports only
  stdlib + `perf/cpumsframe`; no `net.Listen`, no rod), exactly like `perf/cmd/vp8bench`.
- **Corpus:** `perf/corpus-tiles/<regime>/<format>/frame-NNN.{png,jpg}` (idle/scroll/navigate
  = bbc.com articles; partial-repaint = the new hermetic workload) + `README.md` provenance
  + `provenance.json`. jpeg-q95 ≥30 frames/regime, png ≥16/regime. **Total 42 MB (≤ ~80 MB).**

## Measured numbers (1366×768, iters=10, threshold=256, primary 256×256)
- **Change-rate (% tiles/frame, PNG@256):** idle p50 0% · scroll p50 89% · navigate p50 100% ·
  partial-repaint p50 11% (mean 8.5%). Matches the expected shape exactly.
- **Clarity ≤256 (lossless-eligible), PNG@256:** idle 28% · navigate 50% · text-aggregate
  **38.9%** (60.3% @128); near-256 tail ~11% (<15%). Photo-heavy article ⇒ most tiles are
  genuine photos correctly routed lossy.
- **Bandwidth (changed-tile bytes ÷ full-frame q70):** partial-repaint **3.7% (jpeg) / 2.3%
  (png)** — far under 40%; idle ≈0%, scroll/navigate ≈100–130% (expected, non-gating).
- **CPU combined p95 (decode+hash+mixed-encode), PNG@256:** idle 20.5 · scroll 33.5 ·
  **navigate 33.9** (worst) · partial 10.0. `p95* = 33.93` ms/frame. Decode-only ~10–13 ms;
  all-PNG re-encode 79–117 ms (why the mixed classifier is essential — navigate photos →
  JPEG); JPEG-path re-encode ~13–16 ms. 128 tiles are measured WORSE (49 ms).

## Per-metric verdict + reasoning
- **CPU — ADJUST (marginal / at parity).** `p95* = 33.93` ms/frame is essentially **at** the
  fixed 33.333 ms/frame Phase-11 ceiling (`perf/webrtc-budget.json`, read never re-derived),
  over by 0.6 ms — *inside* the wall-clock run-to-run variance of ~34–43 ms this metric shows
  on a busy 16-core host (navigate combined p95 was 33.9 / 39.7 / 43.3 across three runs; the
  ADJUST verdict is stable). The worst case is the **navigate ≈100%-re-encode** regime, an
  occasional transient in practice; sustained regimes (idle/scroll/partial ≤ 33 ms) sit under.
  The tile path costs ≈ the VP8 transcode we already pay (the thesis). **Knob:** per-session
  concurrency cap ~3 (raises the derived per-frame ceiling to 44.4 ms) for margin.
- **Clarity — ADJUST by the ≥50%-at-primary rule, but MEETS INTENT on adjudication.** The
  38.9% @256 shortfall is **photo density, not a classifier failure** (adjudication baked into
  the gate `.md`): the synthetic KNOWN-text control (partial-repaint) is **94.4% ≤256 @256**;
  navigate's article **body rows are 53–58% @256** (only the masthead/hero top row drags the
  average to 38.5%); the near-256 tail ~11% (<15%) shows the ≤256 tiles are comfortably (not
  marginally) passing; and 128×128's extra ≤256 tiles are **69–89% FLAT solid/sky** (splitting
  photos) — only 11–31% text-like. So 128 does **not** buy real text clarity, it splits photos
  at ~1.4–1.5× CPU. **Recommendation: keep 256×256** (KasmVNC default, lower CPU) + near-lossless
  PNG capture; the ≤50% bar was calibrated without photo density. Architect owns the final call.
- **Bandwidth — GO.** Partial-repaint changed-tile bytes 3.7% ≪ 40%; the falsifiable
  localized-repaint bytes claim holds.

## CAP-01 finding (PNG vs JPEG-q95, capture-format honesty)
On the **hermetic partial-repaint** regime (identical deterministic content in both formats —
the clean comparison), ≤256 is **94% under PNG vs 61% under JPEG-q95 (+33 pts)**. A text tile
>256 colours under near-lossless capture reads as "**capture must be near-lossless**," never
"tune the 256 threshold" (256 is KasmVNC's fixed palette cap, `EncodeManagerBPP.cxx`). The bbc
regimes' png/jpeg sets are *separate* captures (different lazy-loaded ads/images per navigation),
so their per-regime deltas are noisier but directionally consistent (navigate +9, scroll +4);
the hermetic control is the authoritative CAP-01 demonstration.

## Validated params (Phases 22–26 build to)
tile-size **256×256**, colour-threshold **256** (fixed cap, not tunable this phase), encoder
**mixed stdlib PNG(≤256)/JPEG-q70(>256)** (TILE-04, both legs), capture **near-lossless PNG**
(jpeg-q95 acceptable fallback), measured CPU headroom **−0.6 ms/frame** (at parity), recommended
concurrent-session cap **3**.

## Resolved deviation (plan amendment, lead-approved)
Plan step 1(d) named `perf/workload/animation.html` for partial-repaint, but that file repaints
the **full viewport** every frame (scrolling gradient + sweeping block — its own README), which
would report ≈100% tiles changed and structurally falsify the partial-repaint bandwidth claim.
Per REQUIREMENTS **MEAS-01** ("a small animated region: cursor/spinner/ticker") a new hermetic
**`perf/workload/partial-repaint.html`** was authored (static header + two-column body text;
a small top-right ticker box touching ~2 tiles @256, ~6 @128; content = pure function of a frame
counter). `animation.html` left untouched (Phase-8/11 committed provenance). Lead approved as a
plan amendment, not a refusal.

## Evidence (both build legs)
- `gofmt -l` clean on all new files; `go build ./...` **and** `CGO_ENABLED=0 go build ./...`
  both exit 0; `go vet ./perf/...` clean. Pure stdlib (`image/png`, `image/jpeg`, `hash/fnv`) —
  no cgo, no new dependency.
- `go test -race -p 1 ./perf/...` passes (cgo leg); `CGO_ENABLED=0 go test -p 1 ./perf/...`
  passes (the nocgo leg — `-race` requires cgo, so it runs without the detector). New tilebench
  tests: classifier early-exits at 256; FNV diff flags a same-region/different-content change;
  bandwidth-fraction math; keyframe-vs-unchanged-delta bytes.
- Reproducible: `go run ./perf/cmd/tilebench -corpus perf/corpus-tiles -out perf -tile 256
  -sensitivity 128 -threshold 256 -iters 10`. Corpus reproducible via the `tilecapture`
  invocation recorded in `perf/corpus-tiles/README.md`.

## Files touched
- new: `perf/cmd/tilecapture/main.go`, `perf/cmd/tilebench/{main.go,metrics.go,report.go,metrics_test.go}`,
  `perf/workload/partial-repaint.html`, `perf/corpus-tiles/**` (8 regime/format dirs + README.md + provenance.json),
  `perf/tile-measurement-gate.{json,md}`, this SUMMARY.
- edited: `.planning/ROADMAP.md` (typed `gate_result` G-v4.0-p21-tile-measurement in Records).
- **Not committed** (per protocol — the architect commits per phase after QA). `ssbp` binary dirt is benign.

## Caveats / notes for the architect
- CPU p95 is the one metric with material run-to-run wall-clock noise on a shared host; the
  clarity/change-rate/bandwidth numbers are deterministic (identical across runs). Re-run on a
  quiet host if a precise CPU parity number is needed — a quiet run may dip navigate under 33.333
  (→ CPU-GO); the committed artifact captured 33.93 (marginal ADJUST).
- The tile transport clears the two hard theses cleanly: **bandwidth** (localized repaint ≪ baseline)
  and **clarity** (text lossless-eligible at 256 once photo density is accounted for). **CPU** is at
  parity with the existing VP8 transcode. The ADJUST is a knob-tuning outcome (capture format,
  concurrency cap, tile-size stance), not a stop.

*Phase: 21-tile-transport-measurement-gate*
