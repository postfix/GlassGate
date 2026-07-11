---
author: architect
responsible: architect
emitted_at: 2026-07-10T14:20:00.000Z
phase: 32
artifact_kind: context
milestone: v6.0
status: active
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: true
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-DECISION.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-SUMMARY.md
---

# Phase 32 — DOM Producer, Asset Proxy & Reliable Delivery (CONTEXT)

**Productionize the Phase-31 DOM-transport spike for the classes the gate ratified as usable.**
Phase 31 resolved the feasibility gate `HYBRID-ONLY` (`D-31-gate`): the DOM tier is a measured **win** for
static-doc / dashboard / low-motion-form (GO) and **works with a heavy initial snapshot** for
Wikipedia-style articles / infinite-scroll (HYBRID). This phase turns the throwaway slice into a
production-quality tier **for exactly those GO/HYBRID classes**. The NO-GO classes (canvas/WebGL, `<video>`,
mutation-storm, very-heavy-framework churn) stay knowingly-degraded until **Phase 33** adds the pixel-fallback
detector + coexistence. REL-02 is **NOT** in scope — `D-31-rel02-fork` resolved **REL-01-sufficient**.

Requirements advanced: **DOM-01, DOM-02, DOM-03, DOM-04** (harden from minimal), **ASSET-01, ASSET-02**
(productionize the proxy), **INPUT-01** (reuse unchanged), **INPUT-02** (watertight suppression),
**REL-01** (self-heal + documented drift oracle). REL-02 explicitly excluded (gate-resolved).

## Contract (Hoare frame)

**P (assume):** the Phase-31 spike exists on branch `anvil/phase-31-dom-transport-feasibility-gate` and works
end-to-end (`--transport dom` reconstructs a live page; measured HYBRID-ONLY). The pixel path (`ws-binary`
default + `tile` + WebRTC) is the unchanged main line on `main`. rrweb 2.1.0 is vendored under
`web/vendor/rrweb/`. The injection precedent (`EvalOnNewDocument`+`page.Expose`) and the SSRF guard
(`internal/browser/hijack.go` + `internal/security.HostIsBlocked`) are in-repo. Single-writer WS + the
transport-agnostic mailbox seams (`Session.Send` cap-16 drop-oldest, `Session.SendFrameEnvelope` cap-1
latest-wins) hold. Chromium v149 + go-rod v0.116.2 available.

**Q (establish):** `--transport dom` gives a **faithful, reliable live mirror of the GO/HYBRID-class content
named in `D-31-gate`**, with: (a) subresources (incl. auth'd ones) fetched through a **browser-mediated,
cookie-bearing, SSRF-bounded, MIME-checked** `/proxy` route; (b) **watertight** capture-phase suppression so
a rebuilt `<a>`/`<form>`/key/drag/wheel never drives the *client* — input round-trips to the server only;
(c) **client-side IME composition capture** so CJK/dead-key composed text reaches the server page; (d)
**REL-01 self-heal** against silent mailbox drops with a **documented CDP `DOMSnapshot` drift oracle**; (e)
a **materially lighter initial snapshot** for the HYBRID article class. The pixel path stays **byte-for-byte
behaviorally unchanged** and both build legs stay green; work stays branch-isolated (ADDITIVE-ONLY).

**wp note:** Phase 33 requires from Phase 32 exactly (a) a production DOM producer/client/proxy it can layer
a content-type detector + pixel-fallback onto, and (b) the DOM tier reachable via `caps`/config so Phase 33's
coexistence negotiation has something to negotiate. Phase 32 does NOT build the detector, the auto-fallback,
or the auto-coexistence — those are Phase 33's whole reason to exist; building them here would strand
unverified fallback code.

## Locked constraints (from PROJECT/REQUIREMENTS/PROJECT decisions — apply throughout)

- **ADDITIVE-ONLY.** The pixel path stays the default, main, unchanged line. Every pixel transport path
  (`ws-binary`/`ws-base64`/`tile`/WebRTC) stays byte-for-byte behaviorally unchanged (DOM-02). The DOM tier
  stays **operator-opt-in** via `--transport dom`; **auto-coexistence/negotiation with the pixel default is
  Phase 33** (HYBRID-02), NOT this phase.
- **Branch-isolated.** Continue on `anvil/phase-31-dom-transport-feasibility-gate` (project
  `git.branching_strategy: none`; the dedicated branch is the isolation mechanism). NOT merged to `main`
  until the hardening phases complete.
- **FIDELITY-FIRST, isolation-hardening deferred — but the day-one posture is load-bearing.** The
  reconstruction stays inside rrweb's `sandbox="allow-same-origin"`, **no-`allow-scripts`** Replayer iframe
  (UI-02: target JS never executes client-side). The broad reconstruction attack surface (CSS exfil, auto-fetch
  beacons, mXSS, `/proxy` abuse) stays **enumerated, not closed** (deferred hardening/DLP milestone; carried
  in INV-10 for the milestone security review). Phase 32 hardens the proxy's SSRF/abuse boundary because it is
  a NEW server-side fetch path — but does NOT take on content sanitization/CSP.
- **Both build legs stay buildable** (`go build ./...` + `CGO_ENABLED=0 go build ./...`); **no new cgo** (the
  DOM path is pure-Go/CDP + client JS).
- **Invariants preserved:** single-writer WS (the pump is the only writer), the lossy-mailbox contract
  (Send cap-16 / SendFrameEnvelope cap-1), session isolation, and the `SetStreamStop` teardown lifecycle
  (producer stop must reap the `bindingCalled` pump + injected script before the browser is killed).

## In scope (productionize the GO/HYBRID tier)

1. **ASSET-02 — browser-mediated, cookie-bearing asset proxy.** `handleProxyAsset` fetches the subresource
   **through the session's browser context** so session cookies + the `hijack.go` SSRF guard apply (auth'd
   subresources render); the **bare-Go fallback** independently re-applies scheme allow-list +
   `security.HostIsBlocked` + size cap. Add a **response MIME allow-list** (image/font/css/media only — never
   `text/html`/`application/javascript` back into the mirror) and scope targets to the session's
   **visited/target origins** where derivable. (ASSET-01 rewrite already lands URLs on `/proxy`; keep it.)
