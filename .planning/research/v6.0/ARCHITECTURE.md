# v6.0 — DOM-Transport Tier: Additive Integration Architecture

**Author:** GlassGate integration architect (research pass — DESIGN PROPOSAL, no code changes)
**Question this file answers:** *How does a "Semantic DOM Transport" tier plug into GlassGate's existing architecture as a new opt-in transport, without touching the pixel path?*
**Companion files:** `STACK.md` (rrweb internals/version pinning — StackRrweb), `FEATURES.md` (per-dimension SPA fidelity — FidelitySPA), `PITFALLS.md` (feasibility red-flags/isolation — PitfallsFeasibility). This file owns the *integration seams*, not the fidelity verdict or the rrweb internals.

Every non-trivial claim is graded **HIGH** (source-verified: repo code read this pass, or primary rrweb/CDP docs) / **MEDIUM** (reasoned from verified facts, single-source) / **LOW** (speculative).

---

## 1. What the DOM tier must reuse (existing seams, mapped to real code)

I read the actual code. These are the load-bearing seams a new transport tier plugs into. The DOM tier is *additive*: it borrows these seams; it changes none of them.

| Seam | Real symbol / file | What it does today | DOM-tier relationship |
|---|---|---|---|
| **Transport enum** | `StreamingConfig.Transport` (`internal/config/config.go:125`), validated in `Load` switch (`config.go:495-499`: `auto`/`ws-binary`/`ws-base64`/`tile`) | Operator picks the wire family; fail-loud on typo | **NEW value `"dom"`** added to the switch + flag help (`config.go:392`) |
| **Capability handshake** | `caps` struct (`internal/server/websocket.go:33-51`), sent first on connect (`handleWS`, `websocket.go:109-116`) | Server advertises `binary/base64/webrtc/tile/clipboard`; client selects via `select_transport`. Explicitly forward-compatible ("client ignores keys it does not recognize") | **NEW additive field `Dom bool`**; advertised `true` when the pipeline is available |
| **Sink seam (pixel)** | `session.FrameSink` (`internal/session/session.go:44-51`); impls `stream.WSBase64Sink`/`WSBinarySink` (`internal/stream/sink.go`), `tile.Sink` (`internal/tile/sink.go`), `webrtc.Sink`; stored atomically via `Session.Sink()`/`SetSink()` (`session.go:293-315`) | The screencast producer loads the active Sink per frame and calls `SendFrame(seq,ts,format,w,h,payload,encodeNS)` | **NOT reused as an interface** — see §3. The DOM tier is a *distinct producer*, not a FrameSink. |
| **Single-writer mailbox + pump** | `Session.Send` (control, cap-16, drop-oldest — `session.go:229-254`), `Session.SendFrameEnvelope` (frames, cap-1 latest-wins — `session.go:256-283`), drained by the *sole* `writePump` (`internal/server/websocket.go:274-338`) | Only the pump writes the socket (Pitfall-3 invariant). Frame `{meta,payload}` pair emitted back-to-back in one `select` case | **REUSED verbatim** — DOM events enqueue through this mailbox; the single-writer invariant holds by construction (§3, §7) |
| **Producer start / teardown** | `stream.Start(page,sess,cfg,log)` (`internal/stream/screencast.go:60`), called once in `handleWS` (`websocket.go:166`); stop stored via `Session.SetStreamStop` (`session.go:356`), invoked by `Manager.Close` before killing Chromium | Subscribes `Page.screencastFrame`, ACKs each, hands to Sink | **NEW producer `dom.Start(...)`** on a `case "dom"` fork; reuses `SetStreamStop` for teardown |
| **Injected-JS precedent** | `page.EvalOnNewDocument` (go-rod `page.go:879`, wraps CDP `Page.addScriptToEvaluateOnNewDocument`) + `page.Expose` (go-rod `page_eval.go:186`, wraps `Runtime.addBinding`) — both used *today* by the v5.0 copy hook (`internal/browser/clipboard.go:171,180`) | Injects an IIFE on every document + a JS→Go binding; stop func removes both + reaps the `bindingCalled` pump | **EXACT reuse pattern** for injecting rrweb-record and streaming events Go-ward (§4) |
| **Input path** | client capture (`web/client.js:1008-1114`) → `controlMessage` decode (`websocket.go:345-383`) → readLoop dispatch (`websocket.go:437-469`) → `Session.Input` (`internal/session/input.go:12`) → `input.Dispatch` → CDP `proto.Input*` (`internal/input/dispatcher.go:36-60`) | Mouse/kbd/wheel/resize forwarded as CSS-pixel viewport coords; drives the *real* server page | **REUSED UNCHANGED** (§6) |
| **Client render** | `ws.onmessage` → `handleMessage` switch (`web/client.js:177-220`); canvas draw (`drawFrame`/`drawBinaryFrame`/`compositeTileFrame`); `handleCaps` transport select (`client.js:280-330`) | Decodes frames to `<img>`, draws to `canvas#viewport`; never injects remote HTML (UI-01) | **NEW render branch** — DOM reconstruction into a container; canvas stays dormant (§5) |
| **Server egress / SSRF boundary** | `browser.InstallGuard` hijacks *every* browser request (`internal/browser/hijack.go:31-68`); `security.HostIsBlocked` + scheme allow-list (`hijack.go:74-87`, `internal/security/`) | ALL target-origin fetches happen *inside* the browser, so the guard sees them (Pitfall-6 / D3-ssrf) | **NEW asset-proxy route** must preserve this boundary (§4.3 — the main new build surface) |
| **Static asset embed** | `web/embed.go` (`//go:embed index.html browser.html client.js style.css debug.html`); served via `http.FS(web.FS)` at `GET /static/` (`internal/server/routes.go:43-44`) | Single static binary; client JS shipped embedded | **rrweb client bundle** added to the embed list + a new client glue file |

