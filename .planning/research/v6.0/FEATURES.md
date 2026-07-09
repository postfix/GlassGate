# v6.0 Research — FEATURES: DOM-Reconstruction Transport Fidelity on Heavy Interactive SPAs

**Researcher:** FidelitySPA · **Date:** 2026-07-09 · **Milestone:** v6.0 Semantic DOM Transport (feasibility POC)

**Question answered:** For a DOM-mirror transport where the client reconstructs an inert, script-free DOM and *input is forwarded to a server-side real browser*, **what is transparent and what breaks** — especially on heavy, interactive SPAs (React/Vue/Angular apps, infinite scroll, live dashboards, video sites, canvas apps, maps)?

**Scope boundary (coordinated with siblings):** This file owns the **per-pattern user-facing fidelity verdict** and the **interaction round-trip tolerance analysis**. Mechanism internals (rrweb capture APIs, DOMSnapshot vs injected-record, the two server-capture approaches) are owned by `STACK.md`. The bandwidth/CPU crossover, state-desync failure modes, isolation attack surface, and the aggregate GO/NO-GO/HYBRID verdict are owned by `PITFALLS.md`. This file feeds both.

---

## 0. The transport model being graded

```mermaid
flowchart LR
  U[Thin client: trusted rrweb Replayer + input capture] -- "input (click/type/scroll/hover) forwarded via CDP proto.Input*" --> S
  S[Server headless Chromium: runs REAL page + target JS] -- "serialized inert DOM + incremental mutations (no target JS)" --> U
```

Two facts fix every verdict below (confirmed by `StackRrweb` over IRC, 2026-07-09):

1. **Target-site JavaScript executes ONLY in the server Chromium.** The client receives serialized DOM/CSS + a MutationObserver-style incremental stream and replays it with *our* trusted rrweb Replayer. Target JS never reaches the client. rrweb-snapshot's own description: it produces "a static HTML based 'screenshot' of the current web page state, **with all Javascript deactivated**" (rrweb README, "Project Structure", github.com/rrweb-io/rrweb/blob/master/README.md).
2. **The client mirror is inert but is still a live browser.** It runs CSS, layout, native form widgets, native scrolling, and native text selection on the reconstructed DOM. This is the crux of the fidelity split: **anything the browser does from static CSS/DOM alone survives; anything driven by the page's own JS must round-trip to the server.**

Two consequences frame the whole analysis:

- **Rendering fidelity** (can the *current computed state* be serialized and reconstructed?) is largely an rrweb-snapshot capability question.
- **Interactivity fidelity** (does *interacting* feel right?) is governed by (a) whether the interaction can be satisfied locally on the inert mirror or must round-trip, and (b) whether the authoritative JS state on the server stays in sync with the mirror.

Latency framing (from `PitfallsFeasibility`, IRC 2026-07-09, to be the citation anchor for the comparative verdict): **DOM transport does not add input→first-visible-change latency over the shipped pixel path** — both round-trip input and both compute the reaction server-side. The DOM mirror's *advantage* is that some interactions never need the round-trip at all (local handling); its *risk* is that JS-authoritative interactions desync because the JS lives on the server.

---

## 1. Fidelity table

Verdict legend: **Transparent** = reconstructs and behaves indistinguishably for the common case; **Partial** = renders/works but with caveats, degradation, or lag; **Broken** = cannot be faithfully reconstructed via DOM alone → needs pixel/media fallback.

Two sub-columns separate the two failure axes:
- **Render** = can the current state be serialized + rebuilt as inert DOM/CSS?
- **Interact** = does interacting with it feel right given round-trip + inert mirror?

### 1a. CSS & static rendering

