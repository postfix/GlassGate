# Feature Research

**Domain:** Server-side remote-browser gateway — streaming transport & performance (GlassGate v2.0 "Streaming Performance & WebRTC")
**Researched:** 2026-07-05
**Confidence:** HIGH (transport / codec / instrumentation), MEDIUM (WebRTC end-to-end — pion API is source-verified but the frame→encoder→track glue is inferred from examples, not from GlassGate code that does not yet exist)

Scope note: this covers ONLY v2.0-new concerns — binary WS transport ("Option B"), WebRTC as a *coexisting* high-performance path (WS stays as always-available fallback), codec selection (WebP vs JPEG, fixed/configurable quality only), and performance instrumentation. v1.0 concerns (sessions, SSRF, downloads, input, lifecycle) are out of scope — already built and verified.

## Feature Landscape

### Table Stakes (Users Expect These)

Features a POC-grade high-performance remote-browser gateway is expected to have once "performance" is the milestone theme.

| Feature | Why Expected | Complexity | Notes |
| --- | --- | --- | --- |
| Binary WS frame transport (SPEC §11 Option B) | The base64-in-JSON path (Option A) inflates every frame by ~33% and forces a base64 encode server-side + decode client-side per frame; "Better" is called out in SPEC itself | LOW–MEDIUM | `frame_meta` JSON control msg (seq/format/w/h/bytes) immediately followed by one `websocket.MessageBinary` frame carrying raw JPEG/WebP bytes. Client pairs them by arrival order. Touches `internal/stream/screencast.go` (stop double-marshaling `Data` into JSON), `internal/server/websocket.go` writePump (add a `MessageBinary` write arm), `web/client.js` (`Blob`→`createImageBitmap`→`drawImage`). Preserves the single-writer invariant — still one goroutine, just two frame types. |
| Client-side binary decode via `createImageBitmap` | `img.src=data:...;base64` decode is main-thread and slow; `createImageBitmap(blob)` decodes off the main thread and yields an `ImageBitmap` drawable directly | LOW | Client already sets `ws.binaryType="arraybuffer"`. Replace the base64 `Image` path with `createImageBitmap(new Blob([bytes]))` → `ctx.drawImage(bitmap,...)` → `bitmap.close()`. Async decode means frames must still be seq-ordered / latest-wins to avoid drawing a stale bitmap. |
| Configurable frame quality + FPS cap | Operators expect to trade bandwidth vs fidelity; already partially present (`cfg.Streaming.Quality`, `MaxFPS`) | LOW | Already wired: JPEG `Quality` passed to `Page.startScreencast`, `MaxFPS` enforced by the time-based limiter in `screencast.go`. v2.0 extends the same knobs to WebP and (if adopted) codec selection. Fixed/configurable only — NOT adaptive (see anti-features). |
| Performance instrumentation: bandwidth + FPS + frame-drop | You cannot claim a "performance" milestone without before/after numbers; bytes/sec and delivered-vs-produced FPS are the minimum proof Option B/WebRTC helped | LOW–MEDIUM | Server already has `seq` (produced) and the latest-wins mailbox drops (produced−delivered = server-side drop). Add byte counters at the writePump. Client counts rendered frames per second via `requestAnimationFrame`/timestamps. |
| Codec negotiation / capability signaling | With two transports (WS+WebRTC) and two codecs (JPEG/WebP) the client must be told, or tell the server, what it can decode | MEDIUM | A connect-time control message (client advertises `webrtc` + `webp`/`createImageBitmap` support; server picks). WebP decode is universal in modern Chrome/Firefox but the negotiation seam is what keeps WS the guaranteed fallback. |

### Differentiators (Competitive Advantage)