---

## 2. The one hard architectural tension: **UI-01**

`web/client.js:6-8` states the invariant verbatim:

> *"Per UI-01 the client renders image frames + status ONLY and NEVER injects remote page HTML into the DOM (all text goes through `textContent`; frames are decoded as images, never HTML)."*

This is not incidental — it is the isolation cornerstone of the pixel design. **The DOM transport fundamentally re-interprets UI-01**: reconstructing the DOM *is* injecting remote-derived markup into the client. This is the whole point of the milestone and the whole source of the deferred isolation gap.

**Architecture stance (additive):** UI-01 stays literally true for every pixel transport (they are untouched). The DOM tier operates under a *new, narrower* invariant — call it **UI-02** — that must be written down before any code:

> *DOM-mode reconstruction injects only INERT, server-serialized markup (scripts neutralized to `<noscript>`, per rrweb-snapshot §1), rendered inside an isolation boundary (a sandboxed iframe — rrweb's own required posture, §5), never into the top-level client document. Target-site JavaScript NEVER executes on the client.*

**The isolation gap this leaves open (ENUMERATE only — closure is the deferred follow-up milestone; do NOT design it here):**

- **Inert ≠ safe.** Even with scripts neutralized, attacker-influenced markup rendered in GlassGate's *client origin* carries: CSS data-exfiltration (attribute-selector + `background:url()` beacons), `<img>/<video>/<source>` auto-fetch beacons, event-handler attributes (`onerror=`, `onload=`), `javascript:`/`data:` URLs, `<meta http-equiv=refresh>`, `<form action=…>` posting to the attacker, CSS `@import`, SVG `<use>`/`<foreignObject>`, `srcdoc` iframes.
- **rrweb's own primary-source warning (HIGH):** the rrweb-snapshot README states `rebuild()` in a browser *"requires a document created by `rebuildIntoSandboxedIframe()`, unless `UNSAFE_allowUnprotectedRebuild: true` is passed. Untrusted replay data must not be rebuilt directly into the top-level document."* → **The POC MUST use `rebuildIntoSandboxedIframe` from day one** (it is nearly free and gives the iframe boundary), but full sanitization/CSP/proxy-scoping is out of scope.
- **New egress surface:** the asset proxy (§4.3) is a fresh server-side fetch path — its SSRF exposure is enumerated there; hardening deferred.

The milestone's REQUIREMENTS must carry UI-02 + this enumerated gap as an explicit, accepted, time-boxed risk of the *experimental* tier.

---

## 3. Producer shape: a distinct producer, **NOT** a `FrameSink`

**Decision (recommend): the DOM tier is its own producer that reuses the mailbox + pump, but does NOT implement `session.FrameSink` and does NOT start the CDP screencast.** — confidence **HIGH** on the reasoning, **MEDIUM** on it being the best of the two options.

Why not shoehorn it into `FrameSink`:
- `FrameSink.SendFrame(seq, ts, format, w, h, payload, encodeNS)` (`session.go:50`) is pixel-frame-shaped: `format` is `jpeg/png/webp`, `w/h` are device pixels, `payload` is an encoded image, `encodeNS` is codec CPU. A DOM snapshot/mutation event has none of these semantics.
- The screencast loop that drives Sinks (`stream.Start` → `EachEvent(*proto.PageScreencastFrame)`, `screencast.go:137`) *decodes JPEG frames*. DOM mode produces no screencast frames, so that loop would have to be bypassed anyway — installing a "DOM FrameSink" that never receives a frame is a dead seam.
- The `frameCache`/`SetSink`-seed logic (`session.go:53-66,304-315`) and the `keyframeForcer` seam (`session.go:317-343`) are pixel-transport-swap machinery irrelevant to DOM.

**What the DOM tier actually reuses:** the *transport-agnostic* half of the seam — the single-writer mailbox (`Session.Send` / `Session.SendFrameEnvelope`) and the `writePump`. Those carry arbitrary JSON control messages and `{meta,binary}` pairs already; they neither know nor care that a pixel Sink produced them.

**Where the fork lives — `handleWS` (`websocket.go:129-190`):** today the `switch s.cfg.Streaming.Transport` (`websocket.go:130-138`) installs a pixel Sink, then `stream.Start` runs unconditionally (`websocket.go:166`). The additive change is one branch:

```go
// websocket.go handleWS — ADDITIVE fork (pixel cases unchanged)
switch s.cfg.Streaming.Transport {
case "ws-binary": sess.SetSink(stream.NewWSBinarySink(sess))
case "tile":      tileSink = s.newTileSink(sess); sess.SetSink(tileSink)
case "dom":       /* no pixel Sink; DOM producer started below */
default:          sess.SetSink(stream.NewWSBase64Sink(sess))
}
...
if sess.Page != nil {
    if s.cfg.Streaming.Transport == "dom" {
        stop, err := dom.Start(sess.Page, sess, s.cfg, s.log)   // NEW producer
        // (else) stream.Start(...) — the UNCHANGED pixel path
    } else {
        stop, err := stream.Start(sess.Page, sess, s.cfg, s.log) // untouched
    }
    sess.SetStreamStop(stop) // reused teardown seam
}
```

```mermaid
flowchart LR
  A[handleWS: transport switch] -->|ws-binary/base64/tile/auto| B[stream.Start pixel screencast]
  A -->|dom NEW| C[dom.Start rrweb producer]
  B --> D[FrameSink.SendFrame]
  D --> E[Session.SendFrameEnvelope cap-1]
  C --> F[Session.Send / SendFrameEnvelope]
  E --> G[writePump single writer]
  F --> G
  G --> H[client.js onmessage]
  H -->|pixel| I[canvas draw]
  H -->|dom NEW| J[rrweb rebuild in sandboxed iframe]
```

The pixel branch (B→D→E) is byte-for-byte what ships today; the DOM branch (C→F) joins the same pump (G).

---

## 4. The producer internals (`internal/dom`, NEW package)

### 4.1 Mechanism anchor: rrweb-record injection (RECOMMENDED) vs server-side DOMSnapshot diff

**rrweb is the right anchor — confirm, don't replace.** Primary-source verification (rrweb-snapshot README, HIGH):
- `snapshot()` serializes the DOM to a stateful id-tagged tree; during it, rrweb **"Turn[s] script tags into `noscript` tags to avoid scripts being executed"**, **"inline[s] stylesheets"**, and **"make[s] relative paths in href, src, CSS to be absolute"**. The library's stated standalone use is *"a static HTML based 'screenshot' of the current web page state, with all Javascript deactivated"* — precisely this milestone's vision.
- `record` builds on the initial snapshot to stream **all HTML state changes (mutations) and user interactions** as incremental events (`rrweb` README, Project Structure).
- `rebuild()` / `rebuildIntoSandboxedIframe()` reconstruct client-side (§5).

**Injection path — exact clipboard-hook precedent (HIGH, the code exists today):**
1. `page.Expose("__ggDomEmit", func(arg gson.JSON){ forward(arg) })` — the JS→Go binding, identical to `InstallCopyHook`'s `page.Expose("__ggCopyEmit", …)` (`clipboard.go:171`). go-rod pumps `Runtime.bindingCalled` on a background goroutine that the returned `stop`/`unbind` reaps.
2. `page.EvalOnNewDocument("("+rrwebRecordBootstrap+")()")` — inject rrweb-record + a tiny bootstrap that calls `rrweb.record({ emit: e => window.__ggDomEmit(JSON.stringify(e)) })`, mirroring `clipboard.go:180`'s `EvalOnNewDocument("("+copyHookFn+")()")`. Injected on every document so it survives the kiosk navigation and SPA route changes.
3. The Go binding callback forwards each rrweb event to the mailbox (§4.2). Its `stop` bundles `unbind()` + `removeScript()` + stop-forwarding, stored via `SetStreamStop` and invoked by `Manager.Close` before Chromium is killed — same lifecycle contract as `SetCopyHookStop` (`session.go:434-453`).

**Trust model (as required):** rrweb-record runs *inside the server Chromium*, which is exactly where the untrusted target JS already runs today — injecting rrweb there adds no new client-side trust. The rrweb *rebuild/replay* runs client-side as **our** trusted reconstruction code. Target-site JS never reaches the client. **HIGH.**

**Why NOT the server-side `proto.DOMSnapshotCaptureSnapshot` diff-loop (available — go-rod `lib/proto/dom_snapshot.go:421`, confirmed):** it is a *one-shot static capture* with no mutation stream — you'd poll + diff in Go, reinventing rrweb's `MutationObserver` observer, with worse latency, no input-state inlining, and no incremental semantics. **Recommendation: rrweb-record for the live stream; keep `DOMSnapshotCaptureSnapshot` only as an optional server-side fidelity oracle** (capture the "truth" DOM to diff against the reconstruction in tests). Confidence **MEDIUM** (reasoned; StackRrweb should confirm rrweb-record's mutation coverage vs a raw MutationObserver).

### 4.2 Wire protocol additions (forward-compatible, additive)

Two new control-message types, dispatched by a new arm in the client's `handleMessage` switch (`client.js:177`) — no existing case touched:

- **`dom_snapshot`** — the initial full rrweb snapshot (rrweb `FullSnapshot`/`Meta` events). Potentially multi-MB on a heavy SPA → carry the JSON body as a **binary `FrameEnvelope.Payload`** via `SendFrameEnvelope` (the same `{meta,payload}` pump path the ws-binary/tile sinks use, `websocket.go:285-338`) so it is not re-encoded through JSON-in-JSON. `Meta` carries `{type:"dom_snapshot", seq, ts}`.
- **`dom_mutation`** — incremental rrweb events (mutations, input, scroll, media). Small JSON → `sess.Send` (control mailbox).

`caps` gains `Dom bool` (`websocket.go:33-51`); `handleWS` advertises `Dom: true` when the tier is compiled in and `sess.Page != nil`. `select_transport{mode:"dom"}` is handled in `selectTransport` (`websocket.go:561`) only under `auto`, mirroring the `tile` case (`websocket.go:576-581`) — though for the POC `dom` will most naturally be a **forced** config transport (like the current default), since it can't coexist frame-by-frame with a pixel Sink on one connection.

### 4.3 Asset / subresource proxying — **the main new build surface** (FUNCTIONAL, not just hardening)

The reconstructed DOM references images, fonts, stylesheets, background images **by URL**. rrweb-snapshot **rewrites relative → absolute** (verified §4.1), so those URLs point at the **target origin** — which the client **cannot** reach and **must not** fetch (it has no route to it; and a direct fetch would leak the client IP/cookies to the target and defeat isolation). Therefore subresources MUST flow through the GlassGate server. This is the largest net-new component beyond serialization.

**Proposed seam — a new per-session route** (registered additively in `routes.go:41-71`, alongside `/ws/{session_id}` etc.):

```
GET /proxy/{session_id}?u=<abs-url>     →  handleProxyAsset
```

**URL rewriting (recommend server-side, in the `dom` producer):** before emitting a `dom_snapshot`/`dom_mutation`, rewrite every resource URL (`img src`, `link[rel=stylesheet] href`, `srcset`, CSS `url()`) to `/proxy/{sid}?u=<escaped-abs-url>`. Doing it in Go keeps the client dumb and the rewrite unit-testable. The client then fetches subresources through GlassGate transparently.

**Fetch strategy — recommend browser-mediated, with a bare-Go fallback:**
- **(A, recommended) fetch via the session's Chromium** (e.g. CDP `Network.loadNetworkResource`, or a page-context fetch). Pros: rides the session's real cookies (authenticated images/fonts work), and — critically — **stays inside the browser, so `browser.InstallGuard`'s SSRF hijack still governs it** (`hijack.go`), preserving the Pitfall-6/D3-ssrf boundary with zero new egress policy. Cons: more CDP plumbing; CORS/CSP nuances if done via page JS (prefer the browser-level CDP primitive over page `fetch`).
- **(B, fallback) bare Go `net/http` fetch in `handleProxyAsset`.** Simpler, but it is a **NEW server-side egress path that BYPASSES the browser hijack guard** — so it MUST independently apply `security.HostIsBlocked` + the scheme allow-list (`security/urlcheck.go`, `security/privateip.go`) and would not carry the session's cookies (breaks authenticated subresources). Acceptable only as a POC crutch.

**Stylesheet inlining is partly free:** rrweb-snapshot already inlines stylesheets (verified §4.1), so much CSS never hits the proxy. Recommend **hybrid**: let rrweb inline CSS; proxy images/fonts/other. Lazy-loaded and mutation-added resources still need the proxy, so it can't be avoided entirely.

**Isolation note (enumerate, defer):** the proxy is an open server-side fetch keyed by a client-supplied URL. Even scoped to `{session_id}` and gated by `security.HostIsBlocked`, it widens the SSRF/abuse surface (cache poisoning, request smuggling, header leakage, response-splitting into the client). Full hardening (origin allow-list bound to `sess.VisitedOrigins()` — `session.go:466`, content-type sniffing, size caps, MIME allow-listing) is **deferred**. For the POC: reuse `security.HostIsBlocked`, cap size to the existing `1<<20`-class budget, and scope by session.

---

## 5. Client render mode (new branch, canvas untouched)

`handleCaps` (`client.js:280`) already resolves a preference from `window.__ggConfig.transport` (injected by `browser.html:15`) with a `tile → ws-binary → ws-base64` fallback chain. **Additive change:** a new first rung — `if (msg.dom === true && pref === "dom") { window.__ggTransport = "dom"; startDomMode(); return; }` — before the pixel rungs. Every existing rung is untouched.

**`startDomMode()` (new client glue, recommend a new `web/dom-client.js` bundled beside `client.js`):**
- Creates the reconstruction surface as a **sandboxed iframe** via rrweb's `rebuildIntoSandboxedIframe` (rrweb's *required* posture for untrusted data — §2, HIGH), appended over the (hidden) `canvas#viewport`. The canvas and `<video id=rtcvideo>` (`browser.html:10-11`) stay in the DOM, dormant — the pixel path is not removed, just not driven.
- On `dom_snapshot`: `rebuildIntoSandboxedIframe(snapshot, {root, mirror, cache})`.
- On `dom_mutation`: feed events into rrweb's incremental applier (the replayer's `applyIncremental`, or a `Replayer` fed a live event stream). StackRrweb owns which exact API (`Replayer` live-mode vs low-level apply) is the right client-side entry point.
- **UI-01/UI-02:** all injected markup is inert (scripts → `<noscript>` server-side) and confined to the sandboxed iframe; no target JS runs.