2. **INPUT-02 — watertight native-interaction suppression.** Belt-and-suspenders capture-phase suppression in
   the reconstruction (mirror doc, reachable via `allow-same-origin`) of ALL native interaction —
   click/auxclick/submit/keydown/keypress/drag/dragstart/drop/wheel/contextmenu/beforeinput/paste — so a
   rebuilt `<a>`/`<form>` never navigates or acts on the *client*. Input continues to round-trip to the
   server via the unchanged overlay path (INPUT-01: raw coords → CDP, no element-refs).
3. **IME — client-side composition capture (D6 caveat closure).** Capture
   `compositionstart`/`compositionupdate`/`compositionend` (+ `beforeinput`) on the client and forward
   composed text through the existing input path (`insert_text`) so CJK/dead-key composition reaches the
   server page. (Phase 31 measured the return-path at 115 ms with `insert_text`; this closes the uplink.)
4. **REL-01 — self-heal + drift oracle, productionized.** Keep the in-page `checkoutEveryNms` periodic full
   re-snapshot; add the **documented CDP `DOMSnapshot` drift check** (mirror-vs-server-truth oracle) named in
   REL-01; tune the re-snapshot cadence so the anti-instrumentation over-resnapshot (88/7 s observed) is
   bounded (rate-limit / min-interval) without losing self-heal on the GO/HYBRID classes.
5. **Heavy-initial-snapshot optimization (HYBRID article class).** Reduce the Wikipedia-class 3.6 MB initial
   snapshot via rrweb record tuning — `slimDOMOptions` (drop comments/head-noise), route large stylesheets
   through `/proxy` instead of full inline where safe, and/or lazy CSS — measured against the P31 baseline.
6. **DOM-01/02/03/04 cleanup — strip the throwaway framing.** Remove the gate-only measurement plumbing that
   should not ship in a production tier (the `Stats`/`StatsFor`/`RegisterStats` harness registry, the
   `__ggDomServerLongTaskMs`/`__ggDomStats` probes) or gate it behind metrics; keep the producer, wire
   messages, and client rebuild. Update the EXPERIMENTAL/THROWAWAY doc-comments to production framing while
   preserving the ADDITIVE-ONLY + opt-in caveats.

## Out of scope (Phase 33 or the deferred hardening milestone)

- **HYBRID-01 pixel-fallback detector** (canvas/WebGL/`<video>`/cross-origin/closed-shadow structural
  detector + automatic per-subtree handoff) — **Phase 33**.
- **HYBRID-02 coexistence / auto-`caps`-negotiation** (DOM tier auto-selected alongside the `ws-binary`
  default) — **Phase 33**. Phase 32 keeps DOM operator-opt-in.
- **Full v1–v5 invariant re-verification with the DOM tier present** (the six-trigger leak matrix incl. the
  rrweb injection/`bindingCalled` pump, `-race`, SPEC §20, SSRF incl. `/proxy`) — **Phase 33 (INV-09)**.
- **Making the NO-GO classes work** (mutation-storm/heavy-framework/canvas/video) — structurally handled by
  Phase 33 fallback, never by pure DOM.
- **Closing the reconstruction attack surface** (content sanitization, CSP on the rebuild iframe, cookie/DLP
  policy) — the deferred hardening/DLP milestone; enumerated in INV-10 for the milestone security review.

## Design forks (resolved here; flag if evidence contradicts during planning)

