# v6.0 STACK — Semantic DOM Transport toolchain (frameworks & APIs)

**Researcher:** StackRrweb (DOM-streaming frameworks) · **Date:** 2026-07-09
**Scope:** WHAT the candidate frameworks/APIs provide to (1) serialize a
server-rendered DOM, (2) stream incremental mutations, (3) rebuild a
live-looking, script-free DOM on a thin client. **Non-goal:** GlassGate
integration design — that is ARCHITECTURE.md's lane. This file names libraries +
versions, states what each gives us **for a LIVE MIRROR (not session replay)**,
and lays out the two server-side capture approaches with a verdict. Per-element
transparent/partial/broken *fidelity* verdicts are FidelitySPA's FEATURES.md;
this file supplies the mechanism (native-capture vs plugin vs dropped) that
FEATURES.md consumes. Isolation *closure* is a deferred milestone — the gap is
**enumerated** here, not designed.

Every non-trivial claim is graded: **HIGH** (primary-source-verified) /
**MEDIUM** (reasoned or single-source) / **LOW** (speculative).

---

## TL;DR verdict

- **rrweb 2.x is the right anchor, with one correction.** The umbrella `rrweb`
  package is **deprecated**; use the split packages `@rrweb/replay` (client
  rebuild + **live mode**) and, if we take the injection route, `@rrweb/record`.
  MIT-licensed. rrweb's replayer is **explicitly designed to be driven live**
  (`liveMode:true` + `startLive()` + `addEvent()`), which is exactly our
  "real-time mirror," not merely recorded playback. **HIGH.**
- **Two server-capture approaches, and they are not equivalent.**
  - **(A) Inject `@rrweb/record` into the server-side page** via CDP
    `Page.addScriptToEvaluateOnNewDocument` + go-rod `page.Expose` (our v5.0
    clipboard precedent) → get rrweb's full snapshot + incremental **mutation
    stream for free**, in exactly the shape `@rrweb/replay` consumes.
  - **(B) Pure server-side CDP** (`DOMSnapshot.captureSnapshot` +
    `CSS.getComputedStyleForNode`) → no page injection at all, but CDP gives you
    **one-shot snapshots only**; you would have to build the mutation-diffing
    engine yourself in Go.
  - **Verdict:** For the fidelity-first POC, **(A) is the pragmatic anchor** —
    the mutation-streaming machinery is the hard part and rrweb already solves
    it. **(B) is a valuable purity/robustness benchmark** (zero target-JS
    surface, no rrweb-in-target-page footprint) but is a much larger build and
    only produces static snapshots without a bespoke diff loop. A **hybrid**
    (rrweb-record for mutations; CDP DOMSnapshot as an out-of-band correctness
    oracle / periodic full-resync) is worth roadmapping. **MEDIUM.**
- **Heavy-SPA transparency is gated by a known short-list of hard cases** —
  `<canvas>`/WebGL, `<video>`/media, cross-origin iframes, and web-component
  shadow DOM — each of which rrweb handles **natively, via plugin, or drops**.
  These are the falsifiable feasibility questions (see end). **HIGH** on the
  taxonomy; the GO/NO-GO turns on measured fidelity (FEATURES.md).

---

## 1. rrweb — version, packages, license (the anchor)

| Fact | Value | Grade | Source |
|---|---|---|---|
| Current release | **2.1.0** | HIGH | npm registry metadata (`_id: rrweb@2.1.0`, `license: MIT`) — https://registry.npmjs.org/rrweb/latest |
| License | **MIT** | HIGH | same |
| Repo | github.com/rrweb-io/rrweb | HIGH | README — https://github.com/rrweb-io/rrweb |
| Umbrella `rrweb` pkg | **Deprecated** — "new projects should use `@rrweb/record` and `@rrweb/replay` (or `@rrweb/all`)" | HIGH | guide.md — https://github.com/rrweb-io/rrweb/blob/master/guide.md |

**Principal parts** (README "Project Structure", HIGH):
- **`rrweb-snapshot`** — `snapshot()` serializes the DOM+state into a
  serializable tree with per-node ids; `rebuild()` reconstructs the DOM **with
  all JavaScript deactivated**. *"This package can be used on its own to provide
  a static HTML based 'screenshot' of the current web page state, with all
  Javascript deactivated."*
