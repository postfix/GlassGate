# GlassGate — recommended production configuration

The bench-backed answer to "what settings should I actually run?" Every claim
here cites a measurement in `docs/benches.md` or a test run in this session —
none of this is asserted from first principles.

## The optimal configuration is the shipped default

```
./ssbp                                    # no flags needed — this IS the recommendation
```

Explicitly, that's:

| Setting | Value | Why |
|---|---|---|
| `webrtc.enabled` | `true` (default) | The adaptive video-mode target (v4.0): the `tile` default hands sustained video off to WebRTC/VP8 (Phase 24), so keep it enabled. Best quality-at-matched-bytes of any codec measured (PSNR 56.75dB vs JPEG 46.4 / WebP 35.3 at ~16.5KB/frame) and lowest jitter (~8ms/frame). |
| `webrtc.bitrate_kbps` | `6000` (default, raised 2026-07-07) | The original 2000kbps (Phase-11 keyframe-only sweep) plateaus for STATIC quality, but under sustained scroll motion it quantizes ~39% harder than idle (QP ~70→~98, measured via `qpSum`/`framesDecoded`) — real, visible blockiness. 6000kbps keeps scroll-period QP (~21) below the old idle QP (~70), at ~3× bandwidth cost during motion only (idle bandwidth is nearly unaffected — the rate controller doesn't spend it when content isn't changing). |
| `streaming.transport` | `tile` (default, v4.0) | The dirty-tile transport is the shipped default (ratified against the WS/WebRTC paths — see the committed baseline `perf/tile-comparison.{json,md}`). On detected sustained video the Phase-24 adaptive detector hands the session off to WebRTC/VP8, reverting on settle. `auto`/`ws-binary`/`ws-base64` remain available via config as the operator escape hatch (see the fallback notes below — within the WS family, prefer `auto` over hard-forcing `ws-binary`). |
| `streaming.format` | `jpeg` (default) | Zero-cost passthrough (CDP already emits JPEG); keeps the `CGO_ENABLED=0` build shippable. `webp` costs ~2.7× more encode CPU (41.5ms vs 16ms transcode) for 30-55% smaller frames — only worth it if you are bandwidth-constrained, not CPU-constrained. |
| `streaming.quality` | `70` (default) | SSIM 1.0000 at this quality (effectively lossless vs the CDP source); higher quality buys negligible fidelity for real bytes. |
| `browser.isolation` | `shared` (default) | Resource-efficient (one Chromium process, N incognito contexts); accepted crash-blast-radius trade documented in `docs/persistence-threat-model.md`, mitigated by session persistence if enabled. |
| `clipboard.enabled` | `true` (default, v5.0) | Transparent copy/paste is on by default **but inert under `shared` isolation** (CLIP-04): the shared process-global clipboard buffer would leak across sessions, so the bridge stays off there (`caps.clipboard=false`). To actually get clipboard, set **`browser.isolation: process`** (dedicated per-session Chromium processes with isolated buffers). That is a deliberate resource/crash-blast-radius trade — pick it only if you need transparent clipboard. Native-equivalent pastejacking residual (text/plain-only, capped, logged) → future DLP milestone. |

**Not config flags — shipped code fixes as of 2026-07-07, rebuild if you're on
an older build:**
1. Client decode: base64 + `Image` instead of `createImageBitmap`
   (`web/client.js`, `handleBinaryFrame`) — see `docs/benches.md`.