**A subtle but critical client requirement — swallow native interaction inside the reconstruction.** The rebuilt DOM contains real `<a href>`, `<form action>`, focusable inputs. Left alone, a click would navigate/submit *the client's* iframe. The glue MUST capture-phase `preventDefault()` **all** pointer/key/submit events in the container and instead forward coordinates to the server (§6). The rebuilt DOM is a *display + hit-test target only*; the server's real page owns behavior. **MEDIUM** (design-sound; needs POC validation that capture-phase suppression is watertight across event types).

---

## 6. Input path: **REUSED UNCHANGED** + targeting recommendation

**Confirmation (HIGH):** the entire input chain is transport-agnostic and drives the *server's real page*:

`client.js` capture (`1008-1114`) → `controlMessage` (`websocket.go:345-383`) → readLoop dispatch (`websocket.go:437-469`) → `Session.Input` (`session/input.go:12`) → `input.Dispatch` (`input/dispatcher.go:36`) → CDP `proto.Input*`.

Nothing in this chain knows about the display transport. In DOM mode the model is identical to today's canvas model: client forwards input → server's real page reacts → resulting DOM mutations stream back. **`internal/input` and `Session.Input` require ZERO changes.**

**Targeting recommendation — forward RAW viewport coordinates; the SERVER hit-tests. Do NOT switch to element refs. Confidence HIGH.**