- **`record`** (`@rrweb/record`) — builds on the initial snapshot, records all
  HTML state changes (mutations) and user interactions.
- **`replay`** (`@rrweb/replay`) — rebuilds the initial snapshot and **replays
  the list _or stream_ of subsequent events**.
- **`rrweb-player`** — optional GUI (play/pause/seek) on top of `replay`. Not
  needed for a live mirror; the raw `Replayer` is the relevant surface.

**What we actually consume for GlassGate's DOM tier:** `@rrweb/replay`'s
`Replayer` runs **client-side as OUR trusted reconstruction code**. Target-site
JS is never in these packages' output — `snapshot()` turns `<script>` into inert
`<noscript>` (§2). So the anchor confirmation for FidelitySPA's "trusted
reconstruction" framing holds: **the client only ever runs rrweb over inert
serialized data.** HIGH.

---

## 2. What `rrweb-snapshot` serializes, and how `rebuild` works

Primary source: `docs/serialization.md` + `packages/rrweb-snapshot/README.md`
(HIGH throughout unless noted).

**Serialize (`snapshot()`), the five documented transforms:**
1. **Scripts neutralized** — `<script>` tags are replaced with placeholder
   `<noscript>`; script *content* is discarded (the DOM effects scripts produce
   are captured instead, as mutations). This is the core "inert" guarantee.
2. **View-state inlined into attributes** — state not reflected in HTML is read
   and stored, e.g. `<input type="text">`'s live `.value` becomes a `value=`
   attribute. (Also dialog open/modal state via `rr_open_mode`, per
   `rrweb-snapshot/src/types.ts`.)
3. **Relative → absolute paths** — `href`/`src` **and URLs inside CSS** are
   rewritten to absolute so they resolve against the replay origin, not the
   client page.
4. **Stylesheets inlined** — "If the recorded page links to external style
   sheets, we can get its parsed CSS rules from the browser, generate an inline
   style sheet containing all these rules." → **This is authored/parsed CSS
   rules pulled from `CSSStyleSheet.cssRules`, NOT `getComputedStyle` per node.**
   rrweb transports *stylesheets* (rules), not per-element computed style. This
   is a key contrast with CDP DOMSnapshot (§6B), which transports **computed**
   style. Controlled by the `inlineStylesheet` option (default `true`, but
   **deprecated since 2.0.0**, slated to be superseded by future `captureAssets`
   APIs — guide.md). MEDIUM on the deprecation trajectory.
5. **Per-node id + id→Node map** — every Node (elements, text, comments) gets a
   unique stable `id`; the recorder and replayer both maintain an identical
   `id → Node` "mirror" so incremental events reference only an `id`.

**Serialized tree shape** (serialization.md): `{ type, tagName, attributes,
childNodes[], id }`, node types include Document / Element / Text / Comment. The
top-level event carrying it is `EventType.FullSnapshot` whose `data.node` is a
`serializedNodeWithId` plus `initialOffset` (scroll). HIGH.

**Rebuild (`rebuild()`), and the 2.x security posture change (isolation-relevant):**
- `rebuild()` reconstructs DOM from the snapshot, storing serialized meta in the
  mirror so incremental events can find nodes.
- **NEW in 2.x:** `rebuild()` is now a low-level API that **requires a document
  created by `rebuildIntoSandboxedIframe()`** unless you pass
  `UNSAFE_allowUnprotectedRebuild: true`. *"Untrusted replay data must not be
  rebuilt directly into the top-level document or a caller-created iframe
  document."* (rrweb-snapshot/README.md). **HIGH — directly load-bearing for the
  isolation-gap section (§7).**

---

## 3. `record` — the incremental event model & wire shape

Primary source: `docs/observer.md`, `packages/types/src/index.ts` (the `@rrweb/types`
enums/type defs), guide.md options table. HIGH throughout.

**Event envelope** (`eventWithTime`): `{ type: EventType, data, timestamp, delay? }`.

