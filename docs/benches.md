# GlassGate — live UAT benchmark log

Captured during a UAT session on this exact host (AMD Ryzen 9 7950X3D 16-Core,
32 threads), re-running the committed `perf/` tooling live rather than trusting
the checked-in reports alone, plus an ad-hoc client-decode investigation that
led to a real code fix (see "Fix implemented" below) and a full rebench
afterward. This file exists so these results aren't lost across sessions —
re-run the commands below to refresh it.

_Captured: 2026-07-07. Rebenched same day after the client-decode fix._

## Reproduce

```
go run ./perf/cmd/codec    -corpus perf/corpus -out /tmp/perf-live -iters 20
go run ./perf/cmd/compare  -out /tmp/perf-live -runs 3 -duration 6s
```

(WebRTC jitter/latency numbers below came from a live browser capture — see
"WebRTC jitter/latency" — not yet a scripted `perf/cmd/*` tool.)

## Full table — codec × transport × WebRTC (rebenched after the client-decode fix)

| Config | Transport (wire) | WebRTC | Bytes/frame | Encode/Transcode CPU (p50/p95 ms) | SSIM | PSNR (dB) | Jitter buffer delay | Client decode | fps |
|---|---|---|---|---|---|---|---|---|---|
| ws-base64 (JSON) | base64 text | off | 22,146 wire / 16,536 jpeg | marshal 0.0244 | 1.0000 | 79.5* | n/a | 0.47–0.53ms p50 | 13.1–13.3 |
| ws-binary | binary + meta | off | 16,465 wire / 16,374 jpeg | marshal 0.0098–0.0039 (~2.5–6× lower than base64 across runs) | 1.0000 | 79.5* | n/a | **0.42–0.78ms** (floor-robust agg, 2 fresh runs) | — |
| webrtc/VP8 @2000kbps | RTP/UDP | on | 17,205 | transcode 18.28–19.25 / 29.51–29.95 | 0.9994 | 56.75 | 7.65–9.17 ms/frame (2 live captures) | n/a (video element) | 13–14 decoded, ~74.7–75.3ms cadence |
| jpeg q70 (codec-only) | — | — | 26,131 | transcode 16.05–16.41 / 24.77–24.94 | 1.0000 | 79.5* | — | — | — |
| webp q70 (codec-only) | — | — | 11,612 | transcode 41.51–43.61 / 68.13–70.63 | 0.9966 | 35.28 | — | — | — |

\* 79.5dB at q70 is a near-lossless JPEG-of-JPEG re-encode artifact, not a
general JPEG PSNR figure — use the matched-bitrate table below for an honest
codec comparison.

**Client decode, before vs after the fix (same official `perf/cmd/compare`
harness, `binaryFloorRobustAggMs`):**

| | Before (createImageBitmap) | After (base64+Image) |
|---|---|---|
| ws-binary client decode | 2.12ms | **0.42–0.78ms** |
| vs ws-base64 (0.47–0.53ms p50) | binary ~4–4.5× SLOWER | binary now **comparable or faster** |

ws-binary now wins on all three axes simultaneously: wire bytes, server CPU,
**and** client decode — it no longer trades decode latency for the other two.

### Matched-bitrate 3-way (all ≈16.5KB — the real apples-to-apples comparison)

| Codec | Setting | Bytes | SSIM | PSNR |
|---|---|---|---|---|
| JPEG | q40 | 21,957 | 0.9994 | 46.38 dB |
| WebP | q80 | 14,072 | 0.9966 | 35.33 dB |
| **VP8** | **2000kbps** | **17,205** | **0.9994** | **56.75 dB** |

**Bottom line:** ws-binary beats ws-base64 on wire bytes (−25.7%) and server
CPU (~2.5–6× lower marshal cost across runs) for the fallback path, **and**
(after the fix) client decode is now comparable to or better than base64's.
VP8/WebRTC beats both JPEG and WebP on quality-at-matched-bytes (PSNR 56.75dB
vs 46.4/35.3) with ~8ms/frame jitter and ~75ms display cadence. This is why
the WS/WebRTC escape-hatch family ships WebRTC-on (primary) + ws-binary (fallback); as of **v4.0** the shipped top-level default is `tile` (see the v4.0 note under "Fix implemented" below and the committed baseline `perf/tile-comparison.{json,md}`).

### Raw artifacts

- `/tmp/perf-live/codec-comparison.json` — full JPEG/WebP/VP8 quality sweep.
- `/tmp/perf-live/compare-09-binary-vs-base64.json` — full ws-binary vs base64
  capture (`assertions.negotiationOK: true` after the harness fix below).

### Perf-harness bug found + fixed during this session