| Dimension | Render | Interact | Verdict | Why / source |
|---|---|---|---|---|
| Static text & layout | ✅ | ✅ | **Transparent** | rrweb-snapshot's core competency; the "static HTML screenshot" case (rrweb README). This is the baseline the whole POC rests on. |
| External stylesheets | ✅* | ✅ | **Transparent → Partial** | rrweb inlines linked CSS (`inlineStylesheet` default `true`, rrweb guide). *Caveat:* cross-origin stylesheets blocked by CORS can't be read into `cssRules` and fail to inline → styling gaps; rrweb docs note "browser differences, security configurations (CORS, CSP)… a DOM recording might not look exactly like the page" (rrweb live-mode limitations, YC/GitHub via search). `inlineStylesheet` is deprecated in 2.0 toward a `captureAssets` API. |
| @font-face / web fonts | ⚠️ | ✅ | **Partial** | Font collection is opt-in (`collectFonts` default `false`, rrweb guide). Without it the mirror falls back to client-available fonts → different metrics, FOUT/FOIT, reflow, and layout drift on font-dependent designs. |
| CSS animations / transitions | ✅ | ⚠️ | **Partial** | Pure keyframe/transition CSS runs **client-side on the inert mirror** → decorative animation plays locally with zero round-trip (a win). But when the *trigger* is a JS class toggle (`.is-open`), the trigger round-trips; and the rrweb Replayer pauses CSS animation when the player is paused (`pauseAnimation` default `true`, rrweb guide). Declarative = transparent; JS-orchestrated = partial. |
| Pseudo-elements ::before / ::after | ✅ | ✅ | **Transparent** | Rendered by the client browser from serialized CSS (incl. generated `content`). No JS dependency. |
| Media queries | ✅ | ⚠️ | **Partial** | CSS `@media` re-evaluates on the client against the *replay iframe* size, so if the mirror is sized to the client viewport, breakpoints resolve locally. Risk: the server rendered at the **server** viewport, so any JS-driven responsive logic (`matchMedia` listeners, ResizeObserver) reflects the server's size, not the client's → possible double-responsive / mismatch. Viewport must be matched server↔client. |
| CSS custom properties (variables) | ✅ | ⚠️ | **Transparent → Partial** | Static variables live in serialized CSS; the client browser resolves them (transparent). Runtime JS mutation of `--vars` (theming toggles, animated vars) round-trips as a style mutation. |

### 1b. SPA structure & navigation

| Dimension | Render | Interact | Verdict | Why / source |
|---|---|---|---|---|
| Client-side routing / SPA navigation | ✅ | ✅* | **Transparent → Partial** | A route change in React/Vue/Angular is a large subtree swap the server's MutationObserver captures and streams; the mirror follows it. No hard browser navigation fires, so there is no natural full-snapshot checkpoint — it arrives as a **mutation burst** (bandwidth/desync risk → `PITFALLS.md`). The URL bar / history is a separate concern the transport must synthesize. Functionally followable = the mirror's sweet spot for structure. |
| Real-time (WebSocket / SSE-driven) DOM updates | ✅ | ✅ | **Transparent** | **Best-fit case.** A live dashboard's own WS/SSE connection runs server-side and mutates the server DOM; MutationObserver captures; mutations stream to the mirror. *No user interaction needed* — the server does all the work and pushes. Only cost is mutation volume (mutation-storm bandwidth → `PITFALLS.md`). This is precisely what a DOM mirror is good at. |
| Shadow DOM / web components | ✅ | ⚠️ | **Partial** | rrweb's `ShadowDomManager` patches `attachShadow` and installs per-root observers, so shadow trees are captured and rebuilt (DeepWiki "Special Element Recording", shadow-dom-manager.ts). But a custom element's **upgrade** (its JS class) never runs client-side — the mirror shows the server-rendered shadow content, and future component behavior is server-authoritative → structurally supported, behaviorally round-tripped. |
| Portals / modals / tooltips | ✅ | ⚠️ | **Partial** | Portal/modal open = append-to-`<body>` mutation the mirror follows and renders correctly. But the *trigger* (open-on-click) round-trips, and JS-positioned overlays (Popper.js/floating-ui) compute position server-side. CSS-only tooltips render + hover locally (win); JS tooltips lag. |
| Virtualized / windowed lists (react-window, react-virtualized, TanStack Virtual) | ⚠️ | ❌ | **Broken (interactively)** | Virtualization recycles DOM rows on scroll **in JS, server-side**. If the client scrolls its local mirror (the natural win), it scrolls into rows that don't exist yet → blank gaps until the scroll forwards, the server virtualizer runs, and new rows stream back. If instead scroll is fully forwarded (mirror not locally scrolled), it degrades to round-trip lag like pixels. Either way fast scroll feels broken. |
| Lazy-loaded / IntersectionObserver content | ⚠️ | ❌ | **Broken (interactively)** | `IntersectionObserver` fires against the **server** viewport/scroll. Local mirror scroll does not trigger it; the scroll must forward → server IO fires → content loads → mutations return → laggy reveal / pop-in. `loading="lazy"` images behave the same. |
| Infinite scroll feeds | ⚠️ | ❌ | **Broken (interactively)** | Same mechanism as lazy-load + virtualization: new page loads are server-JS-triggered on scroll position. Continuous fast scroll outruns the round-trip → blank runway then bursts. |