**`EventType` enum** (order = numeric value):
`DomContentLoaded, Load, FullSnapshot, IncrementalSnapshot, Meta, Custom,
Plugin, Asset`.
- `Meta` carries `{ href, width, height }` (viewport) — needed to size the mirror.
- A recording is **one `FullSnapshot` event followed by a stream of
  `IncrementalSnapshot` events.** This is precisely the shape a live mirror
  needs: send the full snapshot once, then forward increments.

**`IncrementalSource` enum** (what the increments carry):
`Mutation, MouseMove, MouseInteraction, Scroll, ViewportResize, Input, TouchMove,
MediaInteraction, StyleSheetRule, CanvasMutation, Font, Log, Drag,
StyleDeclaration, Selection, AdoptedStyleSheet, CustomElement`.

**The mutation wire shape** (`mutationCallbackParam`, the heart of the transport):
```
{ texts:      [{ id, value }],
  attributes: [{ id, attributes: { name: value | styleOM | null } }],
  removes:    [{ parentId, id, isShadow? }],
  adds:       [{ parentId, nextId, node: serializedNodeWithId }] }
```
This is a classic virtual-DOM-diff-over-the-wire: adds/removes reference parent+
sibling by id, attribute/text changes reference a single id. `removedNodeMutation`
carries an `isShadow?` flag (→ shadow DOM is a first-class citizen, §5). HIGH.

**How the increments are produced** (observer.md):
- **DOM changes via `MutationObserver`** — bulk async callback; rrweb does
  "lazy" processing + dedup across a callback batch, and drops nodes that were
  added-then-removed within the same batch ("dropped nodes"). This is the
  non-trivial correctness core rrweb already solved (and that Approach B would
  have to re-implement).
- **Input** — listens to `input`/`change`, plus **hooks property setters**
  (`Object.defineProperty`) to catch *programmatic* value changes that don't
  fire events; radio-group siblings handled specially.
- **Mouse move** — two-layer throttle (≤ once/20 ms sampled, flushed ≤ once/500 ms),
  with negative `delay` correction for replay timing.
- **Attribute coalescing** — only the final value of an attribute per node per
  callback is kept (e.g. textarea resize spam is collapsed).

**Relevant `record()` options** (guide.md options table, HIGH) — these are the
capability knobs for hard cases:
`recordCanvas` (default false), `sampling.canvas` (`'all'` | 1–60 fps),
`recordCrossOriginIframes` (default false; **requires rrweb injected into each
child iframe**), `collectFonts` (default false), `inlineStylesheet`/`inlineImages`
(deprecated-but-supported), `slimDOMOptions`, `dataURLOptions` (canvas image
format/quality), `plugins[]`, `checkoutEveryNth`/`checkoutEveryNms` (periodic
full re-snapshot — a natural **resync** primitive for a live mirror).

**Typical sizes** (MEDIUM — reasoned from the model, not a benchmark in this pass;
Phase-11-style measurement is required, see Open questions):
- FullSnapshot ≈ serialized HTML + inlined CSS of the current view → **tens to
  low-hundreds of KB** for a heavy SPA (dominated by inlined stylesheets).
- Steady-state increments are **small** (an add/remove/attr/text touches only
  changed ids), typically **hundreds of bytes to a few KB per mutation batch** —
  the whole premise of the DOM-transport bandwidth win over pixels. rrweb's own
  throttling (mousemove) and coalescing (attributes) are aimed at keeping the
  stream small. **This is the central quantity the POC must measure vs the pixel
  path**, not assume.

---

## 4. LIVE MIRROR — can the replayer be driven live? **YES.** (the critical finding)

Primary source: `docs/recipes/live-mode.md` + Replayer options table (guide.md).
**HIGH.** This is the single most load-bearing capability question, and rrweb
answers it directly — the replayer is a first-class **real-time mirror**, not
only a recorded-session player.

```js
import { Replayer } from '@rrweb/replay';
const replayer = new Replayer([], { liveMode: true });
replayer.startLive();                 // baseline = Date.now() by default
function onReceive(event) { replayer.addEvent(event); }  // feed WS events as they arrive
```
- `liveMode: true` + `startLive(baselineTime?)` + `addEvent(event)` is the
  documented "real-time way … also useful for real-time collaboration."
