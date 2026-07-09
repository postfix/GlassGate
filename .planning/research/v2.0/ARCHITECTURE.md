# Architecture Research

**Domain:** Server-side-Chromium frame pipeline → WebRTC video track + binary-WS fallback (Go 1.26, `go-rod/rod`, `pion/webrtc`)
**Researched:** 2026-07-05
**Confidence:** HIGH on CDP capability, pion API surface, and the transcode-path shape (all source-verified); MEDIUM on measured CPU cost of VP8 encoding at 1366×768/15fps (community benchmarks, no in-repo measurement yet).

> Scope: v2.0-new concerns only — binary WS transport ("Option B"), codec choice, and the WebRTC coexisting path. v1.0 (sessions, SSRF, downloads, input, lifecycle) is shipped and out of scope; this doc only *names* its integration points.

---

## Central Feasibility Answer (read this first)

**(a) Does CDP expose a native WebRTC / H264 media stream to the driver?**
**No.** `Page.startScreencast` accepts `format` of **`jpeg` or `png` only**, plus `quality`, `maxWidth`, `maxHeight`, `everyNthFrame`. Frames arrive one at a time as base64-compressed stills on the `Page.screencastFrame` event. There is **no** CDP command that hands the driver an encoded H264/VP8 RTP stream or a WebRTC track — Chromium's own WebRTC stack is internal to the renderer and is not exposed over the DevTools protocol. (Confidence: HIGH — CDP `Page` domain docs; matches GlassGate's existing `internal/stream/screencast.go`, which is already built on exactly `PageStartScreencastFormatJpeg` + `PageScreencastFrame` + `PageScreencastFrameAck`.)

**Consequence:** a WebRTC video track can only be produced by **transcoding** the JPEG still stream server-side. There is no zero-copy / passthrough option.

**(b) The transcode path (only viable route):**
```
Page.screencastFrame (base64 JPEG, already decoded to []byte by rod)
  → image/jpeg.Decode            → image.Image (YCbCr)
  → convert to I420 (YUV 4:2:0)  → raw planar frame
  → VP8 encoder (libvpx via cgo) → encoded VP8 frame ([]byte)
  → media.Sample{Data, Duration} → TrackLocalStaticSample.WriteSample
  → pion packetizes to RTP/SRTP  → client <video> element
```
Encoder library: **`github.com/pion/mediadevices/pkg/codec/vpx`** (VP8/VP9, cgo wrapper over **libvpx**; `apt install libvpx-dev` build/runtime dependency). H264 alternative is `pkg/codec/openh264` or `x264` (also cgo + extra licensing friction), so **VP8 is the recommended first codec** — universally supported by browser WebRTC receivers, no patent/licensing gate, simplest pion registration. The pure-Go `thesyncim/govpx` exists but is immature and not recommended for the primary path.

CPU / keyframe / timing implications:
- **Per-frame cost is dominated by JPEG decode + RGB→I420 convert + VP8 encode.** All three are CPU-bound and run per session; at 1366×768 / 15fps this is the single largest new CPU consumer v2.0 introduces. Budget **one encoder goroutine per session** and expect it to be the scaling bottleneck (see Scaling table). (Confidence: MEDIUM — no in-repo bench.)
- **Keyframes:** VP8 needs a keyframe (a) at stream start and (b) on receiver request (RTCP PLI/FIR after packet loss). `TrackLocalStaticSample`/pion's interceptor chain surfaces PLI; the encoder must be able to force a keyframe on demand or recovery stalls. libvpx params expose keyframe interval (`KeyFrameInterval`).
- **Frame timing:** `media.Sample.Duration` drives RTP timestamping. Because the screencast source is **repaint-driven, not clock-driven** (a static page emits one frame then goes silent — see the existing `everyNthFrame` comment in screencast.go), the WebRTC path must either (i) pass real inter-frame deltas as `Duration`, or (ii) repeat the last encoded frame on a timer to keep the track alive. Recommend computing `Duration` from wall-clock delta between delivered frames.

**(c)(d)(e)** answered structurally below.

