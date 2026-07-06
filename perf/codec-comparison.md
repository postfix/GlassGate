# Codec Comparison — JPEG vs WebP (CODEC-02)

**Generated:** 2026-07-06 · **Data:** [`perf/codec-comparison.json`](codec-comparison.json)
(reproduce: `go run ./perf/cmd/codec -corpus perf/corpus -out perf -iters 20`)

Measured on the committed CDP-JPEG corpus (`perf/corpus/`): **48 frames, 1366×768**.
All numbers are from **real encodes** — nothing here is asserted.

## Decision

**The default codec stays `jpeg`. WebP ships as a measured opt-in (`--codec webp`,
cgo builds only). No baseline re-capture — the frozen Phase-8 baseline stands.**

This follows the CONTEXT **measure-then-default** discipline: WebP's bandwidth win
is real, but it does **not** justify displacing the incumbent as the *default*,
for two decisive reasons plus a genuine upside:

1. **Fallback-safety (hard constraint).** The config default governs the
   `CGO_ENABLED=0` fallback build too, where the WebP codec is not registered.
   A `webp` **default** would make the cgo-free build **fail to load on defaults**
   (CODEC-03 / INV-01: the fallback must compile *and run* with no C toolchain).
   The default must be a codec available in **both** builds → `jpeg`.
2. **CPU cost (measured).** The live `jpeg` path is a **zero-recode passthrough**
   (0.00002 ms/frame). WebP is a per-frame decode+encode at **p50 43.7 ms /
   p95 69.9 ms** per 1366×768 frame. At the default 15 fps that is
   **≈0.66 core/session (p50), ≈1.05 core/session (p95)** — a large concurrency
   regression to impose on every session by default.
3. **Upside (why it's an opt-in, not dropped).** At quality 70 WebP is
   **~30% smaller than the incumbent passthrough** (11.6 KB vs 16.5 KB) and
   **~56% smaller than an equal-quality JPEG re-encode**, at SSIM ≈ 0.9966
   (near-visually-lossless). For **bandwidth-constrained** deployments that can
   spend the CPU and are built with cgo, `--codec webp` is the measured win.

## Bytes + quality per quality level

Bytes are mean/frame. SSIM/PSNR are each re-encode decoded back and compared to
the decoded corpus JPEG (the real pipeline source). Incumbent JPEG passthrough
(what the live default actually ships) = **16,525 B/frame**.

| q  | JPEG B | WebP B | WebP vs JPEG | JPEG SSIM | WebP SSIM | JPEG PSNR | WebP PSNR |
|----|--------|--------|--------------|-----------|-----------|-----------|-----------|
| 40 | 21,957 | 8,833  | **−59.8%**   | 0.9994    | 0.9964    | 46.4 dB   | 35.2 dB   |
| 50 | 24,454 | 9,653  | **−60.5%**   | 0.9997    | 0.9965    | 48.4 dB   | 35.2 dB   |
| 60 | 25,070 | 10,996 | **−56.1%**   | 0.9999    | 0.9963    | 50.6 dB   | 35.3 dB   |
| 70 | 26,131 | 11,612 | **−55.6%**   | 1.0000    | 0.9966    | 79.5 dB   | 35.3 dB   |
| 80 | 28,173 | 14,072 | **−50.1%**   | 0.9999    | 0.9966    | 58.2 dB   | 35.3 dB   |
| 90 | 31,930 | 23,105 | **−27.6%**   | 1.0000    | 0.9970    | 69.4 dB   | 35.4 dB   |

## Encode CPU-ms/frame (@ q70, standalone `perf/cpumsframe`)

| path | p50 | p95 |
|------|-----|-----|
| JPEG passthrough (the live default) | **0.00002** | — |
| JPEG transcode (decode+re-encode, hypothetical) | 14.97 | 25.05 |
| **WebP transcode (decode+encode, the opt-in cost)** | **43.71** | **69.86** |

## Matched bitrate (nearest points to the 16,525 B incumbent)

- JPEG q40 → 21,957 B, SSIM 0.9994 (re-encode never drops below the incumbent —
  double-lossy inflation).
- WebP q80 → 14,072 B, SSIM 0.9966 (under budget with headroom).

WebP reaches the incumbent's bitrate with room to spare; JPEG re-encode cannot.

## Honesty caveats

- **Double-lossy.** The SSIM/PSNR reference is the corpus JPEG, itself already
  lossy. JPEG re-encoding a JPEG stays in-family and preserves it almost perfectly
  (hence JPEG's ~1.0 SSIM / very high dB) — this **flatters JPEG** relative to
  WebP's cross-codec transcode. WebP's 0.996 SSIM is not "worse quality"; it is
  the honest cost of a codec change at far fewer bytes.
- **SSIM** is an 8×8-window luma approximation, not full 11×11 Gaussian MSSIM.
- **WebP encode speed** uses libwebp's default method; it is tunable (method 0–6)
  to trade CPU for size — the measured p50/p95 are the default-method cost.
- **Bytes are localhost-valid** (size is size); no `tc netem` needed for the byte
  comparison. WebP's smaller frames would also reduce on-link latency under a
  constrained link, but that is a downstream consequence of fewer bytes, not a
  separate measurement.

## Baseline handling

The default codec/quality is **unchanged** (`jpeg`, q70), so per CODEC-02 **no new
baseline is captured** — the frozen `perf/baseline-08-base64.json` remains the
reference for Phases 11–14. Had the default flipped to WebP, this is where a
`perf/baseline-10-webp.json` would have been re-captured and committed.