- **Jitter buffer built in:** `startLive(Date.now() - BUFFER_MS)` delays replay
  by a fixed lag to absorb network + rrweb's own throttle delay ("If the time of
  data transportation is not longer than 1 second, the user will not feel
  laggy"). Directly maps to GlassGate's WS transport latency budget.
- Replay runs inside a **sandboxed replay iframe** with a `requestAnimationFrame`
  calibrated timer; incremental snapshots apply within ~1 frame.
- Replayer emits lifecycle events (`fullsnapshot-rebuilded`, `event-cast`,
  `resize`, …) via `.on(EVENT, cb)` — useful hooks for the client's readiness/
  health signalling.

**Consequence for GlassGate:** the client side of the DOM tier is essentially
`@rrweb/replay` in live mode listening on the existing WS. Input still forwards
to the server exactly as today (§ contract: `internal/input` CDP `proto.Input*`);
the server's real Chromium reacts; rrweb increments stream back and `addEvent()`
applies them. The DOM tier does **not** need rrweb's replay of recorded mouse/
input events for correctness — those are the *server's* reality being mirrored —
though rrweb's mouse/interaction increments can optionally drive a cosmetic
remote-cursor overlay.

**Note (MEDIUM):** `useVirtualDom` (default true) is a replay optimization for
*seeking* in recorded sessions; in pure forward live mode it is largely inert.
No blocker, flagged for the perf spike.

---

## 5. Hard-case handling — native / plugin / dropped (mechanism only)

FEATURES.md owns the transparent/partial/broken *user-facing* verdict; this table
states the **mechanism** rrweb uses so that verdict is grounded. Grades cite the
enum/options/recipe primary sources.

| Case | rrweb mechanism | Grade | Source |
|---|---|---|---|
| **External stylesheets** | Inlined at snapshot from parsed `cssRules`; runtime rule edits stream as `StyleSheetRule` / `StyleDeclaration` increments | HIGH | serialization.md; `IncrementalSource` enum |
| **`@font-face` / web fonts** | `collectFonts: true` collects fonts; `Font` increment (`fontParam { family, fontSource, buffer, descriptors }`) | HIGH | guide.md option; `fontParam` type |
| **Constructable / adopted stylesheets** (web components) | `AdoptedStyleSheet` increment (`adoptedStyleSheetParam { id, styles[], styleIds[] }`) | HIGH | `IncrementalSource`; type def |
| **`<canvas>` / WebGL / WebGL2** | **NOT captured by default.** `recordCanvas:true` serializes canvas ops as `CanvasMutation` commands (`canvasMutationParam`, `CanvasContext {2D,WebGL,WebGL2}`); or `sampling.canvas: N` snapshots the canvas as images at N fps (≤60). **Replay requires `UNSAFE_replayCanvas:true`, which adds `allow-scripts` to the replay iframe and OPTS OUT of sandbox protection.** Alt: WebRTC canvas plugin (below). | HIGH | canvas.md; `CanvasContext`/`canvasMutationParam` types; Replayer options |
| **`<video>` / `<audio>` / media** | Element + attributes serialized; play/pause/seek/rate/mute stream as `MediaInteraction` increments. The **media bytes themselves are not transported by the DOM stream** — the element `src` is rewritten absolute and the *client* would fetch it (isolation-relevant, §7). | MEDIUM | `IncrementalSource.MediaInteraction`; serialization.md (absolute src) |
| **`<input>` / `<textarea>` / `<select>` form state** | Value inlined at snapshot; live changes (human + programmatic via setter hooks) stream as `Input` increments; radio groups special-cased; masking options exist | HIGH | observer.md; guide.md |
| **Shadow DOM / web components** | First-class: serialized nodes carry shadow-host/shadow flags (`removedNodeMutation.isShadow`), plus `CustomElement` and `AdoptedStyleSheet` increments | HIGH (support) / MEDIUM (heavy-WC fidelity) | `IncrementalSource` enum; mutation types |
| **Cross-origin iframes** | `recordCrossOriginIframes:true` **but rrweb must be injected into EACH child iframe** (postMessage id-mirroring via `ICrossOriginIframeMirror`). Same-origin iframes are captured inline. | HIGH | guide.md option; `ICrossOriginIframeMirror` type |
| **Scroll / focus / selection** | `Scroll`, `MouseInteraction` (Focus/Blur), `Selection` increments; initial scroll in FullSnapshot `initialOffset` | HIGH | `IncrementalSource` enum |
| **`:hover` (no JS to trigger it client-side)** | Replayer rewrites `:hover` rules to a `.:hover` class and toggles it on mouse increments | HIGH | replay.md |
| **Plugin surface** (extends record+replay) | `plugins[]` on both sides; official plugins incl. **canvas-over-WebRTC** (`rrweb-plugin-canvas-webrtc-record`/`-replay`), console, network | HIGH | canvas.md; guide.md; `RecordPlugin` type |

