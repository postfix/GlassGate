# Phase 25 — tile vs ws-binary vs WebRTC measured comparison (PERF-06)

Generated 2026-07-07T22:49:42Z on AMD Ryzen 9 7950X3D 16-Core Processor (32 CPU, linux/amd64). Hermetic replay of the committed `perf/corpus-tiles` near-lossless PNG corpus (1366x768 viewport); binds no port, no browser, no network. 30 CPU iterations, ws-binary JPEG q70, VP8 @6000kbps/15fps.

## Bytes/frame (per regime × transport)

Tile = REAL changed-tile envelope (meta+payload) via internal/tile.Sink; ws-binary = REAL WSBinarySink full-frame JPEG-q70 envelope; WebRTC = VP8 stream. Mean is over all frames (incl. the initial keyframe); Δ-mean is the steady-state delta (frames 1..N-1).

| regime | tile mean | tile Δ-mean | tile p50 | ws-binary mean | WebRTC-VP8 mean |
|---|---:|---:|---:|---:|---:|
| idle | 7303 | 0 | 0 | 95856 | 9522 |
| scroll | 110154 | 111781 | 96547 | 93004 | 44560 |
| navigate | 119357 | 120658 | 124312 | 94003 | 47154 |
| partial-repaint | 9234 | 2938 | 2962 | 120190 | 8427 |

- Tile keyframe (first full frame) bytes per regime: idle=116850, scroll=85762, navigate=99840, partial-repaint=103669.

## Server encode+hash CPU (ms/frame, p50 / p95)

tile = full Sink.SendFrame pipeline (decode+hash+classify+per-tile encode+marshal); ws-binary = full-frame q70 encode only; WebRTC = JPEG/RGBA→I420→VP8 transcode.

| regime | tile p50 | tile p95 | ws-binary p50 | ws-binary p95 | WebRTC-VP8 p50 | WebRTC-VP8 p95 |
|---|---:|---:|---:|---:|---:|---:|
| idle | 12.806 | 17.822 | 11.524 | 12.410 | 7.822 | 11.043 |
| scroll | 10.399 | 14.864 | 11.371 | 13.391 | 18.039 | 22.156 |
| navigate | 10.650 | 14.556 | 11.466 | 15.445 | 17.424 | 23.796 |
| partial-repaint | 7.365 | 10.204 | 11.751 | 18.487 | 8.997 | 11.575 |

## Worst-case client decode+composite CPU (navigate, ms/frame)

server-side proxy of the client cost on the navigate (≈100% tiles change) worst case: tile decodes every changed tile + composites onto a full-viewport canvas; ws-binary decodes one full-frame JPEG; WebRTC decodes one VP8 keyframe. The real browser decode is the Phase-23 E2E (internal/server/tile_integration_test.go).

| transport | p50 | p95 |
|---|---:|---:|
| tile (decode N tiles + composite) | 7.623 | 10.936 |
| ws-binary (one full-frame decode) | 5.904 | 9.014 |
| WebRTC-VP8 (one keyframe decode) | 3.583 | 6.219 |

## Text SSIM (regime partial-repaint, frame-000; text-dominant: 94.4% of tiles are ≤256-colour)

Reference: the near-lossless PNG corpus source frame itself (NOT a re-encoded intermediate): each transport encodes these exact source pixels and is scored against them. Method: 8x8-window luma SSIM (perf/imgquality.SSIM, documented approximation).

| transport | SSIM |
|---|---:|
| tile | 0.9997 |
| ws-binary (JPEG q70) | 0.9979 |
| WebRTC-VP8 | 1.0000 |

- text-dominant frame auto-selected by measured <=256-colour tile fraction (94.4% of tiles here). tile PNG-encodes <=256-colour text tiles losslessly -> byte-identical to source (SSIM 1.0 on those tiles); >256-colour tiles route to JPEG-q70. ws-binary re-encodes the whole frame at q70. Higher = crisper. On the photo-heavy article regimes (idle ~28%, navigate ~50% <=256) whole-frame SSIM is near parity because most tiles are photos both paths encode lossily — tile's win is concentrated on the <=256-colour text tiles, which dominate here.

## Navigation latency (re-reported)