**GO / NO-GO: GO — build WebRTC as a coexisting path, VP8 first, behind a per-session negotiation flag, with the binary-WS "Option B" transport shipping FIRST as the always-available fallback. Confidence: HIGH that it is feasible and correctly bounded; MEDIUM that VP8 transcode CPU stays acceptable beyond a handful of concurrent sessions.** The gating risk is CPU, not correctness — see go/no-go section.

---

## Standard Architecture

### System Overview

```
┌──────────────────────────────────────────────────────────────────────┐
│                         Per-Session (internal/session)                 │
│                                                                        │
│  ┌────────────────────┐    screencastFrame (JPEG []byte)               │
│  │ internal/stream    │─────────────┐                                  │
│  │  screencast.go     │             ▼                                  │
│  │  (CDP frame loop,  │      ┌───────────────┐  Sink interface        │
│  │   ack-first)       │      │  Sink selector │  (one source drives    │
│  └────────────────────┘      │  (per session) │   EITHER sink)         │
│         source               └──┬─────────┬───┘                        │
│                                 │         │                            │
│                    negotiated=WS│         │negotiated=WebRTC           │
│                                 ▼         ▼                            │
│                      ┌──────────────┐  ┌────────────────────────────┐  │
│                      │ WSBinarySink │  │ WebRTCSink                 │  │
│                      │ (JPEG/WebP   │  │  jpeg→I420→VP8 encoder     │  │
│                      │  binary msg) │  │  goroutine → media.Sample  │  │
│                      └──────┬───────┘  │  → TrackLocalStaticSample  │  │
│                             │          └───────────┬────────────────┘  │
│                             ▼                      ▼                    │
│               session.SendFrame()      pc.WriteSample() (own RTP path) │
│                             │                      │                    │
│  ┌──────────────────────────┼──────────────────────┼─────────────────┐ │
│  │ internal/server/websocket.go  (SINGLE WRITER)   │  pion PeerConn   │ │
│  │  writePump: JSON control + BINARY frames        │  (SRTP/ICE/DTLS) │ │
│  │  readLoop:  JSON control incl. SDP/ICE signaling│  own UDP sockets │ │
│  └──────────────────────────┬──────────────────────┴─────────────────┘ │
└─────────────────────────────┼──────────────────────────────────────────┘
                              ▼ (signaling: SDP + ICE over the WS)
                     ┌───────────────────────────────────┐
                     │  Browser client (web/client.js)   │
                     │  WS binary → canvas.drawImage      │
                     │  OR  RTCPeerConnection → <video>   │
                     └───────────────────────────────────┘
```

**Key invariant preserved:** the WS remains a strict single-writer channel (Pitfall 3). WebRTC media does **not** flow over the WS — it rides its own pion-managed SRTP/UDP path. Only *signaling* (SDP offer/answer + ICE candidates) is tunneled over the WS as JSON control messages, which the existing `writePump`/`readLoop` already serialize safely.

### Component Responsibilities

| Component | Responsibility | Implementation |
| --------- | -------------- | -------------- |
| `internal/stream` (screencast source) | Owns CDP `Page.startScreencast` loop, ack-first, latest-wins hand-off | EXISTS — `screencast.go`. Refactor to emit to a `Sink` instead of hard-coding `sess.SendFrame` |
| `Sink` interface (new) | Abstract "consume one decoded/still frame" so source is codec/transport-agnostic | New, small: `WriteFrame(f Frame) error` + `Close()` |
| `WSBinarySink` (new) | Option B: wrap raw JPEG/WebP bytes in a binary WS frame envelope, hand to `session.SendFrame` | New in `internal/stream` (or `internal/transport/ws`) |
| `WebRTCSink` (new) | Run jpeg→I420→VP8 encoder goroutine, `WriteSample` to the track | New pkg `internal/webrtc` |
| `internal/webrtc` (new) | Per-session `*webrtc.PeerConnection`, track, encoder lifecycle, signaling glue | New |
| `internal/server/websocket.go` | Single-writer pump + read loop; now also routes signaling control msgs and writes binary frames | EXISTS — extend switch + add `MessageBinary` write |
| `internal/session` | Owns per-session PeerConnection handle + stop func (mirror `streamStop`) | EXISTS — add `SetWebRTCStop`/`stopWebRTC`, wired into `Manager.Close` |
| `web/client.js` | Negotiate path; draw canvas (WS) OR attach `<video>` (WebRTC) | EXISTS — extend |
| `internal/config` | New `webrtc`/`transport` config block (enable, ICE servers, codec) | EXISTS — add fields to `StreamingConfig` or new `WebRTCConfig` |

