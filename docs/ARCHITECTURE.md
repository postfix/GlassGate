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

As of **v4.0** the default document-content transport is a coexisting
**dirty-tile** family (KasmVNC-inspired): the screencast is captured
near-lossless, split into fixed 256×256 tiles, each tile FNV-1a hashed and
diffed against the previous frame, and only the *changed* tiles are (re)encoded
— lossless PNG for ≤256-colour text/UI, lossy JPEG (or optional WebP) for photos
— then packed into one wire envelope the client composites onto a canvas. `tile`
is the shipped default (`streaming.transport`); the WebSocket family
(`auto`/`ws-binary`/`ws-base64`) stays available as the operator escape hatch,
and on **detected sustained video** a per-session adaptive detector hands the
tile session off to WebRTC/VP8 and reverts on settle. All four transports share
the one FrameSink seam — switching is a sink swap, never a protocol change.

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
8. **Transport coexistence + Connected-gate**: the four transports share the
   FrameSink seam and switch by sink swap (no protocol change). The v4.0 default
   is the **tile** transport for document content; WS binary/base64 are the
   escape hatch; WebRTC is the adaptive video target. The WebRTC sink is
   installed only after `PeerConnectionStateConnected` (pion `WriteSample`
   no-ops before negotiation), and a WebRTC failure/exit reverts to the prior
   (tile/WS) sink with no gap (plus a forced keyframe on the tile revert).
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

## Experimental DOM Transport (v6.0 — feasibility POC, branch-only)

> **Status: CONCLUDED AS A FEASIBILITY POC (2026-07-10), `HYBRID-ONLY`. Branch-only — NOT on `main`.**
> This tier exists on `anvil/phase-31-dom-transport-feasibility-gate` and is **not merged**; the default,
> shipped product streams pixels (ws-binary / tile / WebRTC). It is operator-opt-in via `--transport dom`.

Instead of streaming rendered pixels, the DOM transport serializes the server-rendered DOM into inert,
script-free HTML/CSS and streams incremental mutations to the thin client, which reconstructs a live-looking
DOM in a **sandboxed iframe** (no `allow-scripts` — target-site JS never runs client-side; invariant UI-02).
It is **additive** and coexists with the pixel paths on the existing single-writer WS + `caps` negotiation:

- **Producer** (`internal/dom`): injects pinned `@rrweb/record` (2.1.0) into the server page via
  `EvalOnNewDocument` + `page.Expose` (the v5.0 clipboard-hook mechanism), TOP-frame only, and forwards
  `FullSnapshot` + `IncrementalSnapshot` events onto the session mailbox.
- **Negotiation / wire**: `caps.Dom` advertisement + a `case "dom"` fork in `handleWS` (in place of the CDP
  screencast) + `dom_snapshot` (initial, binary) / `dom_mutation` (incremental, JSON) messages; every pixel
  transport path is byte-for-byte unchanged.
- **Client** (`web/dom-client.js`): rebuilds via rrweb `rebuildIntoSandboxedIframe` + live-mode `addEvent`;
  input reuses the unchanged mouse/keyboard/wheel path (raw-coord server hit-test) with capture-phase
  suppression of all native interaction inside the reconstruction (INPUT-02); client-side IME composition
  capture (`compositionend` → `insert_text`).
- **Asset proxy** (`GET /proxy/{session_id}?u=<abs-url>`): reconstructed-DOM subresource URLs are rewritten
  server-side to this per-session route, so the client fetches images/fonts/CSS **through** GlassGate (never
  the target origin). Browser-mediated inside the `hijack.go` SSRF guard + a bare-Go `HostIsBlocked` +
  scheme-allow-list + size-cap fallback + a passive-media MIME allow-list on the way back.
- **Reliability** (REL-01): a periodic full re-snapshot self-heals silent mailbox drops (the tile WIRE-05
  discipline), validated against a CDP `DOMSnapshot` drift oracle. The gate proved this **sufficient** — no
  dedicated ordered channel needed (rrweb coalesces mutations to ~1 event/frame; the mailbox never overflows).

**Feasibility verdict (`31-DECISION.md`, pre-registered-rubric-scored):** a measured **win** for low-motion
document / text / dashboard / form content (crisp selectable text, find-in-page, tiny bandwidth, correct
sub-300 ms interaction incl. CJK/IME); works-but-heavy for articles / infinite-scroll; **structural walls**
at `<canvas>`/WebGL / `<video>` / heavy-churn frameworks that mandate pixel-fallback.

**Deferred (accepted debt, prerequisite to any `main` merge — `MILESTONE-AUDIT.md` D6.0-1/D6.0-2):** the
automatic pixel-fallback for DOM-unfaithful content + `caps` coexistence, the full v1–v5 invariant
re-verification with the DOM tier present, and the reconstruction-attack-surface security review (the tier's
isolation is a weaker boundary than opaque pixels — re-injected markup vs frames — enumerated, not yet closed).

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
