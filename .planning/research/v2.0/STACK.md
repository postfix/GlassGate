# Stack Research

**Domain:** Go server-side browser gateway — v2.0 "Streaming Performance & WebRTC"
**Researched:** 2026-07-05
**Confidence:** HIGH (all library/API claims below verified against primary source: library Go source, official CDP protocol docs, pkg.go.dev)

> Scope: ONLY v2.0-new streaming concerns — WebRTC path, binary WS transport ("Option B"),
> codec (WebP vs JPEG), and the encode pipeline. v1.0 (sessions, SSRF, downloads, input,
> lifecycle) is out of scope and already shipped. WebRTC is a **coexisting** high-perf path;
> the binary-WS fallback stays always-available. Nothing here removes the WS path.

---

## Recommended Stack

### Core Technologies

| Technology | Version | Purpose | Why Recommended |
| ---------- | ------- | ------- | --------------- |
| `github.com/pion/webrtc/v4` | **v4.2.16** (latest, published 2026-06-28, MIT) | Go WebRTC stack: `PeerConnection`, local video track, SDP/ICE | Canonical pure-Go WebRTC impl; ships a `TrackLocalStaticSample` that packetizes encoded frames for us. No browser/native runtime needed on server. |
| `github.com/coder/websocket` | **v1.8.15** (already in `go.mod`) | Binary WS transport ("Option B") + SDP/ICE signaling tunnel | Already the project's WS lib; native `MessageBinary` write path, per-message read limit. No new dep. |
| CDP `Page.startScreencast` (via `go-rod/rod` v0.116.2) | Chromium protocol `tot` | Frame source (existing `internal/stream/screencast.go`) | Already integrated. **Emits `jpeg` or `png` ONLY** — see codec note below. This is the hard constraint that shapes the whole encode pipeline. |

### Supporting Libraries (encode pipeline — choose per path)

| Library | Version | Purpose | When to Use |
| ------- | ------- | ------- | ----------- |
| `github.com/pion/webrtc/v4/pkg/media` | bundled w/ v4.2.16 | `media.Sample{Data,Duration}` → `track.WriteSample` | Required for the WebRTC path; feed it VP8/H264/etc. encoded frames. |
| `github.com/pion/mediadevices/pkg/codec/vpx` | latest | libvpx (VP8/VP9) encoder wrapper | If encoding CDP frames → VP8 in Go for WebRTC. **cgo**, needs `libvpx-dev`. |
| `github.com/pion/mediadevices/pkg/codec/openh264` | latest | H264 encoder | Alternative to VP8. **cgo**, but openh264 is bundled as a static binary (no system `apt install`). |
| `github.com/kolesa-team/go-webp` | latest | Lossy+lossless WebP **encode** (libwebp binding) | WebP codec for the *binary-WS* path (Option B), if we want WebP over JPEG. **cgo**, needs `libwebp-dev`. |
| `github.com/chai2010/webp` | latest | WebP encode, **bundles libwebp C source** | WebP encode without a system `libwebp-dev` — but still **cgo** (needs a C compiler; blocks `CGO_ENABLED=0`). |
| `github.com/HugoSmits86/nativewebp` | latest | **Pure-Go** WebP encode | Only pure-Go WebP encoder. **VP8L lossless ONLY** — no lossy mode; poor fit for photographic browser frames (large output). Keeps `CGO_ENABLED=0` single-binary intact. |
| `golang.org/x/image/webp` | latest | WebP **decode only** | NOT an encoder (see "What NOT to Use"). Server has no need to decode; listed to prevent a wrong turn. |

### Development Tools

| Tool | Purpose | Notes |
| ---- | ------- | ----- |
| `CGO_ENABLED` env | Controls single-binary build | Any WebP-lossy or libvpx/x264 path forces `CGO_ENABLED=1` + a C toolchain in the build image and breaks trivial cross-compile. Keep JPEG/PNG/pure-Go paths on `CGO_ENABLED=0`. |
| `go build -tags nomicrophone` | Strip mediadevices audio cgo | Only relevant if pulling in `pion/mediadevices`; we don't need mic/camera drivers — use only its `pkg/codec/*` sub-packages. |

## Installation

