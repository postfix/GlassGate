---
author: engineer
responsible: architect
emitted_at: 2026-07-10T03:20:00.000Z
phase: 31
artifact_kind: summary
milestone: v6.0
status: complete
parent_artifacts:
  - .planning/phases/31-dom-transport-feasibility-gate/31-DECISION.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-RUBRIC.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-results/
---

# Phase 31 — SUMMARY (DOM-Transport Feasibility Spike & Gate)

**Verdict: `HYBRID-ONLY`** (the pre-registered research expectation, confirmed by
measurement). A throwaway, branch-isolated end-to-end DOM-transport slice was
built, measured against a pre-registered rubric on a real SPA corpus + a live
Wikipedia baseline, and produced a committed typed GO/NO-GO/HYBRID decision. The
pixel path is proven unregressed. `main` is untouched; all spike work is on
`anvil/phase-31-dom-transport-feasibility-gate`.

## What was built (the throwaway slice)

- **Vendored rrweb 2.1.0** (`@rrweb/record` + `@rrweb/replay` UMD browser bundles,
  MIT) under `web/vendor/rrweb/` with `PROVENANCE.md` (version/source URLs/SHA-256)
  and the MIT `LICENSE`; added to `web/embed.go`.
- **`internal/dom` producer** (`dom.Start`): injects rrweb-record via the exact
  `clipboard.go` precedent (`page.Expose("__ggDomEmit")` + `EvalOnNewDocument`),
  forwards `FullSnapshot` (+ its `Meta`) → binary `dom_snapshot` `FrameEnvelope` and
  incremental events → JSON `dom_mutation` on the single-writer mailbox, with in-page
  batching (`checkoutEveryNms` REL-01 re-snapshot + a server-main-thread `longtask`
  observer for the P1 metric) and server-side resource-URL rewrite to `/proxy`
  (unit-tested). It is a DISTINCT producer — NOT a `FrameSink`, no CDP screencast.
- **Additive negotiation:** `caps.Dom` (advertised only under `--transport dom`),
  a `case "dom"` fork in `handleWS` (no pixel Sink; `dom.Start` via the reused
  `SetStreamStop` teardown seam), `"dom"` in the config transport switch + flag help
  + a `DomResnapshotInterval` knob.
- **Client `web/dom-client.js`:** rrweb `Replayer` in **live mode** (its default
  `sandbox="allow-same-origin"`, no-`allow-scripts` iframe IS the mandated
  `rebuildIntoSandboxedIframe` posture — UI-02: target JS never runs client-side);
  the `#viewport` canvas becomes a transparent (`opacity:0`) input-capture overlay so
  the existing input path is reused verbatim (INPUT-01) and the rebuilt DOM never
  navigates the client (INPUT-02) by construction. Additive `dom` rung in `handleCaps`
  + `dom_snapshot`/`dom_mutation` arms in `handleMessage`/`handleBinaryFrame`.
- **Bare `/proxy/{session_id}?u=` route** (ASSET-01): scheme allow-list +
  `security.HostIsBlocked` + a 1 MiB cap (the sanctioned bare-Go POC fallback that
  independently re-applies the SSRF boundary the browser hijack guard would give).
- **Throwaway measurement harness** (`perf/domgate/`): in-process GlassGate server +
  a real go-rod client, driving a local corpus (win→loss + 2 adversarial pages +
  interaction/IME) in `--transport dom` vs a `--transport tile` baseline; emits JSON +
  a human summary + acceptance screenshots. `/proc`-based server-browser RSS/CPU
  attribution; client `__ggDomStats` read out-of-band.

Both build legs (`go build` + `CGO_ENABLED=0 go build`) stay green; no new cgo.

## What was measured (GATE-02)

