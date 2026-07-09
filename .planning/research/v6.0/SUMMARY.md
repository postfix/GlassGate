---
author: architect
responsible: architect
emitted_at: 2026-07-09T22:40:00.000Z
phase: null
artifact_kind: research-summary
milestone: v6.0
status: locked
parent_artifacts:
  - .planning/research/v6.0/STACK.md
  - .planning/research/v6.0/FEATURES.md
  - .planning/research/v6.0/ARCHITECTURE.md
  - .planning/research/v6.0/PITFALLS.md
---

# v6.0 Research SUMMARY — Semantic DOM Transport (Feasibility POC)

Architect's in-band synthesis of four parallel research candidates (StackRrweb / FidelitySPA /
ArchIntegration / PitfallsFeasibility), each source-cited and confidence-graded. This drives
REQUIREMENTS + ROADMAP. **The ARCHITECTURE seams were independently re-verified by the architect
against the real code** (FrameSink shape, `caps` handshake, `internal/browser/clipboard.go` injection
precedent, single-writer pump, `config.go` transport switch) — they hold.

## TL;DR — the honest verdict is HYBRID-ONLY (to be confirmed by a measured gate)

**Directional conclusion (all four researchers converge, evidence-grounded):** a DOM-reconstruction
transport is a **genuine, defensible win for crisp low-motion document / text / dashboard content** — and
delivers things the pixel path *structurally cannot*: selectable/copyable text, find-in-page, tiny
steady-state bandwidth, native scroll/hover handled locally. It is a **clear loss for
video / canvas / WebGL / animation-heavy SPAs**, and its interactive core (fast typing, IME, drag, JS
hover-intent menus, scroll-linked animation) desyncs because the authoritative JS runs server-side. The
milestone's headline hypothesis — *"transparent for heavy interactive SPAs"* — is the one **most likely
to be FALSIFIED**. The right shape is therefore **HYBRID**: DOM transport as a new tier for the content it
wins, GlassGate's existing pixel path (which it already owns) as the complement/fallback for the rest.

This is not a NO-GO signal — it is exactly why the milestone is a **feasibility POC with a hard gate**: a
measured decision (GO / NO-GO / HYBRID-ONLY + the crossover numbers) before any full build, so we never
strand a half-built transport. **HYBRID-ONLY is the expected — and fully acceptable — outcome.**

## Mechanism (STACK — HIGH)

- **rrweb 2.1.0, MIT.** Umbrella `rrweb` pkg is deprecated → use split `@rrweb/record` + `@rrweb/replay`.
- **LIVE MIRROR CONFIRMED (the load-bearing capability):** `Replayer([], {liveMode:true})` + `startLive()`
  + `addEvent()` is a first-class real-time mirror with a built-in jitter buffer — not recorded-playback
  only. This was the make-or-break "is it even possible" question. YES.
- `rrweb-snapshot` serializes to an id-tagged tree: **`<script>`→inert `<noscript>`**, input `.value`
  inlined, relative→absolute URLs (incl. CSS `url()`), **authored stylesheet rules inlined** (not per-node
  computed style). `rebuild()` in 2.x **requires `rebuildIntoSandboxedIframe()`** unless you pass an
  `UNSAFE_` flag — the sandboxed-iframe posture is free and mandatory day-one.
- Incremental model = one `FullSnapshot` then a stream of `IncrementalSnapshot` (mutation/input/scroll/
  media/…) events referencing nodes by id — a classic vDOM-diff-over-the-wire.
- **Capture approach A (anchor): inject `@rrweb/record`** via CDP `Page.addScriptToEvaluateOnNewDocument`
  + `page.Expose` — the **exact v5.0 clipboard-hook precedent** (`internal/browser/clipboard.go`). Gets
  the mutation stream + a matching replayer for free. Pure-Go/CDP + client JS, **no new cgo, both build
  legs stay green.** Approach B (server-side CDP `DOMSnapshot.captureSnapshot`) is one-shot only (no
  mutation stream) → kept as an optional **fidelity/drift oracle**, not the primary.