### 1c. Forms, input, and selection state

| Dimension | Render | Interact | Verdict | Why / source |
|---|---|---|---|---|
| Text input `value` | ✅ | ❌ | **Broken-feeling** | rrweb records input value as events, but under **input forwarding** each keystroke goes client→server, the server input fires, its value mutates, and the change streams back → per-keystroke echo lag. Classic co-browsing pain. Requires local optimistic echo to feel usable, which reintroduces desync risk (→ `PITFALLS.md`). |
| Focus / blur | ✅ | ⚠️ | **Partial** | rrweb captures focus (`triggerFocus` default `true` on replay, rrweb guide). Native focus on the inert mirror can be applied locally, but authoritative focus (which field the *server* thinks is active) must stay synced. |
| Caret position / text selection | ⚠️ | ⚠️ | **Partial** | Selecting/copying text works **locally** on the inert mirror with zero round-trip — a genuine win pixels can't do (pixels have no selectable text; Menlo cites copy-paste + find-in-page breaking under pixel streaming, menlosecurity.com). But an *editing* caret inside a controlled input must reconcile with the server's caret. |
| IME / composition (CJK, accents) | ❌ | ❌ | **Broken** | Composition sessions are stateful and latency-sensitive; round-tripping `compositionstart/update/end` to a server-side field while echoing candidate windows is a known-hard problem. High risk of dropped/duplicated characters. |
| Checkbox / radio / select | ✅ | ⚠️ | **Partial** | Discrete state change round-trips cleanly (tolerant of ~1 RTT). Native `<select>` popups are OS-drawn and outside the DOM (rrweb "cannot record… native OS menus", live-mode limits via search). |
| contenteditable / rich-text editors | ⚠️ | ❌ | **Broken** | Combines every hard case: caret, selection, composition, JS-driven formatting, all round-tripped against a server-authoritative editor. Notion/Google Docs-class editing is not faithfully reproducible via inert DOM mirror. |

### 1d. Scroll & pointer states

