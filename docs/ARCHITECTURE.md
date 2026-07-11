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

As of **v3.0** each session's browser state lives in an **isolated context**
(config-selectable `browser.isolation`: `shared` — one Chromium process + one
incognito `BrowserContext` per session, the resource-efficient default — or
`process` — one dedicated Chromium process per session, the v1/v2 model,
stronger crash isolation), and a session's cookies + per-origin localStorage
can be **persisted** to an encrypted SQLite store keyed by an opaque restore
token, so a returning client's session is restored. **Persistence is OFF by
default** — no encryption key configured means no store, and the server
behaves exactly as the v1/v2 ephemeral POC (SPEC §4/§8) unchanged.

As of **v4.0** a coexisting **dirty-tile** transport family (KasmVNC-inspired)
joined the WS/WebRTC set: the screencast is captured near-lossless, split into
fixed 256×256 tiles, each tile FNV-1a hashed and diffed against the previous
frame, and only the *changed* tiles are (re)encoded — lossless PNG for
≤256-colour text/UI, lossy JPEG (or optional WebP) for photos — then packed into
one wire envelope the client composites onto a canvas. As of **v4.1** the default
transport is **`ws-binary`** (full-frame JPEG over a binary WebSocket — lowest
server CPU for interactive browsing); `tile`, `auto`, and `ws-base64` stay
selectable via `streaming.transport`, and on **detected sustained video** (under
`tile` + WebRTC) a per-session adaptive detector hands the session off to
WebRTC/VP8 and reverts on settle. As of **v7.0** an opt-in **`dom`** transport
(`--transport dom`) adds a distinct non-pixel surface (see **DOM Transport**
below). All pixel transports share the one FrameSink seam — switching is a sink
swap, never a protocol change. See `docs/CONFIGURATION.md` for the full transport
profile + config reference.

> **POC, not a production security boundary** (SPEC §7). One server, localhost/trusted
> network, anonymous ephemeral sessions.

## Components

```
cmd/ssbp/         composition root: config → logger → manager → persistence store (if keyed) → server → graceful shutdown
internal/
  config/         YAML + CLI flag config (SPEC §17); precedence: defaults → YAML → flags (incl. streaming, codec, transport, webrtc, ui, metrics, isolation, persistence)
  log/            slog JSON structured logging (SPEC §16)
  server/         HTTP routes (stdlib ServeMux 1.22) + WebSocket (coder/websocket, single-writer pump); transport selection (websocket.go: caps handshake, forced/auto sink install, select_transport); v4.0 adaptive video-mode detector + tile→WebRTC hand-off/revert (video_mode.go); WebRTC signaling (webrtc_signal.go); restore-token cookie transport (routes.go)
  session/        session registry + lifecycle: Create/CreateWithToken (launch + optional restore-on-create), Close (captureOnClose + kill/dispose + delete), sweeper (idle/absolute/grace), orphan sweep; snapshotLoop (periodic persistence snapshot, s.ctx-bound); the FrameSink seam + last-frame cache + stopStream/stopWebRTC/stopDownloads teardown hooks
  browser/        Rod/CDP: launcher.go (process-mode isolated Chromium) + shared.go (shared-mode: one process, per-session incognito BrowserContext, per-context download quarantine), navigation, SSRF guard (HijackRequests + origin-tracking hook), download wiring, state.go (Capture/SnapshotLive/Restore — cookies + per-origin localStorage)
  browserstate/   the serializable BrowserState type (cookies + per-origin localStorage) — rod-free, so the persistence store doesn't depend on the browser/Chromium surface
  persistence/    the durable Store seam: MemStore (tests) + SQLiteStore (pure-Go modernc.org/sqlite, AES-256-GCM at rest, hash(token) PK, fail-closed key handling, bounded retention)
  stream/         CDP screencast pipeline: frame-ack, FPS cap, latest-wins backpressure; WS sinks (WSBase64Sink, WSBinarySink); v4.0 CAP-01 capture coupling — near-lossless PNG/~q95 JPEG handed to the tile Sink verbatim (whole-frame codec bypassed), q70 JPEG for WS/WebRTC
  tile/           v4.0 dirty-tile FrameSink: decode near-lossless frame → 256×256 tiles → FNV-1a-64 hash → per-attach diff → ≤256-colour classify (PNG lossless / JPEG-q70 lossy, opt WebP) → bounded content-addressed dedup cache → one FrameEnvelope per frame; periodic full-tile refresh + changed-area signal for the adaptive detector; pure-Go (both build legs)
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
docs/             ARCHITECTURE.md (this file), persistence-threat-model.md (v3.0 credential-store threat model)
```

## Data flow