| Feature | Value Proposition | Complexity | Notes |
| --- | --- | --- | --- |
| WebRTC video-track streaming (primary path when negotiated) | Real motion-to-photon latency + bandwidth wins: inter-frame video codec (VP8/H264) vs per-frame full JPEG stills; congestion control + jitter buffer come free from the stack. This is how Guacamole-successors, cloud-gaming (Stadia/GFN), and browser-isolation vendors (Kasm, Cloudflare/Menlo) stream | HIGH | `pion/webrtc/v4`: `NewPeerConnection(Configuration)`, `AddTrack(TrackLocalStaticSample)`, `WriteSample(media.Sample)`. THE hard part is NOT pion — it is producing an encoded VP8/H264 bitstream from CDP frames. pion ships NO video encoder; you feed it already-encoded samples. Options: (a) switch CDP to nothing and encode raw frames with a CGo libvpx/x264 binding, or (b) drive Chromium's own WebRTC encoder. Large blast radius; new `internal/stream` producer that bypasses the JPEG path. |
| DataChannel input transport | Sending mouse/keyboard over an SCTP DataChannel removes the WS round-trip and rides the same low-latency peer connection as video; matches VDI/cloud-gaming designs | MEDIUM | `pc.CreateDataChannel("input", nil)` / `OnDataChannel`; `dc.OnMessage(func(DataChannelMessage))`. For a POC this is OPTIONAL — input already works over the existing WS control channel (`internal/input`, SPEC §12), which stays regardless. Adds complexity for marginal POC gain; keep input on WS unless latency measurements demand otherwise. |
| WebP frames over Option B | ~25–34% smaller than JPEG at equal SSIM for typical web content; a cheap bandwidth win reusing the entire Option B binary path (only the encoder + `format:"webp"` changes) | MEDIUM | Blocked by Go encoder reality: `golang.org/x/image/webp` is DECODE-ONLY. Lossy encode needs CGo (`chai2010/webp`, unmaintained) or a pure-Go encoder (`HugoSmits86/nativewebp` is VP8L/lossless only; `deepteams/webp` claims pure-Go lossy ~48ms for 1536×1024 @ q75). CDP `Page.startScreencast` has no WebP format — WebP requires re-encoding the decoded frame server-side, adding encode CPU that partly offsets the bandwidth win. Grade LOW confidence on the pure-Go encoder maturity. |
| Glass-to-glass latency instrumentation | Motion-to-photon is the headline number remote-rendering is judged on; measuring it end-to-end (input event → server → frame → client paint) is a genuine differentiator over "it feels fast" | MEDIUM | Per-stage server timestamps (capture→encode→enqueue→write) stamped into `frame_meta`; client stamps decode-start/`drawImage` in a `requestAnimationFrame` callback. True glass-to-glass needs a client input timestamp echoed back in the frame that reflects it (harder; approximate with per-stage sums for the POC). |

### Anti-Features (Commonly Requested, Often Problematic)

| Feature | Why Requested | Why Problematic | Alternative |
| --- | --- | --- | --- |
| Adaptive/dynamic bitrate & quality | "Auto-tune quality to the network" sounds essential | EXPLICITLY OUT OF SCOPE for this milestone. Needs a bandwidth estimator + control loop + feedback channel; interacts badly with fixed-FPS assumptions and is a tuning rabbit-hole that dwarfs the transport work | Fixed/configurable quality + FPS only. WebRTC's built-in congestion control gives *some* adaptation for free on that path without GlassGate implementing it. |
| WebRTC replacing the WS path | "WebRTC is better, drop the old transport" | LOCKED design decision says NO — WebRTC coexists; binary WS ("Option B") is the always-available fallback (some networks/proxies block UDP/ICE; TURN adds ops). Removing WS breaks the guaranteed-connectivity guarantee | Negotiate per session: WebRTC primary when it connects, WS fallback otherwise. Both MUST stay. |
| Audio track / mic / multi-track | "It's WebRTC, add audio" | SPEC §1 lists audio support as explicitly out; doubles the encode/sync surface for zero POC value | Video track + optional input DataChannel only. |
| TURN relay + full ICE trickle infra | "Make WebRTC work everywhere" | Real STUN/TURN deployment is an ops project; on a localhost/trusted-network POC (matches the current `InsecureSkipVerify` WS posture) host candidates suffice | STUN-only (or host-candidate-only) for POC; WS fallback covers the networks where WebRTC can't connect. |
| Per-frame ACK / reliable ordered delivery over the video path | "Don't drop frames" | Remote rendering WANTS latest-wins frame dropping (the existing 1-slot mailbox is correct); reliable in-order delivery of stale frames adds latency and head-of-line blocking | Keep latest-wins on both WS and WebRTC; drop stale frames, never queue them. |

## Feature Dependencies