- Methodology: glass-to-glass = wall(render) - wall(frame build), via the WS PERF-04 latency hook (rendered - (serverTS + clock-offset)); the offset aligns the server Unix-milli clock with the browser performance.timeOrigin clock (perf/runner.go). Localhost-scoped (network transit ≈ 0).
- WS glass-to-glass: p50 1.300 ms / p95 1.833 ms.
- WebRTC: jitter-buffer ~7.65–9.17 ms/frame (2 live Phase-13 captures); ≈30–40 ms composed localhost end-to-end (Phase-13, RTC-05).
- tile rides the SAME single-writer WS envelope pump as ws-binary and forces a full-tile keyframe on navigation (Session.ForceKeyframe -> next frame is a full-tile refresh), so its navigation settle ≈ ws-binary glass-to-glass (one full-tile refresh delivered over the same PERF-04-instrumented path). Not re-measured here — referenced.
- Refs: docs/benches.md; perf/BASELINE.md (glass-to-glass 1.300/1.833 ms); perf/BENCHMARKS.md Phase 13 (WebRTC receive-path latency).
- Caveat: tc/netem is unavailable on this host, so these are localhost (unshaped-loopback) latencies, not link-shaped glass-to-glass. A rigorous cross-transport shared-clock netem run is the remaining manual rigour (docs/benches.md GAP #2).

## No-freeze convergence (re-reported)

- PASS — after forced mid-session mailbox drops the client canvas reconciles to pixel-correct once the periodic full-tile refresh fires (the falsifiable no-freeze gate), proven end-to-end in a real browser.
- Forced loss (W): W = a burst of 300 valid full-frame envelopes flooding the capacity-1 latest-wins mailbox far faster than the single-writer pump can drain, forcing it to drop undelivered envelopes (Metrics FramesDropped > 0 asserted).
- Refresh bound: the periodic full-tile refresh interval (RefreshFrames = 6 in the test); the canvas is polled until pixel-correct within that window.
- Test: internal/server/tile_integration_test.go:TestTileBrowserDropConvergence (Phase 23, D-08b/D-07).
- Caveat: tc/netem is unavailable, so convergence-under-loss is proven with PROGRAMMATIC drops (the latest-wins mailbox draining under a burst), exactly as perf/BASELINE.md documents; a real netem ≥W run is an optional manual confirmation (D-03/D-07).

## Methodology

- Hermetic: reads only the committed perf/corpus-tiles/ PNG frames; binds no port, opens no browser, touches no network (like perf/cmd/vp8bench / tilebench).
- Source of truth = the near-lossless PNG corpus (16 frames/regime). All three transports encode the IDENTICAL decoded pixels, so the byte + CPU + SSIM comparison is apples-to-apples and shares one SSIM reference.
- bytes/frame: tile = the REAL internal/tile.Sink changed-tile envelope wire size (meta manifest + concatenated tile blobs), read by draining the Sink's capacity-1 latest-wins mailbox per frame (tile.Options{} — no periodic refresh, so bytes are pure change-driven delta traffic; the RefreshFrames/RefreshInterval reliability refresh is excluded for apples-to-apples delta accounting). ws-binary = the REAL WSBinarySink envelope (frame_meta + full-frame JPEG-q70). WebRTC = the VP8 stream size (keyframe + P-frames).
- server encode+hash CPU: p50/p95 CPU-ms/frame via perf/cpumsframe (numpy R-7 percentiles, warm-up-trimmed). tile = full Sink.SendFrame pipeline; ws-binary = full-frame q70 encode only; WebRTC = JPEG/RGBA->I420->VP8 transcode.
- worst-case client decode+composite CPU: measured on the navigate regime (≈100% tiles change) — tile decodes every tile + composites; ws-binary/WebRTC decode one full frame. A documented server-side proxy of the client cost.
- text SSIM: perf/imgquality.SSIM of each transport's decoded output vs the near-lossless source, on the text-dominant frame auto-selected by measured <=256-colour tile fraction (partial-repaint on this corpus).
- navigation latency + no-freeze convergence: re-reported (not re-measured) from docs/benches.md + the Phase-13/Phase-23 results.

## Caveats (honest reporting, D-03)

- tc/netem is UNAVAILABLE on this host (the documented perf-harness condition, perf/BASELINE.md / D-03). Bytes are measured from the committed corpus frames (loopback captures); loss-dependent numbers use programmatic drops, not shaped links. The tile-vs-WebRTC byte comparison is reported honestly: tile can LOSE bytes to VP8 on high-motion regimes (navigate/scroll) while WINNING pixel clarity on text (lossless PNG tiles).
- perf/imgquality.SSIM is a non-overlapping 8x8-window luma SSIM (standard C1/C2), a compact deterministic approximation of Wang et al. MS-SSIM — NOT a full 11x11 Gaussian-windowed implementation. Read the SSIM numbers as that approximation.
- ws-binary server CPU is the modeled full-frame q70 encode; production ws-binary passes through the CDP-encoded JPEG (the encode happens in Chromium's capture), so its real Go-side encode CPU is ~0 — the q70-encode figure is the apples-to-apples full-frame-encode cost vs tile's in-Go per-tile encode.
- WebRTC/VP8 CPU includes the RGBA->I420 per-pixel conversion because the near-lossless source is RGBA; the production JPEG->I420 fast path is cheaper (see perf/vp8-transcode-gate.json). VP8 BYTES are unaffected by the I420 fill path (same pixels -> same VP8 output).
- VP8 client-decode + SSIM use forced keyframes so each frame is self-contained (internal/vp8.Decode is stateless).

_Objective measurement only (PERF-06). The default-transport decision is plan 25-02; this harness changes no shipped default._