First live run of `compare` **failed** its own negotiation assertion
(`auto` picked `webrtc` instead of `ws-binary`). Root cause: `perf/runner.go`'s
shared harness (`baselineConfig`, used by both the Phase-8 baseline tool and
this Phase-9 compare tool) builds from `config.Defaults()` and never touched
WebRTC — so it silently inherited WebRTC-on-by-default (added later, Phase
12/13), which pre-empts the WS negotiation this tool exists to test. Fixed:
`cfg.WebRTC.Enabled = false` in `baselineConfig` (perf/runner.go), with a
comment explaining why. Reran clean: `assertions: byteReduction=true
marshalDrop=true negotiation=true`, `autoClientSelectedTransport: "ws-binary"`.
`go build`/`go vet`/`go test ./perf/...` all green after the fix; production
code untouched (perf tooling only).

## Client decode cost: why binary shows HIGHER per-frame decode latency than base64

Raised during UAT: the table above shows ws-binary's client decode (2.15ms)
costing *more* than base64's (0.57ms), despite binary needing less total work
(no base64-decode step). Investigated live with an isolated micro-benchmark
(real Chromium, a real corpus frame — `perf/corpus/frame-000.jpg`, 15,379
bytes raw / 20,508 base64 chars) rather than theorizing:

1. **Naive decode-only timing** (`Image.onload` vs `createImageBitmap` promise):
   `Image`/data-URI: mean 0.0075ms (suspiciously fast — flagged as likely a
   lazy-decode artifact, not a true measurement, before trusting it).
2. **Full pipeline including canvas paint** (to check whether `Image.onload`
   defers real decode work to paint time): `onloadToDraw` measured ~0ms too
   (mean 0.0035ms) — **ruled out** the lazy-decode theory. `Image.onload`
   really is a full-decode signal here; total decode+paint ≈0.21ms mean.
   `createImageBitmap` path: `readyToDraw` ~0ms, total ≈3.44ms mean — the cost
   is entirely in getting bytes → ready bitmap, not in painting it.
3. **Isolating Blob construction from the createImageBitmap call** (build the
   `Blob` once outside the timing loop): construction alone ≈0.09ms mean —
   cheap, not the bottleneck. `createImageBitmap` on the shared blob: ≈2.57ms
   mean — barely different from the fresh-blob case. Ruled out Blob
   construction as the cost, but "off-main-thread dispatch" was still a LABEL
   for the remaining cost at this point, not a proven mechanism — see step 4.
4. **Decisive isolation** (4 variants, same corpus frame, N=150 each):

   | Variant | Mean | What it shows |
   |---|---|---|
   | `createImageBitmap(blob)`, default options | 2.71ms | baseline |
   | same, `colorSpaceConversion:'none', premultiplyAlpha:'none'` | 4.52ms (slower) | rules out color/alpha management as the cost |
   | `img.decode()` (explicit native decode promise) | 0.027ms | confirms, via a second independent API, native decode really is ~0ms-scale here |
   | `createImageBitmap(alreadyDecodedImageElement)` — **zero bytes to decode** | **2.06ms** | the decisive result |

   The last row is decisive: feeding `createImageBitmap` an *already-decoded*
   `HTMLImageElement` (no JPEG decoding needed at all) still costs ~2ms —
   almost as much as decoding from raw encoded bytes (2.71ms). **The cost has
   nothing to do with JPEG decoding.** It is a fixed cost of
   `createImageBitmap()` producing the `ImageBitmap` object itself, paid on
   every call regardless of input. `ImageBitmap` is a transferable,
   GPU-backable resource in Chromium's architecture — creating one most
   likely means a round-trip to allocate GPU/shared-memory-backed storage,
   independent of whatever pixel data goes into it; `Image`/`.decode()` never
   creates that kind of resource, so it skips this fixed cost entirely.
   **Caveat stated plainly:** "GPU/compositor round-trip" is the best-supported
   inference from what this isolation rules in/out (decode-independent, ~2ms
   fixed, present even with zero bytes to decode) — this was not confirmed via
   Chromium-internal tracing. What IS proven, not inferred: the cost is
   decode-independent and intrinsic to ImageBitmap object creation itself.

**Follow-up isolation (this ruled out "createImageBitmap is just slow"):**

| Path | Mean | What it shows |
|---|---|---|
| `createImageBitmap(blob)` | 3.08ms | current impl at the time |
| `Image` + `URL.createObjectURL(blob)` — **no base64 anywhere** | 3.65ms (slower!) | `<img>` is ALSO slow via a `Blob`/`blob:` URL — it's not "createImageBitmap slow, Image fast" |
| `Image` + base64 data-URI, **including** the `btoa` encode cost | 0.22ms | the actual fast path |