| Dimension | Render | Interact | Verdict | Why / source |
|---|---|---|---|---|
| Scroll position (passive) | ✅ | ✅ | **Transparent (local win)** | The mirror can scroll its own reconstructed DOM locally with no round-trip — smoother than pixels, which must stream every scrolled frame (`PitfallsFeasibility` verdict). rrweb records scroll for sync, but co-browse scroll can be client-local. |
| Scroll-linked effects (parallax, sticky-on-scroll, scroll-triggered animation) | ⚠️ | ❌ | **Broken (desync)** | These are driven by JS scroll listeners running server-side. Local mirror scroll won't fire them; forwarding scroll makes the effect lag the actual scroll → parallax/sticky visibly desyncs. Pure CSS `position: sticky` and `scroll-snap` work locally (transparent); JS scroll effects break. |
| Hover / :focus / :active (CSS) | ✅ | ✅ | **Transparent (local win)** | Pure CSS `:hover/:focus/:active` apply on the client mirror as the user's real cursor moves — instant, no round-trip. Pixels cannot do local hover at all. |
| Hover-intent menus / tooltips (JS) | ⚠️ | ❌ | **Broken-feeling** | `onmouseover`-built dropdowns and hover-intent mega-menus run server-side → the menu appears one RTT after the cursor arrives; sub-menu traversal compounds lag. This is the single most visible "feels broken" interaction. |
| Drag & drop (HTML5 or pointer-based) | ⚠️ | ❌ | **Broken** | Requires continuous low-latency pointer round-trips; the drag image / reorder preview is JS-rendered server-side → the dragged element trails the cursor. Trello/Kanban/sortable lists feel unusable. |

### 1e. Rich media & foreign content

| Dimension | Render | Interact | Verdict | Why / source |
|---|---|---|---|---|
| `<canvas>` 2D | ❌ | ❌ | **Broken → pixel fallback** | Canvas has no DOM representation of its pixels. rrweb offers only: (a) imperative op capture by patching `CanvasRenderingContext2D` methods (needs injected record, async-throttled, fragile — DeepWiki), (b) **image snapshots at max 15 fps** (`sampling.canvas`, rrweb canvas recipe) = low-fps video by another name, or (c) a **WebRTC pixel-stream plugin** (`rrweb-plugin-canvas-webrtc-*`, rrweb canvas recipe) = literally pixels. All three are fallbacks, not DOM. |
| WebGL / three.js / WebGPU | ❌ | ❌ | **Broken → pixel fallback** | Worse than 2D: WebGL is stateful; rrweb's WebGL recorder tracks a per-context object map and is the most fragile path (DeepWiki, webgl.ts). Interactive 3D/animation cannot round-trip. Pixel/video is the only faithful option. |
| `<video>` / `<audio>` | ❌ | ⚠️ | **Broken → media fallback** | rrweb captures playback **state** (play/pause/seek/volume/rate), not frames (DeepWiki media elements; Multiplayer docs: "media elements… playback state"). Reconstructing playback would require the client to fetch/play the media itself — an isolation break — and MSE/EME streams (YouTube, Netflix, Twitch, DRM) cannot be reconstructed from DOM at all. Needs the existing pixel/video path. |
| Cross-origin iframes (Stripe, embedded YouTube, OAuth, ads) | ⚠️ | ❌ | **Partial → Broken** | `recordCrossOriginIframes` is off by default and requires rrweb injected into **each** child frame via postMessage bridge (rrweb guide). Otherwise "only the iframe container is recorded, not its DOM or interactions" (Multiplayer docs). Server-side CDP can reach frames it controls, but sandboxed/3rd-party embeds commonly reconstruct as empty boxes. |
| Native OS surfaces (`<select>` dropdown, date picker, file dialog, `alert()`) | ❌ | ❌ | **Broken** | Outside the DOM entirely — "cannot record… data in popup dialogs, other browser tabs, or native OS menus" (rrweb live-mode limits via search). These already need special handling in the pixel path too. |

---

## 2. Interactivity round-trip analysis

rrweb by itself is a **one-way visual mirror, not a remote-control tool**: "The rrweb replayer… reconstructs the DOM visually but does not execute the original JavaScript… it's a visual replica rather than a live, manipulable environment," and "rrweb itself does not inherently support forwarding input… from the replayer's viewer back to the live user's session" (rrweb live-mode research, GitHub/YC/dev.to via search). GlassGate's v6.0 model = **rrweb visual mirror + GlassGate's existing input-forwarding** (`internal/input` CDP `proto.Input*`), i.e. co-browsing. That composition is the novel part and where interactivity fidelity is decided.