2. **Mouse input while WebRTC is active** (`web/client.js`, `showVideo`) — a
   real, severe bug found via UAT: `showVideo()` set `canvas.style.display =
   "none"` when the WebRTC `<video>` connects, but EVERY mouse listener
   (`mousemove`/`mousedown`/`mouseup`/`wheel`) is bound to the canvas. A
   `display:none` element is removed from hit-testing entirely, so `<video>`'s
   `pointer-events:none` (meant to let clicks "pass through to the canvas
   underneath", per `style.css`'s own comment) had nothing to pass through
   to — **every click, scroll, and in-page navigation attempt was silently
   swallowed whenever WebRTC was the active transport** (the default,
   primary path). Fixed: the canvas now stays `display:block` always; the
   opaque, full-size video simply covers it visually. Confirmed via UAT this
   was the root cause of "in-page navigation doesn't work". Separately,
   `README.md`'s "Using the client" section documented a URL
   bar/toolbar/Ctrl+L that never existed in the shipped UI (pure kiosk mode
   by design) — that was a doc bug, now corrected there; it was a red
   herring for the actual navigation defect, not the cause of it.

## The fallback chain, and why it's robust — tested, not asserted

```mermaid
graph LR
    A[Client connects] --> B{WebRTC negotiates?}
    B -->|yes| C[WebRTC / VP8<br/>primary — best quality]
    B -->|no / fails mid-session| D{Client can decode<br/>off createImageBitmap?}
    D -->|always true now| E[ws-binary<br/>auto-negotiated]
    D -->|forced by operator| F[ws-base64<br/>universal fallback]
    C -->|connectionstatechange:<br/>failed/disconnected/closed| E
```

Three tiers, each **live-tested this session**, not just read from the code:

1. **WebRTC (primary).** Opened a real session against a continuously-repainting
   workload: negotiated in <1s, `window.__ggTransport === "webrtc"`,
   `status: connected (webrtc)`.
2. **ws-binary (automatic mid-session fallback).** Injected a
   `RTCPeerConnection` stub (via `page.evaluateOnNewDocument`, before
   `client.js` loads) that lets signaling succeed normally but flips
   `connectionState` to `"failed"` 800ms later — simulating a realistic
   real-world failure (ICE/DTLS blocked by a restrictive firewall/NAT,
   *after* signaling already succeeded), not a total-incompatibility case.
   Result: client correctly called `fallbackToWS()`,
   `window.__ggTransport` flipped to `"ws-binary"`, canvas became visible
   again, and **321 real frames** kept decoding post-fallback at **~1.03ms/frame**
   (consistent with the fixed decode path — see `docs/benches.md`). No blank
   screen, no stall.
3. **ws-base64 (universal ultimate fallback).** Forced `--transport ws-base64
   --webrtc=false` server-side. Confirmed `window.__ggDecodeAgg.count === 0`
   (zero binary frames ever arrived — the server-side force is real, not just
   a client preference) while the canvas kept rendering live, non-blank
   content (verified via direct pixel sampling) through the base64 `"frame"`
   JSON path. Client still *requests* ws-binary via `select_transport`
   (`window.__ggTransport` reads `"ws-binary"` — that's the client's ask, not
   what's delivered; `TestForcedModeIgnoresSelect` in
   `internal/server/transport_negotiation_test.go` covers this same
   ask-vs-delivered distinction at the unit level) — the server's forced
   override wins, proving the operator escape hatch works.

## Verify this yourself

```bash
# Primary + fallback both come from the same default build — no special flags:
./ssbp --headless=true

# Force the bottom tier to test the escape hatch:
./ssbp --headless=true --webrtc=false --transport ws-base64

# Full bench suite (codec + transport, ~4 min):
go run ./perf/cmd/codec   -corpus perf/corpus -out /tmp/perf-live -iters 20
go run ./perf/cmd/compare -out /tmp/perf-live -runs 3 -duration 6s
```

## What NOT to do

- **Don't hard-force `--transport ws-binary`.** `tile` is the shipped default
  (v4.0); if you drop to the WebSocket escape hatch, prefer `auto` over forcing
  `ws-binary` — `auto` reaches the same outcome in practice (every modern
  browser negotiates up) while keeping the base64 escape hatch alive for
  anything that can't. Forcing binary removes tier 3 entirely.
- **Don't switch to `--codec webp` by default.** It only wins on bytes, not
  CPU — only reach for it under a genuine bandwidth constraint, and re-measure
  with `perf/cmd/codec` on your own corpus first.
- **Don't disable WebRTC "for simplicity."** It's the best-quality,
  lowest-jitter path and it degrades gracefully on its own — disabling it
  server-side permanently forfeits quality for a robustness property the
  fallback chain already provides for free.
