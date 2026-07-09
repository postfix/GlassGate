# GlassGate — Codebase Map (HEAD @ v5.0)

The compounding subsystem map future milestones start from. It is SMTC-grounded:
every claim is tied to a file/symbol you can open. It complements — does not
duplicate — `docs/ARCHITECTURE.md` (narrative + invariants) and `SPEC.md`
(requirements). Data flow and the numbered invariants live in ARCHITECTURE.md;
this file is the package/seam/public-surface reference.

_Last mapped: 2026-07-08, after the v4.0 "Adaptive Tile Streaming" milestone
close (phases 21–26)._

## What GlassGate is

A **server-side browser gateway** (remote browser isolation): the target site
runs inside server-side Chromium driven by Go via Rod/CDP; the client is a thin
terminal that receives rendered frames and forwards input. Target JS, cookies,
storage, and downloads never touch the client (`docs/ARCHITECTURE.md`, SPEC §2/§7).

Composition root: `cmd/ssbp/` (config → logger → session manager → optional
persistence store → HTTP/WS server → graceful shutdown).

## Version lineage

| Milestone | Theme | Landmark subsystems |
|---|---|---|
| v1.0 | POC (transport/session skeleton) | `internal/{server,session,browser,input,download,security}` |
| v2.0 | Streaming perf + WebRTC | `internal/{stream,codec,vp8,webrtc,metrics}` |
| v3.0 | Session persistence | `internal/{persistence,browserstate}` + `browser/state.go` |
| **v4.0** | **Adaptive tile streaming** | **`internal/tile`** + `server/{video_mode,websocket,webrtc_signal}.go` + `web/client.js` compositor |

## Package map (`internal/`)

| Package | Responsibility | Key public surface |
|---|---|---|
| `config` | YAML + CLI-flag config, precedence defaults→YAML→flags, fail-loud validation (SPEC §17). Owns the v4.0 `streaming.transport` default + tile/video-mode knobs. | `Load(args)`, `Defaults()`, `Config`, `StreamingConfig` |
| `log` | slog JSON structured logging (SPEC §16). | `applog.Event` |
| `server` | HTTP routes (stdlib `ServeMux` 1.22) + WebSocket (single-writer pump), transport negotiation, WebRTC signaling, adaptive video-mode detector, restore-token cookie transport. | `Server`, `handleWS`, `writePump`, `readLoop`, `selectTransport`, `newTileSink`, `webrtcSignaler`, `videoModeController`, `startVideoModeDetector` |
| `session` | Per-session registry + lifecycle (Create/CreateWithToken/Close, sweeper, orphan sweep, snapshotLoop), **the FrameSink seam** (SetSink/Sink/SendFrameEnvelope + last-frame cache + `keyframeForcer`), and **the v5.0 clipboard chokepoint** (`ClipboardPaste` paste-in + `pushClipboardContent` copy-out + `InstallCopyHook`/`SetCopyHookStop` lifecycle). | `Manager`, `NewManager`, `Session`, `FrameSink`, `FrameEnvelope`, `Session.{SetSink,Sink,Send,SendFrameEnvelope,ForceKeyframe,Metrics,Context,ClipboardPaste,InstallCopyHook}` |
| **`tile`** | **v4.0 dirty-tile FrameSink**: decode near-lossless frame → 256×256 tiles → FNV-1a-64 hash → per-attach diff → colour-count classify → encode only changed tiles → bounded content-addressed dedup cache → pack into one FrameEnvelope; adaptive changed-area signal + periodic full-tile refresh. | `Sink`, `NewSink`, `Options`, `Sink.{SendFrame,ForceKeyframe,RecentChangedAreaFraction}`, `TileSize`, `ColourThreshold` |
| `browser` | Rod/CDP: `launcher.go` (process-mode isolated Chromium) + `shared.go` (shared-mode: one process, per-session incognito `BrowserContext`), navigation, SSRF guard (`hijack.go`), download wiring, `state.go` (Capture/SnapshotLive/Restore — cookies + per-origin localStorage), and **the v5.0 clipboard CDP seam** (`clipboard.go`: `GrantClipboard`/`SeedClipboard` + `InstallCopyHook` copy/writeText hook). | `Launch*`, `NewShared*`, `Navigate`, `Capture`, `SnapshotLive`, `Restore`, `NavTimeout`, `GrantClipboard`, `SeedClipboard`, `InstallCopyHook` |
| `browserstate` | Rod-free serializable `BrowserState` (cookies + per-origin localStorage) so persistence doesn't depend on the Chromium surface. | `BrowserState` |
| `persistence` | Durable `Store` seam: `MemStore` (tests) + `SQLiteStore` (pure-Go `modernc.org/sqlite`, AES-256-GCM at rest, `hash(token)` PK, fail-closed key, bounded retention). | `Store`, `MemStore`, `NewSQLiteStore` |
| `stream` | CDP screencast pipeline: frame-ack, FPS cap, latest-wins backpressure; the WS sinks; **CAP-01 near-lossless capture coupling when transport is tile**. | `Start`, `WSBase64Sink`, `WSBinarySink`, `NewWSBase64Sink`, `NewWSBinarySink` |
| `codec` | Whole-frame codec abstraction: jpeg passthrough + webp transcode (cgo `libwebp`, build-tag isolated). Bypassed in tile mode. | `Codec`, `Transform` |
| `vp8` | cgo `libvpx` VP8 encoder (JPEG→I420→VP8) + decoder; `//go:build cgo` with a `!cgo` stub (`ErrNoCGO`). | `Encoder`, `Decoder`, `ErrNoCGO` |
| `webrtc` | Per-session pion `PeerConnection` + VP8 track + transcode/keepalive/RTCP goroutines; `WebRTCSink`; concurrent-session `Gate`/`Manager`. | `Conn`, `NewSink`, `Gate`, `NewGate`, `Manager`, `NewManager`, `ErrAtCapacity` |
| `input` | Raw CDP input: mouse, keyboard (insert_text for non-US), resize. | `Event`, `Dispatch` |
| `download` | Browser-domain download manager: quarantine/block, metadata-only (no HTTP file route). | `Manager` |
| `metrics` | Per-session performance recorder (timing, size, CPU, FPS/drop) — config-toggled, no-op when off. Exposes `RecentProducedFPS` (the sink-independent video-mode signal). | `Recorder`, `RecentProducedFPS`, `Snapshot` |
| `security` | URL normalization + scheme allow-list + private-IP/SSRF classification. | `urlcheck`, `privateip` classifiers |

