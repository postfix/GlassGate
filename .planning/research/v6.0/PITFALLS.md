# Pitfalls Research — Semantic DOM Transport (v6.0 POC)

**Domain:** Server-serialized, inert-DOM streaming as an alternative local surface to pixel/tile/video streaming, for a server-side Remote Browser Isolation (RBI) gateway (GlassGate v6.0 "Semantic DOM Transport" feasibility POC).
**Researched:** 2026-07-09
**Anchor mechanism under test:** rrweb (github.com/rrweb-io/rrweb) — `rrweb-snapshot` serialize + `MutationObserver` incremental stream (record half) and `rebuild` + `applyMutation` (replay half).
**Confidence:** HIGH on the failure *classes* and their directional cost (rrweb source/docs + rrweb issue tracker + CDP docs are primary and version-current); MEDIUM on the exact numeric crossover points (no GlassGate measurement exists yet — this is pre-POC; every number is labeled with its grade and the measurement that would confirm it).

> This is the **honest "why this might be NO-GO or HYBRID-ONLY"** dimension. It exists to surface *falsifiable* feasibility risks with evidence, not to sell the idea. The companion files (`STACK.md`, `FEATURES.md`, `ARCHITECTURE.md`) argue the case *for*; per the measure-first / Phase-11 feasibility-gate discipline the milestone may honestly conclude **GO / NO-GO / HYBRID-ONLY**. FidelitySPA owns the per-pattern fidelity table; this file owns the bandwidth/CPU crossover, the desync failure modes, the deferred isolation surface, the CDP scaling limits, and the latency-vs-pixel comparison that frames the verdict.

---

## 0. The transport-model reframing (read this first — it changes every risk below)

In GlassGate's proposed split, **both halves of rrweb are used, across the wire**:

- **Record half runs SERVER-SIDE**, injected into the headless Chromium (`Page.addScriptToEvaluateOnNewDocument` + go-rod `page.Expose` — the exact v5.0 clipboard-hook precedent). `MutationObserver` + serialization therefore execute **on the server renderer's main thread, additive to the target page's own JS, once per session.**
- **Replay half runs CLIENT-SIDE** as GlassGate's trusted reconstruction code. Target-site JS never executes on the client; the client only ever runs `rebuild`/`applyMutation` over data it received.

Three consequences that recur throughout:

1. **The recording overhead is a per-session tax on the shared server renderer**, not a distributed client cost like it is in ordinary rrweb session-replay deployments (where each visitor's own browser pays). GlassGate's default isolation is **`shared`** (one Chromium process for all sessions — `docs/ARCHITECTURE.md` INV-5), so a mutation-storm page multiplies across concurrent sessions on one box. Every rrweb "blocks the main thread" report (see P1) lands on **our** server.
2. **The pixel path's isolation guarantee is *constructive*** — only decoded images/`<video>` reach the client, so nothing executable crosses by construction (INV-7 / UI-01). **The DOM path's payload is semantically active markup by nature.** "Inert / script-free" HTML+CSS is *not* inert (P7). This is the single largest structural difference and the reason the isolation surface must be re-enumerated.
3. **The pixel path already round-trips input** (client → server CDP `Input.*` → server browser reacts → frames stream back). So DOM transport is **not automatically worse on interaction latency** — but its overload failure mode *is* worse (P2), and it can only match pixel latency, never beat it on the server-reaction axis (P4).

---

## Critical Pitfalls

### Pitfall 1 — Mutation-storm bandwidth **and** server-CPU blowup (the headline feasibility risk)

**Severity: CRITICAL. Evidence grade: HIGH (mechanism); MEDIUM (exact crossover).**

**What goes wrong.** Animated/interactive SPAs — spinners, live tickers, chart libraries, progress bars, JS-driven transitions, streaming text, virtualized lists — generate DOM mutations at a rate bounded only by the page's own JS, with **no FPS cap**. `MutationObserver` fires a batched callback before every paint; rrweb must serialize each record. Two independent costs blow up together: **(a) server renderer CPU** (serialization on the main thread) and **(b) wire bytes** (one record per changed node/attribute/text).

**Evidence (primary):**
- rrweb issue **#1447** ("Performance issue with Mutation observer and rr-block", v2.0.0-alpha.11, open): a page of many Highcharts SVG charts — *"whenever there is a large number 10k+ [mutations] the page gets stuck due to many rrweb manipulations."* `rr-block` on the parent does **not** stop the observation cost — it only removes the element from the replay; the CPU is spent in observation+serialization regardless. → In our design that stall is on the **server renderer**.
- rrweb issue **#1820** ("Session Replay blocks main thread when Zendesk Web Widget is present", Chrome 130+, Apr 2026): sustained `ui.long-task` (>50 ms) spans from rrweb's `MutationObserver`/serialization on a mutation-heavy 3rd-party widget. The reporter confirmed *"setting replay sample rates to 0 completely eliminates the thread blocking"* — i.e. rrweb, not the widget, was the cost. Crucially: **`block` selectors and every downstream `beforeAddRecordingEvent`/network filter did NOT reduce the blocking** — *"the overhead is in rrweb's internal DOM observation, not in event transmission."* You cannot filter your way out of a storm cheaply; the cost is upstream of any drop.
- rrweb docs (`/docs/observer`, primary): mutations are batched but **each new node is serialized (tree-walked) and every attribute change is recorded**. The only built-in economy is "overwrite same-attribute-of-same-node within one callback batch" (helps a resizing `<textarea>`; does **not** help distinct nodes or cross-batch animation). There is **no mutation-rate throttle** analogous to the mousemove throttle (20 ms/500 ms two-layer) — DOM mutations stream at full rate.
- MutationObserver cost primer (alexweblab, Apr 2026, MEDIUM): `subtree:true` on a high node = *"hundreds of mutations per second"* on a complex page; the callback *"runs before the next `requestAnimationFrame`, before the browser paints"* — so a heavy callback directly delays the server's own frame production.

**The crossover (where DOM-diff becomes MORE expensive than pixel/tile) — reasoned model, grade MEDIUM:**

| | Pixel / tile path (shipped) | DOM-diff path (proposed) |
|---|---|---|
| Cost driver | `MaxFPS × changed-tile-area × quality` | `Σ mutation records × record size` + initial snapshot |
| Ceiling | **Bounded**: FPS cap (`EveryNthFrame`), viewport size, ack flow-control (INV-2), latest-wins drop | **Unbounded in mutation rate**: no FPS cap, no lossy drop possible (P2) |
| Static page | ~0 (only periodic tile refresh) | ~0 (**win** — even beats tile refresh) |
| Low-motion doc/form | Low, FPS-capped | **Lower** (win — text as text, tiny diffs) |
| CSS/compositor animation (transitions, transforms, pure-CSS spinner) | FPS-capped repaint of the region | **Cheap** — CSS animations/transitions don't mutate the DOM; ship keyframes once, client animates locally (win) |
| JS-driven animation (rAF style writes, React re-render loops, live charts, canvas-as-DOM, streaming text) | FPS-capped, area-bounded (and hands off to VP8 on sustained video — INV-8) | **Blows up**: ≈ (animated-element-count × frame-rate) records/sec, each serialized on the server main thread |

**The governing rule (state this in the roadmap):** the crossover is **not** primarily about DOM *size* — it is about **whether visual change is expressed as DOM mutations (JS-driven) or as compositor-only work (CSS/scroll).**
- Compositor-only motion is *free-ish* for DOM transport and FPS-taxed for pixels → **DOM wins.**
- JS-driven motion produces a mutation per element per frame with no cap, while the pixel path stays FPS-capped and area-bounded → **DOM loses, and loses harder as it also stalls the server renderer.**

**Concrete falsifiable thresholds to measure in the POC (proposed gates, grade MEDIUM):**
- Sustained mutation rate above **~a few hundred records/sec**, or any single callback batch above **~500–1000 new nodes** (the #1447 "10k gets stuck" region divided by typical batch cadence), is where server long-tasks (#1820-class, >50 ms) begin and the DOM path is presumed to lose to tile. **Gate:** measure records/sec and server main-thread long-task time on the SPA corpus; NO-GO the "transparent for heavy SPAs" claim if a mainstream SPA (e.g. a Google-Sheets-class or trading-dashboard-class target) sustains long-tasks that degrade *input responsiveness of the underlying page itself*.
- Anything driven by `<canvas>`/WebGL or `<video>` cannot be a DOM diff at all (P5) → pixel-fallback, so it is out of scope for the DOM tier's cost model by construction.

---

### Pitfall 2 — Lossless-ordered-stream vs. latest-wins-drop backpressure **mismatch** (seam-contract killer)

**Severity: CRITICAL. Evidence grade: HIGH.**

**What goes wrong.** The entire GlassGate delivery pipeline is built on **latest-wins, lossy** backpressure: the screencast producer hands each frame to the active `Sink`, which enqueues onto a **1-slot latest-wins mailbox** (`session.SendFrameEnvelope`) so *"a slow socket only ever drops stale frames and never blocks the CDP event loop or OOMs the process"* (`internal/stream/screencast.go` header). Dropping a stale *frame* is safe — the next full frame is self-describing.

**A DOM mutation stream cannot use this.** Mutations are an **ordered, dependent log**: applying mutation N+1 requires mutation N to have been applied (rrweb keys everything off an `id → Node` map — `/docs/observer`, `/docs/serialization`). Drop or reorder one record and the client mirror is **silently, permanently corrupted** (P3). So the DOM tier **cannot reuse the latest-wins mailbox** that the whole transport layer is built around.

**The consequence is the feasibility problem, not a detail:** a lossless ordered channel under a producer that outruns the consumer must **buffer without bound** (→ server memory pressure / OOM, the exact thing the mailbox was designed to prevent) **or block the producer** (→ head-of-line blocking that stalls the server CDP event loop) **or force a full re-snapshot** (→ a fresh `DOMSnapshot` storm, P5, plus a visible reset). **The pixel path degrades gracefully under overload (stays real-time, drops stale pixels); the DOM path degrades catastrophically (unbounded latency growth, memory, or reset-thrash).** For "heavy, interactive SPAs" — precisely the storm generators of P1 — this is where the transparency claim is most likely to fail.

**Why it's easy to miss.** The `stream.Sink` seam *looks* reusable (the assignment even names it as the plug-in point). It is reusable for the *marshaling* boundary, but the **mailbox semantics behind it are wrong for mutations** and must be replaced by a lossless ordered queue with an explicit overflow policy — which is new, load-bearing, and unproven. Note also INV-1 (single-writer WS pump): the mutation channel must still serialize through `session.Send` (fine), but the pump now carries a potentially unbounded ordered backlog.

**Falsifiable gate:** drive a storm SPA and measure server-side queue depth + end-to-end mutation latency over 60 s. If latency grows monotonically (no steady state) under a realistic interactive load, the "transparent" claim is falsified for that content class.

---

### Pitfall 3 — Silent mirror desync / replay drift (correctness, not performance)

**Severity: HIGH. Evidence grade: HIGH.**

**What goes wrong.** Snapshot + incremental mutations must stay **perfectly ordered and internally consistent**. rrweb's own docs and issue tracker document how fragile this is even in the single-machine record→store→replay case; a *network* between record and replay (our case) adds reorder/loss/duplication risk on top.

**Evidence (primary):**
- rrweb issue **#182** ("Node with id xxx not found"): a React + styled-components app replays fine at ≤~1k events but *"when it increased to more than 1k it started playing improperly"* with floods of `Node with id … not found` warnings. This is the canonical drift signature — a mutation references an `id` the mirror never materialized (added-then-removed race, dropped add, or out-of-order apply).
- rrweb issue **#1449** ("Duplicate Element Displayed / 'Node not found'"): if sync/incremental snapshots re-apply a mutation, the system *"attempt[s] to apply the mutation again and attempt[s] to remove node once more… that particular node would not be found"* → duplicate or missing nodes. Duplication corruption, not just loss.
- rrweb issue **#1414** ("[replayer] Exception in mutation Failed to execute…", v2.0-alpha.11): a mutation can throw *inside* `applyMutation` and, historically, crash the replay.
- rrweb `/docs/observer` (primary) spends its longest section on the **add/remove ordering hazard**: because `MutationObserver` is batch-async, a node may be added and removed within one batch ("dropped nodes"), and naive processing double-records or mis-parents. rrweb solves this *within a single recorder*; a transport that batches/coalesces/reorders across the wire can reintroduce exactly these bugs. The cross-origin-iframe "goes blank on parent checkout" bug (search-corroborated, MEDIUM) is the same class: a full snapshot that isn't perfectly synchronized with a child's incremental stream.

**Why it's severe for RBI specifically.** In session-replay, a drifted replay is a cosmetic annoyance reviewed after the fact. In GlassGate it is **the user's live, only view of the page** — a silently corrupted mirror means the user clicks the wrong (stale/duplicated/missing) element, or sees stale form/balance/state, with **no pixel ground-truth to fall back to**. There is no built-in "is my mirror still correct?" oracle; detecting drift needs an out-of-band consistency check (periodic re-snapshot compare) that itself costs a snapshot storm (P5). Contrast the pixel path: every full frame is self-correcting by construction.

---

### Pitfall 4 — Interaction round-trip latency: honest comparison to the pixel path

**Severity: MEDIUM (and partly a WIN). Evidence grade: MEDIUM (reasoned from architecture; FidelitySPA owns the per-pattern breakdown).**

**The fair comparison.** Every interaction whose result depends on target JS must round-trip: client input → server CDP `Input.*` → server browser runs the site's JS → change captured → streamed back. **This is true for the pixel path today, too.** So on the **input → first server-driven change** axis, DOM transport is **the same as pixels, not worse** — both wait for the server. A native local SPA reacts in <16 ms; *both* GlassGate transports are gated by RTT + server render regardless of wire format. DOM does **not** introduce a new round-trip.

**Where DOM can be BETTER (the reason to build it):** because the client holds a live DOM mirror, some interactions can be serviced **locally, with zero round-trip**, that the pixel path *must* round-trip: **native scrolling, text selection/copy, hover highlight on CSS-`:hover` elements, focus rings, find-in-page, and crisp reflow on client resize.** These are exactly the "feels laggy over RBI" complaints for document content. (This is FidelitySPA's fidelity lane; cited here only as the latency upside.)

**Where DOM is WORSE / breaks:**
- **Scroll-linked & JS-driven-on-input effects.** Sticky headers, parallax, scroll-spy, IntersectionObserver-driven lazy content, `:hover` menus whose contents are *built by JS on mouseover*, drag with JS-computed positioning — the JS runs **server-side**, so a locally-serviced scroll/hover **desyncs** from the effect until the round-trip lands (or forever, if the client short-circuited the event locally and never forwarded it). The client cannot know which events the server's JS cares about.
- **Optimistic UI / typing echo.** Native inputs echo keystrokes locally in <16 ms. Over DOM transport the *character* can be echoed locally (client owns the input element), **but any JS-driven consequence** (autocomplete dropdown, inline validation, character counter, contenteditable rich formatting) is server-round-tripped and arrives late — producing the classic "text appears instantly but the suggestions/validation lag" split-brain. Deciding what to echo locally vs. defer is an unsolved policy question, and getting it wrong is *worse* than pixels (which never lie because they only ever show server truth).
- **Added serialization latency on top of RTT.** Even when the answer is server-driven, the DOM path adds serialize→JSON→transmit→`applyMutation` on top of the RTT; the pixel path adds encode (JPEG passthrough ≈ 0, or webp/VP8 transcode). For a *small* change DOM's added latency is tiny; for a *storm* the queue (P2) makes it unbounded. So DOM latency ≤ pixel latency only in the low-motion regime; in the storm regime it is strictly worse.

**Net:** DOM is a latency **win for local document navigation**, **neutral for simple server-driven interactions**, and a **loss for JS-input-coupled effects and any storm**. This asymmetry is itself the argument for HYBRID.

---

### Pitfall 5 — CDP / Chromium capture constraints (hard walls, not tuning)

**Severity: HIGH. Evidence grade: HIGH.**

**(a) Snapshot cost at scale.** The initial full serialization (and any forced re-snapshot for drift-recovery, P3) is expensive whether via injected `rrweb-snapshot` (JS tree-walk computing needed inline styles) or via CDP `DOMSnapshot.captureSnapshot` with `computedStyles`. CDP docs + corroborating sources (HIGH/MEDIUM): computing styles forces **layout/reflow and full CSS rule matching** (a node 10 levels deep against 120 rules ≈ ~1200 `matches()` calls; `getComputedStyle` is a documented "very heavy operation"). Lighthouse flags **>800 nodes (warn) / >1400 nodes (error)**; heavy SPAs are routinely 2k–10k+ nodes. So the snapshot is a **multi-hundred-ms server main-thread stall per capture**, and every drift-recovery re-snapshot repeats it. This bounds how often the mirror can be re-anchored.

**(b) `<canvas>` / WebGL cannot be serialized as DOM — pixel fallback is mandatory.** rrweb does **not** record canvas by default; with `recordCanvas:true` it captures **image snapshots at max ~15 fps**, and *"complex WebGL or highly animated canvas content may not be perfectly reproduced"* (search-corroborated + rrweb canvas recipe, HIGH). i.e. even rrweb's answer for canvas **is pixels**. Any canvas-heavy target (maps, games, drawing tools, some charting) must fall back to the existing tile/VP8 path → **the DOM tier is inherently partial; a hybrid is unavoidable, not optional.**

**(c) Cross-origin iframes.** Same-origin policy blocks DOM access; rrweb's workaround requires **injecting the recorder into *each* child frame** and `postMessage` plumbing, with known replay breakage (child frame "goes blank" when the parent re-snapshots) (search-corroborated, MEDIUM/HIGH). For GlassGate this means the server injection (`addScriptToEvaluateOnNewDocument`) must reach **every frame** and reconstruct nested browsing contexts correctly — high complexity, and any ad/embed/payment iframe is a fidelity/consistency risk.

**(d) Shadow DOM.** Only **open-mode** shadow roots are serializable; **closed shadow roots are inaccessible** (browser security). Web-component-heavy SPAs with closed roots will have holes. Even open-mode "can push the limits… incomplete, incorrect, or subtle deviations" (search-corroborated, MEDIUM).

**Net:** canvas, closed shadow DOM, and (partially) cross-origin iframes are **hard walls** requiring pixel-fallback or accepting fidelity holes. The transport is **structurally hybrid** from day one.

---

### Pitfall 6 — Memory / GC of holding the live mirror (both ends)

**Severity: MEDIUM. Evidence grade: MEDIUM.**

**What goes wrong.** Unlike the pixel path (server holds ~1 latest frame in the mailbox; client holds a canvas bitmap), the DOM path requires **both ends to hold a full live DOM + the `id → Node` map for the session's lifetime**, plus the server's mutation backlog (P2).
- **Server:** per session, the injected recorder retains the id-map and any coalescing buffer, **on top of** the page's own DOM — under **`shared` isolation (default), all sessions share one process**, so N heavy DOMs + N id-maps + N backlogs coexist and compete for one heap. GC pauses on the server renderer directly stall mutation production.
- **Client:** the thin client stops being thin — it now reconstructs and retains a full DOM (potentially 10k+ nodes) and mirror map per session, with GC pressure that a canvas-drawing client never had. Very large / infinite-scroll DOMs grow without an obvious bound (the mirror must retain removed-but-referenced nodes until mutations delete them).

**Falsifiable gate:** measure server RSS and client heap vs. session count on the heavy-SPA corpus; compare to the pixel path's near-flat memory profile. If per-session memory scales with DOM size × session count in a way that caps concurrency well below the pixel path, that caps the tier's usefulness.

---

### Pitfall 7 — The re-opened isolation attack surface (ENUMERATE only — deferred by co-driver directive)

**Severity: HIGH (as accepted, enumerated debt). Evidence grade: HIGH (attack classes are established; "scriptless attacks" are a documented field).**

**Per the fidelity-first / isolation-hardening-deferred decision, this section ENUMERATES the classes the DOM transport RE-OPENS; it does NOT design their closure.** That is the explicit scope of a follow-up milestone. The point here is to make the cost of fidelity-first *legible* so the GO/NO-GO decision is informed.

**The structural reason there IS a new surface.** The pixel path's isolation is **constructive**: only decoded images / a `<video>` track ever reach the client (INV-7 / UI-01: *"target HTML/JS never reaches it"*), so nothing the target authored is ever *interpreted* by the client. The DOM path **must ship target-authored markup+CSS for the client to re-parse and render** — and **"inert, script-free HTML/CSS" is not inert.** rrweb's own replayer only stays safe by rendering into a **sandboxed iframe** (no `allow-scripts`), and even then documents that enabling canvas replay needs `UNSAFE_replayCanvas` which *"adds `allow-scripts`… bypasses rrweb's sandbox script-execution protection"* (rrweb canvas recipe, HIGH) — proof that the reconstruction surface is security-load-bearing.

**Attack classes re-opened (vs. pixel path, which re-opens NONE of these):**

| # | Class | Vector carried in reconstructed markup | Fires when |
|---|---|---|---|
| A | Inline event handlers | `onclick`/`onerror`/`onload`/… attributes | client re-parses into a script-enabled document, or `onerror` on a broken `<img>` |
| B | `javascript:` URLs | `href`/`src`/`action`/`formaction` = `javascript:…` | user clicks / form submits in the mirror |
| C | `data:` URIs | `data:text/html`, `data:image/svg+xml` (SVG can script) | navigation / embedding / SVG parse |
| D | `<script>` / module / import maps | script tags in serialized markup | client parse, unless stripped **and** re-injection blocked |
| E | SVG active content | `<svg>` inline `<script>`, event attrs, `<use xlink:href>`, `<foreignObject>` | SVG parse/interaction — SVG is a scripting context |
| F | **CSS-based exfiltration & scriptless attacks** | attribute-selector + `background:url()` / `@import` / `@font-face` value stealers, CSS keyloggers, `content` leaks | **CSS parse/render on the client — no user action needed** |
| G | Resource-URL fetches | `<img src>`, `<link rel=preload/prefetch>`, `background-image`, web fonts | render — client issues the request |
| H | `<meta http-equiv="refresh">` / `<base>` | meta refresh, base-URL hijack | parse |
| I | Nested browsing contexts | `<iframe>`/`<frame>`/`<object>`/`<embed>` re-created in the mirror | render |
| J | DOM-clobbering / mutation-XSS (mXSS) | crafted markup that mutates on re-serialization/re-parse | client re-parse |

**The meta-issue that dwarfs the rest — resource loading & the RBI network boundary.** To render faithfully (classes F/G/I), subresources (images, fonts, CSS `url()`s, iframes) must be fetched from *somewhere*. Two options, both a milestone:
- **Client fetches them** → the client's browser talks directly to the target's origins. This **collapses the core RBI premise** (the client must never contact the target) and **bypasses the server SSRF guard (INV-3)** and per-session origin isolation. Unacceptable without closure.
- **Server proxies every subresource** → a large new rewriting/proxy surface (URL rewriting, CSP synthesis, cookie/credential scoping) — essentially building a rewriting web proxy, the classic hard-to-secure RBI-DOM approach.

**Honest framing for the roadmap:** the DOM tier trades the pixel path's *provable* "nothing executable crosses" for a payload that is *inherently interpretable*, and faithful rendering *requires* re-opening the network boundary. Enumerated here as the **known, accepted, deferred** cost of fidelity-first; sanitization + resource-boundary design is the **follow-up milestone's entire scope** (the analog of v5.0's deferred-DLP acceptance). The POC must render this list into `.planning/MILESTONE-SECURITY-REVIEW.md` as accepted-and-deferred, exactly as v5.0 did for pastejacking — *a decision, not a gap.*

---

## Per-content-type verdict (feeds GO / NO-GO / HYBRID)

Grade: MEDIUM (reasoned from the cost models above; POC measurement confirms). "vs. shipped tile/pixel path."

| Content type | DOM transport | Why |
|---|---|---|
| Static article / docs / long-form text | **Clearly BETTER** | crisp selectable text, tiny/no diffs, local scroll & find-in-page, near-zero bandwidth (beats tile refresh) |
| Forms / settings / low-motion dashboards (between updates) | **Better** | small diffs, real inputs, local focus/scroll; storm only at update ticks |
| Content SPAs w/ CSS transitions & compositor animation | **Better / neutral** | CSS motion is free-ish on DOM (ship keyframes once); pixels pay FPS tax |
| General interactive SPA w/ moderate JS-driven updates | **Neutral / risky** | depends on mutation rate; the P1 crossover + P2 overload decide it — this is the honest "maybe" the POC must measure |
| Heavy/animated SPA (live charts, trading dashboards, JS rAF animation, streaming feeds) | **Clearly WORSE** | mutation storm (P1) + unbounded queue (P2) + server long-tasks; pixels stay FPS-capped/area-bounded and hand off to VP8 |
| `<canvas>` / WebGL (maps, games, drawing, some charts) | **Worse / impossible as DOM** | not DOM-serializable; even rrweb falls back to ≤15 fps image snapshots (P5b) |
| `<video>` | **Worse / N/A** | must be pixels/VP8; DOM cannot carry a decoded stream |
| Closed shadow DOM / cross-origin-iframe-heavy | **Worse (fidelity holes)** | inaccessible / partial capture (P5c,d) |

**This table is the GO/NO-GO/HYBRID argument.** DOM transport is a **real win at one end (crisp low-motion document/text content)** and a **clear loss at the other (video, canvas, animation-heavy SPAs)**, with a measured "maybe" band in the middle. That shape points strongly at **HYBRID-ONLY**: a DOM tier that is the additive, opt-in, per-content choice for document-class targets, with **automatic pixel-fallback** (reuse the shipped tile/VP8 path, and the v4.0 adaptive detector as precedent) for canvas/video/storm content. A blanket "transparent for heavy interactive SPAs" claim is the most likely thing the POC **falsifies**.

---

## Performance / architecture traps (summary)

| Trap | Symptom | Why it breaks | Grade |
|---|---|---|---|
| Reusing the latest-wins mailbox for mutations | silent mirror corruption OR unbounded server memory/latency | mutations are an ordered dependent log; can't drop stale (P2/P3) | HIGH |
| No mutation-rate cap | server main-thread long-tasks (#1820), wire flood | MutationObserver has no FPS cap; rrweb throttles only mousemove | HIGH |
| Forced re-snapshot for drift recovery | periodic multi-hundred-ms server stalls | `DOMSnapshot`/`getComputedStyle` reflow + rule matching (P5a) | HIGH |
| `shared` isolation + heavy DOMs | one heap, N mirrors, GC stalls production | default isolation shares one Chromium process (P6) | MEDIUM |
| Assuming "script-free = safe" | re-opened XSS/CSS-exfil/SSRF-from-client | inert HTML/CSS is not inert (P7) | HIGH |

## "Looks feasible but isn't (for heavy SPAs)" checklist

- [ ] Storm SPA (live chart / trading dashboard) held for 60 s: server main-thread long-task time, mutation records/sec, **and** whether the *underlying page's own* responsiveness degrades under our recorder.
- [ ] Ordered-lossless queue depth + end-to-end mutation latency under storm — does it reach steady state or grow monotonically (P2)?
- [ ] Drift oracle: after a scripted heavy interaction, does the client mirror still match a fresh server snapshot? (Detects #182/#1449-class drift.)
- [ ] Canvas/video target: confirmed automatic pixel-fallback (not a blank/garbage mirror).
- [ ] Memory vs. session count under `shared` isolation vs. the pixel path's flat profile.
- [ ] Both build legs still green (`go build ./...` **and** `CGO_ENABLED=0 go build ./...`) — DOM path must be pure-Go/CDP + client JS, no new cgo.
- [ ] Isolation surface (P7 classes A–J + resource boundary) written into `MILESTONE-SECURITY-REVIEW.md` as accepted-and-deferred.

---

## Open feasibility questions

1. **Where is the empirical mutation-storm crossover?** At what sustained records/sec and per-batch node count does the DOM path's server-CPU + wire cost exceed the tile path on GlassGate's own hardware/corpus? (P1 — the central falsifiable number; nothing here replaces measuring it.)
2. **Can a lossless ordered mutation channel stay real-time under a heavy interactive SPA, or does it inevitably grow latency/memory without bound?** (P2 — arguably the make-or-break question for the "transparent for heavy SPAs" claim.)
3. **Is there an affordable live drift oracle?** Without one, silent corruption (P3) is undetectable in production; with one (periodic re-snapshot compare) it costs a snapshot storm (P5a). Is there a cheaper consistency check?
4. **What is the honest local-echo policy for input?** Which events can the client service locally without desyncing JS-coupled effects, and is "get it wrong = worse than pixels" an acceptable POC risk? (P4 — overlaps FidelitySPA's per-pattern tolerance table.)
5. **Resource boundary:** does *any* faithful-rendering path exist that does **not** either make the client fetch target resources (breaks RBI/INV-3) or require a full server-side rewriting proxy? (P7 meta-issue — likely the follow-up milestone's hardest problem; its answer may retroactively bound v6.0's ambition.)
6. **Is rrweb the right anchor, or does its record/replay split need forking?** rrweb assumes record-here/replay-there on *trusted* data and a *sandboxed* replay iframe. Our split (record server-side over a network to a client that must render interactively, not just replay) stresses ordering (P2/P3) and security (P7) beyond rrweb's design center. Confirm StackRrweb's verdict on whether we consume rrweb as-is, fork the snapshot/rebuild core, or use CDP `DOMSnapshot` for capture + rrweb only for rebuild.
7. **Does canvas/video/closed-shadow fallback + storm-detection reduce to the v4.0 adaptive-tile detector,** or does it need a new content classifier? (P5 — determines whether HYBRID is cheap to build on existing seams.)

## Overall confidence

**HIGH that the failure *classes* are real and directional** — the mutation-storm CPU/bandwidth blowup (#1447, #1820), the lossless-ordered vs latest-wins mismatch (GlassGate's own pipeline design), silent desync (#182, #1449, #1414), the CDP snapshot/canvas/iframe/shadow walls, and the re-opened isolation surface are all source-grounded and structural, not speculative.

**MEDIUM on the exact crossover thresholds and the middle-band SPA verdict** — no GlassGate measurement exists yet; every number above is flagged with the POC measurement that would confirm or falsify it. That is by design: this is the *pre-POC* risk map, and the measure-first gate exists precisely to resolve the MEDIUM items.

**Directional recommendation this file supports (not a decision — that's the milestone's):** the evidence points at **HYBRID-ONLY**, not a blanket GO. DOM transport is a genuine, defensible win for crisp low-motion document/text content and a clear loss for video/canvas/animation-heavy SPAs; the honest POC deliverable is the measured crossover plus an automatic pixel-fallback, with "transparent for *heavy interactive* SPAs" treated as the hypothesis most likely to be **falsified**.

---

## Sources

- rrweb source & docs (PRIMARY): incremental-snapshot / MutationObserver ordering & throttling — https://rrweb.com/docs/observer ; recipes index (canvas, optimize-storage, live-mode) — https://rrweb.com/docs/recipes ; replay/serialization design — https://rrweb.com/docs/replay , https://dev.to/yuyz0112/how-does-session-replay-work-part3-replay-3nol
- rrweb issue tracker (PRIMARY): #1447 MutationObserver perf + rr-block, 10k-mutation stall, Highcharts SVG — https://github.com/rrweb-io/rrweb/issues/1447 ; #1820 main-thread block, filters don't help, cost is in observation not transmission — https://github.com/rrweb-io/rrweb/issues/1820 ; #182 "Node with id not found" drift >1k events (React + styled-components) — https://github.com/rrweb-io/rrweb/issues/182 ; #1449 duplicate/missing node on re-applied mutation — https://github.com/rrweb-io/rrweb/issues/1449 ; #1414 exception in applyMutation crashing replay — https://github.com/rrweb-io/rrweb/issues/1414
- rrweb architecture (DeepWiki, corroborating, MEDIUM): Mutation Buffer & Processing — https://deepwiki.com/rrweb-io/rrweb/3.2-mutation-buffer-and-processing ; Incremental Event Application (`applyMutation`) — https://deepwiki.com/rrweb-io/rrweb/4.3-incremental-event-application
- rrweb canvas / cross-origin-iframe / shadow-DOM limits (canvas recipe PRIMARY + search-corroborated, HIGH/MEDIUM): 15 fps image snapshots, `UNSAFE_replayCanvas` adds `allow-scripts`/bypasses sandbox, cross-origin needs per-frame injection + postMessage (unencrypted, blank-on-checkout), open-mode-only shadow DOM.
- MutationObserver cost (MEDIUM): "The Hidden Cost of MutationObserver" — https://alexweblab.com/articles/mutation-observer-cost
- CDP `DOMSnapshot.captureSnapshot` / `getComputedStyle` cost (Chrome DevTools Protocol docs + corroborating, HIGH/MEDIUM): forced layout/reflow + CSS rule-matching on large DOM; Lighthouse >800 warn / >1400 error node thresholds; https://chromedevtools.github.io/devtools-protocol/tot/DOMSnapshot/ , https://developer.mozilla.org/en-US/docs/Web/API/Window/getComputedStyle
- Scriptless / CSS-exfiltration attack class (concept, HIGH): Heiderich et al., "Scriptless Attacks – Stealing the Pie Without Touching the Sill"; OWASP mutation-XSS (mXSS) — https://owasp.org/www-community/attacks/xss/
- GlassGate internals (PRIMARY, this repo): `docs/ARCHITECTURE.md` (INV-1 single-writer, INV-2 frame-ack, INV-3 SSRF, INV-5 shared/process isolation, INV-7/UI-01 no-target-HTML, INV-8 transport coexistence + v4.0 tile default + adaptive VP8, performance posture VP8 p95 ≈ 26 ms) ; `internal/stream/screencast.go` (latest-wins mailbox, ack flow control) ; `internal/stream/sink.go` + `internal/session/session.go` (`FrameSink` seam, atomic sink swap) ; `web/client.js` (ws.onmessage switch, `caps` handshake, textContent-not-innerHTML discipline) ; `.planning/research/PITFALLS.md` (v5.0 deferred-DLP accepted-residual precedent).
- Companion v6.0 research: `FEATURES.md` (FidelitySPA — per-pattern fidelity + interaction-tolerance table; authoritative fidelity source) ; `STACK.md` (StackRrweb — rrweb-vs-alternatives + consume/fork verdict, Q6) ; `ARCHITECTURE.md` (ArchIntegration — seam integration).

---
*Pitfalls research for: Semantic DOM Transport as an additive, experimental tier in a server-side RBI gateway.*
*Researched: 2026-07-09*