Three interaction classes, by round-trip tolerance:

**Class A — Locally handled by the inert mirror (zero round-trip; a win pixels structurally cannot match):**
- Passive scrolling of already-delivered content
- CSS `:hover / :focus / :active` visual states
- Text selection, copy, and find-in-page (Menlo explicitly cites these as *broken under pixel streaming* — menlosecurity.com)
- Native caret movement within an already-focused field (read-oriented)

These make DOM transport feel *better* than pixels for reading-heavy browsing.

**Class B — Round-trip-tolerant discrete actions (~1 RTT, acceptable):**
- Link/button click and the resulting SPA route change
- Checkbox/radio/toggle, `<select>` value change
- Form submit, expand/collapse, tab switch, click-to-open menu/modal
- Pagination clicks

These match the pixel path's latency exactly (both round-trip) and read as responsive at LAN/broadband RTT.

**Class C — Round-trip-intolerant / desyncing (feels broken; authoritative JS is server-side):**
- **Fast typing** — per-keystroke echo lag unless locally echoed (which risks desync)
- **IME / composition** — stateful, latency-fatal
- **Drag & drop** — continuous pointer stream + server-rendered drag preview trails the cursor
- **Hover-intent menus / mega-menus / autocomplete-typeahead** — dropdown appears one RTT late; the most visible degradation
- **Scroll-linked animation / parallax / sticky-JS** — effect lags the scroll it's tied to
- **Virtualized / infinite-scroll lists** — local scroll outruns server-side row generation → blank runway
- **Canvas / WebGL interaction, video scrubbing, games** — not reconstructible; must fall back to pixels

**Design implication for GlassGate:** the DOM tier is compelling for Class A + Class B content and structurally poor for Class C. Class C overlaps heavily with "heavy interactive SPA," which is exactly the transparency question the milestone poses — so the honest expectation is **hybrid**, not wholesale replacement. How rrweb-based live mirrors and RBI products handle this in practice (below) confirms the direction.

**How the field handles interactivity:**
- rrweb live mirrors (RePlaya-style "live tailing") stream ~50 events/sec and are read-only observers; they add custom logic for any control channel and explicitly manage latency/throttling (rrweb live-mode research via search). None claim transparent SPA *control* from the mirror alone.
- Menlo ACR offloads rendering (scroll/animation) to the endpoint GPU so those *feel* native, while execution stays in the cloud container — i.e. it leans on exactly the Class A local-handling advantage (menlosecurity.com).

---

## 3. Documented pixel-fallback list (the hybrid signal)

Every serious DOM-reconstruction RBI product is **adaptive** — it renders most content as DOM and **falls back to pixels for what DOM can't safely or faithfully reproduce.** This directly informs a HYBRID conclusion for GlassGate. Concretely, fall-back triggers documented in the field:

1. **`<canvas>` / WebGL / WebGPU** — rrweb's own escape hatches are pixel-based: 15 fps image snapshots or the WebRTC canvas pixel-stream plugin (rrweb canvas recipe). This is a pixel fallback living *inside* the DOM library.
2. **`<video>` / `<audio>`, especially MSE/EME/DRM** — no DOM representation of frames; needs the media/pixel path.
3. **Cross-origin iframes & 3rd-party embeds** (payment widgets, ad frames, OAuth) — container-only under DOM capture (Multiplayer docs).
4. **"High-risk or complex content that can't be safely reconstructed"** — Menlo ACR "dynamically adjusts the isolation method — using DOM reconstruction for most content and falling back to pixel pushing for high-risk or complex content" (blog.send.win, "Dom Reconstruction Browser Isolation", 2026, via search [5]).
5. **Enterprise collaboration / complex dynamic apps** — DOM reconstruction "struggles with enterprise collaboration tools" and "can frequently lead to websites rendering improperly… Microsoft 365 or Google Workspace… particularly challenging" (Cloudflare NVR-vs-DOM comparison via search; virtualbrowser.com: "some page elements may not render correctly due to DOM reconstruction").
6. **Native OS surfaces** — OS-drawn selects/date-pickers/dialogs are outside the DOM.