**Takeaway for FEATURES.md:** the DOM stream natively covers structural/text/
style/form/scroll/selection and (opt-in) fonts, canvas, media-controls, shadow
DOM. The genuinely **pixel-territory** cases — WebGL/canvas at high fps, live
`<video>` frames — are exactly where rrweb points you at **WebRTC canvas
streaming** or image sampling, i.e. a hybrid that reintroduces the pixel path for
those subtrees. That hybrid boundary is the crux of "transparent for heavy SPAs."
MEDIUM.

---

## 6. Server-side capture — the two approaches

Both run **entirely inside the server-side headless Chromium** (Chromium v149,
`--headless=new`), driven by go-rod v0.116.2 / CDP. In both, **target-site JS
executes only server-side; the client receives only serialized data.** The
difference is *who builds the mutation stream*.

### Approach A — Inject `@rrweb/record` into the page (rrweb-shaped)

**Mechanism (pure-Go/CDP + client JS, no new cgo — matches the constraint):**
- Inject the rrweb-record bundle + a start-hook on every document via
  **`Page.addScriptToEvaluateOnNewDocument`** — in-repo this is
  go-rod's `page.EvalOnNewDocument(...)`, the **exact v5.0 clipboard precedent**
  (`internal/browser/clipboard.go`: `EvalOnNewDocument` for the hook, `page.Expose`
  for the JS→Go binding). HIGH (verified in-repo).
- Exfil each rrweb `emit(event)` to Go via **`page.Expose("__ggEmit", …)`**,
  which go-rod implements as `Runtime.addBinding` + a `Runtime.bindingCalled`
  pump goroutine (same shape as the clipboard `__ggCopyEmit` binding). HIGH.
- Go then frames events onto the WS; the client's `@rrweb/replay` live Replayer
  applies them.

**Pros:** rrweb solves the hard parts for us — MutationObserver batching/dedup/
dropped-node handling, setter-hook input capture, throttling, stylesheet
inlining, the `id→Node` mirror, and a **matching replayer**. Full snapshot +
increment stream + live mode are turnkey (§3, §4). Lowest build risk for a
fidelity-first POC. HIGH.

**Cons / risks:**
- rrweb runs **inside the target page's JS realm** → it shares globals with
  hostile target JS; a page can in principle detect, disable, or feed rrweb
  garbage (monkey-patch `MutationObserver`, `Object.defineProperty`, etc.). This
  is a *fidelity/robustness* risk in the POC and an *integrity* concern for the
  deferred isolation milestone. MEDIUM.
- Per-event `bindingCalled` has IPC overhead; a chatty SPA can emit many
  increments/sec. Batching in the injected JS before `emit` is the mitigation
  (measure in the perf spike). MEDIUM.
- Bundle-injection footprint + version coupling between injected `@rrweb/record`
  and client `@rrweb/replay` (keep them the same 2.x version). LOW.

### Approach B — Pure server-side CDP snapshot (no page injection)