**Corrected root cause:** the fast path is specifically `data:` URIs, not `<img>` decode in general — `data:` URIs are parsed and decoded inline by the renderer; both `createImageBitmap(blob)` and `Image`+`blob:`-URL route through Chromium's Blob-registry/URL-loader machinery (a resource-loading subsystem with real overhead even for a purely local Blob), which is the actual shared cost between those two paths despite them using different decode APIs.

## Fix implemented: client decode switched to base64 + Image (2026-07-07)

Given the above, `web/client.js`'s `handleBinaryFrame` (ws-binary transport)
now re-encodes the received raw bytes to base64 client-side and decodes via
the same `Image`/data-URI path as the base64 transport, instead of
`createImageBitmap(Blob)`. `bytesToBase64` chunks at 32K chars to stay under
`String.fromCharCode.apply`'s call-stack argument limit for larger frames.
The stale `typeof createImageBitmap === "function"` capability gate in
`handleCaps` was removed — decoding no longer depends on that API, and
`Image`/`btoa` are universally supported, so there's no meaningful capability
check left to make.

**Trade-off made explicit:** this moves decode from off-main-thread
(`createImageBitmap`) to on-main-thread (`btoa` loop + `Image` decode). Judged
worth it given the load-tested numbers below, but it is a real, deliberate
reversal of the prior documented architecture choice.

**Validated under sustained load** (not just isolated single-frame timing):
15s real-time run against a continuously-repainting workload, ws-binary
forced, WebRTC off, **226 concurrent mouse/wheel input events** fired
throughout (~15/sec) to contend for the main thread:

- Client decode aggregate: **721 frames, 493.8ms total → 0.685ms/frame
  average** — ~3× better than the old `createImageBitmap` baseline (2.15ms
  floor-robust agg), higher than the isolated single-frame test (0.22ms) as
  expected once concurrent input/WS-parse work is competing for the main
  thread — an honest real-world number, not the best-case isolated one.
- Session stayed `status: ready` throughout; no freeze, no dropped
  connection, despite the added main-thread work.
- Server-side unaffected (client-only change): `deliveredFPS: 13.16`
  (≈15fps cap, correctly enforced), `marshalMs p50: 0.00375`, `sendMs p50:
  0.0498` — matches the pre-change baseline.

Verified: `go build`/`go vet`/`go test ./...` (whole repo, `-p 1`) green, both
build legs (cgo + `CGO_ENABLED=0`) clean, before and after the change.

**Why ship binary anyway despite the ORIGINAL higher per-frame client cost**
(kept for the historical record — largely superseded by the fix above, but
the framing is still the right way to reason about transport trade-offs):
it's a different bottleneck being optimized. Server marshal CPU and wire
bytes matter for scaling *N concurrent sessions* (the actual constraint — one
server, many clients); client decode cost is paid *per client*. This is also
honest grounds for why, *within the WS escape-hatch family*, `--transport` uses
`auto` rather than hard-forcing binary: on a client where decode latency (not
server CPU) is the actual bottleneck, base64 would still be worth re-measuring.
(As of **v4.0** the shipped top-level default is `tile` — see the committed
baseline `perf/tile-comparison.{json,md}`; this base64-vs-binary reasoning
governs the WS fallback family, not the default path.)

## v4.0 UAT: WebSocket transports (ws-binary vs tile) vs WebRTC — quality, bandwidth, jitter (2026-07-09)

Live three-server A/B/C UAT on this host, driven through the browser thin client
(headless Chromium client → per-session server-side headless Chromium), **not**
the `perf/cmd/*` harness — an operator-eyes comparison of the shipped transports
on real BBC content.

_Captured: 2026-07-09. Binary: `CGO_ENABLED=1 go build ./cmd/ssbp` (libvpx 1.15.0
+ libwebp 1.5.0 dynamically linked)._

### Setup — three concurrent servers, same page + viewport

| Port | Flags (beyond `--headless --metrics --start-url https://www.bbc.com`) | Negotiated (verified `window.__ggTransport`) |
|---|---|---|
| 8090 | `--transport ws-binary --webrtc=false` | `ws-binary` — full JPEG frame per change, over WS |
| 8091 | `--transport auto --webrtc=true` | `webrtc` — VP8 media track (WS = signaling only) |
| 8092 | `--transport tile --webrtc=false` | `tile` — dirty tiles over WS, near-lossless PNG capture |

Viewport 1366×768, `streaming.quality 70`, `max_fps 15`; WebRTC leg VP8 @6000kbps.
Transport negotiation confirmed live: `caps.webrtc = cfg.WebRTC.Enabled &&
transport != "tile"` (`internal/server/websocket.go:106`), so the tile default
suppresses the WebRTC cap and the client never opts in.