**Third-approach note (not chosen, but bounds the design):** Cloudflare Browser Isolation avoids the DOM-vs-pixel dichotomy entirely with **Network Vector Rendering (NVR)** — intercepting Skia *draw commands* pre-rasterization, tokenizing/compressing them, and replaying via a client Wasm lib; "no actual website code… is ever transmitted" and it "renders the final visual output… supporting dynamic and complex sites natively" (Cloudflare via search). NVR is neither DOM nor raw pixels; it's a vector-command stream. It is out of scope for v6.0 (pure-Go/CDP + client-JS constraint, no Skia intercept), but it is the strongest existence proof that *the market treats DOM reconstruction as a partial-coverage technique that must be complemented* — either by pixels (Menlo) or by a lower-level vector stream (Cloudflare). GlassGate already owns the pixel complement (v2/v4 transports), which makes the additive hybrid the natural fit.

**Fidelity-vs-isolation tension to record (not to close — deferred milestone):** the two levers that would *raise* fidelity for the hardest cases both *weaken* the isolation the reconstruction is supposed to provide. rrweb's `UNSAFE_replayCanvas` "adds `allow-scripts` to the replay iframe and opts out of rrweb's sandbox script-execution protection" (rrweb canvas recipe); and rrweb 2.x `rebuild()` now **defaults to a sandboxed iframe** (`rebuildIntoSandboxedIframe`) and refuses raw rebuild unless `UNSAFE_allowUnprotectedRebuild:true` (per `StackRrweb`, IRC 2026-07-09). Enumerated here as a gap; closure is the deferred sanitization milestone.

---

## 4. SPA test-target corpus (feasibility-gate measurement set)

Concrete, public, real targets to measure fidelity against in later phases. Each names the specific fidelity hypothesis it stresses and the expected outcome, so the feasibility gate has falsifiable pass/fail cases. Prefer logged-out/public views to keep tests reproducible.

| Category | Target(s) | Stresses | Expected outcome |
|---|---|---|---|
| **Static baseline (control)** | Wikipedia article; MDN docs page; a Next.js SSG marketing/docs page | Proves the transparent baseline — static text/layout/CSS | **GO** — must be near-perfect or the POC is dead |
| **News / content SPA** | The Guardian (theguardian.com, React/hydration); Reddit (new, React); BBC News | SPA route changes as mutation bursts; hydration; infinite-ish feeds | **GO with caveats** — structure follows; feed scroll = Class C |
| **Infinite-scroll feed** | X/Twitter home; Instagram web; LinkedIn feed; Pinterest (virtualized masonry) | Virtualization + IntersectionObserver + fast scroll | **Pixel-fallback / degraded** — canonical Class C break |
| **Productivity web app** | Notion (contenteditable); Trello (drag-drop); Linear (fast SPA); Airtable; Microsoft 365 Word/Excel online | contenteditable, drag-drop, dense JS interactivity | **NO-GO / pixel-fallback** — editors + drag are worst-case; matches Menlo/Cloudflare "struggles with collaboration tools" |
| **Canvas / drawing app** | Figma (WebGL); Excalidraw (canvas); tldraw; Photopea; **Google Docs (now canvas-rendered)** | `<canvas>`/WebGL as primary render surface | **Pixel-fallback (definitional)** — the DOM blind spot; note the irony that Google Docs/Maps/Figma moved core rendering to canvas |
| **Video site** | YouTube (MSE/EME); Netflix (DRM); Vimeo; Twitch (live) | `<video>` frames, MSE/EME, DRM | **Media/pixel-fallback** — DOM captures state not frames; DRM impossible |
| **Maps** | Google Maps (WebGL vector); Mapbox GL JS (WebGL); **OpenStreetMap/Leaflet (DOM raster tiles)** | WebGL map vs DOM-tiled map — a natural A/B | Google/Mapbox = **pixel-fallback**; Leaflet raster = **Partial/GO** (tiles are `<img>` in DOM) — a rare canvas-category GO |
| **Live dashboard (server-push)** | Grafana live panels; a public status page (e.g. a statuspage.io page); a crypto ticker (Binance/CoinGecko); FlightRadar24 | WS/SSE-driven DOM mutation without user input; mutation volume | **GO (best-fit)** for DOM-mutation panels; **pixel-fallback** for any canvas/WebGL chart (TradingView, FlightRadar24 map) — good to measure the mutation-storm bandwidth crossover (→ `PITFALLS.md`) |
| **Forms / auth flow** | A multi-step signup with validation; a site embedding Stripe Elements or a Google OAuth popup | Typing echo, focus/caret, cross-origin iframe embeds | **Partial/Broken** — typing lag + cross-origin iframe container-only |
| **IME stress** | Any CJK input field (e.g. a Japanese/Chinese search box) | Composition over round-trip | **NO-GO** — expected worst-case for input |