```
Client → WebSocket → server read-loop → session.Input/Navigate → internal/browser → CDP → Chromium
Chromium → CDP screencast → stream.Start → session.Sink().SendFrame → one of:
  { tile sink → dirty-tile pipeline → FrameEnvelope{meta manifest, tile blobs} → write pump → WebSocket → client canvas compositor }   (default)
  { WS sink → write pump → WebSocket → canvas }   (ws-binary / ws-base64 escape hatch)
  { WebRTC sink → webrtc.Conn transcode (JPEG→VP8) → pion track → RTP → client <video> }   (adaptive video / client-selected)
WebRTC negotiation: client select_transport{webrtc} → server webrtc_offer (SDP) → client webrtc_answer → trickle ICE (both via the WS control channel)
Adaptive hand-off (v4.0, forced-tile + webrtc on): server video-mode detector (recent produced-FPS + changed-tile area, hysteresis) → sig.start() + video_mode{active:true} → tile→WebRTC; on settle → StopWebRTC → revert to tile sink + ForceKeyframe + video_mode{active:false}
Chromium download → Browser-domain event → download.Manager → session.Send → WebSocket → #downloads panel
Restore (persistence ON): client presents `ggrt` cookie → server.handleSessionNew →
session.Manager.CreateWithToken → persistence.Store.Load (decrypt) → browser.Restore
(cookies via SetCookies, then per-origin navigate→inject localStorage→reload) — all
BEFORE the session is registered/usable, so no client interaction races the restore.
Capture (graceful close): Manager.Close → captureOnClose (liveness-probe-gated) →
browser.Capture (navigate-per-origin, all origins) → persistence.Store.Save (encrypt).
A live session also periodically snapshots (session.snapshotLoop → browser.SnapshotLive
→ Store.Save) so a crash loses at most the last snapshot.
```

The **FrameSink seam** (`session.FrameSink`) decouples the wire format from the
transport family: the screencast source drives whichever `Sink` is active
(`tile.Sink` / `WSBase64Sink` / `WSBinarySink` / `webrtc.Sink`), swapped
atomically behind an `atomic.Pointer` so the swap never races the per-frame
producer. The sink is installed at connect (per configured/negotiated mode —
`tile` and `ws-binary` forced from connect, `auto`/`ws-base64` start on base64)
and re-swapped for the WebRTC sink once the PeerConnection reaches `Connected`
(reverting to the prior sink on WebRTC close). On a **forced-tile** session the
tile↔WebRTC swap is driven by the server-side adaptive video-mode detector, not
a client select (which is rejected for forced-tile). A `keyframeForcer` hint
(`ForceKeyframe`) resets the tile diff baseline on navigation and on revert so
the surface repaints cleanly. WebRTC = **server-side JPEG→VP8 transcode** because
CDP emits JPEG/PNG and pion is transport-only.

## Key invariants

1. **WebSocket single-writer**: exactly one goroutine (the write pump) writes each
   connection; frames + control + ping + WebRTC signaling all serialize through it
   (signaling enqueues via `session.Send`) (Pitfall 3).
2. **Screencast frame-ack is mandatory**: every `PageScreencastFrame` is acked first
   or Chromium stalls (Pitfall 2).
3. **SSRF enforced in the browser path**: Rod `HijackRequests` blocks private/metadata
   IPs on every request (WebRTC adds no navigation path) (decision D3-ssrf).
4. **Downloads never auto-forward**: no HTTP route serves file content; only WS metadata.
5. **Per-session isolation**: config-selectable `browser.isolation` — `shared` (default:
   one Chromium process, one incognito `BrowserContext` per session, disposed on
   close) or `process` (one dedicated process per session, ephemeral
   `--user-data-dir`, deleted on close — the v1/v2 model, stronger crash isolation).
6. **Idempotent teardown**: `Close` via `Closed.CompareAndSwap`; all six termination
   triggers route through it, releasing the screencast, WebRTC engine (`stopWebRTC`,
   between context-cancel and browser-kill), downloads, the persistence capture
   (`captureOnClose`, liveness-probe-gated), and dirs/context.
7. **UI-01 — no target HTML in the client DOM**: the client renders decoded images
   (canvas) or a decoded media track (`<video>`); target HTML/JS never reaches it.
8. **Transport coexistence + Connected-gate**: the pixel transports share the
   FrameSink seam and switch by sink swap (no protocol change). The v4.1 default
   is **`ws-binary`**; `tile`/`ws-base64`/`auto` are selectable and WebRTC is the
   adaptive video target (the opt-in `dom` transport is a separate non-pixel
   surface — see DOM Transport). The WebRTC sink is installed only after
   `PeerConnectionStateConnected` (pion `WriteSample` no-ops before negotiation),
   and a WebRTC failure/exit reverts to the prior (tile/WS) sink with no gap (plus
   a forced keyframe on the tile revert).
9. **Enforced concurrent-WebRTC cap**: an atomic admission `Gate` (default 4, the
   Phase-11 measured budget) — over-cap sessions shed to WS-binary.
