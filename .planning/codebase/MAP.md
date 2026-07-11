# GlassGate — Codebase Map (v7.0: DOM tier graduated to `main` as opt-in)

The compounding subsystem map future milestones start from. It is SMTC-grounded:
every claim is tied to a file/symbol you can open. It complements — does not
duplicate — `docs/ARCHITECTURE.md` (narrative + invariants) and `SPEC.md`
(requirements). Data flow and the numbered invariants live in ARCHITECTURE.md;
this file is the package/seam/public-surface reference.

_Last mapped: 2026-07-11, after the v7.0 "DOM-Tier Merge-Gate Hardening" milestone (phases 39–43). The DOM
tier GRADUATED to `main` in v7.0 as a shipped, OPT-IN (`--transport dom`) coexisting transport (it lived
branch-only from v6.0–v6.1). `ws-binary` stays the unchanged default; the pixel path (ws-binary / tile /
WebRTC) is byte-for-byte identical (INV-11, re-verified on `main`). The DOM path fails safe to pixels on any
NO-GO content or mitigation failure._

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
| v4.0 | Adaptive tile streaming | `internal/tile` + `server/{video_mode,websocket,webrtc_signal}.go` + `web/client.js` compositor |
| v5.0 | Transparent clipboard bridge | `internal/{session,browser}` clipboard seam + `web/client.js` |
| v6.0 | DOM transport feasibility gate | `internal/dom` + `server/{proxy,websocket}.go` + `web/dom-client.js` |
| v6.1 | DOM transport speed / robustness / clipboard | `server/{proxy_client,asset_cache,proxy_cookies}.go` + `internal/dom` compression + `web/{dom-client,client}.js` + `perf/domgate` |
| **v7.0** | **DOM tier merge-gate hardening + graduation (opt-in on `main`)** | **`internal/dom/detect.go` + `server/{hybrid_fallback,dom_resnapshot_limiter}.go` + DOM CSP in `web/browser.html` + producer sanitization in `internal/dom/dom.go`** |

## Package map (`internal/`)