Recommended minimum gate set (breadth over depth): Wikipedia (baseline GO), The Guardian (SPA structure), X/Twitter (infinite scroll), Notion (editor), Figma or Google Docs (canvas), YouTube (video), Google Maps + Leaflet (WebGL-vs-DOM A/B), a live dashboard (server-push best-fit). This corpus alone should let the milestone honestly land GO / NO-GO / HYBRID per category.

---

## 5. Confirmation of rrweb as the mechanism anchor

rrweb is the right anchor: it is the mature, widely-deployed (PostHog, Sentry, Datadog, Amplitude, New Relic — rrweb README) implementation of exactly the two needed halves — `rrweb-snapshot` (serialize the computed DOM into an inert, JS-deactivated tree + `rebuild`) and `record` (MutationObserver + input/scroll/media/canvas/shadow observers). It already draws every fidelity boundary this report grades (canvas opt-in + pixel fallbacks; cross-origin iframe opt-in; font opt-in; media-state-only), which means adopting it imports both the capability *and* the well-understood limits rather than rediscovering them. No better OSS anchor exists for a pure-Go/CDP + client-JS constraint (Cloudflare NVR needs a Skia intercept; commercial ACR is closed). Caveat for the additive design: rrweb 2.x's sandboxed-rebuild default aligns with GlassGate's isolation posture and should be kept, not disabled, in the POC.

---

## Open feasibility questions