```
[Binary WS transport (Option B)]
    └──requires──> [frame_meta + MessageBinary wire format] (websocket.go writePump, screencast.go)
    └──requires──> [client createImageBitmap decode] (client.js)
    └──enables───> [WebP frames]  (reuses the same binary path; only encoder + format tag change)

[WebRTC video streaming]
    └──requires──> [WS signaling channel] (SDP offer/answer + ICE over existing WS control msgs)
    └──requires──> [VP8/H264 encoder for CDP frames]  (NOT provided by pion — external/CGo)
    └──requires──> [path negotiation] (client advertises WebRTC; server picks; WS remains fallback)
    └──enhances──> [input] via optional [DataChannel input]  (else input stays on WS §12)

[Performance instrumentation]
    └──enhances──> [Binary WS transport]  (proves the ~33% bandwidth win)
    └──enhances──> [WebRTC]               (proves the latency win)
    └──requires──> [server per-stage timestamps] + [client rAF timing]

[Codec selection]  ──conflicts──>  [Adaptive quality]  (out of scope; fixed/configurable only)
```

### Dependency Notes

- **Option B requires the wire-format + client-decode pair:** the JSON `frame_meta` and the following `MessageBinary` frame are meaningless apart; the client must pair them by arrival order (single-writer guarantees ordering). Integration points: `internal/stream/screencast.go` (emit raw bytes, stop marshaling `Data` into JSON), `internal/server/websocket.go` `writePump` (add a `MessageBinary` write arm alongside the text arm; single writer preserved), `web/client.js` (`createImageBitmap`).
- **WebRTC requires a signaling channel and an encoder:** signaling (SDP + ICE) rides the *existing* WS control-message plumbing (`readLoop`/`Send`), so no new socket. The blocking dependency is an encoder: `pion/webrtc` `WriteSample` consumes already-encoded VP8/H264 `media.Sample`s — pion does not encode pixels. This is the milestone's critical unknown.
- **WebP depends on a viable Go lossy encoder:** the whole Option B binary path is codec-agnostic, but WebP needs server-side re-encode of the decoded frame (CDP emits only JPEG/PNG). Encoder maturity in pure Go is the risk; CGo `libwebp` works but adds a C toolchain to the build.
- **Instrumentation enhances everything and blocks nothing:** it can land first (measure Option A baseline), then re-measure after Option B and WebRTC to quantify each.
- **Codec selection conflicts with adaptive quality:** keep quality fixed/configurable; adaptive is explicitly deferred.

## MVP Definition

### Launch With (v2.0 core)

- [ ] Binary WS transport (Option B) end-to-end — biggest win/effort ratio; removes base64 overhead + double-encode, reuses all existing plumbing.
- [ ] Client `createImageBitmap` decode — required half of Option B; off-main-thread decode.
- [ ] Performance instrumentation (bandwidth, delivered-vs-produced FPS, frame-drop, per-stage encode time) — the proof the milestone worked.
- [ ] Path/codec negotiation seam — even trivial, it's what makes WebRTC "coexist" rather than "replace" and keeps WS as guaranteed fallback.

### Add After Validation (v2.0.x)

- [ ] WebRTC video track as the negotiated primary path (WS fallback intact) — trigger: Option B measured and the encoder story de-risked.
- [ ] Glass-to-glass / motion-to-photon latency measurement — trigger: WebRTC path exists to compare against WS.

### Future Consideration (deferred)

- [ ] DataChannel input — defer: input already works over WS; add only if latency data justifies it.
- [ ] WebP frames — defer behind Option B; gated on a trusted Go lossy encoder or accepting a CGo dependency.
- [ ] Adaptive bitrate/quality — explicitly OUT of this milestone.
- [ ] Audio, TURN infra, multi-track — out of POC scope.

## Feature Prioritization Matrix

| Feature | User Value | Implementation Cost | Priority |
| --- | --- | --- | --- |
| Binary WS transport (Option B) | HIGH | LOW–MEDIUM | P1 |
| Client createImageBitmap decode | HIGH | LOW | P1 |
| Performance instrumentation | HIGH | LOW–MEDIUM | P1 |
| Path/codec negotiation seam | MEDIUM | LOW | P1 |
| WebRTC video track (primary, WS fallback) | HIGH | HIGH | P2 |
| Glass-to-glass latency measurement | MEDIUM | MEDIUM | P2 |
| WebP frames over Option B | MEDIUM | MEDIUM | P3 |
| DataChannel input | LOW (POC) | MEDIUM | P3 |
| Adaptive quality | (out of scope) | HIGH | — |