- Prior art: Menlo ACR = DOM reconstruction (relies on sanitization); Cloudflare NVR = Skia draw-commands
  (a third category); **BrowserBox "Regular" = server DOM-as-text + media-via-WebRTC — a direct OSS
  precedent for exactly the DOM+pixel HYBRID we're converging on.**

## Additive architecture (ARCHITECTURE — HIGH on seams; re-verified against real code)

- **New `internal/dom` package + `dom.Start(page,sess,cfg,log)`**, forked in `handleWS` as a `case "dom"`
  that starts the rrweb producer instead of `stream.Start` — **pixel cases byte-for-byte unchanged.**
- **NOT a `FrameSink`** (that interface is pixel-frame-shaped). The DOM tier reuses only the
  *transport-agnostic* half of the seam: the single-writer mailbox (`Session.Send` / `SendFrameEnvelope`)
  + `writePump`. Single-writer invariant holds by construction (the producer never writes the socket,
  exactly like the copy-hook goroutine).
- **Negotiation:** additive `caps.Dom bool` + a `"dom"` config transport value (`config.go:496` switch).
- **Wire:** `dom_snapshot` (initial full snapshot → binary `FrameEnvelope.Payload`) + `dom_mutation`
  (incremental → JSON `Send`). New client `handleMessage`/`handleCaps` arms; canvas path dormant, untouched.
- **Client render:** new `web/dom-client.js` glue → `rebuildIntoSandboxedIframe`; canvas + `<video>` stay
  in the DOM but dormant. **Must capture-phase `preventDefault` ALL events** (rebuilt `<a>`/`<form>` would
  navigate the *client*) — the reconstruction is a display + hit-test target only.
- **Input REUSED UNCHANGED** — client capture → `controlMessage` → `Session.Input` → CDP `proto.Input*`
  drives the real server page. Targeting: **forward RAW viewport coords, server hit-tests** (element-refs
  rejected — would break hover/drag/selection/scroll). Wheel stays server-forwarded.
- **Asset proxy = the main NEW build surface (FUNCTIONAL, not just hardening).** rrweb absolutizes resource
  URLs to the *target* origin, which the client can't/mustn't reach. New route `GET /proxy/{session}?u=…`;
  **fetch browser-mediated (CDP) so it stays inside the existing `hijack.go` SSRF guard** + rides session
  cookies; bare-Go fallback must independently apply `security.HostIsBlocked`. rrweb inlines CSS for free →
  hybrid: inline CSS, proxy images/fonts.

## The two CRITICAL risks (PITFALLS — HIGH on class, MEDIUM on thresholds)

1. **Mutation-storm blowup (P1).** Animated SPAs / live charts / spinners can fire hundreds–thousands of
   MutationObserver records/sec; the cost is in *observation*, not transmission (rrweb #1447 Highcharts
   10k-mutation stall, #1820 >50ms long-tasks, filters don't help). There is a crossover where DOM costs
   MORE server-CPU + bytes than the tile/pixel path. **The central falsifiable number — must be measured.**
2. **Lossless-ordered stream vs GlassGate's LOSSY mailbox (P2 = ArchIntegration §7 — two researchers
   independently flagged this).** Both existing mailboxes drop under pressure (`Send` drops oldest cap-16;
   `SendFrameEnvelope` latest-wins cap-1). Fine for pixels (next frame overwrites); **fatal for DOM — one
   dropped mutation permanently, silently desyncs the mirror.** POC posture: reuse the tile transport's
   **periodic-full-refresh self-heal** (WIRE-05) as a periodic rrweb re-snapshot (stays additive);
   escalate to a dedicated reliable `Session.SendDOM()` channel *only if* drops prove fatal under
   measurement (a design fork to resolve with data, not up front).