Corpus (documented minimum subset spanning win→loss + both adversarial pages +
interaction/IME, per the plan's allowance): local fixtures for static-doc,
dashboard, infinite-scroll, heavy-framework-app, mutation-storm, canvas, video,
anti-instrumentation, plus an **interactive + CJK/IME** fixture, plus a **live
public Wikipedia baseline** (network-reachable, not blocked). Full numbers:
`31-results/domgate-results.json` / `domgate-summary.txt`.

Headline numbers:
- **Initial snapshot + first paint:** static-doc 79 KB @ 432 ms (1.23× pixel);
  Wikipedia 3.6 MB @ 1.26 s (heavy inlined CSS); heavy-app 326 KB.
- **Steady-state bytes vs tile:** dashboard **1.1 KB/s vs 18.3 KB/s (0.06× — a 17×
  bandwidth WIN)**; infinite-scroll 1.86×; heavy-app **5.5× (loss)**; storm 1.35 MB/s
  (loss). Server CPU: storm DOM 63% vs tile 111%; canvas DOM 11% (blank) vs tile 79%.
- **Mutation-storm crossover:** the loss begins where visual change is JS-driven DOM
  churn (heavy-app 5.5×, storm 1.35 MB/s + 63% CPU); compositor/low-motion content is
  a DOM win.
- **P2 steady-vs-monotonic:** **STEADY** (60 s storm: produced==delivered==~60 ev/s,
  backlog slope ~0, driftDrops 0 on every class, addEventErrors 0) — the feared
  unbounded-queue did not occur (rrweb batches to ~1 event/frame).
- **Interaction/IME:** click 102 ms, type 207 ms, CJK IME commit 115 ms — all correct
  and < 300 ms (return-path).

Unreachable/substituted corpus sites (honesty floor): the named heavier public SPAs
(Notion/Linear/Figma/Excalidraw/YouTube/Google Maps/X/LinkedIn) were **not driven
live** — they gate headless browsers and/or require auth, and are network-noisy.
They are represented by content-class-equivalent local fixtures (heavy-app ≙ heavy
framework SPA; canvas ≙ Figma/Excalidraw; video ≙ YouTube; storm ≙ live
chart/dashboard), which is MORE trustworthy for the localhost-valid metrics (CPU /
latency / mutation-rate / ordered-delivery) than a bot-blocked live site would be.
**Wikipedia is the one real, live public baseline** and it fully reconstructs
(screenshot `31-results/mirror-wikipedia.png`), so the "real page" claim is grounded,
not asserted.

## The decision (GATE-03)

`HYBRID-ONLY` — see `31-DECISION.md` for the per-class scoring, the two typed
`decision:` records (`D-31-gate`, `D-31-rel02-fork`), and the decision→phase table.
- **GO:** static-doc, dashboard, low-motion forms (crisp selectable text, tiny
  bandwidth, correct fast interaction).
- **HYBRID:** Wikipedia-style articles (heavy initial snapshot), infinite-scroll.
- **NO-GO → pixel-fallback:** heavy-framework churn, mutation-storm, canvas/WebGL,
  video (the last two are structural walls).
- **REL-02 fork:** resolved **REL-01-sufficient** (no dedicated reliable channel
  needed). Phase 32 productionizes the GO/HYBRID classes; Phase 33 (pixel-fallback +
  coexistence + INV) runs regardless.

## Pixel no-regression (GATE-01a) — PASS

Both build legs green (`go build ./...` + `CGO_ENABLED=0 go build ./...`) AND the
shipped pixel/tile E2E suite green (real Chromium): `TestBinaryFrameRoundTripViaGoClient`,
`TestBinaryPairAtomicUnderSlowConsumer`, `TestTileBrowserPixelCorrectVsWSBinary`,
`TestTileBrowserFallbackStreams`, `TestCapsOnConnect`, `TestSinkResolutionPerMode`,
`TestForcedModeWireFormat`, `TestAutoSwitchObservedOnWire` (3.0 s), plus
`internal/tile` + `internal/stream` + `internal/config` unit tests. The additive DOM
edits to the shared dispatch (caps struct + advertisement, transport switch,
`stream.Start` call site, `config.go` switch, `client.js` `handleCaps`/`handleMessage`)
leave every pixel transport byte-for-byte behaviorally unchanged.

## Residual reconstruction attack surface (ENUMERATED, accepted-and-deferred — INV-10)

Per the FIDELITY-FIRST / isolation-hardening-deferred directive, the sandboxed-iframe
rebuild is the ONE day-one measure (in place); the following classes the DOM tier
re-opens are enumerated here, NOT closed (that is the deferred hardening milestone;
PITFALLS §P7 A–J):

- **UI-02 holds** (target JS never executes client-side: scripts → `<noscript>`
  server-side; Replayer iframe has no `allow-scripts`), but **inert ≠ safe**:
  - **CSS-based exfiltration / scriptless attacks** (attribute-selector +
    `background:url()` beacons, `@import`, `@font-face`, CSS keyloggers, `content`
    leaks) — fire on CSS parse, no user action.
  - **Auto-fetch beacons** (`<img>/<video>/<source>/<link rel=preload>` URLs) — fire
    on render (currently routed through `/proxy`, which bounds but does not sanitize).
  - **Inline event-handler attributes** (`onerror`/`onload`/…), **`javascript:` /
    `data:` URLs**, `<meta http-equiv=refresh>`, `<base>` hijack, `<form action>`
    posting to an attacker, SVG active content (`<script>`, `<use>`, `<foreignObject>`),
    nested browsing contexts (`<iframe>`), and DOM-clobbering / mutation-XSS (mXSS) on
    client re-parse — all carried inert in the serialized markup, none neutralized.
  - **The `/proxy` egress** is a NEW server-side fetch path keyed by a client-supplied
    URL: the spike re-applies scheme allow-list + `HostIsBlocked` + size cap, but does
    NOT scope origins to `sess.VisitedOrigins()`, does NOT sniff/allow-list MIME, does
    NOT carry session cookies (auth'd subresources fail — an enumerated fidelity gap),
    and widens the SSRF/abuse surface (cache-poisoning, header leakage, response
    splitting into the client).

Closure (sanitization, CSP on the reconstruction iframe, `/proxy` origin allow-listing,
MIME/cookie hardening) is the deferred hardening/DLP-class milestone (Future
Requirements). This enumeration belongs in the milestone security review (INV-10).

## Honest caveats / limitations

- **localhost-valid vs network-dependent:** CPU%, latency, sizes, mutation-rate are
  localhost-valid; wire bytes on loopback reflect the produce/send rate and are used
  only as DOM-vs-tile RATIOS, never as absolute link capacity.
- The injected `longtask` observer read 0 everywhere (rrweb serialization is spread
  across sub-50 ms frames); the P1 CPU signal is **server-browser CPU %** (storm 63%).
- Chrome quantizes `performance.memory` (10 MB floor) → client heap is a weak signal;
  **server RSS** is the memory measure. Per-session RSS (226 MB DOM / 177 MB tile) is
  the worst-case heavy-app fixture; lighter pages are far cheaper.
- **IME:** the return-path CJK fidelity is correct (115 ms); client-side IME
  *composition capture* is not implemented in the POC client (Phase-32 client work) —
  `insert_text` drove the probe.
- The anti-instrumentation page was `captured` (doc-start injection wins the race over
  the page's `MutationObserver` redefinition) but drove a high re-snapshot count — a
  Phase-32 efficiency tuning note.

## Branch disposition

Kept on `anvil/phase-31-dom-transport-feasibility-gate` as the seed for Phase 32/33
(HYBRID-ONLY is a non-NO-GO outcome). NOT merged to `main` until the hardening phases
complete (ADDITIVE-ONLY). `main`'s pixel path is untouched and unregressed.