| Package | Responsibility | Key public surface |
|---|---|---|
| `config` | YAML + CLI-flag config, precedence defaults→YAML→flags, fail-loud validation (SPEC §17). Owns the v4.0 `streaming.transport` default + tile/video-mode knobs. | `Load(args)`, `Defaults()`, `Config`, `StreamingConfig` |
| `log` | slog JSON structured logging (SPEC §16). | `applog.Event` |
| `server` | HTTP routes (stdlib `ServeMux` 1.22) + WebSocket (single-writer pump), transport negotiation, WebRTC signaling, adaptive video-mode detector, restore-token cookie transport. **DOM tier (v6.0/v6.1/v7.0, opt-in on `main`): the `caps.Dom`/`caps.DomDeflate` handshake + `case "dom"` producer fork + `dom_resnapshot` control case in `websocket.go`; the DOM asset `/proxy` egress in `proxy.go` + `proxy_client.go` / `asset_cache.go` / `proxy_cookies.go` / `proxy_metrics.go`; the v7.0 hybrid DOM→pixel fallback (`hybrid_fallback.go`) + non-blocking resnapshot limiter (`dom_resnapshot_limiter.go`).** | `Server`, `handleWS`, `writePump`, `readLoop`, `selectTransport`, `newTileSink`, `webrtcSignaler`, `videoModeController`, `startVideoModeDetector`; `handleProxyAsset`, `newProxyClient`, `proxyCheckRedirect`, `assetCache`, `cookieCache`; `runHybridDetector`, `runHybridSwap`, `swapDomToPixel` |
| `session` | Per-session registry + lifecycle (Create/CreateWithToken/Close, sweeper, orphan sweep, snapshotLoop), **the FrameSink seam** (SetSink/Sink/SendFrameEnvelope + last-frame cache + `keyframeForcer`), and **the v5.0 clipboard chokepoint** (`ClipboardPaste` paste-in + `pushClipboardContent` copy-out + `InstallCopyHook`/`SetCopyHookStop` lifecycle). | `Manager`, `NewManager`, `Session`, `FrameSink`, `FrameEnvelope`, `Session.{SetSink,Sink,Send,SendFrameEnvelope,ForceKeyframe,Metrics,Context,ClipboardPaste,InstallCopyHook}` |
| **`tile`** | **v4.0 dirty-tile FrameSink**: decode near-lossless frame → 256×256 tiles → FNV-1a-64 hash → per-attach diff → colour-count classify → encode only changed tiles → bounded content-addressed dedup cache → pack into one FrameEnvelope; adaptive changed-area signal + periodic full-tile refresh. | `Sink`, `NewSink`, `Options`, `Sink.{SendFrame,ForceKeyframe,RecentChangedAreaFraction}`, `TileSize`, `ColourThreshold` |
| **`dom`** (opt-in, main-line) | **v6.0→v7.0 DOM-transport producer + NO-GO detector** — NOT a `session.FrameSink`, NO CDP screencast. Inject `@rrweb/record` via `EvalOnNewDocument`+`page.Expose` (TOP-frame only) → forward `FullSnapshot`+`IncrementalSnapshot` onto the session mailboxes; rewrite subresource URLs to `/proxy` + INV-10 producer sanitization; REL-01 periodic + `Resync` reconnect/drift self-heal (fnv64a dedup); LOAD-01 payload-only raw-DEFLATE + DOS-01 8 MiB cap; `detect.go` `ClassifyNoGo` NO-GO detector (CDP node-count divergence pierces closed shadow + rich-media element scan). Pure-Go both legs. | `Start`, `Resync`, `DriftCheck`, `ClassifyNoGo`, `StopProducer`, `FellBackToPixel`, `Stats`, `StatsFor`, `SetDeflateNegotiated`, `deflateRaw`, `buildSnapshotFrame`, `domSnapshotMeta`, `recordBootstrapFn` |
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

Client: `web/` (go:embed) — `client.js` (canvas compositor + WebRTC `<video>`; plus
the opt-in DOM arms: the `caps.dom` rung, `dom_resnapshot` requester wiring,
`copyMirrorSelection` copy-out, `normalizeClipboardText`/`truncateClipboardText`,
`handleTransportFallback` pixel-swap surface switch), `dom-client.js` (DOM mirror:
sandboxed-iframe rrweb rebuild, `inflateRaw` LOAD-01 decode + DOS-01 abort,
loading-state + reveal-on-first-non-blank, `caretRangeFromPoint`/`getSelectionText`
copy-out selection, bounded drift recovery, `teardownForFallback`), `browser.html`
(with the v7.0 DOM-only reconstruction CSP — INV-10 primary egress mitigation),
`style.css`. `perf/` — measure-first benchmark harness + committed baselines/corpus;
`perf/domgate` (DOM-transport perf harness, retained: `measure_load.go`,
`measure_warmcache.go`, `corpus/{reconnect-iframe-heavy,storm,closed-shadow}.html`).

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

## DOM transport tier (v6.0→v7.0 — opt-in, main-line, ADDITIVE / coexisting)

GRADUATED to `main` in v7.0 as a shipped, operator-opt-in (`--transport dom`) coexisting transport;
`ws-binary` stays the default. Serializes the server DOM (rrweb) and streams inert snapshots+mutations for a
sandboxed-iframe client rebuild instead of pixels; every pixel path is byte-for-byte unchanged (INV-11). A
NO-GO content class (rich-media / closed shadow) transparently falls back to pixels mid-session — the DOM
path fails safe, never a broken mirror. Narrative + invariants + known gaps: `docs/ARCHITECTURE.md`
"DOM Transport". Files + seams:

| File | Responsibility | Key symbols |
|---|---|---|
| `internal/dom/dom.go` | DOM producer: serialize → forward; URL rewrite to `/proxy` + INV-10 producer sanitization (on*/js-scheme/meta-refresh/base/url()/@import); REL-01 self-heal + `Resync`; LOAD-01 payload-only raw-DEFLATE + DOS-01 8 MiB cap; `DriftCheck` (now production — reused by the detector) | `Start`, `Resync`, `DriftCheck`, `StopProducer`, `FellBackToPixel`, `deflateRaw`, `buildSnapshotFrame`, `SetDeflateNegotiated`, `Stats` |
| `internal/dom/bootstrap.go` | The injected in-page rrweb bootstrap IIFE: TOP-frame-only guard, `checkoutEveryNms` (REL-01), re-injectable (reconnect forces a fresh `FullSnapshot`) | `recordBootstrapFn` |
| `internal/dom/detect.go` (v7.0) | HYBRID-01 server-side NO-GO detector: `ClassifyNoGo` unions CDP `DOMSnapshot` node-count divergence (via `DriftCheck` — pierces declarative+imperative closed shadow) + an in-page rrweb-visibility scan for `<canvas>`/WebGL/`<video>`/viewport-dominant cross-origin iframe; pure `classifyCounts` (precedence + `blindSubtreeMargin`=40) | `ClassifyNoGo`, `classifyCounts`, `NoGoResult`, `blindSubtreeMargin`, `domScanJS` |
| `internal/server/hybrid_fallback.go` (v7.0) | HYBRID-02/03 mid-session DOM→pixel swap (stop OUTGOING producer FIRST, compose teardown — never the single `SetStreamStop` slot) + signal-agnostic `contentGate` hysteresis (own `DomFallbackDwell`, enter-dwell+latch+no-flap, nav-only rearm) + the 500 ms detector loop | `runHybridDetector`, `runHybridSwap`, `swapDomToPixel`, `contentGate`, `startHybridDetector` |
| `internal/server/dom_resnapshot_limiter.go` (v7.0) | DOS-02 per-connection lock-free NON-BLOCKING token bucket gating `dom_resnapshot`→`dom.Resync` (drop-not-sleep; readLoop never wedges under flood) | `resnapshotLimiter`, `allow` |
| `internal/server/websocket.go` | `caps.Dom`/`caps.DomDeflate` advertise (dom transport only); `case "dom"` producer install (resets deflate flag, `dom.Start`/`dom.Resync`); `select_transport{mode:"dom",domDeflate}` ack; `case "dom_resnapshot"` → `dom.Resync` (REL-05); paste-in `ClipboardEffective` gate | `caps`, `handleWS`, `readLoop` |
| `internal/server/proxy.go` | DOM asset `/proxy/{sid}?u=` handler: scheme + `HostIsBlocked` SSRF + MIME allow-list + size/timeout caps; sniff-and-restrict empty CT; cache lookup/store/revalidate | `handleProxyAsset`, `mediaTypeAllowed`, `sniffAllowed` |
| `internal/server/proxy_client.go` | Shared keep-alive `http.Client` + per-hop redirect SSRF re-check (ASSET-03, `O-v6.1-ssrf-per-hop`), depth cap 5 | `newProxyClient`, `proxyCheckRedirect`, `proxyMaxRedirects` |
| `internal/server/asset_cache.go` | Process-wide cookie-safe bounded LRU (key = URL + `sha256`(exact Cookie)); bypass floor + fresh/revalidatable store; lock-guarded `get` copy + `refreshExpiry` (ASSET-04) | `assetCache`, `assetCacheKey`, `assetCacheDecision`, `get`/`put`/`refreshExpiry` |
| `internal/server/proxy_cookies.go` | Per-(session,origin) cookie-header TTL cache (~2 s) + singleflight coalescing; nav-generation + `Set-Cookie` invalidation (ASSET-04) | `cookieCache`, `proxyCookieHeader`, `getOrFetch`, `invalidateCookies` |
| `internal/server/proxy_metrics.go` | Measurement-only `/proxy` waterfall counters (metrics-gated); v6.1 added `CookieCDPCalls`/`CacheHits`/`CacheMisses` | `proxyStats`, `ProxyStatsFor`, `RegisterProxyStats` |
| `web/dom-client.js` | DOM mirror: sandboxed-iframe rrweb rebuild (no `allow-scripts`, UI-02); `inflateRaw` decode; loading-state + reveal-on-first-non-blank; `caretRangeFromPoint`/`getSelectionText` copy-out; bounded drift recovery (debounce + cap) | `start`, `applySnapshot`, `inflateRaw`, `getSelectionText`, `maybeRequestResnapshot`, `setResnapshotRequester` |
| `web/client.js` (DOM arms) | `caps.dom` rung: `select_transport{mode:"dom",domDeflate}` ack, wire the `dom_resnapshot` requester, `applyClipboardCap` (paste-in), Ctrl/Cmd-C → `copyMirrorSelection`; LF/UTF-8/256 KiB normalize | `handleCaps`, `copyMirrorSelection`, `applyClipboardCap`, `normalizeClipboardText`, `truncateClipboardText` |
| `web/browser.html` (v7.0) | INV-10 primary egress mitigation: a DOM-only Content-Security-Policy on the reconstruction iframe (inherited + enforced by rrweb's `about:blank` mirror) bounding all cross-origin subresource/beacon/@import/frame/object/form-action egress to `'self'`/`data:`; applied only on the `transport=="dom"` branch | (DOM-branch CSP `<meta>`) |
| `perf/domgate/` | DOM-transport perf harness + corpus (retained per D-43-plumbing-retain) | `measure_load.go` (LOAD-01 A/B), `measure_warmcache.go` (ASSET-04), `corpus/{reconnect-iframe-heavy,storm,closed-shadow}.html` |

Wire: `caps{dom,domDeflate}` → `select_transport{mode:"dom",domDeflate}` →
`dom_snapshot` (a `{meta,payload}` pair; payload `enc="deflate-raw"` when
negotiated) + `dom_mutation` (JSON) + `dom_resnapshot` (C→S drift-recovery control).
Compression is PAYLOAD-ONLY — the shared `FrameEnvelope`/`writePump` are untouched
and WS `permessage-deflate` is forbidden (INV-11). Tests: `internal/server/
{proxy_redirect,proxy_cache,proxy_cookie_browser,dom_deflate,dom_robustness,
clipboard_dom}_test.go`, `internal/dom/dom_load_test.go`.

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

**DOM-tier merge-gate — CLOSED in v7.0 (graduated to `main`).** The prerequisites that gated the DOM tier's
merge are all discharged: **D6.0-1** → HYBRID pixel-fallback + coexistence (Phase 39) + the full v1–v6
invariant re-verify **INV-09** (Phase 42, GREEN); **D6.0-2** → the reconstruction-attack-surface review
**INV-10** (Phase 41, no unmitigated HIGH/CRITICAL); **SEC-v6.1-1** → **DOS-01** bounded decompression (8 MiB
cap, over-cap → pixel); **SEC-v6.1-2** → **DOS-02** non-blocking `dom_resnapshot` limiter. Remaining are the
documented, bounded fidelity residuals `D-39` (closed-shadow-below-margin, peripheral cross-origin iframe),
`D-39-one-way-swap` (deferred in-connection pixel→DOM reverse swap), and two non-blocking QA coverage
observations (`F-QA-41-1` CSP-off baseline-toggle lock, `F-QA-42-1` DOM-named reap test). All are fail-safe
(never a broken/unsanitized mirror). See `docs/ARCHITECTURE.md` "DOM Transport" (Known gaps & fail-safe
posture), the Phase 39–42 `*-SUMMARY.md`/`*-VERIFICATION.md`, and `.planning/MILESTONE-AUDIT.md`.