## Competitor Feature Analysis

| Feature | Cloud-gaming / VDI (Stadia, GFN, Parsec) | Browser isolation (Kasm, Cloudflare/Menlo, Guacamole) | Our Approach |
| --- | --- | --- | --- |
| Pixel transport | WebRTC/WebTransport video track (H264/VP9/AV1), HW-encoded | Mix: WebRTC (Kasm) or image/WS stills (Guacamole `png/jpeg/webp` "instructions") | WebRTC primary when negotiated; binary-WS JPEG/WebP stills as guaranteed fallback |
| Input | DataChannel / low-latency channel | WS or DataChannel | WS control messages (existing); DataChannel deferred |
| Codec | HW H264/VP9/AV1 | JPEG/PNG/WebP tiles (Guacamole picks per-region) | JPEG now, WebP optional; fixed/configurable quality |
| Adaptive bitrate | Yes (core feature) | Some | No — explicitly out of scope this milestone |
| Signaling | Custom over WS/HTTPS | WS/HTTP | Reuse existing WS control channel for SDP/ICE |

## Sources

- **SPEC.md §11 (GlassGate repo)** — Option A vs Option B frame strategies; §1 out-of-scope list (WebRTC/audio deferred at v1); §1293 "replace CDP screencast with WebRTC" listed as a future extension. Verbatim excerpts below.
- **`internal/stream/screencast.go` (GlassGate repo)** — current base64-JPEG-in-JSON path, `frameMessage`, latest-wins mailbox, MaxFPS/Quality knobs (integration points for Option B).
- **`internal/server/websocket.go` (GlassGate repo)** — single-writer `writePump`, `MessageText`-only writes today; `ws.binaryType="arraybuffer"` already set client-side.
- **`web/client.js` (GlassGate repo)** — current `img.src="data:image/jpeg;base64,"+data` decode path to be replaced by `createImageBitmap`.
- **pion/webrtc `track_local_static.go` (raw.githubusercontent.com/pion/webrtc/master)** — `NewTrackLocalStaticSample(RTPCodecCapability, id, streamID, ...opts)`, `WriteSample`, `Bind`; confirms pion consumes `media.Sample` (already-encoded), packetizes RTP, and ships NO pixel encoder.
- **pion/webrtc v4 PeerConnection/DataChannel usage** (pkg.go.dev/github.com/pion/webrtc/v4, DeepWiki track-management, pion data-channels example) — `NewPeerConnection`, `CreateDataChannel`, `OnDataChannel`, `CreateOffer/CreateAnswer`, `SetLocalDescription/SetRemoteDescription`, `AddICECandidate`, `OnICECandidate`, `GatheringCompletePromise`, `DataChannelMessage`.
- **Go WebP encoding survey** — `golang.org/x/image/webp` (decode-only, official), `github.com/chai2010/webp` (CGo libwebp lossy, unmaintained), `HugoSmits86/nativewebp` (pure-Go, VP8L/lossless only), `deepteams/webp` (pure-Go lossy, ~48ms/1536×1024 q75 per project benchmark — LOW confidence).
- **coder/websocket** (pkg.go.dev/github.com/coder/websocket, `write.go`) — `Conn.Write(ctx, MessageType, []byte)` supports `MessageBinary`; confirms Option B needs no library change, only a second write arm.
- **MDN `createImageBitmap`** — off-main-thread image decode from a `Blob`/`ArrayBuffer`, returns a directly-drawable `ImageBitmap`.

### Verbatim SPEC excerpts

- SPEC.md line 415: "For first implementation, Option A is acceptable. For better performance, move to Option B."
- SPEC.md lines 398–413: "### Option B: JSON metadata + binary payload … Better. … {type:"frame_meta", seq, format, width, height, bytes} … Followed by binary JPEG message."
- SPEC.md line 56–58: out-of-scope at v1 — "WebRTC streaming / audio support / file upload passthrough".
- SPEC.md line 1293: future extension — "replace CDP screencast with WebRTC video streaming".

---
*Feature research for: server-side remote-browser streaming transport & performance (GlassGate v2.0)*
*Researched: 2026-07-05*
