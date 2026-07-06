# Codec Comparison — JPEG vs WebP vs VP8 (CODEC-02, GAP #1)

**Generated:** 2026-07-06 · **Data:** [`perf/codec-comparison.json`](codec-comparison.json)
(reproduce: `go run ./perf/cmd/codec -corpus perf/corpus -out perf -iters 20`)

Measured on the committed CDP-JPEG corpus (`perf/corpus/`): **48 frames, 1366×768**.
All numbers are from **real encodes** — nothing here is asserted. WebP uses the
`internal/codec` cgo libwebp encoder; VP8 uses the `internal/vp8` cgo libvpx
encoder+decoder (the same code path the WebRTC transcode uses).

## Decision

**The default codec stays `jpeg`. WebP ships as a measured opt-in (`--codec webp`,
cgo builds only). No baseline re-capture — the frozen Phase-8 baseline stands.**

This follows the CONTEXT **measure-then-default** discipline: WebP's bandwidth win
is real, but it does **not** justify displacing the incumbent as the *default*,
for two decisive reasons plus a genuine upside:

1. **Fallback-safety (hard constraint).** The config default governs the
   `CGO_ENABLED=0` fallback build too, where the WebP/VP8 codecs are not registered.
   A `webp` **default** would make the cgo-free build **fail to load on defaults**
   (CODEC-03 / INV-01: the fallback must compile *and run* with no C toolchain).
   The default must be a codec available in **both** builds → `jpeg`.
2. **CPU cost (measured).** The live `jpeg` path is a **zero-recode passthrough**
   (0.00002 ms/frame). WebP is a per-frame decode+encode at **p50 42.8 ms /
   p95 70.4 ms** per 1366×768 frame. At the default 15 fps that is
   **≈0.64 core/session (p50), ≈1.06 core/session (p95)** — a large concurrency
   regression to impose on every session by default.
3. **Upside (why it's an opt-in, not dropped).** At quality 70 WebP is
   **~30% smaller than the incumbent passthrough** (11.6 KB vs 16.5 KB) and
   **~56% smaller than an equal-quality JPEG re-encode**, at SSIM ≈ 0.9966
   (near-visually-lossless). For **bandwidth-constrained** deployments that can
   spend the CPU and are built with cgo, `--codec webp` is the measured win.

**VP8 is not a still-image WS codec option — it is the WebRTC transcode codec.**
It is measured here for the same quality-per-byte lens so the WebRTC path (Phase 11
feasibility gate → Phase 12 build) has an apples-to-apples quality number, closing
the previously-open GAP #1.

## Bytes + quality per JPEG/WebP quality level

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

## VP8 keyframe bitrate sweep

VP8 rate control is stream-oriented, so quality is swept by **target bitrate**, and
each still is encoded as **one keyframe** (no inter-frame history). Bytes are the
corpus mean keyframe size at that bitrate; SSIM/PSNR are the decoded keyframe vs the
same decoded-corpus-JPEG reference.

| kbps | VP8 B  | VP8 SSIM | VP8 PSNR |
|------|--------|----------|----------|
| 500  | 7,883  | 0.9984   | 48.7 dB  |
| 1000 | 12,112 | 0.9988   | 52.7 dB  |
| 1500 | 15,207 | 0.9992   | 54.1 dB  |
| 2000 | 17,205 | 0.9994   | 56.8 dB  |
| 2500 | 21,260 | 0.9998   | 61.6 dB  |
| 3000 | 27,947 | 1.0000   | 65.4 dB  |
| 4000 | 27,947 | 1.0000   | 65.4 dB  |
| 6000 | 27,947 | 1.0000   | 65.4 dB  |

The sweep **plateaus at ≥3000 kbps**: a single keyframe reaches the minimum
quantizer (best VP8 quality for this content) and stops growing, so more target
bitrate buys nothing — the honest ceiling of VP8 keyframe fidelity here.

## Encode/transcode CPU-ms/frame (@ q70, VP8 @ 2000 kbps, standalone `perf/cpumsframe`)

| path | p50 | p95 |
|------|-----|-----|
| JPEG passthrough (the live default) | **0.00002** | — |
| JPEG transcode (decode+re-encode, hypothetical) | 14.99 | 24.85 |
| **WebP transcode (decode+encode, the opt-in cost)** | **42.79** | **70.42** |
| **VP8 transcode (decode+I420+keyframe, the WebRTC cost)** | **18.70** | **29.71** |

VP8's transcode is **~2.3× cheaper than WebP** and consistent with the Phase-11
gate's streaming p95 (26.2 ms) — the keyframe run is the upper bound.

## Matched bitrate — the 3-way headline (nearest points to the 16,525 B incumbent)

| codec | setting | bytes | SSIM | PSNR |
|-------|---------|-------|------|------|
| JPEG re-encode | q40 | 21,957 | 0.9994 | 46.4 dB |
| WebP | q80 | 14,072 | 0.9966 | 35.3 dB |
| **VP8** | **2000 kbps** | **17,205** | **0.9994** | **56.8 dB** |

At the incumbent's byte budget, **VP8 delivers the best luma fidelity of the three**
(SSIM 0.9994 / PSNR 56.8 dB) while landing closest to the target size — JPEG
re-encode cannot even reach the budget (its smallest point, q40, is +33% over), and
WebP hits the budget with headroom but at markedly lower luma PSNR. This is the
quality evidence the WebRTC transcode direction needed: the JPEG→VP8 recode does
**not** sacrifice perceptual quality at the incumbent bitrate.

## Honesty caveats

- **Double-lossy.** The SSIM/PSNR reference is the corpus JPEG, itself already
  lossy. JPEG re-encoding a JPEG stays in-family and preserves it almost perfectly
  (hence JPEG's ~1.0 SSIM / very high dB). VP8's keyframe is intra-coded from the
  already-JPEG content and preserves **luma** very well too (its high PSNR is
  genuine on this luma metric). WebP's cross-codec transcode diverges more on luma
  (its ~35 dB PSNR is flat across quality). None of this is "worse quality" in the
  abstract; it is the honest cost of each codec change measured against a lossy
  reference. All three are scored with the **same** metric on the same reference, so
  the comparison is apples-to-apples on that metric.
- **Luma-only.** PSNR/SSIM here are computed on BT.601 luma. Both JPEG and VP8
  decode to full-resolution-luma 4:2:0; chroma fidelity is not separately scored.
- **SSIM** is an 8×8-window luma approximation, not full 11×11 Gaussian MSSIM.
- **VP8 = one keyframe per still.** Matched-bitrate VP8 bytes are keyframe bytes.
  The live WebRTC stream sends far smaller inter-frames (P-frames) after the first
  keyframe — see `perf/vp8-transcode-gate.json` (P-frame mean ≪ keyframe on a
  typical page). The keyframe number is the size/quality upper bound, not the
  steady-state stream cost.
- **WebP encode speed** uses libwebp's default method; it is tunable (method 0–6)
  to trade CPU for size — the measured p50/p95 are the default-method cost.
- **Bytes are localhost-valid** (size is size); no `tc netem` needed for the byte
  comparison. Smaller frames would also reduce on-link latency under a constrained
  link, but that is a downstream consequence of fewer bytes, not a separate
  measurement.

## Baseline handling

The default codec/quality is **unchanged** (`jpeg`, q70), so per CODEC-02 **no new
baseline is captured** — the frozen `perf/baseline-08-base64.json` remains the
reference for Phases 11–14. Had the default flipped to WebP, this is where a
`perf/baseline-10-webp.json` would have been re-captured and committed.