Rationale:
- The reconstruction is a faithful geometric mirror (rrweb rebuild preserves layout). A click at client viewport `(x,y)` lands on the visually-corresponding element; forwarding `(x,y)` to CDP `dispatchMouseEvent` at the same `(x,y)` makes the *server's real page* hit-test the *real* element. This reuses `input.Dispatch` with no new code.
- The server viewport is already pinned to the client viewport via the existing `resize` message (`client.js:141-146`, `device_scale_factor:1`), so client CSS-px ≈ server CSS-px 1:1.
- The **element-ref alternative** (rrweb assigns a mirror id to every node; send "click node N") would require a whole new wire verb, a new server CDP path (resolve mirror-id → live node → `DOM.getBoxModel`/synthetic dispatch), and would **break hover, drag, text-selection, multi-touch, and scroll-linked behavior** — all of which raw coordinates handle for free. It also re-introduces a client→server *semantic* coupling the coordinate model avoids.

**Two small client-side deltas (additive, in the DOM glue only — canvas listeners untouched):**
1. Input listeners currently bind to `canvas` (`client.js:1008`). In DOM mode, bind the same handlers (capture-phase) to the reconstruction container / iframe wrapper.
2. Coordinate mapping: canvas mode scales by `canvas.width/rect.width` (`canvasScale`, `client.js:986`). DOM mode has no bitmap — map `clientX/Y` relative to the container's bounding box directly (1:1). A `toViewport`-equivalent for the container. Small, self-contained.