---

## Recommended Project Structure

```
internal/
├── stream/                 # EXISTS — CDP screencast source
│   ├── screencast.go       # MODIFY: Start() drives a Sink, not sess.SendFrame directly
│   ├── sink.go             # NEW: Sink interface + Frame type (raw JPEG bytes + dims + seq + ts)
│   └── wsbinary.go         # NEW: WSBinarySink (Option B: binary WS frame envelope)
├── webrtc/                 # NEW — everything WebRTC, cgo-gated
│   ├── peer.go             # NEW: per-session PeerConnection create/close, track, OnConnectionStateChange
│   ├── signaling.go        # NEW: SDP offer/answer + ICE candidate marshal/unmarshal (WS control msgs)
│   ├── sink.go             # NEW: WebRTCSink — implements stream.Sink, owns encoder goroutine
│   └── encode_vp8.go       # NEW: jpeg → image.Image → I420 → VP8 (pion/mediadevices/pkg/codec/vpx)
├── server/
│   └── websocket.go        # MODIFY: binary-frame write in writePump; SDP/ICE cases in readLoop
├── session/
│   └── session.go          # MODIFY: add pc handle + SetWebRTCStop/stopWebRTC (mirror streamStop)
│   └── manager.go          # MODIFY: Close calls stopWebRTC BEFORE killing browser (mirror stopStream)
├── config/
│   └── config.go           # MODIFY: WebRTCConfig{Enabled, ICEServers, Codec, BitRate} + transport toggle
└── transport/              # OPTIONAL — if wire-format grows, hoist envelope encoding here
```

