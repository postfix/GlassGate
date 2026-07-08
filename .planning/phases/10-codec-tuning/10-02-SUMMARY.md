---
phase: "10"
plan: "02"
author: engineer
responsible: architect
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/10-codec-tuning/10-02-PLAN.md
  - .planning/phases/10-codec-tuning/10-01-SUMMARY.md
subsystem: streaming/codec
tags: [CODEC-01, CODEC-02, CODEC-03, jpeg, webp]
completed: 2026-07-06
---

# Phase 10 Plan 02 — SUMMARY (measured JPEG-vs-WebP comparison + default)

**Verdict:** EXECUTE COMPLETE. Deliverables committable: `perf/codec-comparison.{json,md}`.

## Built (CODEC-02)
- **`perf/imgquality`** (new package): pure-Go `PSNR` + `SSIM` (BT.601 luma; SSIM =
  8×8-window approximation) with a fast luma path (YCbCr Y-plane / RGBA `Pix`, At()
  fallback). Tests: identity → PSNR +Inf / SSIM 1.0, monotonic degradation, NaN on
  dim mismatch.
- **`perf/cmd/codec`** (`//go:build cgo`; `main_nocgo.go` stub keeps `CGO_ENABLED=0
  go build ./...` green): over the committed 48-frame 1366×768 corpus, per quality
  {40,50,60,70,80,90} it records mean JPEG (stdlib) vs WebP (10-01 codec) bytes/frame,
  SSIM/PSNR of each re-encode vs the decoded corpus JPEG, encode CPU-ms/frame via the
  Phase-8 `perf/cpumsframe` helper (passthrough / jpeg-transcode / webp-transcode),
  and a matched-bitrate point. Writes `perf/codec-comparison.json`.
- **`perf/codec-comparison.md`** — authored decision citing the JSON.

## Measured (real encodes, 48 frames)
- **Bytes:** WebP is **−50% to −60%** vs equal-quality JPEG re-encode (q40–q80),
  −27.6% at q90; at q70 WebP (11.6 KB) is **~30% smaller than the incumbent
  passthrough** (16.5 KB).
- **Quality:** WebP SSIM ≈ 0.9963–0.9970 vs JPEG re-encode ≈ 0.9994–1.0 (JPEG
  flattered by same-family double-lossy re-encode; noted honestly). PSNR WebP ~35 dB.
- **Encode CPU @q70:** JPEG passthrough **0.00002 ms** (live path) · JPEG transcode
  p50 15.0 / p95 25.1 ms · **WebP transcode p50 43.7 / p95 69.9 ms/frame**.

## Decision (measure-then-default)
**Default stays `jpeg`; WebP is a measured opt-in (`--codec webp`, cgo builds).**
Rationale: (1) fallback-safety — the config default governs the `CGO_ENABLED=0`
build, where a `webp` default would fail to load (CODEC-03/INV-01); (2) CPU — WebP
adds ~43.7 ms p50/frame (≈0.66 core/session @15fps) vs JPEG's 0 ms passthrough;
(3) WebP's ~30–60% byte win at ~0.996 SSIM makes it the right opt-in for
bandwidth-constrained cgo deployments.

## Baseline
Default codec/quality **unchanged** → **no baseline re-capture** (CODEC-02); the
frozen `perf/baseline-08-base64.json` stands for Phases 11–14. Stated explicitly in
`perf/codec-comparison.md`.

## Evidence
- gofmt/build/vet clean (cgo + `CGO_ENABLED=0`); `go test ./... -race` green incl.
  `perf/imgquality`.
- `perf/codec-comparison.json` regenerable via
  `go run ./perf/cmd/codec -corpus perf/corpus -out perf -iters 20`.

*Phase: 10-codec-tuning*