**Scroll stays forwarded (not local):** wheel must go to the server so the real page's scroll handlers fire (infinite scroll, sticky headers, scroll-linked SPA animations) and emit mutations. Local scrolling of the reconstructed DOM would desync. This matches today's `wheel` forwarding (`client.js:1036`) — unchanged.

---

## 7. Reliability of the mailbox for DOM (a real, must-flag finding)

**Both existing mailboxes are LOSSY** — verified: `Session.Send` drops the *oldest* on overflow (cap 16, `session.go:229-254`); `SendFrameEnvelope` drops the *stale* frame (cap 1 latest-wins, `session.go:256-283`). For pixels that's correct ("prefer responsiveness over perfect delivery", §14.5). **For DOM reconstruction it is not:** a dropped mutation permanently desyncs the reconstructed tree (unlike a dropped JPEG, which the next frame overwrites).

**Recommended POC posture — reuse the tile transport's self-heal discipline (WIRE-05):** the tile Sink already emits a *periodic full refresh* so any invisible mailbox drop self-heals within an interval (`tile/sink.go:179-204`, config `TileRefreshFrames/Interval`, `config.go:142-153`). The DOM tier adopts the same: mutations are best-effort over `sess.Send`; a **periodic full rrweb re-snapshot** (every N seconds / on drop-pressure) re-syncs the client. rrweb's replayer is built to accept a fresh full snapshot mid-stream. This keeps the tier fully additive (no new Session plumbing).