1. **Local-echo vs desync:** Can Class A/C interactions (typing, scroll) be optimistically echoed on the inert mirror without diverging from server-authoritative state, or does correctness force full round-trip (killing the local-handling advantage)? — the make-or-break UX question. (Overlaps `PITFALLS.md` desync.)
2. **Fallback switching granularity:** Can the transport fall back to pixels *per-element/per-region* (a canvas inside an otherwise-DOM page) rather than per-page? Menlo/ACR implies per-content; is per-region feasible over GlassGate's single-writer WS + `stream.Sink`/`caps` seams without a second video pipe?
3. **Mutation-storm threshold:** At what mutation rate (live dashboards, big SPA route swaps, virtualized scroll) does DOM stream volume exceed the pixel path's bytes? — hand-off to `PITFALLS.md`, but it gates the "live dashboard = best-fit" claim.
4. **Viewport & media-query coherence:** Does matching client↔server viewport fully resolve responsive/`matchMedia` mismatch, or do JS-responsive SPAs still render at the wrong breakpoint?
5. **Canvas prevalence in "productivity":** Google Docs, Figma, Google Maps have moved core rendering to `<canvas>`. How much of the *interesting* SPA universe is now canvas-first, i.e. structurally outside DOM transport? (Corpus phase should quantify.)
6. **Cross-origin iframe reconstruction via CDP:** Can server-side CDP faithfully capture same-controlled child frames (vs rrweb's per-frame injection) well enough to avoid empty-box embeds for common cases (payment, OAuth, embedded video)?
7. **contenteditable/IME:** Is there *any* acceptable-fidelity path for rich-text/CJK input via inert mirror, or is this a hard NO-GO that must always fall back to pixels?

## Overall confidence grade

**HIGH** on the rendering-fidelity verdicts, the canvas/video/cross-origin fallback necessity, and the "hybrid, not replacement" conclusion — all grounded in primary rrweb docs/source (README, guide, canvas recipe, DeepWiki source refs) and corroborated across three independent RBI vendors (Menlo ACR, Cloudflare NVR comparison, VirtualBrowser). **MEDIUM** on the precise interactivity round-trip feel (Class A/B/C boundaries are reasoned from the architecture + `PitfallsFeasibility`'s latency verdict and rrweb's documented one-way nature, but not yet measured on GlassGate's stack). **LOW/unmeasured** on exact fallback-switching granularity and the mutation-storm crossover — deferred to the measurement phase and `PITFALLS.md`.

### Sources
- rrweb README — project structure, "static HTML… with all Javascript deactivated", adopters: github.com/rrweb-io/rrweb/blob/master/README.md
- rrweb guide — record options (`recordCanvas`, `recordCrossOriginIframes`, `collectFonts`, `inlineStylesheet`, input masking), replay options (`liveMode`, `UNSAFE_replayCanvas`, `pauseAnimation`, `triggerFocus`): github.com/rrweb-io/rrweb/blob/master/guide.md
- rrweb canvas recipe — canvas not recorded by default, 15 fps image snapshots, `UNSAFE_replayCanvas` adds `allow-scripts`, WebRTC canvas pixel-stream plugin: rrweb.com/docs/recipes/canvas
- rrweb DeepWiki "Special Element Recording" — ShadowDomManager, canvas 2D/WebGL op capture, media playback state, form inputs, adoptedStyleSheets: deepwiki.com/rrweb-io/rrweb/3.4-special-element-recording
- rrweb live-mode / interactivity limits — replayer is one-way, no input forwarding, ~50 events/sec, DOM-only (no popups/tabs/native menus), cross-origin iframe + canvas not recorded by default, CORS/CSP fidelity caveats (aggregated GitHub/YC/dev.to via web search, 2026-07-09)
- Multiplayer session-recorder docs — cross-origin iframe container-only, canvas recorded but not drawing ops: multiplayer.app/docs/session-recorder/user-interactions
- Menlo Security ACR — DOM Mirroring, strips `<script>`/`onclick`, pixel streaming broke print/copy-paste/find-in-page, rendering offloaded to endpoint GPU: menlosecurity.com/blog/considerations-on-closing-the-browser-security-gap-part-5-doing-rbi-right
- blog.send.win "Dom Reconstruction Browser Isolation" (2026) — ACR adaptive: DOM for most, pixel fallback for high-risk/complex content (via web search [5])
- VirtualBrowser "Pixel Pushing vs DOM" — "some page elements may not render correctly due to DOM reconstruction", relies on sanitization accuracy: virtualbrowser.com/en/post/rendering-technology-rbi-pixel-pushing-vs-dom-comparison
- Cloudflare NVR vs DOM reconstruction — Skia draw-command interception; DOM reconstruction "struggles with enterprise collaboration tools", breaks layouts, higher compute (Cloudflare sources via web search, 2026-07-09)
- IRC handoffs (2026-07-09): `StackRrweb` (two server-capture approaches; target JS never reaches client; rrweb 2.x sandboxed-rebuild default); `PitfallsFeasibility` (DOM adds no input→change latency over pixels; local-handling win for scroll/hover/selection offset by JS-driven desync)