**Mechanism:** build the serialization in Go from CDP, no JS in the target page.
- **`DOMSnapshot.captureSnapshot(computedStyles[])`** — *"Returns a document
  snapshot, including the full DOM tree of the root node (including iframes,
  template contents, and imported documents) in a flattened array, as well as
  layout and white-listed computed style information for the nodes. **Shadow DOM
  in the returned DOM tree is flattened.**"* Returns `documents[]`
  (`DocumentSnapshot`: nodes table, layout tree, post-layout text boxes, scroll
  offsets, content width/height) + a shared `strings[]` table (all string props
  are indices into it). HIGH — Chrome DevTools Protocol `tot` docs
  (https://chromedevtools.github.io/devtools-protocol/tot/DOMSnapshot/) and
  go-rod `lib/proto` (`DOMSnapshotCaptureSnapshot` / `DOMSnapshotDocumentSnapshot`).
- Supporting APIs: `DOM.getDocument`/`DOM.getFlattenedDocument`,
  `CSS.getComputedStyleForNode`, `DOM.getBoxModel`. `DOMSnapshot.getSnapshot` is
  **deprecated** — use `captureSnapshot`. HIGH.

**What `captureSnapshot` gives you vs rrweb (critical distinction):**
- It transports **computed style** (a whitelist of CSS properties per laid-out
  node) + **layout rectangles** + **post-layout text boxes** — i.e. a
  *flattened, computed, layout-resolved* picture. rrweb transports **authored
  stylesheet rules** + the live DOM tree and lets the client's browser re-layout.
- Computed-style-per-node is **large and lossy for reconstruction**: it is the
  resolved output, not the cascade, so rebuilding an editable/interactive DOM
  from it (rather than a static paint) is awkward — you would emit huge inline
  `style=""` per node. It's well suited to a *static* faithful snapshot, less so
  to a *live editable mirror*. MEDIUM.

**The disqualifying gap for a live mirror:** **CDP `DOMSnapshot` is one-shot.**
There is **no CDP "DOM mutation stream" equivalent to rrweb's increment feed.**
CDP `DOM` domain emits low-level events (`DOM.childNodeInserted`,
`childNodeRemoved`, `attributeModified`, `characterDataModified`, …) but these
are unbatched, node-handle-oriented, and **you would have to build the entire
diff/dedup/dropped-node/id-mirror engine yourself in Go** — re-deriving exactly
what observer.md documents rrweb already does, plus write a matching client
rebuilder (you could still target `@rrweb/replay`'s event schema to reuse the
client, but you'd be hand-authoring rrweb-shaped increments from CDP events).
HIGH that this is a much larger build; MEDIUM on feasibility.

**Pros:** zero target-JS interaction (no rrweb in the hostile realm → cannot be
detected/subverted by page JS), pure-Go control of the serialized bytes, natural
fit with the deferred **sanitization** milestone (Go owns the tree before it
leaves the server). MEDIUM.

**Cons:** one-shot only (no native mutation stream), computed-style bloat,
you re-implement rrweb's mutation engine, and per-snapshot cost is high for a
heavy SPA if used as a polling loop. HIGH.

### Trade-off verdict

| | A: inject rrweb-record | B: CDP DOMSnapshot |
|---|---|---|
| Mutation stream | **native (rrweb)** | **build it yourself** |
| Live mirror ready | **yes (§4)** | only via bespoke diff loop |
| Target-JS surface in page | rrweb shares realm (subvertible) | **none** |
| CSS model | authored rules (re-layout on client) | computed style (bloated, lossy for edit) |
| Shadow DOM | native flags | flattened by CDP |
| Build size for POC | **small** | large |
| Fits deferred sanitization | client-side sandbox only | **Go owns tree pre-egress** |

**For the fidelity-first POC: anchor on A** — it's the fastest path to a truthful
answer to "can a heavy SPA be mirrored transparently?", because rrweb already
owns the mutation-streaming correctness that dominates the risk. **Keep B on the
roadmap as (i) a correctness oracle** — periodically `captureSnapshot` and diff
against the rrweb-reconstructed client DOM to *measure* fidelity drift, and
**(ii) the natural substrate for the future isolation milestone** where Go must
own/sanitize the tree before egress. A **periodic full re-snapshot resync**
(rrweb `checkoutEveryNms`, or a CDP re-snapshot) bounds drift in both. MEDIUM.

---

## 7. Isolation gap — ENUMERATED (not designed; deferred per co-driver)

The DOM transport, unlike the pixel path, **sends web technologies (HTML/CSS/
URLs) to the client**. Even with target JS stripped, the reconstruction surface
is real. Enumerated, so the follow-up milestone can scope closure:

1. **Reconstruction attack surface exists by construction.** Cloudflare's own
   articulation of why NVR avoids DOM reconstruction: *"it still transmits
   underlying web technologies (HTML, CSS, etc.) to the local device … the
   underlying data transport can still be an attack vector, as malicious scripts
   or content might potentially evade sanitization."* (Cloudflare NVR docs,
   HIGH). Menlo's DOM-reconstruction RBI **relies on sanitization** (stripping
   `<script>`, active content) as the security control (Menlo ACR, HIGH). Our
   POC defers that sanitizer.