**If drops prove fatal under heavy SPAs** (the feasibility question), the additive escalation is a **dedicated reliable, ordered DOM channel** — a new bounded-but-backpressuring `Session.SendDOM()` + channel, which is *additive* (new field + method; touches none of `Send`/`SendFrameEnvelope`/`Sink`). This is a design fork to resolve with measurement, not up front.

---

## 8. The additive-only boundary — explicit inventory

### UNTOUCHED (the pixel path stays the default, main, unchanged line)
- `internal/stream` — `WSBase64Sink`, `WSBinarySink`, `Start` (the whole CDP screencast producer). **No edits.**
- `internal/tile` — `tile.Sink` and the dirty-tile pipeline. **No edits.**
- `internal/webrtc` — `webrtc.Sink`, signaling, the VP8/adaptive video path. **No edits.**
- `internal/input`, `Session.Input` — reused verbatim. **No edits.**
- `session.FrameSink` interface + `Sink()`/`SetSink()`/`SendFrameEnvelope()`/`Send()`/`CacheFrame()`/`ForceKeyframe()` — the *bodies* are reused as-is; no signature or behavior change.
- `writePump` single-writer discipline (`websocket.go:274-338`) — DOM events ride the same mailbox; the invariant is preserved by construction (the DOM producer never writes the socket, exactly like the copy-hook goroutine).
- The **default transport `ws-binary`** (`config.go:304`) and every existing transport value — unchanged. `dom` is opt-in only (`--transport dom`).
- The canvas/tile/WebRTC render paths in `client.js` — unchanged; DOM mode is a new dormant-canvas branch.
- The `caps` handshake *mechanism* — unchanged; only an additive `Dom` field.
- No new cgo. The DOM path is pure-Go/CDP (`page.EvalOnNewDocument`/`page.Expose`/optional `DOMSnapshot`) + client JS. **Both build legs (cgo + `CGO_ENABLED=0`) stay buildable** — matches the project invariant (memory + `config.go` codec build-tag discipline).