Also: silent desync/drift (P3, rrweb #182/#1449/#1414 — no pixel ground-truth, so needs a drift oracle);
CDP `DOMSnapshot`/`getComputedStyle` reflow cost at scale (P5); memory/GC of the live mirror ×N sessions
under `shared` isolation (P6).

## Fidelity verdict (FEATURES — HIGH on rendering, MEDIUM on interaction "feel")

- **Transparent:** static text/layout, external CSS, `::before/::after`, CSS vars, passive scroll +
  CSS `:hover/:focus` (handled LOCALLY by the mirror = a win pixels can't match), **text selection / copy /
  find-in-page**, SPA route changes (structure follows), and **WS/SSE-driven live dashboards = the BEST
  fit** (server pushes, no interaction round-trip).
- **Partial:** web fonts (opt-in), CSS animations (declarative ok, JS-triggered lags), media queries,
  shadow DOM (structure ok), modals/portals, focus/caret, checkbox/select.
- **Broken (→ the HYBRID/pixel-fallback boundary):** fast typing echo + IME/composition, contenteditable/
  rich-text, drag-drop, JS hover-intent menus, scroll-linked/parallax, virtualized/infinite lists,
  **canvas/WebGL/three.js, `<video>`/`<audio>`/DRM, cross-origin iframes, native OS surfaces.**
- Interaction round-trip: DOM is **no worse than pixels** for discrete server-driven input (both
  round-trip), a **local win** for scroll/hover/selection, and **worse** only for JS-input-coupled /
  optimistic-UI effects.

## Deferred isolation gap (ENUMERATED, not closed — per the fidelity-first co-driver directive)

DOM reconstruction re-interprets the pixel path's UI-01 ("client never injects remote HTML"). A narrower
**UI-02** governs the DOM tier: *only inert, server-serialized markup, rebuilt in a sandboxed iframe,
never into the top-level client document; target JS never runs client-side.* The **residual attack
surface** (accepted + deferred to a future hardening/DLP-class milestone, v5.0-pastejacking-style):
CSS-exfil (attribute-selector + `url()` beacons), `<img>/<video>` auto-fetch beacons, event-handler
attributes, `javascript:`/`data:` URLs, `<meta refresh>`, `<form action>`, SVG active content, mXSS, and
the new `/proxy` server-side egress surface. The sandboxed-iframe rebuild is mandatory day-one; full
sanitization/CSP/proxy-scoping is out of v6.0 scope.

## What the feasibility gate must measure (the corpus + numbers)

A thin end-to-end vertical slice, measured on a **named public SPA corpus** (FidelitySPA): baseline
(Wikipedia/MDN) · news SPA (Guardian/Reddit) · infinite scroll (X/LinkedIn) · productivity (Notion/Linear/
M365) · canvas (Figma/Excalidraw/Google Docs) · video (YouTube) · maps (Google Maps WebGL vs Leaflet
DOM-tiles A/B) · live dashboard (Grafana/tickers) · IME stress (CJK). Numbers: initial-snapshot weight +
glass-to-first-paint vs pixel; steady-state bytes + server-CPU vs tile/pixel per content class; the
mutation-storm crossover; drift events over the lossy mailbox + periodic re-snapshot; per-content
GO / NO-GO / pixel-fallback. Both build legs green; no new cgo.

## Recommendation (feeds ROADMAP)

Proceed as a **research-first, feasibility-GATED POC**, additive-only:
1. **Gate phase first** — a minimal end-to-end slice (inject rrweb-record → forward → client live rebuild
   in a sandboxed iframe, with a bare asset proxy) built *just enough to measure* the corpus above →
   a **decision deliverable (GO / NO-GO / HYBRID-ONLY + crossover)**. This is a hard gate; later phases are
   contingent (Phase-11 discipline — never strand a half-built transport).
2. **Contingent on GO/HYBRID** — productionize the `internal/dom` producer + `/proxy` asset route +
   reliable-enough delivery (periodic re-snapshot, or the dedicated channel if the gate proves it needed)
   + input targeting + watertight native-interaction suppression.
3. **Contingent** — the HYBRID fallback (auto pixel-fallback for canvas/video/cross-origin subtrees or
   whole-page) + `caps` negotiation + re-verify every v1–v5 invariant (both legs, `-race`) + write the
   enumerated isolation gap into the milestone security review as accepted-and-deferred.

**Confidence:** HIGH on the mechanism (live mirror), the additive integration (code-verified), and the
failure *classes*; MEDIUM on the exact crossover numbers and the middle-band SPA verdict — which is
precisely what the gate exists to resolve.