```bash
# Core — WebRTC path
go get github.com/pion/webrtc/v4@v4.2.16          # brings pkg/media

# coder/websocket already present (v1.8.15)

# Encode pipeline — pick ONE strategy (see recommendations):
# (A) WebRTC VP8  (cgo, needs libvpx-dev):
go get github.com/pion/mediadevices/pkg/codec/vpx
#     apt install libvpx-dev
# (A') WebRTC H264 (cgo, static openh264, no apt):
go get github.com/pion/mediadevices/pkg/codec/openh264
# (B) WebP for binary-WS, lossy (cgo, bundled libwebp):
go get github.com/chai2010/webp
# (B') WebP pure-Go, lossless only (no cgo):
go get github.com/HugoSmits86/nativewebp
```

---

## Source-Verified Answers (per assignment question)

### 1. WebRTC in Go — `pion/webrtc`  [HIGH]

- **Version:** `v4.2.16` is the current stable release (pkg.go.dev + GitHub releases feed, published 2026-06-28, MIT).
  Import path is versioned: `github.com/pion/webrtc/v4`.
- **One-way server→browser video track — exact API** (from `examples/play-from-disk/main.go`, verbatim):
  ```go
  pc, _ := webrtc.NewPeerConnection(webrtc.Configuration{
      ICEServers: []webrtc.ICEServer{{URLs: []string{"stun:stun.l.google.com:19302"}}},
  })
  videoTrack, _ := webrtc.NewTrackLocalStaticSample(
      webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8}, "video", "pion")
  rtpSender, _ := pc.AddTrack(videoTrack)          // returns *RTPSender; drain its Read() for RTCP
  // per frame:
  videoTrack.WriteSample(media.Sample{Data: frame, Duration: dur})
  ```
- **`TrackLocalStaticSample` vs `TrackLocalStaticRTP`** (from `track_local_static.go`):
  - `TrackLocalStaticSample` accepts a `media.Sample` (encoded frame + duration) and **packetizes it for you** — on `Bind` it builds an `rtp.Packetizer` via `payloaderForCodec(codec)`, and `WriteSample` calls `packetizer.Packetize(sample.Data, ticks)`. **Use this** — you hand it whole encoded VP8/H264 frames.
  - `TrackLocalStaticRTP` accepts pre-formed `*rtp.Packet` (`WriteRTP`) — lower level; only needed if you packetize yourself. Not recommended here.
- **`media.Sample`** (from `pkg/media/media.go`): `struct{ Data []byte; Timestamp time.Time; Duration time.Duration; PacketTimestamp uint32; PrevDroppedPackets uint16; Metadata any; RTPHeaders []*rtp.Header }`. In practice set `Data` + `Duration`.
- **SDP offer/answer + ICE:** standard pion `PeerConnection` methods — `CreateOffer`/`CreateAnswer`, `SetLocalDescription`, `SetRemoteDescription` (`webrtc.SessionDescription`), `OnICECandidate(func(*webrtc.ICECandidate))`, `AddICECandidate(webrtc.ICECandidateInit)`. Since browser is the offerer and we the answerer (or vice versa), **tunnel `SessionDescription` and `ICECandidate` JSON as control messages over the existing WS** (`internal/server/websocket.go`) — no separate signaling server. Trickle ICE works by relaying `OnICECandidate` payloads both ways; or gather-complete then send one SDP if you prefer non-trickle.
- **`pion/mediadevices`:** it is a MediaDevices (`getUserMedia`/screen-capture) abstraction — **its capture side is OUT OF SCOPE** (our frames come from CDP, not a camera/screen driver). What IS useful: its `pkg/codec/{vpx,openh264,x264,svtav1}` cgo encoder wrappers, which are the realistic Go VP8/H264 encoders. You can use those encoder packages *without* the device drivers.

### 2. Feeding CDP frames into a pion track  [HIGH]

A pion video track needs an RTP-packetizable codec payload (VP8/VP9/H264/AV1). CDP gives us JPEG stills. Options:

- **(a) Encode JPEG → VP8/H264 in Go.** Decode JPEG (`image/jpeg`, stdlib) → `image.Image` → encode with a codec lib:
  - VP8/VP9 via `pion/mediadevices/pkg/codec/vpx` — **cgo, `apt install libvpx-dev`**.
  - H264 via `pion/mediadevices/pkg/codec/openh264` — **cgo, but openh264 ships as a bundled static binary** (no system package). Best "cgo but self-contained" option.
  - x264 (`pkg/codec/x264`) — cgo, needs `libx264-dev`.
  - AV1 (`svtav1`) — cgo, needs `libsvtav1enc-dev`.
  - **All real WebRTC video encoders are cgo.** There is no production-grade pure-Go VP8/H264 encoder. This is the central build-cost of the WebRTC path.