10. **cgo isolation / two build legs**: all cgo (libvpx, libwebp) lives behind
    `//go:build cgo` with `!cgo` stubs, and the persistence store uses a pure-Go
    SQLite driver (`modernc.org/sqlite`), so `CGO_ENABLED=0 go build ./...` compiles
    and streams the WS/JPEG fallback (WebRTC + WebP simply unavailable; persistence
    is unaffected — it's cgo-free either way).
11. **Persistence OFF by default**: no encryption key configured → no `Store` → no
    restore token, no snapshot goroutine, no capture — byte-for-byte the v1/v2
    ephemeral posture. Enabling persistence is a deliberate operator decision (SPEC
    §4/§8 posture inversion); see `docs/persistence-threat-model.md`.
12. **Encrypted at rest, fail-closed**: persisted `BrowserState` is AES-256-GCM
    encrypted (fresh nonce per record, the restore token as AAD, `hash(token)` as
    the DB primary key — never the raw token); a missing/invalid key disables
    persistence (never a plaintext write, never a crash).
13. **Tile transport self-heals + stays bounded** (v4.0): an empty per-attach
    baseline forces a full-tile frame (fresh/reconnect/post-keyframe/resize); a
    whole frame's tiles pack into ONE latest-wins `FrameEnvelope` (dropped
    atomically, never mid-frame); a periodic full-tile refresh
    (`tile_refresh_frames`/`tile_refresh_interval`) reconciles any invisible
    mailbox drop; the content-addressed dedup cache is LRU-bounded (cap 512); and
    the untrusted frame decode is dimension-capped (`maxFrameDim` 16384) before
    any pixel alloc. The client bounds-checks the whole tile manifest and rejects
    an out-of-bounds frame wholesale (UI-01: images only).