### Subjective (operator)

- **ws-binary ≈ tile** on image quality — near-indistinguishable on BBC.
- **Both WS transports > WebRTC** on static/browsing sharpness *and* navigation
  snappiness. WebRTC is two lossy stages (CDP JPEG → I420 4:2:0 → VP8) plus a
  keyframe + bitrate-ramp settle on every full-page change; the WS family is
  single-stage and shows the new frame as soon as it arrives. WebRTC only pulls
  ahead on sustained video motion (its intended role; tile hands off to it
  adaptively — ADAPT-01).

### Measured: ws-binary vs tile (controlled, identical driven workload)

Fresh sessions, run concurrently on the same timeline: **10 s idle → ~13.5 s
scripted scroll** (15× wheel `deltaY 500` @ 800 ms on the canvas). Bandwidth =
server `/debug/metrics` `bytesSentTotal` deltas; jitter = client `__ggMetrics`
inter-frame `arrival` deltas.

| Metric | ws-binary | tile |
|---|---|---|
| Idle 10 s (bytes / frames) | 0 KB / 0 | 0 KB / 0 |
| Scroll bandwidth | 3251 KB · 1969 kbps | 2954 KB · 1789 kbps |
| Scroll frames / fps | 31 / 2.29 | 28 / 2.07 |
| Scroll wire size/frame (p50) | 106,539 B | 99,984 B |
| Scroll jitter ms (stdev / p50 / p95) | 290 / 282 / 801 | 296 / 308 / 833 |
| Server CPU/frame — marshal (p50 / p95) | 0.0043 / 0.0058 ms | 34.6 / 53.3 ms |

### Findings

1. **Idle: identical (both 0 bytes, 0 frames).** CDP screencast is change-driven
   — neither transport sends anything on a settled page. (Corrects the intuition
   that ws-binary continuously streams full frames.)
2. **Scroll: near-tie on bandwidth (~9%) and identical jitter.** A full-viewport
   scroll repaints ~every tile, so tile's dirty-rect advantage collapses;
   per-frame payloads are equal and tile's small total edge is just 3 fewer
   frames. Jitter under this workload is dominated by page repaint/encode cost
   (~2 fps, well under the 15 cap), not the wire format — p95 ≈ the 800 ms scroll
   cadence for both.
3. **CPU is the real divergence:** tile costs ~35 ms/frame server marshal
   (per-tile diff/classify/encode) vs ws-binary's ~0.004 ms (a pass-through of
   the CDP JPEG). Invisible at ~2 fps on a heavy page; on a light high-fps page
   it eats the ~66 ms/frame budget (15 fps) and can cap framerate / add latency —
   ws-binary can be *smoother* there.
4. **Not quantified this session:** tile's design win is *localized*-change
   bandwidth (caret / spinner / small widget → a few changed tiles vs a full
   ~100 KB frame). Idle and a nav-hover attempt produced no repaint on BBC (0
   frames both), and full-viewport scroll is the opposite extreme — so this
   session brackets the middle without hitting tile's best case. A controlled
   local page with one small animated element is needed for a hard number.

**Bottom line (browsing/scroll on BBC-class pages):** ws-binary and tile are
near-equivalent on quality, bandwidth, and jitter; ws-binary is far cheaper on
server CPU. Tile earns its default status specifically on (a) near-lossless
still-image sharpness and (b) localized-change bandwidth — neither of which a
full-viewport-scroll workload exercises. WebRTC stays reserved for sustained
video motion. This is consistent with the shipped posture: `tile` default,
ws-binary as the always-available WS fallback, WebRTC-for-video via ADAPT-01.

### Reproduce

```
CGO_ENABLED=1 go build -o /tmp/ssbp-uat ./cmd/ssbp
# distinct session roots so two servers don't share /tmp/ssbp/sessions:
printf 'sessions:\n  root_dir: /tmp/ssbp/ws\n'   > /tmp/ssbp-ws.yaml
printf 'sessions:\n  root_dir: /tmp/ssbp/tile\n' > /tmp/ssbp-tile.yaml
/tmp/ssbp-uat --config /tmp/ssbp-ws.yaml   --listen 127.0.0.1:8090 --transport ws-binary --webrtc=false --headless --metrics &
/tmp/ssbp-uat --config /tmp/ssbp-tile.yaml --listen 127.0.0.1:8092 --transport tile      --webrtc=false --headless --metrics &
# open each server's / in a browser, then read live server counters:
curl -s http://127.0.0.1:8090/debug/metrics   # counts.bytesSentTotal, localhost_valid.wireSizeBytes/marshalMs, counts.framesDelivered
# client-side jitter: window.__ggMetrics — per delivered frame {seq, serverTS, arrival, rendered}
```