Client: `web/` (go:embed) — `client.js` (canvas compositor + WebRTC `<video>`),
`browser.html`, `style.css`. `perf/` — measure-first benchmark harness +
committed baselines/corpus.

## Key seams

### 1. FrameSink seam (`internal/session/session.go`)
The wire-format ⟂ transport decoupler. The screencast source
(`stream.Start`) drives whichever `session.FrameSink` is active; the active sink
is stored behind an atomic pointer and swapped race-safely:
- `type FrameSink interface { SendFrame(seq, ts, format, w, h, payload, encodeNS) }` — session-local (no import cycle; `stream`/`tile`/`webrtc` import `session`, never the reverse).
- `type FrameEnvelope { Meta []byte; Payload []byte }` — text `Meta` then optional binary `Payload`, dropped atomically (XPORT-04).
- `Session.SetSink` stores the pointer AND seeds the new sink with the last cached frame (so a swap onto a static page delivers a frame immediately).
- `Session.Sink()` — atomic load per frame by the producer.
- Optional `keyframeForcer { ForceKeyframe() }`, invoked via `Session.ForceKeyframe()` (type-asserted; no-op for sinks that don't implement it). WS still-image sinks don't need it; `webrtc.Sink` and `tile.Sink` do.

Concrete sinks: `stream.WSBase64Sink`, `stream.WSBinarySink`, `webrtc.Sink`,
`tile.Sink` (all satisfy `session.FrameSink`; `var _ session.FrameSink = (*tile.Sink)(nil)`).

### 2. Transport selection (`internal/server/websocket.go`)
- On connect `handleWS` advertises a `caps{binary,base64,tile,webrtc}` control message BEFORE `status`. `tile` is always advertised (pure-Go pipeline); `webrtc` is advertised only when `cfg.WebRTC.Enabled && Transport != "tile"` (a forced-tile session suppresses webrtc caps so the video path can't steal the tile compositor's screen — the hand-off is server-driven, §Phase 24).
- `handleWS` installs the connect-time sink from `cfg.Streaming.Transport`: `ws-binary` and `tile` are **forced from connect**; `auto`/`ws-base64` start on base64 (upgraded on client select).
- `newTileSink` builds `tile.NewSink` from config (`TileLossyFormat`, `TileRefreshFrames`, `TileRefreshInterval`).
- `readLoop` dispatches client `select_transport{mode}` → `selectTransport` (swaps the WS/tile sink) — but only honored in `auto` mode; a forced mode ignores it (operator's choice wins). `select_transport{webrtc}` on a **forced-tile** session is rejected (video is server-driven only, D-02).
- `stream.Start` couples capture to the transport: tile ⇒ near-lossless PNG (or ~q95 JPEG) capture handed to the tile Sink verbatim (whole-frame `codec.Transform` bypassed); WS/WebRTC ⇒ unchanged q70 JPEG (`internal/stream/screencast.go`, `tileMode`).

### 3. WebRTC hand-off + revert (`internal/server/{video_mode,webrtc_signal}.go`)
- `startVideoModeDetector` runs a per-session `videoModeDriver` goroutine (only when tile is forced AND WebRTC enabled) sampling two signals every 200 ms: `metrics.RecentProducedFPS` (sink-independent) and `tile.Sink.RecentChangedAreaFraction` (EWMA of changed-tile-area).
- `videoModeController` is a pure-Go two-state hysteresis machine: ENTER requires `fps ≥ EnterFPS` AND `area ≥ EnterArea` held for `EnterDwell`; EXIT fires when `fps < ExitFPS` OR `area < ExitArea` held for `ExitDwell` (anti-flap). Callbacks are the only seam.
- `onEnter` → `webrtcSignaler.start()` (server-offer; returns false if disabled/at-capacity/cgo-free → latch "unavailable", no retry storm) + `video_mode{active:true,surface:"video"}` to the client.
- `onExit` → `sess.StopWebRTC()` → `webrtcSignaler.onClosed()` reverts the sink to the prior tile sink AND `ForceKeyframe()` (clean full-tile repaint) + `video_mode{active:false,surface:"canvas"}`.
- `webrtcSignaler.onConnected` swaps to `webrtc.NewSink(conn)`, remembering `prevSink`; `onClosed` reverts + resets per-negotiation state (so a later motion episode negotiates a fresh Conn) + fires `onClosedHook` (`controller.notifyClosed`) so an unexpected ICE teardown returns the detector to tile state.

### 4. Persistence store seam (`internal/persistence`)
`Store{Save,Load}` keyed by opaque restore token. OFF by default (no key ⇒ no
store ⇒ v1/v2 ephemeral posture). Restore-on-create and captureOnClose /
snapshotLoop are wired in `session/manager.go` + `browser/state.go`; encryption
is AES-256-GCM with `hash(token)` as PK (`sqlite.go`, `key.go`). See
`docs/persistence-threat-model.md`.

### 5. SSRF guard (`internal/browser/hijack.go` + `internal/security`)
Rod `HijackRequests` blocks private/metadata IPs on every request; WebRTC/tile
add no navigation path (decision D3-ssrf). Origin-tracking hook records visited
origins for per-origin capture/restore.

### 6. cgo isolation / two build legs
All cgo (`vp8` libvpx, `codec` libwebp, `tile` webp lossy branch) lives behind
`//go:build cgo` with `!cgo` stubs; persistence uses pure-Go `modernc.org/sqlite`.
`CGO_ENABLED=0 go build ./...` compiles and streams the tile/WS/JPEG path
(WebRTC + WebP unavailable; the tile lossy branch falls back to stdlib JPEG —
`tile/encode_nowebp.go`).

### 7. Transparent clipboard bridge (v5.0)
An **additive plain-text control-message pair** over the single-writer WS — `clipboard_paste` (C→S,
inline in `readLoop`, no socket write) + `clipboard_content` (S→C, via `session.Send`). Pure CDP/Go
(both legs); no protocol bump. **Effective only under `process` isolation**
(`config.ClipboardEffective()` = `clipboard.enabled && isolation=="process"`) — inert under the default
`shared` mode (CLIP-04 fork, Option 1). Seams:
- **Paste:** client is the SOLE paste driver (gesture Ctrl+V → `web/client.js driveLocalPaste` → one
  `clipboard_paste`) → `session.Session.ClipboardPaste` → `browser.GrantClipboard` + `browser.SeedClipboard`
  (`navigator.clipboard.writeText` under `__ggClipSeedGuard`) + `input.Paste` (dedicated Ctrl+V) ⇒ the
  site's own `paste` fires `isTrusted`.
- **Copy:** `browser.InstallCopyHook` (`page.Expose("__ggCopyEmit")` + `EvalOnNewDocument(copyHookFn)`)
  captures `copy`/`cut` selections + intercepts `writeText`/`ClipboardItem` → `session.pushClipboardContent`
  (single chokepoint: empty-no-op + 256 KiB rune-safe truncate + `normalizeClipboardText`) → `clipboard_content`
  → client `writeLocalClipboard` (`writeText`, retry-on-focus). Teardown reaped via `SetCopyHookStop`
  (named in the six-trigger leak matrix).
- Accepted residual S30-1 (copy-out pastejacking, native-equivalent + text/plain-only + capped + logged) →
  the future DLP milestone's attachment seam.

## v4.0 tile transport — pipeline at a glance

```
CDP near-lossless frame (png / ~q95 jpeg)
  → tile.Sink.SendFrame
    → beginFrame()        advance refresh cadence; is this a full/refresh frame?
    → buildFrame()        decode once (bounded, maxFrameDim=16384) → 256×256 tiles
                          → FNV-1a-64 hash each → diff vs per-attach baseline
                          → changed tiles: colour-count classify
                            (≤256 colours → lossless PNG; else JPEG-q70 / opt WebP)
                          → dedup cache reuse (content-addressed LRU, cap 512)
    → packEnvelope()      Meta = JSON tile_frame manifest (rects+format+off/len, full flag)
                          Payload = concatenated tile blobs
    → Session.SendFrameEnvelope  (capacity-1 latest-wins mailbox; whole frame drops atomically)
  → writePump (single writer): MessageText Meta, then MessageBinary Payload
  → web/client.js compositeTileFrame: bounds-check whole manifest → decode+draw each tile
                          (full ⇒ repaint all; delta ⇒ leave untouched regions)
```
Self-healing: a periodic full-tile refresh (`RefreshFrames`/`RefreshInterval`,
default 60 frames / 2 s) resets the baseline so any invisible mailbox drop
reconciles within the interval. A no-change delta frame is not enqueued (would
evict a still-pending real frame from the latest-wins slot).

## Transport tiers + negotiation (v4.0)

| Tier | When | Wire | Capture |
|---|---|---|---|
| **tile** (default) | `streaming.transport: tile`, forced from connect | `tile_frame` manifest + concatenated tile blobs | near-lossless PNG / ~q95 JPEG |
| ws-binary | `auto` upgrade or forced | `frame_meta` text + JPEG binary | q70 JPEG |
| ws-base64 | `auto`/`ws-base64` fallback | base64 JSON `frame` | q70 JPEG |
| WebRTC/VP8 | server-initiated hand-off on detected video (tile session), or client-selected in a WS session | RTP/UDP VP8 track | q70 JPEG → VP8 transcode |

Negotiation: server `caps` on connect → client picks (`window.__ggConfig.transport`
preference, chain tile→ws-binary→ws-base64) → `select_transport`. On a forced-tile
session the WebRTC hand-off is **server-driven** (the video-mode detector), never
a client select. Config default: `configs/ssbp.yaml` `streaming.transport: "tile"`,
`config.Defaults().Streaming.Transport = "tile"`.

## Build / test conventions

- Go 1.26; dual legs must both stay green: `go build ./...` (cgo) and `CGO_ENABLED=0 go build ./...`.
- `go test -race -p 1 ./...` (serialize to avoid OOM).
- Chromium at `/usr/bin/chromium`; browser integration tests skip-guarded (`requireChromium`); ephemeral loopback ports.
- Committed `ssbp` binary always shows git-dirty (benign).

## Accepted limitations / tracked debt

See `docs/ARCHITECTURE.md` "Accepted POC limitations", `SPEC.md` §21/§22,
`.planning/MILESTONE-AUDIT.md`, and `.planning/MILESTONE-SECURITY-REVIEW.md`.
v4.0 tracked debt: **O26-B** — a full-frame tile envelope Payload can exceed the
1 MiB `SetReadLimit(1<<20)` contract at ≥2560×1440 for a Go measurement client;
the shipping browser (`web/client.js`) sets no read limit (`ws.binaryType =
"arraybuffer"`, no cap) and does not desync — accepted as v4.1 tracked debt.
v5.0 accepted residual: **S30-1** — copy-out pastejacking (a malicious isolated page writes the local
clipboard on copy); native-equivalent, `text/plain`-only, CLIP-02-capped, logged (direction+size, not
content) = the seam the future DLP/content-policy milestone attaches to. See
`30-SECURITY-REVIEW.md` + `MILESTONE-AUDIT.md`.