14. **Transparent clipboard bridge (v5.0)**: an additive plain-text control-message pair
    (`clipboard_paste` C→S, `clipboard_content` S→C) rides the single-writer WS — no protocol bump,
    pure CDP/Go (both build legs). It is **effective only under `process` isolation** (clipboard.enabled
    && isolation=="process"): under the default `shared` isolation the process-global clipboard buffer
    would leak, so the bridge is **inert** there (no copy hook installed, `caps.clipboard=false`) — the
    CLIP-04 fork resolution (Option 1). Paste: the client is the SOLE paste driver (gesture-only Ctrl+V →
    `clipboard_paste` → server grants + seeds the page clipboard + dispatches a real dedicated Ctrl+V, so
    the site's own `paste` fires `isTrusted`). Copy: a per-page capture-phase `copy`/`cut` hook +
    `navigator.clipboard.writeText` interception forwards the selection to the client, which writes the
    LOCAL clipboard via `writeText` only (UI-01: opaque string, no DOM). Wire normalization (LF / valid
    UTF-8 / control-strip / 256 KiB rune-safe truncation) applies both directions at the session
    chokepoints. The one real self-echo (the paste seed's `writeText`) is suppressed at its source by the
    synchronous `__ggClipSeedGuard`; there is **no** value-equality dedup (would false-positive on a genuine
    re-copy). Accepted residual: copy-out **pastejacking** — native-equivalent, `text/plain`-only,
    size-capped, logged (direction+size, not content) = the seam the future DLP milestone attaches to.
15. **JS dialogs are auto-answered** (`browser.HandleDialogs`): because the CDP Page domain is enabled
    (for the screencast), Chromium hands `alert`/`confirm`/`prompt`/`beforeunload` dialogs to the client —
    so GlassGate MUST answer them or an open dialog wedges the renderer (frozen stream + dead input; the
    pixel client has no dialog UI). Per-session/page auto-answer: beforeunload+alert ACCEPT (never trap a
    navigation / dismiss info), confirm+prompt DISMISS (never auto-approve an unseen decision). Wired for
    both isolation modes at launch.

## Performance posture (measure-first)

Every perf change ships with a baseline→after comparison (`perf/BENCHMARKS.md`).
Highlights: binary WS ≈ 33% fewer wire bytes than base64; JPEG→VP8 transcode p95
≈ 26 ms/frame (under the 33.33 ms/frame per-session budget); WebRTC receiver
jitter-buffer latency ≈ 9 ms/frame at ~13 fps (localhost). Default frame codec is
`jpeg` (0-cost passthrough + cgo-free safety); `webp` is an opt-in.

**v4.0 (tile default):** `tile` was ratified as the shipped default against the
WS/WebRTC paths on a committed baseline (`perf/tile-comparison.{json,md}`); on
detected sustained video the adaptive detector hands off to WebRTC/VP8 (best
quality-at-matched-bytes, PSNR 56.75 dB, ~8 ms/frame jitter — `docs/benches.md`).
Tile capture is near-lossless (PNG / ~q95 JPEG) so the ≤256-colour lossless-PNG
path keeps text crisp. See also `docs/best-practices.md`.

## DOM Transport (v7.0 — graduated, opt-in coexisting transport)

> **Status: SHIPPED, OPT-IN — graduated to `main` in v7.0.** `ws-binary` remains the default transport;
> the DOM tier is selected only under the operator flag `--transport dom` (`caps.Dom` is advertised solely
> under that flag, so a runtime user cannot stumble into it). It is a **coexisting** transport: the pixel
> paths (ws-binary / tile / WebRTC) are unchanged and stay **byte-for-byte identical** (INV-11, re-verified
> on `main` — the real-Chromium `TestTileBrowserPixelCorrectVsWSBinary` pixel-identity smoke passes on both
> build legs). The DOM path **fails safe to pixels** on any NO-GO content or mitigation failure — it never
> serves a broken or unsanitized mirror. v6.0 (phases 31–33) proved feasibility (HYBRID-ONLY); v6.1 (phases
> 34–38) made the tier fast, robust, and clipboard-capable; **v7.0 (phases 39–43)** closed the merge-gate
> (hybrid pixel-fallback, DoS bounds, the reconstruction-attack-surface security review + mitigations, the
> full v1–v6 invariant re-verify) and graduated it as an opt-in main-line transport. See **Known gaps &
> fail-safe posture** below.

Instead of streaming rendered pixels, the DOM transport serializes the server-rendered DOM into inert,
script-free HTML/CSS and streams incremental mutations to the thin client, which reconstructs a live-looking
DOM in a **sandboxed iframe** (`allow-same-origin`, NO `allow-scripts` — target-site JS never runs
client-side; invariant UI-02, enforced in `web/dom-client.js`). It coexists with the pixel paths on the
existing single-writer WS + `caps` negotiation:

- **Producer** (`internal/dom/dom.go`): injects pinned `@rrweb/record` into the server page via
  `EvalOnNewDocument` + `page.Expose` (the v5.0 clipboard-hook mechanism), **TOP-frame only**
  (`window.self !== window.top`), and forwards the serialized `FullSnapshot` + the `IncrementalSnapshot`
  mutation stream onto the session mailboxes (control cap-16 drop-oldest, frames cap-1 latest-wins). It does
  NOT implement `session.FrameSink` and does NOT start the CDP screencast.
- **Negotiation / wire** (`internal/server/websocket.go`): `caps.Dom` is advertised only when the operator
  selected `--transport dom` and the session has a page; a `case "dom"` fork in `handleWS` installs the
  producer in place of the CDP screencast; the wire is `dom_snapshot` (initial — a `{meta,payload}` binary
  pair) + `dom_mutation` (incremental, JSON). Every pixel transport path is byte-for-byte unchanged.
- **Client** (`web/dom-client.js`): rebuilds via rrweb into the sandboxed iframe + live-mode `addEvent`;
  input reuses the unchanged mouse/keyboard/wheel path (raw-coord server hit-test) with capture-phase
  suppression of all native interaction inside the reconstruction (INPUT-02); client-side IME composition
  capture (`compositionend` → `insert_text`).

**Asset proxy** (`GET /proxy/{session_id}?u=<abs-url>`) — reconstructed-DOM subresource URLs are rewritten
server-side (`internal/dom/dom.go` `rewriteAssetURLs`) to this per-session route, so the client fetches
images/fonts/CSS **through** GlassGate, never the target origin. The ASSET-02 egress boundary — scheme
allow-list + bare-Go `security.HostIsBlocked` (private/loopback/metadata SSRF block) outbound, a
passive-media MIME allow-list inbound, and `proxyMaxBytes`/`proxyFetchTimeout` caps — is preserved and, in
v6.1 (Phase 35, ASSET-03/04), **hardened + sped without loosening**:
- **Shared keep-alive client + per-hop redirect SSRF re-check** (`proxy_client.go`): one shared
  `*http.Client` (built once on `*Server`, no `Client.Timeout` — the per-request budget moved to a
  `context.WithTimeout`) whose `CheckRedirect` (`proxyCheckRedirect`) **re-applies the scheme allow-list +
  `HostIsBlocked` on EVERY redirect hop** (honoring `AllowPrivateTargets` exactly like the initial check),
  capped at depth 5 — closing the prior initial-target-only SSRF gap where a `302 → 169.254.169.254`
  bypassed the check (obligation `O-v6.1-ssrf-per-hop`).
- **Sniff-and-restrict empty `Content-Type`** (`proxy.go`): a missing/empty upstream CT is buffered
  (≤512 B), `http.DetectContentType`-sniffed, and relayed ONLY if it resolves to a positively-identified
  passive image type (the `application/octet-stream` unknown fallback is rejected), else `415` before any
  body copy — never blindly relayed. A present-but-disallowed CT (html/js/xhtml) still `415`s.
- **Cookie-safe global LRU asset cache** (`asset_cache.go`): a process-wide, byte-bounded LRU
  (`cfg.AssetProxy.CacheMaxBytes`, default 64 MiB) keyed on **URL + `sha256`(exact `Cookie` header)** — so
  user A's cookie-bearing bytes can never be served to user B (the raw cookie is hashed, never stored). It
  **bypasses** anything that could leak or go stale (`Set-Cookie`, `Cache-Control: private|no-store`,
  `Vary`, a cross-boundary redirect) and stores only a fresh (`max-age`/`s-maxage`) or revalidatable
  (`ETag`/`Last-Modified`) response, doing a conditional `GET` (→ `304`) on a stale hit. `get` returns a
  lock-guarded copy and the `304` expiry refresh routes through a lock-guarded `refreshExpiry`, so no entry
  field is read/written across goroutines unsynchronized.
- **Amortized cookie fetch** (`proxy_cookies.go`): the per-asset `sess.Page.Cookies()` CDP round-trip is
  collapsed to one call per origin by a per-(session, origin) TTL cache (~2 s, invalidated on navigation via
  a `len(VisitedOrigins())` generation proxy and on any seen upstream `Set-Cookie`) PLUS **singleflight
  coalescing** so a page's concurrent subresource burst shares ONE round-trip.
- ASSET-05 Service-Worker interception stays a typed **REJECT for v6.1** (a control-plane-origin SW widens
  the client surface → deferred to the INV-10 review); the in-place server-side rewrite is optimized
  instead. INPUT-02 and UI-02 are unchanged. Measured cross-session warm-cache lever: redundant upstream
  re-fetches 5→0, cookie CDP round-trips 5→1 per session (`35-results/`).

**Snapshot compression + first-paint** (Phase 36, LOAD-01/02/03) — the initial `dom_snapshot` **payload** is
compressed with **raw DEFLATE inside the DOM producer, before `SendFrameEnvelope`** (`dom.go` `deflateRaw` /
`buildSnapshotFrame`), signaled by `domSnapshotMeta.Enc="deflate-raw"` + an additive `caps.domDeflate` flag
the client acks (feature-detecting `DecompressionStream('deflate-raw')` via
`select_transport{mode:"dom",domDeflate:true}`); the **trusted top-level client** inflates per `enc`
(`web/dom-client.js` `inflateRaw`). **Compression is PAYLOAD-ONLY**: the shared `FrameEnvelope` and the
single `writePump` are **never** touched, and **WS `permessage-deflate` is NOT used** — either would change
the pixel-frame wire bytes every pixel transport shares, so both are **forbidden** (INV-11, the locked
`D-v6.1-compress-payload-only`). The producer gates on a per-session negotiated flag **reset to false on
every WS connect**, so an **old client that never acks always receives uncompressed** snapshots; a 1 KiB
threshold + a never-inflate-the-wire guard skip tiny/incompressible payloads. Loopback wire-byte reduction:
article ≈76%, heavy-app ≈94% (`36-results/`; the loopback-valid proxy for the real-network first-paint win —
loopback is bandwidth-free). **Loading state + reveal** (LOAD-02/03): the trusted top-level client (NOT the
sandboxed iframe, NOT target JS — UI-02) shows a lightweight loading overlay from connect and **reveals the
mirror only on the first NON-BLANK snapshot** (killing the blank-then-pop), with a last-resort 8 s timer so
a degenerate page never wedges on the spinner.

**DOM-mode clipboard** (Phase 37 CLIP-05/06/07, extended for shared-mode paste) — bidirectional, honoring
the v5.0 isolation guardrails. Copy-out is client-JS-only; paste-in is caught client-side from the native
`paste` event and routed server-side (`websocket.go` `readLoop`), so it now works under EITHER isolation:
- **Copy-out** is **client-side programmatic selection**. Native selection is blocked by the three
  DOM-client layers (the `opacity:0` input-capture overlay, the mirror-iframe `inert` posture, the
  capture-phase suppress), so the **trusted parent realm** (`allow-same-origin` READ access to the inert
  mirror doc) builds a `Range` from the overlay's pointer gestures via `caretRangeFromPoint` +
  `getSelection().setBaseAndExtent`, and a Ctrl/Cmd-C interception reads it (`getSelectionText`) and writes
  the **local** clipboard via `navigator.clipboard.writeText`. It reads **inert text only** (UI-02: no
  target JS runs, no `allow-scripts`; overlay/`inert`/capture-suppress untouched — INPUT-02 preserved).
  Because it never touches a server clipboard buffer it is gated only on the DOM transport being active
  (`__ggTransport === "dom"`) and works under **EITHER isolation**.
- **Paste-in** works under **EITHER isolation** and **without a clipboard permission prompt**: the client
  reads the pasted text from the **native `paste` ClipboardEvent** (its `clipboardData` is free during the
  user's paste gesture — the async `navigator.clipboard.readText()` API is what prompts) and sends one
  `clipboard_paste`. The server routes it by isolation: under the default **`shared`** it types the text via
  **`insert_text`** (CDP `Input.insertText` into the focused field) — touching **no** per-process clipboard
  buffer, so INV-07 holds and **no `--isolation process` is needed** (trade-off: the site's own `paste` event
  does not fire `isTrusted`); under **`process`** it keeps the higher-fidelity v5.0 `session.ClipboardPaste`
  seed + real dedicated Ctrl+V (the site's OWN `paste` fires `isTrusted`). The pixel transports are
  unchanged — they still use `readText` + the `ClipboardEffective` bridge.
- LF / UTF-8-rune-safe / 256 KiB normalization applies both directions (copy-out mirrors the v5.0 session
  normalize rules client-side; paste-in normalizes server-side at `ClipboardPaste`); an empty/whitespace
  copy is a NO-OP (never clobbers the local clipboard), and a non-clipboard / non-DOM client no-ops
  (caps-advertised).

**Stream robustness** (Phase 38, REL-01/03/04/05 — regression-locked) — the Phase-32 LIVE robustness fixes
are now AUTOMATED, deterministic, `requireChromium`, `-p 1`-safe Go regressions against a LOCAL heavy corpus
fixture (`perf/domgate/corpus/reconnect-iframe-heavy.html`); `bbc.com` stays a MANUAL smoke, never an
automated dependency.
- **Periodic self-heal** (REL-01): a 5 s full re-snapshot (`defaultResnapshotInterval`, rrweb's in-page
  checkout) re-syncs any silent drop over the lossy mailbox; an fnv64a content-hash dedup drops a
  byte-identical re-snapshot so a static page holds `SnapshotEvents == 1`.
- **Reconnect self-heal** (REL-03): a client reload reconnects (within the 30 s `DisconnectGrace`) to the
  still-running producer, which forces a fresh `FullSnapshot` through the WARM binding (`dom.Resync` resets
  the dedup + re-runs the recorder) while the client drains `pending` on Replayer build — no blank, no
  apply-error spike, no session/browser accumulation across cycles.
- **Top-frame-only recording** (REL-03): the bootstrap records only the top frame, so a heavy page's many
  sub-frames (same-origin + cross-origin) — into which `EvalOnNewDocument` still injects the bundle — never
  each start a recorder and flood the shared binding (proven non-vacuous: 8/8 sub-frames injected, 0
  recording).
- **Graceful storm degradation** (REL-04): under a sustained mutation storm the session degrades
  GRACEFULLY (never crashes/wedges) — the cap-16 drop-oldest control mailbox bounds delivery, the producer
  keeps producing, and the client mirror stays live with a bounded heap; a storm is a pixel-fallback class,
  so the bar is survival, not fidelity.
- **Bounded drift recovery** (REL-05): a client rrweb drift-throw (`addEvent` throws — the #1414 desync
  signature) triggers an EVENT-DRIVEN `dom_resnapshot` control message → the server's `dom.Resync` (the
  shipped reconnect recovery path) — **debounced** (≥ 1.5 s apart) and **capped** (≤ 4 / rolling 30 s,
  budget reset on a clean rebuild) client-side, so a continuously-drifting adversarial page heals faster
  than a full interval without ever storming the server. The `readLoop` `dom_resnapshot` case is a safe
  no-op on a pixel / producer-less / nil-page session.

**Feasibility verdict** (`31-DECISION.md`, pre-registered-rubric-scored, `HYBRID-ONLY`): a measured **win**
for low-motion document / text / dashboard / form content (crisp selectable text, find-in-page, tiny
bandwidth, correct sub-300 ms interaction incl. CJK/IME); works-but-heavy for articles / infinite-scroll;
**structural walls** at `<canvas>`/WebGL / `<video>` / heavy-churn frameworks that mandate pixel-fallback.

**Hybrid pixel-fallback & coexistence** (v7.0 Phase 39, HYBRID-01/02/03) — a `--transport dom` session that
hits a NO-GO content class transparently falls back to the pixel transport mid-session, with no dropped
session and no client reconnect. Detection is server-side and renderer-grounded (`internal/dom/detect.go`
`ClassifyNoGo`): it unions the CDP `DOMSnapshot.captureSnapshot` flattened node count (via `DriftCheck` — the
renderer ground truth) minus an in-page rrweb-visibility walk into a **blind-subtree divergence** signal that
pierces BOTH declarative (`<template shadowrootmode="closed">`) and imperative closed shadow DOM (measured
divergence 200 on the fixture; a GO page measures 0), PLUS a direct element scan for `<canvas>`/WebGL,
`<video>`, and a viewport-dominant (≥50%) cross-origin iframe. The swap (`internal/server/hybrid_fallback.go`
`runHybridSwap`) stops the OUTGOING DOM producer FIRST (`dom.StopProducer`, NOT the single overwriting
`Session.SetStreamStop` slot) then starts the pixel producer, composing both teardowns so the DOM producer is
never leaked. A signal-agnostic `contentGate` hysteresis (its OWN `DomFallbackDwell`, enter-dwell + one-way
latch + no-flap, distilled from the v4.0 `videoModeController` core — `video_mode.go` untouched) prevents
flapping; NO-GO is sticky (a `<canvas>` does not leave a page) so pixel→DOM re-evaluation is **nav-only**.
Fail-safe + no false positive: a GO/HYBRID page (the Wikipedia 3.6 MB live proof) is NEVER demoted, a
CDP/eval error is treated as "keep DOM, re-evaluate next tick" (never a spurious demotion), and the client
shows a textContent-only "reconstruction incomplete → pixel fallback" affordance.

**DoS bounds** (v7.0 Phase 40, DOS-01/02) — the snapshot decompression path is bounded by an 8 MiB constant
cap on both tiers: the server bounds the uncompressed group before DEFLATE (over-cap → drop + flag →
`swapDomToPixel`, reason `snapshot-too-large`) and the client `inflateRaw` aborts on cumulative bytes.
Wikipedia's 3.6 MB snapshot passes; a 64 MiB compression bomb aborts without unbounded heap; a 13.5 MiB page
degrades to pixel. `dom_resnapshot` → `dom.Resync` is gated by a per-connection lock-free **NON-BLOCKING**
token bucket (`DomResnapshotBurst`, drop-not-sleep — the readLoop that also serves input/resize/signaling is
never stalled). Latent fixes: `cmd/ssbp/main.go` closes live sessions before `mgr.Shutdown` (no orphaned
per-session browsers under `--isolation process`); IME composition-forwarding is browser-UAT-verified; the
Service-Worker `/proxy` option is a typed REJECT (`D-40-sw-reject`).

**Reconstruction attack surface — reviewed & mitigated** (v7.0 Phase 41, INV-10) — an INDEPENDENT milestone
security review enumerated the passive-exfil surface (`31-SUMMARY.md` P7: CSS-exfil, auto-fetch beacons,
handler attrs, `javascript:`/`data:`, `<meta refresh>`, `<form action>`, SVG active content, mXSS, `/proxy`
egress) PLUS the Phase-39 detector's injected probes (can a hostile page evade or weaponize the detector?).
Two HIGH exfil vectors (CSS-exfil, `<object data>` beacon) are MITIGATED and regression-tested; the
mitigation is proven **non-vacuous** (a discriminating collector measured client→attacker egress dropping
1→0). Two always-on boundaries carry it: the no-`allow-scripts` mirror sandbox (UI-02, re-proven) and a
load-bearing **DOM-only Content-Security-Policy** on the reconstruction iframe (`web/browser.html`) that
bounds every cross-origin subresource/beacon/`@import`/frame/object/form-action egress to `'self'`/`data:` at
the network layer regardless of markup — backed by producer-side sanitization (`internal/dom/dom.go`
`rewriteAssetURLs`: strips `on*`, neutralizes `javascript:`/`vbscript:`, drops `<meta refresh>`/`<base>`,
routes `url()`/`@import`/`_cssText` through `/proxy`) as defense-in-depth. No unmitigated HIGH/CRITICAL
survives; the remaining LOW/INFO items are accepted with typed dispositions. `/proxy` egress stays
origin-bounded (scheme + `HostIsBlocked` + per-hop redirect re-check + MIME allow-list + size/timeout caps).

**Invariants re-verified with the DOM tier present** (v7.0 Phase 42, INV-09 — the verify gate) — the full
v1–v6 invariant suite was re-verified with the DOM tier reachable, both build legs (0 FAIL/0 SKIP): single-
writer WS (`-race`), SSRF (incl. `/proxy` + per-hop), download quarantine, session isolation + cross-session
leak, UI-01/UI-02, persistence, clipboard, and INV-11 pixel byte-identity. The six-trigger leak matrix is
CLEAN including every DOM-tier goroutine (rrweb injection, `bindingCalled` pump, resnapshot ticker, the
Phase-39 detector, the Phase-40 limiter) — counts return to baseline across all six teardown triggers incl.
crash. SPEC §20 no regression.

**Known gaps & fail-safe posture.** The graduation ships with these DOCUMENTED, bounded residuals — all
covered by the same rule: **where the DOM path cannot guarantee fidelity or safety, it falls back to pixels;
it never serves a broken or unsanitized mirror.**
- **Closed-shadow-below-margin** (`D-39`, fidelity residual, fail-safe): a closed shadow subtree SMALLER than
  `blindSubtreeMargin` (40 nodes) is below the divergence threshold and not flagged. Bounded (a small blind
  region), backstopped by the REL-01 periodic re-snapshot + drift oracle; the margin is a conservative
  no-false-positive bias, tunable.
- **Peripheral cross-origin iframe** (`D-39-cross-origin-viewport-frac`): a cross-origin iframe covering <50%
  of the viewport is classified GO (shown blank in the mirror rather than triggering fallback) — a knowing
  cut to honor the locked NO-FALSE-POSITIVE decision (never demote an ad-laden article). A blank peripheral
  embed degrades to the same blank the mirror shows; never a wrongly-served page.
- **One-way DOM→pixel swap** (`D-39-one-way-swap`): the DOM→pixel swap is one-way within a connection (the
  sticky, fail-safe direction; pixels are universally correct). Nav-only pixel→DOM re-evaluation is
  implemented at the hysteresis layer (`contentGate.rearm()`); the physical in-connection reverse swap is a
  deferred fidelity optimization (a reconnect / new session re-enters DOM and re-detects). Not a correctness
  gap.
- **Non-blocking QA residuals** (tracked, not gaps): `F-QA-41-1` — add a CSP-off baseline-toggle regression
  as an explicit lock (the CSP is already empirically proven load-bearing 1→0); `F-QA-42-1` — add a DOM-named
  six-trigger reap test for `runHybridDetector` / the DOM producer stop (the reaping property holds
  structurally + empirically today).

The fail-safe is STRUCTURAL (Phase 41): the CSP is coupled to the `transport=="dom"` template branch and the
sanitizer to the producer, so both are always-on for a DOM session; an un-sanitizable event degrades to the
CSP + sandbox; an over-cap snapshot or a NO-GO detection routes to `swapDomToPixel`. The opt-in
`--transport dom` flag arms the fail-safe by default; the automatic CONTENT-class fallback may be disabled with `--dom-fallback=false` (the DOS-01 over-cap memory guard is NOT gated by it — it always swaps). The v6.1 merge-gate
debts are CLOSED: `SEC-v6.1-1` → DOS-01 (bounded decompression), `SEC-v6.1-2` → DOS-02 (non-blocking
resnapshot limiter), D6.0-1 → HYBRID + INV-09, D6.0-2 → INV-10.

**`--insecure` DOM-ONLY kiosk profile (reduced posture, v-next).** For a TRUSTED, non-hostile thin-client
kiosk where ~all content is DOM-friendly and Chromium memory matters, the operator MAY set `--insecure`
(default off): it forces `--transport dom` (a conflicting explicit `--transport` is a load error) and
DISABLES the pixel fallback ENTIRELY — `startHybridDetector` returns before spawning the detector, so neither
the content-class swap NOR the DOS-01 over-cap swap can fire (`dom.SnapshotOverCap` is read only inside the
detector), and the pixel-transport caps (`binary`/`base64`/`tile`/`webrtc`) are NOT advertised, so no non-DOM
mode exists for the session. The DOS-01 8 MiB heap bound STILL holds: an over-cap DOM is DROPPED (never
rendered), not swapped — a fidelity degrade, not a weakened DoS bound. The name warns the operator of the
trade: NO-GO content (canvas/WebGL/`<video>`/closed-shadow) renders DEGRADED instead of failing safe to
pixels, and the reconstruction attack surface is engaged for ALL content with no pixel escape hatch —
acceptable ONLY on a non-hostile deployment; a loud startup WARN logs the active profile. Memory win: the DOM
tier runs no CDP screencast/encoders, and the default `shared` isolation keeps one ephemeral per-session
incognito context (STILL fully isolated, INV-07) — and DOM copy-out + paste-in both work under `shared`
(CLIP-05/06: client-side selection + `insert_text`), so the kiosk keeps a working clipboard without
`--isolation process`. Config: `Config.Insecure` (`internal/config`), consumed at `server.handleWS` (caps
suppression) + `startHybridDetector` (detector gate). Tests: `internal/config` (force-dom / conflict / default),
`internal/server` `TestInsecureSuppressesPixelCaps` + the E2E `TestInsecureProfileNoFallbackStaysDOM`.

## Stack

Go 1.26 · `go-rod/rod v0.116.2` · `coder/websocket v1.8.15` · `pion/webrtc/v4 v4.2.16`
· `modernc.org/sqlite v1.53.0` (pure-Go, cgo-free) · cgo `libvpx` (VP8) + `libwebp`
(WebP) · `golang.org/x/image` · `yaml.v3` · `oklog/ulid/v2` · stdlib
`flag`+`slog`+`net/http`+`crypto/{aes,cipher,rand,sha256}`. See `.planning/research/STACK.md`.

The v4.0 tile transport adds **no new dependency**: it is pure-Go stdlib
(`image/png`, `image/jpeg`, `hash/fnv`, `container/list`), carried by both build
legs (the optional per-tile WebP lossy branch reuses the existing cgo `libwebp`,
falling back to JPEG cgo-free).

## Accepted POC limitations

SSRF DNS-rebinding TOCTOU · WS origin check disabled · WebRTC ICE exposes host
(local-IP) candidates (localhost posture; mDNS obfuscation not configured) · no live
Chromium-crash watcher (the sweeper reaps crashed sessions) · no audio · no file
upload · no clipboard sync · no multi-tab · shared-mode crash blast radius (one
Chromium process serves all sessions; mitigated by persistence, residual =
unsnapshotted delta) · persistence key is co-located on the appliance (defends
DB-file/backup theft, not host compromise) · restore token is an unbound bearer
credential (theft = full session hijack) · restore-token cookie `Secure` flag is
config-gated, default off (the http-localhost POC) — production behind TLS MUST
enable it. See SPEC §21/§22, `.planning/MILESTONE-AUDIT.md`,
`.planning/MILESTONE-SECURITY-REVIEW.md`, and `docs/persistence-threat-model.md`
(v3.0 credential-store threat model).

**v4.0 tile transport (tracked debt):** a full-frame tile envelope Payload can
exceed the 1 MiB `SetReadLimit(1<<20)` accept-path/measurement-client contract at
very large viewports (≥2560×1440) — finding **O26-B**, accepted as v4.1 tracked
debt. The shipping browser client (`web/client.js`) sets **no** WS read limit
(`ws.binaryType = "arraybuffer"`, uncapped) and does not desync; the cap affects
only a Go measurement client. See `.planning/ROADMAP.md` (Phase 26 records).
