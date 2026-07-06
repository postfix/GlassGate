# GlassGate v2.0 — Benchmark Results (index)

Consolidated results for the Streaming Performance & WebRTC milestone. Each row
links the authoritative artifact; headline numbers are copied here so a reader (or
a fresh session) gets the picture without re-running. All measurements use the
committed `perf/corpus/` (48 × 1366×768 CDP JPEGs) + the `perf/cpumsframe` helper
(warm-up trim + p50/p95, numpy R-7). CPU numbers are single-thread (wall ≈ CPU).

_Last updated: 2026-07-06 (Phase 13: WebRTC signaling + client shipped; WebRTC latency measured — GAP #2 addressed)._

## Reproduce

```
go run ./perf/cmd/baseline  -corpus perf/corpus -out perf            # Phase 8 baseline
go run ./perf/cmd/compare   ...                                       # Phase 9 binary vs base64
go run ./perf/cmd/codec     -corpus perf/corpus -out perf -iters 20  # Phase 10/GAP#1 JPEG/WebP/VP8 quality
go run ./perf/cmd/vp8bench  -corpus perf/corpus -out perf -iters 30  # Phase 11 VP8 gate
```
(vp8bench + the codec cmd's webp path require a cgo build with libwebp + libvpx.)

## Phase 8 — base64/JSON baseline (the frozen yardstick)

- Artifacts: `perf/BASELINE.md`, `perf/baseline-08-base64.json`, `perf/webrtc-budget.{md,json}`.
- base64/JSON frame encode: **0.017 ms/frame p50 / 0.025 ms/frame p95**.
- Published WebRTC go/adjust budget: **per-session ceiling 33.33 CPU-ms/frame**
  (2 cores ÷ 4 sessions ÷ 15 fps).

## Phase 9 — binary WS (Option B) vs base64

- Artifacts: `perf/compare-09-binary-vs-base64.{md,json}`.
- Headline: **~33% fewer wire bytes** (base64 inflation removed) + server marshal/base64
  CPU ~**6.8×** lower on the binary path. WS-binary is the always-available fallback.

## Phase 10 — JPEG vs WebP codec (perf **and** quality)

- Artifacts: `perf/codec-comparison.{json,md}`. Reference = decoded corpus JPEG (double-lossy, noted).
- **Bytes/frame** (mean; webp vs equal-q jpeg re-encode):

  | q  | JPEG B | WebP B | WebP vs JPEG | JPEG SSIM | WebP SSIM | JPEG PSNR | WebP PSNR |
  |----|--------|--------|--------------|-----------|-----------|-----------|-----------|
  | 40 | 21,957 | 8,833  | −59.8%       | 0.9994    | 0.9964    | 46.4 dB   | 35.2 dB   |
  | 70 | 26,131 | 11,612 | −55.6%       | 1.0000    | 0.9966    | 79.5 dB   | 35.3 dB   |
  | 90 | 31,930 | 23,105 | −27.6%       | 1.0000    | 0.9970    | 69.4 dB   | 35.4 dB   |

  (incumbent JPEG passthrough ships ~16,525 B/frame; webp q70 = 11.6 KB ≈ 30% smaller.)
- **Encode CPU/frame @q70:** JPEG passthrough **0.00002 ms** · JPEG transcode p50 15.0 / p95 25.1 · **WebP transcode p50 43.7 / p95 69.9**.
- **Decision:** default stays **jpeg** (0-cost passthrough + cgo-free-fallback safety);
  **webp is an opt-in** (`--codec webp`, cgo) for bandwidth-constrained deployments. No baseline re-capture.

## Phase 11 — JPEG→VP8 transcode feasibility gate (perf only)

- Artifacts: `perf/vp8-transcode-gate.json`, `internal/vp8`, `perf/cmd/vp8bench`.
- Encoder: cgo libvpx 1.15.0, realtime CBR, g_threads=1, cpu-used=8, 2000 kbps, 15 fps (tunable).
- **Transcode CPU/frame (decode+I420+VP8):** streaming p50 18.0 / **p95 26.2** · keyframe upper bound p50 18.3 / p95 29.2.
- **VP8 bytes/frame:** keyframe 15,612 · P-frame mean 14,759 · overall mean 14,777
  (CONSERVATIVE — the corpus is a busy *animated* page; a static/typical page yields far smaller P-frames).
- **Verdict: GO** (streaming p95 26.2 ≤ ceiling 33.33; ~5 sessions achievable @15fps ≥ target 4).
  Recorded: per-session ceiling 33.33 ms/frame, concurrent-session cap 4 (ROADMAP `gate_result` G-11-webrtc-feasibility).

## GAP #1 CLOSED — VP8 perceptual quality (3-way JPEG/WebP/VP8)

- Artifacts: `perf/codec-comparison.{json,md}`, `internal/vp8` (cgo `Decode` via
  `vpx_codec_vp8_dx`), `perf/cmd/codec` (VP8 keyframe bitrate sweep + 3-way matched point).
- **Matched-bitrate 3-way** (nearest points to the 16,525 B incumbent):

  | codec | setting | bytes | SSIM | PSNR |
  |---|---|---|---|---|
  | JPEG re-encode | q40 | 21,957 | 0.9994 | 46.4 dB |
  | WebP | q80 | 14,072 | 0.9966 | 35.3 dB |
  | **VP8** | **2000 kbps** | **17,205** | **0.9994** | **56.8 dB** |

- **Headline:** at the incumbent bitrate VP8 has the best luma fidelity of the three
  and lands closest to budget; JPEG re-encode can't reach the budget (+33% at its
  smallest point), WebP hits it with headroom but lower luma PSNR. The JPEG→VP8
  transcode does **not** sacrifice perceptual quality at matched bytes.
- **VP8 transcode CPU @2000k:** p50 18.7 / p95 29.7 ms/frame (~2.3× cheaper than WebP,
  consistent with the Phase-11 gate). Keyframe sweep plateaus at ≥3000 kbps (minimum
  quantizer reached). Luma-only + double-lossy caveats apply — see the md.

## Phase 13 — WebRTC signaling + client (glass-to-glass latency, RTC-05)

- Path proven END-TO-END in a real browser: a headless Chromium negotiates WebRTC
  over the existing WS control channel (server-offer SDP/ICE) and renders the VP8
  `<video>` (readyState 4, 1365×768, live animated content). Disabling WebRTC
  (`--webrtc=false`) → the client stays on the WS-binary canvas (coexistence +
  fallback proven).
- **WebRTC latency hook:** client `window.__ggRTCStats` (parallel to the PERF-04
  `__ggMetrics`): `getStats()` inbound-rtp + `requestVideoFrameCallback`, read
  out-of-band. Measured on a live localhost session, server-side Chromium
  rendering a continuous ~15 fps animated page, over a 15 s steady-state window.
- **Result (steady ~13 fps decoded):** receiver **jitter-buffer delay ≈ 9.1 ms/frame**;
  display cadence 76 ms (≈13 fps). Composed localhost end-to-end ≈ transcode
  (Phase-11 p95 ~26 ms) + net≈0 + jitter buffer ~9 ms + decode/present ≈ **30–40 ms**.
- **Falsifiable:** an over-buffered/broken path shows hundreds of ms; the measured
  ~9 ms jitter-buffer delay confirms the low-latency claim. (At the static-page
  keepalive rate of ~1 fps the same metric reads ~164 ms — an artifact of the 1 s
  Sample.Duration, NOT transport latency; the measurement therefore uses a
  continuous 15 fps source.)
- **Honest scope:** this is the receive/pipeline latency on localhost (network
  transit ≈ 0). A rigorous wall-clock cross-transport glass-to-glass over `tc netem`
  needs a shared-clock timestamp-in-content harness (visible-timestamp technique) —
  the WS PERF-04 hook is likewise localhost-scoped. That cross-link comparison is
  the remaining rigour; the WebRTC path's latency is now measured and falsifiable.

## Coverage matrix + remaining gap

| Dimension | JPEG | WebP | VP8 |
|---|---|---|---|
| Encoded bytes | ✅ | ✅ | ✅ |
| Encode/transcode CPU | ✅ | ✅ | ✅ |
| **Quality (SSIM/PSNR)** | ✅ | ✅ | ✅ (GAP #1 closed) |
| **Glass-to-glass latency** | ✅ localhost (PERF-04) | — | ✅ localhost (`__ggRTCStats`) |

- **GAP #1 — VP8 perceptual quality — ✅ CLOSED** (see the section above +
  `perf/codec-comparison.md`). Added a cgo VP8 decoder (`vpx_codec_vp8_dx`) to
  `internal/vp8` and extended `perf/cmd/codec` to a 3-way matched-bitrate
  quality+size+CPU table. VP8 at the incumbent bitrate: SSIM 0.9994 / PSNR 56.8 dB,
  17.2 KB, transcode p95 29.7 ms.
- **GAP #2 — cross-transport glass-to-glass latency — ADDRESSED (Phase 13, RTC-05).**
  The WebRTC receive-path latency is measured (jitter-buffer delay ≈ 9.1 ms/frame at
  ~13 fps; composed localhost e2e ≈ 30–40 ms) via the live `__ggRTCStats` hook — see
  the Phase 13 section above. Remaining rigour: a shared-clock, `tc netem`-driven
  wall-clock comparison across all three transports (visible-timestamp technique);
  the localhost figures are honest but transit ≈ 0.