### Structure Rationale
- **`internal/webrtc` is a separate, cgo-gated package** so the whole libvpx/cgo dependency is isolated behind a build tag. A build without WebRTC (`//go:build !webrtc`) compiles a stub `WebRTCSink` that reports "unavailable" during negotiation → the WS-binary path is always shippable even where libvpx isn't present. This directly protects the "coexist, WS is always-available fallback" locked decision.
- **`Sink` lives in `internal/stream`** (the source's package) because it is the source's output contract; both sinks depend inward on it, `internal/webrtc` imports `internal/stream`, never the reverse.
- **Signaling stays in `internal/webrtc/signaling.go` but is *dispatched* from `internal/server/websocket.go`** — the server owns the WS; webrtc owns the SDP semantics.

---

## Architectural Patterns

### Pattern 1: One source, pluggable Sink (strategy)
**What:** `stream.Start` writes each frame to a `Sink` chosen at WS-connect time from the negotiated path.
```go
// internal/stream/sink.go
type Frame struct {
    JPEG   []byte // raw JPEG bytes (rod already base64-decodes)
    Width  int
    Height int
    Seq    uint64
    At     time.Time
}
type Sink interface {
    WriteFrame(Frame) error // non-blocking / latest-wins per implementation
    Close()
}
```
**Trade-off:** one extra interface hop; buys a single ack-first CDP loop feeding either transport with zero duplication. The ack-first + rate-limit logic in `screencast.go` stays exactly as-is — only the final hand-off changes from `sess.SendFrame(b)` to `sink.WriteFrame(f)`.

### Pattern 2: WebRTC media OUT-OF-BAND, signaling IN-BAND
**What:** SRTP media rides pion's own UDP/ICE path; only SDP + ICE candidates tunnel through the existing WS as JSON control messages.
```go
// readLoop new cases (server/websocket.go):
case "webrtc_offer":   go sess.HandleWebRTCOffer(msg.SDP)   // -> CreateAnswer, Send "webrtc_answer"
case "webrtc_answer":  go sess.HandleWebRTCAnswer(msg.SDP)
case "webrtc_ice":     go sess.AddWebRTCICE(msg.Candidate)
// server->client via existing single-writer sess.Send():
//   {"type":"webrtc_answer","sdp":...}  {"type":"webrtc_ice","candidate":...}
```
`pc.OnICECandidate(func(c *ICECandidate){ sess.Send(iceMsg(c)) })` — the callback enqueues onto the existing mailbox, so the single-writer discipline is untouched.
**Trade-off:** no new signaling server; reuses the authenticated, already-open WS. Requires the client to run `RTCPeerConnection` in parallel with its WS.

### Pattern 3: Encoder goroutine with latest-wins input, keyframe-on-demand
**What:** `WebRTCSink.WriteFrame` drops into a 1-slot latest-wins channel (same discipline as `session.frames`); a dedicated encoder goroutine decodes→converts→encodes→`WriteSample`. A PLI from the interceptor sets a "force keyframe" flag the encoder honors on its next frame.
**Trade-off:** bounded memory + never blocks the CDP loop; but a slow encoder drops frames (acceptable — matches the existing latest-wins philosophy).

---

## Data Flow

### Frame flow (source → sink selector → transport → client)
```
CDP repaint
   ↓  Page.screencastFrame  (ack FIRST — mandatory, Pitfall 2)
stream.Start rate-limit (MaxFPS)  →  stream.Frame{JPEG,W,H,seq,ts}
   ↓  sink.WriteFrame(frame)          [sink chosen at connect by negotiation]
   ├── WSBinarySink → session.SendFrame(binaryEnvelope) → writePump c.Write(MessageBinary) → client base64-free → drawImage
   └── WebRTCSink   → encoder goroutine: jpeg.Decode → I420 → vpx.Encode → media.Sample
                    → TrackLocalStaticSample.WriteSample → pion RTP/SRTP → client <video>.srcObject
```

### Signaling flow (control, over the existing WS)
```
client RTCPeerConnection.createOffer → WS {"type":"webrtc_offer","sdp"}
  → readLoop → sess.HandleWebRTCOffer → pc.SetRemoteDescription → pc.CreateAnswer
  → pc.SetLocalDescription → sess.Send {"type":"webrtc_answer","sdp"}  (single writer)
pc.OnICECandidate → sess.Send {"type":"webrtc_ice","candidate"}  (trickle, single writer)
client ICE → WS {"type":"webrtc_ice"} → readLoop → pc.AddICECandidate
pc.OnConnectionStateChange(Connected) → server stops WSBinarySink, switches source's Sink to WebRTCSink
pc.OnConnectionStateChange(Failed/Disconnected) → fall back to WSBinarySink
```

### Negotiation (which path)
1. Client connects WS as today; server sends `status:connected`.
2. Server advertises capabilities: `{"type":"caps","webrtc":true,"binary":true,"codec":"vp8"}` (webrtc=false when the `!webrtc` stub build or config disables it).
3. If client supports WebRTC AND caps.webrtc, client sends `webrtc_offer`; server answers, and **only on `Connected`** swaps the active sink to `WebRTCSink`. Until then (and on any WebRTC failure) frames flow via `WSBinarySink`. This makes WS-binary the always-live default and WebRTC a strictly additive upgrade — satisfying the locked coexist decision.

### Option B binary interleaving on the single writer (`websocket.go`)
The `writePump` already selects over `out` (JSON control) and `frames` (currently JSON text). Change: the frame mailbox now carries **binary** payloads, written as `websocket.MessageBinary`; control stays `MessageText`. Both still exit the **one** writer goroutine — single-writer invariant intact.
```go
case f := <-frames:
    err := c.Write(wctx, websocket.MessageBinary, f) // was MessageText
```
Binary envelope (Option B): small fixed header (magic/type byte + seq + w + h) then raw JPEG/WebP bytes — no base64, ~33% smaller than Option A, and `c.Write` framing gives message boundaries so no length prefix is strictly required. Client distinguishes by WS frame opcode (binary vs text) — no ambiguity with JSON control.

---

## Per-session lifecycle & leak-freedom (MUST NOT regress)

GlassGate v1.0 teardown ordering (verified in `manager.go` Close): `s.cancel()` → `s.stopStream()` → `s.stopDownloads()` → `s.launched.Stop()`. WebRTC adds exactly one mirror:

- Store `*webrtc.PeerConnection` + a `webRTCStop func()` on the session, set via `SetWebRTCStop` (mutex-guarded, mirroring `streamStop`/`downloadStop`).
- `webRTCStop` MUST: signal the encoder goroutine to exit (context cancel), then `pc.Close()` (source-verified: `func (pc *PeerConnection) Close() error`, which tears down ICE/DTLS/SRTP and all goroutines pion owns).
- `Manager.Close` calls `s.stopWebRTC()` **between `s.cancel()` and `s.launched.Stop()`** — before the browser dies, so no encode runs against a torn-down page, and the encoder goroutine + pion goroutines are joined. Idempotent + nil-safe (a session that never negotiated WebRTC is a no-op), exactly like `stopStream`.
- The encoder goroutine is bound to `sess.Context()` so the existing single cancel already reaches it; `pc.Close()` is the explicit belt-and-suspenders for pion's internal goroutines.

**Leak checklist for the WebRTC phase gate:** (1) encoder goroutine exits on ctx cancel; (2) `pc.Close()` called exactly once; (3) UDP sockets released (pion closes them in `Close()`); (4) no frame written after page teardown (ordering above); (5) goroutine-count test at session churn stays flat — reuse the existing Phase 7 leak-free test harness.

---

## Verified API surface (pion/webrtc v4, source-checked on master)

| Signature | Source |
| --- | --- |
| `func (pc *PeerConnection) CreateOffer(*OfferOptions) (SessionDescription, error)` | peerconnection.go:686 |
| `func (pc *PeerConnection) CreateAnswer(*AnswerOptions) (SessionDescription, error)` | peerconnection.go:913 |
| `func (pc *PeerConnection) SetLocalDescription(SessionDescription) error` | peerconnection.go:1107 |
| `func (pc *PeerConnection) SetRemoteDescription(SessionDescription) error` | peerconnection.go:1180 |
| `func (pc *PeerConnection) OnICECandidate(func(*ICECandidate))` | peerconnection.go:479 |
| `func (pc *PeerConnection) AddICECandidate(ICECandidateInit) error` | peerconnection.go:2091 |
| `func (pc *PeerConnection) AddTrack(TrackLocal) (*RTPSender, error)` | peerconnection.go:2202 |
| `func (pc *PeerConnection) OnConnectionStateChange(func(PeerConnectionState))` | peerconnection.go:538 |
| `func (pc *PeerConnection) Close() error` | peerconnection.go:2480 |
| `func NewTrackLocalStaticSample(c RTPCodecCapability, id, streamID string, ...func(*TrackLocalStaticRTP)) (*TrackLocalStaticSample, error)` | track_local_static.go:245 |
| `func (s *TrackLocalStaticSample) WriteSample(sample media.Sample) error` | track_local_static.go:343 |
| `type media.Sample struct { Data []byte; Timestamp time.Time; Duration time.Duration; ... }` | pkg/media/media.go:14 |
| `vpx.NewVP8Params() (VP8Params, error)`; `(*VP8Params).BuildVideoEncoder(video.Reader, prop.Media)` | pion/mediadevices/pkg/codec/vpx |

VP8 codec registration: `MediaEngine.RegisterCodec(RTPCodecParameters{RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000}, PayloadType: 96}, RTPCodecTypeVideo)`; track via `NewTrackLocalStaticSample(RTPCodecCapability{MimeType: MimeTypeVP8, ClockRate: 90000}, "video", "glassgate")`.

---

## Scaling Considerations

| Scale | Adjustment |
| --- | --- |
| 1–3 sessions | VP8 transcode fine on the 7950X3D; one encoder goroutine each. |
| 4–~16 sessions | CPU becomes the ceiling: jpeg-decode + I420 + VP8 per session. Cap MaxFPS (already 15), consider dropping resolution, or gate WebRTC behind config so overflow sessions use WS-binary. |
| 16+ sessions | WebRTC transcode won't fan out on one box without HW encode. WS-binary (WebP) is the horizontal-cheap path; reserve WebRTC for premium/low-latency sessions. |

**First bottleneck:** VP8 encode CPU (not the WS, not memory). **Fix:** per-session FPS/quality caps + a config ceiling on concurrent WebRTC sessions; measure with the perf instrumentation this milestone adds before raising limits.

---

## Anti-Patterns

- **Sending media over the WS as WebRTC "signaling data channel" or muxing SRTP through the WS.** Wrong: defeats WebRTC's low-latency UDP path and re-introduces the single-writer bottleneck. Do: media on pion's own transport, only SDP/ICE over WS.
- **Feeding JPEG bytes straight into `TrackLocalStaticSample` (VP8 track).** Wrong: the track expects **encoded VP8**, not another still format — you MUST decode→I420→VP8 first. (Confirmed community pitfall.)
- **A second WS writer for WebRTC signaling.** Wrong: breaks Pitfall 3. Do: enqueue via existing `sess.Send`.
- **Replacing the WS path.** Explicitly forbidden by the locked decision — WebRTC is additive; keep WS-binary always-live.
- **Clock-driven `Duration` assumption.** The screencast source is repaint-driven; a static page starves the track. Do: derive `Duration` from wall-clock deltas and/or repeat last frame on a keepalive timer.

---

## Integration Points (existing files — name, don't rewrite)

| File | Change |
| --- | --- |
| `internal/stream/screencast.go` | Replace terminal `sess.SendFrame(b)` with `sink.WriteFrame(Frame{...})`; keep ack-first + rate-limit untouched. `Start` gains a `Sink` param. |
| `internal/server/websocket.go` | `writePump`: frame branch writes `MessageBinary`. `readLoop`: add `webrtc_offer`/`webrtc_answer`/`webrtc_ice` cases + `caps` advertise on connect. Choose/assign sink at connect. |
| `internal/session/session.go` | Add `pc *webrtc.PeerConnection` + `webRTCStop func()` + `SetWebRTCStop`/`stopWebRTC` mirroring `streamStop`. |
| `internal/session/manager.go` | `Close`: call `s.stopWebRTC()` after `s.cancel()`, before `s.launched.Stop()`. |
| `web/client.js` | Negotiate; on WebRTC connect, `RTCPeerConnection` + `<video>`; else binary-WS → `drawImage` (blob/ImageBitmap, no base64). |
| `web/embed.go` | No structural change (still serves client assets). |
| `internal/config/config.go` | Add `WebRTCConfig{Enabled bool; ICEServers []string; Codec string; BitRate int}` and a transport/codec (jpeg|webp) toggle in `StreamingConfig`. |

### Suggested build order (feeds the roadmap)
1. **Perf instrumentation** (fps, frame bytes, encode-ms, per-session CPU) — needed to *measure* everything after.
2. **`Sink` interface + refactor `screencast.go`** to drive it (pure refactor, WS-binary sink = today's behavior in binary form). Ships value immediately (Option B) and de-risks the seam.
3. **Option B binary WS transport** end-to-end (server binary write + client ImageBitmap). Codec swap JPEG→WebP as a sub-step.
4. **`internal/webrtc` skeleton**: PeerConnection create/close, track, teardown wired into `Manager.Close` — prove leak-freedom with a no-media loopback first.
5. **VP8 encoder + WebRTCSink**, keyframe-on-PLI, `Duration` timing.
6. **Negotiation + client `<video>`**, coexist fallback, and the **WebRTC-phase gate** (leak test + CPU budget).

---

## Sources

- CDP `Page` domain — `Page.startScreencast` format ∈ {jpeg,png}, `Page.screencastFrame` stills, no native video/H264. (chromedevtools.github.io / pptr.dev; corroborated by in-repo `internal/stream/screencast.go` using `PageStartScreencastFormatJpeg`.) HIGH
- pion/webrtc v4 `peerconnection.go`, `track_local_static.go`, `pkg/media/media.go` — signatures quoted verbatim above (raw.githubusercontent.com/pion/webrtc/master). HIGH
- pion/mediadevices `pkg/codec/vpx` — libvpx cgo VP8/VP9 wrapper, `NewVP8Params`/`BuildVideoEncoder`, `libvpx-dev` dependency. (pkg.go.dev / github pion/mediadevices) HIGH on API, MEDIUM on cost
- pion `play-from-disk` / `TrackLocalStaticSample.WriteSample` usage; VP8 track expects encoded VP8 not JPEG (community pitfall). MEDIUM

---
*Architecture research for: JPEG-screencast → WebRTC-track bridge + binary-WS coexist, GlassGate v2.0*
*Researched: 2026-07-05*