- **F1 — proxy fetch mechanism (ASSET-02).** RESOLVED: **browser-mediated primary, bare-Go fallback.** Fetch
  the subresource in the session's browser context (CDP, riding the page's cookie jar + the hijack SSRF
  guard); on any path where that is unavailable, fall back to the hardened bare-Go fetch (scheme allow-list +
  `HostIsBlocked` + size cap + MIME allow-list). Rationale: ASSET-02 mandates cookie-bearing + guard-inside
  fetch for fidelity, but a total dependency on the browser for every asset is fragile — the fallback keeps
  the SSRF boundary independently enforced. *Flag if the CDP fetch-in-context proves to leak the boundary or
  is impractical in go-rod v0.116.2 — then re-scope to cookie-extraction + bare-Go.*
- **F2 — heavy-snapshot lever.** RESOLVED: prefer **`slimDOMOptions` + proxied stylesheets** over disabling
  `inlineStylesheet` wholesale (which would break the sandboxed rebuild for cross-origin CSS). Measure the
  Wikipedia-class initial snapshot against the 3.6 MB P31 baseline; a material reduction is the bar, not a
  fixed number.

## Success criteria (the hard bar — Q made checkable)

1. **Asset proxy (ASSET-02):** `handleProxyAsset` performs a browser-mediated, cookie-bearing fetch with a
   bare-Go fallback that enforces scheme allow-list + `HostIsBlocked` + size cap + a **MIME allow-list**
   (rejects `text/html`/JS). A test proves: (a) a cookie-gated subresource is fetched with the session cookie;
   (b) a blocked/private target is refused on the fallback path; (c) an `text/html` response is rejected.
2. **Input suppression (INPUT-02):** a test/UAT proves a rebuilt `<a href>` and a `<form>` inside the mirror
   do NOT navigate/submit the client on click/Enter/submit, while the same gesture still forwards to the
   server via the unchanged input path (INPUT-01 unchanged — assert the CDP `proto.Input*` call path is
   untouched).
3. **IME (D6 closure):** a test/UAT proves a composition sequence (`compositionstart`→`update`→`end`)
   forwards the composed string to the server via `insert_text` (CJK sample), reusing the existing input wire.
4. **REL-01:** the periodic re-snapshot self-heal is present with a bounded cadence, and the CDP `DOMSnapshot`
   drift oracle is implemented + documented; a test exercises a dropped-mutation → re-sync within one interval.
5. **Heavy snapshot:** the HYBRID article-class initial snapshot is measurably smaller than the P31 3.6 MB
   baseline, captured/committed, with the fidelity screenshot still faithful.
6. **No pixel regression (ADDITIVE-ONLY):** both build legs green (`go build` + `CGO_ENABLED=0 go build`); the
   shipped pixel/tile transport tests green; no `dom`-path edit changes any pixel-transport byte behavior
   (DOM-02). `go test -race -p 1 ./...` on the touched packages is clean.

## Notes / risks carried in

- **Security-relevant.** `/proxy` is a NEW server-side, client-URL-keyed fetch path. Hardening its SSRF/abuse
  boundary IS in scope; the broader inert-content attack surface is enumerated-and-deferred (INV-10). The
  browser-mediated fetch must not widen SSRF beyond what the pixel navigation path already allows.
- **`-p 1` is mandatory** on `go test -race` (parallel browser tests OOM the host). `requireChromium(t,cfg)`
  skip-guards browser tests; servers bind ephemeral loopback ports (never `:8080`).
- **Don't strand Phase-33 scope.** If a change here starts to need the content-type detector or the
  auto-fallback, STOP — that is Phase 33; degrade the class knowingly instead.
- The tracked `ssbp` binary + `log/`/`rod-cli.yaml`/`rod/`/`domgate` are benign strays — never commit them.

## Records

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-32-scope
  subject_ref: phase-32 DOM transport productionization scope
  statement: >
    Phase 32 productionizes the DOM transport for the GO/HYBRID classes ratified by D-31-gate only.
  author: architect
  chosen: >
    Productionize the asset proxy (ASSET-02: browser cookie-bearing, MIME-checked, SSRF-bounded), watertight
    capture-phase input suppression (INPUT-02), client-side IME composition capture, and REL-01 self-heal +
    CDP DOMSnapshot drift oracle; keep DOM operator-opt-in (--transport dom).
  why: >
    The gate rated only these classes usable (D-31-gate). The pixel-fallback detector, auto-coexistence/
    negotiation (HYBRID-01/02), and full invariant re-verification are Phase 33; building them here would
    strand unverified fallback code. REL-02 is excluded (D-31-rel02-fork = REL-01-sufficient).
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: build the pixel-fallback detector + auto-coexistence in this phase
      reason: Phase-33 scope; canvas/video are structural walls, so a fallback built before its verification would be stranded
```

---

*Phase: 32-dom-producer-asset-proxy-reliable-delivery*
*Context authored: 2026-07-10 by architect (resumed v6.0 after reboot; Phase-31 gate HYBRID-ONLY).*