### NEW (the experimental opt-in tier)
- **config:** `Transport` accepts `"dom"` (add a case at `config.go:496`); `--transport` help string (`config.go:392`). Optional DOM knobs (resnapshot interval) mirroring the tile knobs.
- **`internal/dom`** (new package): `dom.Start(page,sess,cfg,log) (stop func(), err error)` — the rrweb-record injection glue (`EvalOnNewDocument` + `Expose` bootstrap string, à la `clipboard.go`), event forwarding to the mailbox, server-side resource-URL rewriting, periodic re-snapshot.
- **`internal/server`:** `handleWS` `case "dom"` fork (start `dom.Start`, skip `stream.Start`); `caps.Dom` field + advertisement; new `dom` arm in `selectTransport`; new route `GET /proxy/{session_id}` + `handleProxyAsset` (§4.3).
- **wire protocol:** `dom_snapshot` (binary `FrameEnvelope`) + `dom_mutation` (JSON `Send`) message types; new `caps.dom`.
- **`web/`:** vendor the rrweb client bundle (rebuild/replay) + a new `web/dom-client.js` glue; add both to the `//go:embed` list (`web/embed.go`). New `handleMessage`/`handleCaps` branches in `client.js` (additive cases only).
- **`session` (additive-only, IF §7 escalation needed):** `SendDOM()` + a dedicated reliable channel. Not required for the first POC pass.

---