2. **rrweb 2.x already forces a client sandbox** — `rebuild()` refuses to build
   into the top document without `rebuildIntoSandboxedIframe()` or
   `UNSAFE_allowUnprotectedRebuild:true` (§2, HIGH). Using `@rrweb/replay`'s
   default sandboxed replay iframe is a partial mitigation *for free*; bypassing
   it (any `UNSAFE_*` flag) reopens script execution.
3. **Canvas replay is explicitly unsafe** — `UNSAFE_replayCanvas:true` **adds
   `allow-scripts` to the replay iframe**, opting out of sandbox protection
   (canvas.md, HIGH). So the very hard case that pushes fidelity (canvas/WebGL)
   also punctures the client sandbox. This tension must be named in the GO/NO-GO.
4. **Inert-HTML is not inert-content** — CSS can carry exfiltration/UI-redress
   vectors (`url()` requests, `@import`, attribute-selector keyloggers), and any
   client-fetched sub-resource (`<img>`, media `src` rewritten absolute in §2/§5)
   is a beacon/attack channel. Not closed here.
5. **Injection-realm integrity (Approach A)** — hostile page JS shares the realm
   with injected rrweb and can subvert capture (feed false increments). A
   fidelity risk now; an integrity risk later.
6. **Same-origin collapse on the client** — reconstructing multiple origins into
   one replay document erases the target's origin boundaries; cross-origin iframe
   content mirrored inline loses its sandbox unless preserved deliberately.

Closure (a sanitizer/CSP/sub-resource-proxy design) is **out of scope for
v6.0** — this list is the handoff to the deferred isolation-hardening milestone.

---

## 8. Prior art (brief, for context)

- **Menlo Security — Adaptive Clientless Rendering (ACR).** The canonical
  commercial DOM-reconstruction RBI: a cloud "digital twin" browser executes the
  page, **strips active content / `<script>`**, and ships a sanitized/reconstructed
  DOM+CSS that the *endpoint browser renders with its own engine* ("Smart DOM" =
  reconstruct the Layer Tree). This is the closest analogue to GlassGate's v6.0
  goal; its security explicitly **rests on sanitization** — validating our
  decision to treat sanitization as a first-class (deferred) milestone, not an
  afterthought. HIGH (vendor + analyst sources; conceptual, not source code).
- **Cloudflare — Network Vector Rendering (NVR).** A **third category**, neither
  pixels nor DOM: intercepts **Skia draw commands** pre-rasterization, ships
  tokenized/compressed vector commands, replayed by a client WASM+Skia runtime.
  Explicitly rejects DOM reconstruction on the grounds in §7.1. Useful as the
  "what we are NOT doing" contrast and as the strongest articulation of the DOM
  path's security cost. HIGH (conceptual).
- **BrowserBox (DOSAYGO).** OSS/commercial RBI. **Pro = pixel streaming** (~60
  FPS, JPEG screencast frames + JSON metadata; "remote desktop for the browser")
  — same family as GlassGate's *current* path. Notably, **"BrowserBox Regular"
  (older/OSS) streamed the server DOM as text reconstructed on the client, with
  audio/video/canvas via WebRTC** — a direct OSS precedent for *both* the DOM
  transport *and* the exact "media/canvas fall back to WebRTC" hybrid boundary we
  identified in §5. MEDIUM (secondary sources; worth a source-code read in the
  research follow-up).
