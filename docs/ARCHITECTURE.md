# GlassGate — Architecture

GlassGate is a proof-of-concept **server-side browser gateway**: the target website
runs inside server-side Chromium (controlled by Go via [Rod](https://github.com/go-rod/rod)/CDP);
the local user browser is a thin terminal that receives rendered frames and forwards
input back. The target site's JavaScript, cookies, storage, and downloads never touch
the client.

As of **v2.0** frames stream over one of two coexisting transport families —
**WebRTC** (a per-session VP8 video track, the high-performance primary when
negotiated) or **WebSocket** (JPEG/WebP frames as base64 or binary, the
always-available fallback). The client picks the best it can decode; the server
supports both without a protocol change.

> **POC, not a production security boundary** (SPEC §7). One server, localhost/trusted
> network, anonymous ephemeral sessions.

## Components

```
cmd/ssbp/         composition root: config → logger → manager → server → graceful shutdown
internal/
  config/         YAML + CLI flag config (SPEC §17); precedence: defaults → YAML → flags (incl. streaming, codec, transport, webrtc, ui, metrics)
  log/            slog JSON structured logging (SPEC §16)
  server/         HTTP routes (stdlib ServeMux 1.22) + WebSocket (coder/websocket, single-writer pump); WebRTC signaling (webrtc_signal.go)
  session/        session registry + lifecycle: Create (launch), Close (kill+delete), sweeper (idle/absolute/grace), orphan sweep; the FrameSink seam + last-frame cache + stopStream/stopWebRTC teardown hooks
  browser/        Rod/CDP: launcher (per-session isolated Chromium), navigation, SSRF guard (HijackRequests), download wiring
  stream/         CDP screencast pipeline: frame-ack, FPS cap, latest-wins backpressure; WS sinks (WSBase64Sink, WSBinarySink)
  codec/          frame codec abstraction: jpeg passthrough + webp transcode (cgo libwebp, build-tag isolated)
  vp8/            cgo libvpx VP8 encoder (JPEG→I420→VP8) + decoder (perf/tests); //go:build cgo with a !cgo stub (ErrNoCGO)
  webrtc/         per-session pion PeerConnection + VP8 track + transcode/keepalive/RTCP goroutines; WebRTCSink; concurrent-session Gate/Manager
  input/          raw CDP input: mouse, keyboard (insert_text for non-US), resize
  download/       Browser-domain download manager: quarantine/block, metadata-only
  metrics/        per-session performance recorder (timing, size, CPU, FPS/drop) — config-toggled, no-op when off
  security/       URL normalization + scheme allow-list + private-IP/SSRF classification
web/              thin client (go:embed): index.html, browser.html (+<video>), client.js (canvas + WebRTC), style.css
configs/          default ssbp.yaml (SPEC §17)
perf/             benchmark harness + committed baselines/corpus (BENCHMARKS.md); measure-first discipline
```

## Data flow

```
Client → WebSocket → server read-loop → session.Input/Navigate → internal/browser → CDP → Chromium
Chromium → CDP screencast (JPEG) → stream.Start → session.Sink().SendFrame → { WS sink → write pump → WebSocket → canvas }
                                                                            \→ { WebRTC sink → webrtc.Conn transcode (JPEG→VP8) → pion track → RTP → client <video> }
WebRTC negotiation: client select_transport{webrtc} → server webrtc_offer (SDP) → client webrtc_answer → trickle ICE (both via the WS control channel)
Chromium download → Browser-domain event → download.Manager → session.Send → WebSocket → #downloads panel
```

The **FrameSink seam** (`session.FrameSink`) decouples the wire format from the
transport family: the screencast source drives whichever `Sink` is active
(`WSBase64Sink` / `WSBinarySink` / `webrtc.Sink`). The active sink is swapped
atomically — at connect (per configured/negotiated WS mode) and again to the
WebRTC sink once the PeerConnection reaches `Connected` (reverting to the WS sink
on WebRTC close). WebRTC = **server-side JPEG→VP8 transcode** because CDP emits
JPEG/PNG and pion is transport-only.

## Key invariants

1. **WebSocket single-writer**: exactly one goroutine (the write pump) writes each
   connection; frames + control + ping + WebRTC signaling all serialize through it
   (signaling enqueues via `session.Send`) (Pitfall 3).
2. **Screencast frame-ack is mandatory**: every `PageScreencastFrame` is acked first
   or Chromium stalls (Pitfall 2).
3. **SSRF enforced in the browser path**: Rod `HijackRequests` blocks private/metadata
   IPs on every request (WebRTC adds no navigation path) (decision D3-ssrf).
4. **Downloads never auto-forward**: no HTTP route serves file content; only WS metadata.
5. **Per-session isolation**: ephemeral `--user-data-dir`, deleted on close.
6. **Idempotent teardown**: `Close` via `Closed.CompareAndSwap`; all six termination
   triggers route through it, releasing the screencast, WebRTC engine (`stopWebRTC`,
   between context-cancel and browser-kill), downloads, and dirs.
7. **UI-01 — no target HTML in the client DOM**: the client renders decoded images
   (canvas) or a decoded media track (`<video>`); target HTML/JS never reaches it.
8. **Transport coexistence + Connected-gate**: WebRTC is primary when negotiated,
   WS binary the always-available fallback; the WebRTC sink is installed only after
   `PeerConnectionStateConnected` (pion `WriteSample` no-ops before negotiation), and
   a WebRTC failure reverts to the WS sink with no gap.
9. **Enforced concurrent-WebRTC cap**: an atomic admission `Gate` (default 4, the
   Phase-11 measured budget) — over-cap sessions shed to WS-binary.
10. **cgo isolation / two build legs**: all cgo (libvpx, libwebp) lives behind
    `//go:build cgo` with `!cgo` stubs, so `CGO_ENABLED=0 go build ./...` compiles and
    streams the WS/JPEG fallback (WebRTC + WebP simply unavailable).

## Performance posture (v2.0, measure-first)

Every perf change ships with a baseline→after comparison (`perf/BENCHMARKS.md`).
Highlights: binary WS ≈ 33% fewer wire bytes than base64; JPEG→VP8 transcode p95
≈ 26 ms/frame (under the 33.33 ms/frame per-session budget); WebRTC receiver
jitter-buffer latency ≈ 9 ms/frame at ~13 fps (localhost). Default frame codec is
`jpeg` (0-cost passthrough + cgo-free safety); `webp` is an opt-in.

## Stack

Go 1.26 · `go-rod/rod v0.116.2` · `coder/websocket v1.8.15` · `pion/webrtc/v4 v4.2.16`
· cgo `libvpx` (VP8) + `libwebp` (WebP) · `golang.org/x/image` · `yaml.v3` ·
`oklog/ulid/v2` · stdlib `flag`+`slog`+`net/http`. See `.planning/research/STACK.md`.

## Accepted POC limitations

SSRF DNS-rebinding TOCTOU · WS origin check disabled · WebRTC ICE exposes host
(local-IP) candidates (localhost posture; mDNS obfuscation not configured) · no live
Chromium-crash watcher (the sweeper reaps crashed sessions) · no audio · no file
upload · no clipboard sync · no multi-tab. See SPEC §21/§22, `.planning/MILESTONE-AUDIT.md`,
and `.planning/MILESTONE-SECURITY-REVIEW.md`.