- **(b) Can Chromium/CDP emit VP8/H264 directly?** **NO.** `Page.startScreencast` `format` parameter **allowed values are `jpeg`, `png` ONLY** (CDP `tot` Page domain, method `Page.startScreencast`; `quality` applies to jpeg only). There is **no CDP API that emits an encoded VP8/H264/AV1 stream** — WebRTC inside the page is not exposed as a server-consumable encoded track over CDP. (Note: `Page.captureScreenshot` additionally allows `webp`, but that is single-shot, not the screencast stream.) So the encode MUST happen in Go.

**Recommendation for WebRTC path:** CDP `jpeg` screencast → `image/jpeg` decode → **VP8 encode via `mediadevices/pkg/codec/vpx`** (VP8 has the widest, simplest browser interop and best pion support) → `media.Sample` → `TrackLocalStaticSample.WriteSample`. Accept `CGO_ENABLED=1` for the build that enables WebRTC; keep a `CGO_ENABLED=0` build that ships WS-only if a pure-Go binary is required. openh264 is the fallback codec if a static-linked cgo binary is preferred over an apt dependency.

### 3. WebP encoding in Go  [HIGH]

- **`golang.org/x/image/webp` is DECODE-ONLY** — confirmed by source: the package contains only `decode.go`/`webp.go` wrapping `vp8`/`vp8l` decoders; there is **no `Encode` function**. (pkg.go.dev lists only `Decode`/`DecodeConfig`.)
- **Encode options:**
  | Lib | cgo? | System dep | Lossy? | Notes |
  |-----|------|-----------|--------|-------|
  | `chai2010/webp` | **yes** | none (bundles libwebp C src) | yes | Needs a C compiler at build (`GCC`/`MinGW`); blocks `CGO_ENABLED=0`. |
  | `kolesa-team/go-webp` | **yes** | `libwebp-dev` | yes | Cleaner API (`encoder.NewLossyEncoderOptions`), but dynamic-links system libwebp. |
  | `HugoSmits86/nativewebp` | **no (pure Go)** | none | **NO — VP8L lossless only** | Keeps single static binary + cross-compile; but lossless WebP of photographic browser frames is large & slower to produce than lossy JPEG at the same visual quality. |
- **cgo / single-binary tradeoff (explicit):** GlassGate ships as one Go binary. Any *lossy* WebP encoder is **cgo** → the build needs a C toolchain, `CGO_ENABLED=0` no longer works, and cross-compilation (e.g. build-on-amd64-for-arm64) needs a cross C toolchain. The only pure-Go option (`nativewebp`) is **lossless-only**, which negates WebP's usual bandwidth win for screen frames.

**Recommendation for the binary-WS (Option B) codec:** **Ship JPEG as the default Option-B codec** (stdlib `image/jpeg`, zero cgo, already the format CDP emits — no re-encode needed, just re-frame as binary). Treat WebP as an **optional, build-tag-gated** enhancement: if a lossy WebP win is desired, use `kolesa-team/go-webp` (cleanest API) behind a `//go:build webp_cgo` tag so the default binary stays `CGO_ENABLED=0`. Do **not** adopt `nativewebp` for frame streaming — lossless is the wrong tradeoff for photographic content. Net: WebP is not worth breaking the pure-Go build for Option B; JPEG binary frames are the pragmatic default, and the real quality/bandwidth leap is WebRTC/VP8, not WebP.

### 4. `coder/websocket` v1.8.15 binary API  [HIGH]

- **Send binary (Option B):** `func (c *Conn) Write(ctx context.Context, typ MessageType, p []byte) error` with `typ = websocket.MessageBinary` (`MessageBinary` is the 2nd `MessageType` const in `conn.go`; `MessageText` is 1st). Single-frame write; honors the project's existing single-writer discipline. For streaming a message use `Conn.Writer(ctx, MessageBinary) (io.WriteCloser, ...)`. **`wsjson.Write` is JSON-only** (text) — keep it for control/signaling messages (SDP/ICE), use raw `Write`+`MessageBinary` for frames.
- **Read limit for large frames:** `func (c *Conn) SetReadLimit(n int64)`. **Default is `32768` bytes** (`defaultReadLimit`); a large frame or a big inbound control message will hit `ErrMessageTooBig` and close with `StatusMessageTooBig`. Since the server mostly *sends* frames, the limit matters for **inbound** messages (input events, SDP/ICE — SDP can exceed 32 KiB with many candidates). Raise it (e.g. `SetReadLimit(1<<20)`) or `SetReadLimit(-1)` to disable. Set this on the session's `Conn` at accept time.