## Open feasibility questions

These are the falsifiable questions the milestone's measure-first / feasibility-gate (the "Phase-11" pattern) must answer. A NO-GO or HYBRID-ONLY conclusion is an honest outcome.

1. **Reliability vs. mutation volume (§7).** Can a heavy SPA's mutation rate be delivered without desync over the lossy control mailbox + periodic re-snapshot, or does it force a dedicated reliable channel? What resnapshot interval keeps a scroll-heavy SPA coherent, and what is its bandwidth vs. the pixel path? *(Falsifiable: replay a corpus SPA session; measure desync events and bytes.)*
2. **Initial-snapshot weight.** How large is the first `dom_snapshot` for a real heavy SPA (Gmail/Maps/Docs-class), and is glass-to-first-paint competitive with the pixel path's first frame? Does the multi-MB body strain the pump / client rebuild? *(FidelitySPA owns the target corpus; this is the transport cost on it.)*
3. **Asset-proxy correctness (§4.3).** Do authenticated subresources (cookie-gated images/fonts) work via browser-mediated fetch? What fraction of a real SPA's visual fidelity survives inline-CSS + proxied-image reconstruction? Is the proxy's added latency per subresource acceptable at SPA asset counts (100s of requests)?
4. **Native-interaction suppression (§5).** Is capture-phase `preventDefault` across the reconstructed DOM watertight for every event type (pointer, key, submit, drag, IME/composition, wheel), or do edge cases leak client-side navigation/behavior?
5. **Coordinate hit-test fidelity (§6).** Does raw-coordinate forwarding land correctly on transformed/overflow-clipped/`position:fixed`/shadow-DOM/canvas/`<iframe>` content? Where the server DOM contains sub-frames or `<canvas>`, does the reconstruction+coordinate model degrade gracefully (this is where HYBRID pixel-fallback likely enters)?
6. **rrweb coverage gaps (defer to StackRrweb, but gates this design).** Does rrweb-record faithfully capture Shadow DOM, `<canvas>`/WebGL, `<video>`, cross-origin iframes, Web Components, and CSS custom-property/animation state on the target corpus? Any gap is a fidelity hole this architecture cannot paper over — it defines the HYBRID boundary.
7. **Version currency (defer to StackRrweb).** The `rebuildIntoSandboxedIframe` API and the noscript/inline-CSS behavior were read from rrweb `master` this pass — the *pinned* release version, its exact `record`/`Replayer` live-stream entry points, and bundle size must be confirmed and pinned by StackRrweb before build.
8. **Isolation-gap magnitude (defer to PitfallsFeasibility).** Is the enumerated reconstruction attack surface (§2) tolerable for an experimental, opt-in, local-POC tier, given hardening is a separate milestone? The sandboxed-iframe posture is mandatory day-one; is it *sufficient* for the POC's threat model?

---

## Overall confidence grade: **HIGH** (integration architecture) / **MEDIUM** (end-to-end feasibility)

- **HIGH** — the *integration seams* are verified against real code this pass: the transport switch, caps handshake, single-writer mailbox/pump, `FrameSink` seam, input chain, `EvalOnNewDocument`/`Expose` injection precedent (used today by the clipboard hook), the SSRF hijack boundary, and the static embed are all real and cited. The additive fork (`case "dom"` + a distinct producer that reuses the mailbox, not the `FrameSink` interface) is a clean, low-blast-radius integration that leaves every pixel transport untouched. go-rod v0.116.2 / Go 1.26 / CDP `DOMSnapshot`+injection APIs confirmed present in the module cache. rrweb's core mechanism (serialize→neutralize-scripts→inline-CSS→absolutize-URLs→rebuild) verified against the primary rrweb-snapshot README.
- **MEDIUM** — whether the tier is *transparently faithful for heavy interactive SPAs* is exactly the milestone's open question (Q1–Q6). The architecture is sound and additive; the fidelity/reliability/asset-proxy verdicts require the measurement passes those questions name. This design deliberately makes a NO-GO / HYBRID-ONLY outcome cheap to reach (the pixel path is never disturbed).