- **Phoenix LiveView / Hotwire Turbo — DOM-diff-over-WS *mechanism* references
  (not RBI, not proxies).** Both keep the authoritative rendered DOM server-side
  and push **minimal DOM patches over a persistent connection**; the thin client
  morphs its DOM (LiveView: static/dynamic template diffs over Phoenix Channels/
  WebSocket + morphdom-style patching; Turbo Streams: HTML-fragment
  append/prepend/replace/update/remove over WebSocket/SSE). They prove the
  *pattern* — server-authoritative DOM, thin client patches, input round-trips —
  at production scale, and are worth studying for **diff-framing and
  reconnection/resync** ergonomics even though neither reconstructs a *foreign*
  page. MEDIUM (well-established; cite official docs:
  https://hexdocs.pm/phoenix_live_view , https://turbo.hotwired.dev ).

---

## Open feasibility questions

Falsifiable, measure-first (Phase-11 discipline). These drive GO / NO-GO / HYBRID-ONLY:

1. **Fidelity on a heavy SPA (the central question).** For real targets (Gmail,
   Google Maps, Figma-class canvas app, a React/Vue dashboard), does the
   rrweb-reconstructed client DOM stay pixel/behaviour-faithful to the server
   over a multi-minute interactive session, or does drift accumulate? → measured
   by CDP `captureSnapshot` diff oracle (§6B) + visual diff. *Owner: FEATURES.md
   consumes; needs a measurement spike.*
2. **Increment stream volume vs the pixel path.** What is the actual bytes/sec
   and events/sec of the rrweb stream for a chatty SPA, and does it beat
   tile/VP8 at the same fidelity? (§3 sizes are reasoned, not measured.) The
   whole value proposition is unproven until benchmarked against the existing
   `stream.Sink` pixel transports.
3. **Canvas/WebGL/video — can they be transparent without puncturing the client
   sandbox?** rrweb's answers (`UNSAFE_replayCanvas` → `allow-scripts`; image
   sampling; WebRTC canvas plugin) all trade isolation or fidelity. Does the
   hybrid boundary (§5) hold, or does any heavy-canvas SPA force full pixel
   fallback (→ HYBRID-ONLY verdict)?
4. **Injection realm robustness (Approach A).** Can a hostile/uncooperative page
   detect or subvert injected rrweb enough to break the mirror? How often do
   real SPAs monkey-patch `MutationObserver`/`defineProperty`?
5. **`bindingCalled` exfil throughput.** Does `page.Expose` sustain a heavy SPA's
   increment rate, or is in-page batching mandatory (and at what latency cost)?
6. **Cross-origin iframe cost.** `recordCrossOriginIframes` needs rrweb injected
   into every child frame — is that tractable via `addScriptToEvaluateOnNewDocument`
   across frames in go-rod, and what breaks when a target uses many 3rd-party
   iframes?
7. **Resync strategy.** What re-snapshot cadence (`checkoutEveryNms` vs CDP
   re-`captureSnapshot`) bounds drift acceptably without a bandwidth spike that
   erases the pixel-path advantage?
8. **Is Approach B ever worth it for the POC**, or strictly a future/oracle tool?
   (Current lean: oracle + future isolation substrate, not the POC transport.)

## Overall confidence

**HIGH** on the framework capability findings — rrweb 2.1.0 / MIT, the
serialize/rebuild model, the incremental event + mutation wire shape, the
**live-mirror** API (`liveMode`+`startLive`+`addEvent`), the hard-case
mechanisms, the 2.x sandbox-rebuild posture, and the CDP `DOMSnapshot` semantics
are all verified against primary sources (rrweb repo docs/types, CDP `tot` docs,
go-rod `lib/proto`, in-repo v5.0 injection precedent).

**MEDIUM** on the quantitative and outcome questions — stream sizes, heavy-SPA
fidelity, canvas/video hybrid boundary, and injection-realm robustness are
**reasoned, not yet measured**, and are exactly what the milestone's measurement
spike must settle. The toolchain to *build* the POC is confirmed available and
buildable within GlassGate's constraints (pure-Go/CDP + client JS, no new cgo,
both build legs unaffected — the DOM tier is additive alongside the unchanged
pixel `stream.Sink` transports). Whether it is *transparent for heavy SPAs*
remains the open, falsifiable question.