### 5. Client-side APIs  [HIGH — standard web platform]

- **WebRTC:** `RTCPeerConnection` — `pc.setRemoteDescription(offer)` / `pc.createAnswer()` / `pc.setLocalDescription(answer)`, `pc.onicecandidate = e => sendOverWS(e.candidate)`, `pc.addIceCandidate(cand)`, `pc.ontrack = e => videoEl.srcObject = e.streams[0]`. Server track is rendered by attaching the inbound `MediaStream` to a `<video>` element (not the `<canvas>` — WebRTC decodes in the browser natively). Exchange SDP/ICE as JSON over the existing WS control channel.
- **Binary WS frame decode (Option B):** on `ws.onmessage` with `event.data` an `ArrayBuffer`/`Blob` → `createImageBitmap(new Blob([data], {type:'image/jpeg'}))` → `ctx.drawImage(bitmap, 0, 0)` onto the existing `<canvas>` (`web/client.js`). `createImageBitmap` decodes off the main thread and is faster than the current base64→`Image`→`drawImage` path; set `ws.binaryType = 'arraybuffer'` to avoid the Blob hop. This reuses the current canvas draw integration point.

---

## Integration Points (respect, don't rewrite)

| File | v2.0 role |
| ---- | --------- |
| `internal/stream/screencast.go` | CDP screencast loop — add a branch that hands decoded frames to the VP8 encoder (WebRTC) or re-frames JPEG bytes as binary (Option B), instead of base64-in-JSON. |
| `internal/server/websocket.go` | Single-writer WS — add `MessageBinary` frame writes + SDP/ICE control-message tunneling; call `SetReadLimit` for large inbound SDP. |
| `web/client.js` | Add negotiation: try WebRTC (`RTCPeerConnection` + `<video>`), fall back to binary-WS (`createImageBitmap`→canvas). |
| `internal/session/*` | Hold per-session `*webrtc.PeerConnection` + track, or the WS transport, keyed to lifecycle. |
| `internal/config/config.go` | Flags: enable-webrtc, STUN/TURN URLs, Option-B codec (jpeg default), read-limit. |
| `web/embed.go` | Embed updated client assets. |

## Alternatives Considered

| Recommended | Alternative | When to Use Alternative |
| ----------- | ----------- | ----------------------- |
| pion VP8 (`mediadevices/pkg/codec/vpx`) | openh264 (`mediadevices/pkg/codec/openh264`) | Prefer a self-contained cgo binary (bundled static openh264) over an `apt install libvpx-dev` dependency. |
| pion VP8 | AV1 (`svtav1`) / VP9 | Only if bandwidth-critical and CPU budget high; slower encode, heavier cgo. VP8 is the safe default. |
| JPEG binary (Option B default) | `kolesa-team/go-webp` (lossy, build-tag) | Bandwidth-constrained deployments where a C toolchain in the build image is acceptable. |
| JPEG binary | `nativewebp` (pure Go) | Only if you specifically need WebP *and* must keep `CGO_ENABLED=0` *and* can tolerate lossless-only (large) frames — rarely worth it. |
| SDP/ICE over existing WS | Dedicated signaling endpoint | Not needed; reusing the WS control channel is simpler and already authenticated per-session. |

## What NOT to Use / Add

| Avoid | Why | Use Instead |
| ----- | --- | ----------- |
| `golang.org/x/image/webp` for encoding | **Decode-only** — has no `Encode` | `kolesa-team/go-webp` (cgo) or `nativewebp` (pure-Go lossless) |
| Expecting CDP to emit VP8/H264 | `Page.startScreencast` format is **jpeg/png only**; no CDP encoded-video API | Encode in Go from the JPEG stills |
| `pion/mediadevices` capture side (camera/screen/mic drivers) | Out of scope — frames come from CDP, not device drivers; pulls cgo mic deps | Import only `pkg/codec/*` sub-packages (add `-tags nomicrophone` if it sneaks in) |
| `nativewebp` for photographic frame streaming | VP8L **lossless only** → large files, negates WebP bandwidth benefit | JPEG (default) or lossy WebP via cgo if truly needed |
| Removing the base64-JSON path prematurely | v1.0 "Option A" is the safe legacy floor | Add binary/WebRTC as coexisting; negotiate, keep fallback |
| A separate WebSocket lib for binary | `coder/websocket` already does `MessageBinary` | Reuse existing `coder/websocket` v1.8.15 |
| `wsjson` for video frames | JSON/text only; base64 bloat is the very thing we're removing | `Conn.Write(ctx, websocket.MessageBinary, p)` |
| `RTCPeerConnection` DataChannel for the video | Reinvents RTP/pacing/congestion control WebRTC media tracks already give you | Use a media track (`ontrack` → `<video>`) |

## Stack Patterns by Variant

**If deployment MUST be a single static `CGO_ENABLED=0` binary:**
- WebRTC codec: not available (all Go video encoders are cgo) → ship **WS-only** (Option A JSON + Option B JPEG-binary). Skip WebRTC/WebP-lossy in this build.
- Because: no pure-Go lossy encoder exists for VP8/H264/lossy-WebP.

**If a C toolchain in the build image is acceptable (recommended for the perf milestone):**
- WebRTC path: CDP jpeg → `image/jpeg` decode → **VP8 (`vpx`)** → `TrackLocalStaticSample.WriteSample`; STUN configured, ICE/SDP tunneled over WS.
- Option B fallback: JPEG binary frames (no re-encode), `createImageBitmap`→canvas.
- Because: WebRTC/VP8 is the real latency+bandwidth win; JPEG-binary is the cheap always-on fallback.

## Version Compatibility

| Package | Compatible With | Notes |
| ------- | --------------- | ----- |
| `pion/webrtc/v4` v4.2.16 | Go 1.26 | Pure-Go core; only the *encoder* sub-libs (mediadevices/vpx…) add cgo. |
| `coder/websocket` v1.8.15 | Go 1.26 (already in go.mod) | `MessageBinary` + `SetReadLimit` present and stable. |
| `mediadevices/pkg/codec/vpx` | libvpx (system) | `CGO_ENABLED=1`; pkg-config must find `vpx.pc`. |
| `go-rod/rod` v0.116.2 | Chromium CDP `tot` | `startScreencast` jpeg/png confirmed against current protocol. |

## Sources

- https://pkg.go.dev/github.com/pion/webrtc/v4 — version v4.2.16, published 2026-06-28 [HIGH]
- https://github.com/pion/webrtc/releases (atom) — latest tag v4.2.16 [HIGH]
- https://raw.githubusercontent.com/pion/webrtc/master/track_local_static.go — TrackLocalStaticSample/RTP, WriteSample, packetizer [HIGH]
- https://raw.githubusercontent.com/pion/webrtc/master/pkg/media/media.go — media.Sample struct [HIGH]
- https://raw.githubusercontent.com/pion/webrtc/master/examples/play-from-disk/main.go — NewPeerConnection/NewTrackLocalStaticSample/AddTrack/WriteSample [HIGH]
- https://raw.githubusercontent.com/pion/mediadevices/master/README.md — codec list, all cgo; openh264 bundled-static; vpx needs libvpx-dev; nomicrophone tag [HIGH]
- https://chromedevtools.github.io/devtools-protocol/tot/Page/ — Page.startScreencast format allowed values jpeg/png only; captureScreenshot allows webp [HIGH]
- https://raw.githubusercontent.com/golang/image/master/webp/decode.go — x/image/webp is decode-only (no encoder) [HIGH]
- https://raw.githubusercontent.com/kolesa-team/go-webp/master/README.md — cgo, libwebp-dev, lossy encode API [HIGH]
- https://raw.githubusercontent.com/chai2010/webp/master/README.md — cgo, bundles libwebp, needs GCC [HIGH]
- https://raw.githubusercontent.com/HugoSmits86/nativewebp/master/README.md — pure-Go, VP8L lossless only [HIGH]
- https://raw.githubusercontent.com/coder/websocket/master/conn.go — MessageBinary/MessageText const, Write [HIGH]
- https://raw.githubusercontent.com/coder/websocket/master/write.go — Conn.Write / Conn.Writer [HIGH]
- https://raw.githubusercontent.com/coder/websocket/master/read.go — SetReadLimit, default 32768, -1 disables [HIGH]
- MDN RTCPeerConnection / createImageBitmap — standard web platform APIs [HIGH]

---
*Stack research for: Go server-side browser gateway — v2.0 streaming/WebRTC*
*Researched: 2026-07-05*
