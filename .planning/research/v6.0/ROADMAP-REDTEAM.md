---
author: architect
responsible: architect
emitted_at: 2026-07-09T23:30:00.000Z
phase: null
artifact_kind: roadmap-redteam
milestone: v6.0
status: complete
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/v6.0/SUMMARY.md
  - .planning/research/v6.0/ARCHITECTURE.md
  - .planning/research/v6.0/PITFALLS.md
---

# v6.0 ROADMAP RED-TEAM — Adversarial Pre-Mortem (Phases 31–33)

Independent adversarial review of the "Semantic DOM Transport — Feasibility POC" roadmap **before**
co-driver approval. I did **not** author these artifacts. Method: assume the roadmap ships and the
milestone **fails**; explain why; then name the cheapest fold that removes the failure. Every finding is
graded and grounded (repo code read this pass, or the cited research file).

> **VERDICT: `approve-with-folds`** — the gate-first spine, the additive architecture, and the honest
> NO-GO framing are sound and should NOT be reworked. But two folds are **conditions of approval**
> (graded BLOCKER), not optional: the gate has **no pre-registered pass/fail thresholds** (it can soft-pass
> itself — the exact confirmation-bias failure the milestone exists to avoid), and the gate phase **edits
> the pixel-path dispatch code but never asserts the pixel path still works** (the no-regression check lives
> two phases away, in a phase that never runs on NO-GO — violating the #1 locked directive). Fold those two
> plus the MAJORs and this is a strong plan.

---

## Findings

### BLOCKER-1 — The gate has no pre-registered pass/fail thresholds; it can "pass" itself softly

**What's wrong.** GATE-03 requires "a committed DECISION deliverable [that] states GO / NO-GO /
HYBRID-ONLY per content class, grounded in GATE-02." But **nothing in GATE-01/02/03 requires the pass/fail
thresholds to be committed BEFORE the corpus is measured.** A decision made *after* seeing the numbers, with
no pre-registered rubric, is retrospective and fully rationalizable. This is precisely the risk axis the
milestone's own charter names ("NO-GO is an honest, acceptable outcome") — and the charter is defenseless
against it as written, because a team that has invested three phases of research + a spike is structurally
motivated to read a marginal result as GO/HYBRID.

**Basis.** `REQUIREMENTS.md` GATE-02/03 name the corpus and the *metrics* (snapshot weight, first-paint,
steady-state bytes/CPU, mutation-storm crossover, drift events) but contain **zero threshold lines**.
`PITFALLS.md §P1` *proposes* concrete falsifiable gates — e.g. "sustained mutation rate above ~a few hundred
records/sec … is where the DOM path is presumed to lose to tile," and "NO-GO the transparent-for-heavy-SPAs
claim if a mainstream SPA sustains long-tasks that degrade input responsiveness of the underlying page
itself." These live in **research prose, not in the requirements**, so they are not binding on the decision.
`O-v6.0-feasibility-gate` (the milestone's core obligation) demands a "measurement-grounded" decision but is
silent on pre-registration. Measurement without a pre-committed rubric is not a gate; it is a narrative.

**Recommended fold.** Add a requirement — **GATE-02a** (or fold into GATE-03) — "*Before the corpus is run,
a committed rubric fixes the per-content-class GO / NO-GO / HYBRID thresholds (mutation records/sec + server
long-task ceiling; steady-state bytes/CPU vs tile ceiling; glass-to-first-paint ceiling vs pixel; max
tolerable drift events/min under the lossy mailbox + re-snapshot; typing/IME echo correctness pass/fail).
The DECISION deliverable is scored against that pre-registered rubric; any post-hoc threshold change is
itself a recorded decision with rationale.*" Seed the numbers from `PITFALLS.md §P1/§P4/§P6`. This is the
single most important honesty fold and it is cheap (one sub-requirement + a rubric file committed in Phase
31 before the run).

---

### BLOCKER-2 — The gate edits the pixel-path dispatch code, but "no pixel regression" is only gated in Phase 33 (which never runs on NO-GO)

**What's wrong.** ADDITIVE-ONLY is the co-driver's #1 hard directive: the pixel path must never regress,
*including during an abandoned spike.* Yet the Phase-31 gate slice necessarily **edits the exact shared code
that dispatches the pixel path**, while the only pixel-path no-regression assertion (INV-09: single-writer
`-race`, no SPEC §20 regression, both legs) is scheduled in **Phase 33**. Phase 33 is CONTINGENT on
GO/HYBRID — so on a **NO-GO outcome, INV-09 never runs**, and if the "throwaway" slice's edits were
committed to the mainline, the pixel path is left modified with **no regression gate at all**, and the
milestone is "honestly closed" on top of a possibly-regressed default transport. Phase 31's success
criterion today is only "both build legs green" — that is a *compile* check, not a *behavioral* one: a
mis-ordered `handleCaps` rung, a `caps` JSON field that trips an older client, or a `case "dom"` that
mis-falls-through can compile cleanly and still break `ws-binary`/`tile` at runtime.

**Basis (code, this pass).** The `case "dom"` fork edits, in files that govern the default pixel path:
- `internal/server/websocket.go:33-51` — the `caps` struct (add `Dom bool`).
- `websocket.go:109-116` — the `caps` advertisement (`sess.Send(caps{…})`).
- `websocket.go:130-138` — the transport `switch` that installs the pixel Sink.
- `websocket.go:161-190` — the **unconditional** `stream.Start` call, which must become conditional.
- `web/client.js:177` (`handleMessage`) + `client.js:280-302` (`handleCaps`, the tile→binary→base64 rung
  chain a new `dom` rung sits in front of).
- `internal/config/config.go:495-498` — the fail-loud transport switch (must accept `"dom"`).

The ARCHITECTURE claim "pixel cases byte-for-byte unchanged" is true of the *case bodies* but not of the
*enclosing struct/switch/function/rung-chain*, which are all edited — so a regression is possible, and
"both legs green" does not detect it.

**Recommended fold.** (a) Add to **Phase 31 success criteria**: "*the default pixel path (`ws-binary` +
`tile`) still streams unregressed — a pixel smoke test passes AND both build legs are green — before the
DECISION is recorded.*" (b) Add to **GATE-01 / the milestone charter**: "*the throwaway gate slice is
branch-isolated (or fully reverted on NO-GO) so the mainline pixel-path dispatch code is never left carrying
dead spike edits.*" This pulls the additive-only guarantee into the phase that first endangers it, instead of
trusting a contingent, skippable Phase 33.

---

### MAJOR-1 — GATE-02's metric set omits interaction/IME echo and memory-×N — it measures the corpus's falsifying case (CJK/IME) but not the dimension on which it falsifies

**What's wrong.** GATE-02's corpus *includes* a `CJK/IME` content class, but GATE-02's **metrics** are only:
snapshot weight, glass-to-first-paint, steady-state bytes, server-CPU, mutation-storm crossover, and drift
events. **None of those measures typing echo, IME/composition correctness, or input→first-server-change
latency** — i.e. you run the slice on the IME page but never measure whether typing actually works. Yet
`FEATURES.md` flags "fast typing echo + IME/composition" and optimistic-UI as **BROKEN**, and `PITFALLS.md
§P4` names input-echo split-brain as the "worse-than-pixels" failure. Interaction feel is *the* dimension on
which "transparent for heavy interactive SPAs" gets falsified — and it is absent from the gate's rubric.
Likewise `PITFALLS.md §P6` gives a falsifiable memory gate ("server RSS + client heap vs session count under
`shared` isolation vs the pixel path's flat profile"), which GATE-02 also omits — relevant because the
default isolation is `shared` (one Chromium for all sessions), so a heavy live mirror multiplies ×N.

**Basis.** `REQUIREMENTS.md` GATE-02 metric list vs corpus list (mismatch); `FEATURES.md` "Broken" row;
`PITFALLS.md §P4` (latency asymmetry) and `§P6` (memory under shared isolation). `websocket.go` /
`docs/ARCHITECTURE.md` INV-5: shared isolation is the default.

**Recommended fold.** Extend GATE-02 metrics: (a) **interaction correctness+latency** on the CJK/IME page
and a typing-heavy target — input→first-server-change latency, and a pass/fail on local-echo vs
JS-coupled-effect desync (validation/autocomplete/counter lag); (b) **memory vs session count** — server RSS
+ client heap at 1 vs N concurrent DOM sessions under `shared`, compared to the pixel path. These feed
BLOCKER-1's rubric directly.

---

### MAJOR-2 — The corpus has no adversarial / instrumentation-hostile page — rrweb runs inside the hostile target realm and can be silently disabled or fed garbage (a FIDELITY risk, not deferred isolation)

**What's wrong.** rrweb-record is injected into the **target page's own JS realm** and shares its globals
(`MutationObserver`, `Object.defineProperty`, `Node.prototype.*`). A page can monkey-patch or neuter those,
run its own rrweb, detect instrumentation, or throw inside the observer — **disabling or corrupting the
capture**. This is a **fidelity/robustness** failure (the mirror silently goes wrong / blank), NOT the
deferred isolation surface. GATE-02's corpus is organized entirely by *media type* (baseline/news/
infinite-scroll/productivity/canvas/video/maps/dashboard/CJK) — it contains **no adversarial page and no
very-heavy-framework page** (a large Angular/Ember/Web-Components app that stresses the observer). So the
gate cannot see this failure class, and would report a falsely optimistic verdict.

**Basis.** `PITFALLS.md §0` ("Record half runs SERVER-SIDE, injected into the headless Chromium … additive
to the target page's own JS"); `ARCHITECTURE.md §4.1` (injection via `EvalOnNewDocument`+`Expose`, the
clipboard-hook precedent — runs in-page); `PITFALLS.md §P3` drift signatures (#182/#1449) show how garbage
mutation streams corrupt the mirror. `ARCHITECTURE.md` Open-Q6 flags rrweb *coverage* gaps but frames them
as media-type gaps, not adversarial-realm robustness.

**Recommended fold.** Add to GATE-02 corpus: **(i)** an anti-instrumentation / self-defending page (or a
crafted probe that redefines `MutationObserver`/`defineProperty` before rrweb loads), and **(ii)** a very
heavy real framework app. Add a metric: "did rrweb capture faithfully, get disabled, or throw — and did the
periodic re-snapshot recover." A NO-GO/HYBRID input if capture is defeatable by common page patterns.

---

### MAJOR-3 — The contingency branch table is undefined, and a "full-GO that skips Phase 33" is a phantom (research says HYBRID is structural)

**What's wrong.** GATE-03 says the decision "parameterizes (or cancels) the contingent phases," and both
Phase 32 and Phase 33 are labeled "CONTINGENT on P31 GO/HYBRID" — but there is **no explicit mapping** from
{GO, HYBRID-ONLY, NO-GO} to {which of 32/33 run, at what scope}. Worse, `PITFALLS.md §P5` establishes that
canvas/WebGL/`<video>`/closed-shadow are **hard walls** — "the transport is structurally hybrid from day
one." So there is **no realistic outcome where DOM handles everything**; even the most optimistic result
still needs pixel-fallback (Phase 33) for canvas/video. A "full-GO" branch that skips the hybrid fallback is
therefore a phantom, and treating GO and HYBRID identically for phasing hides the fact that **Phase 33 is
mandatory on every non-NO-GO outcome.** Without a defined table, the risk is a soft "GO" that drags 32→33
into a build whose scope was never bounded by the decision.

**Basis.** `REQUIREMENTS.md` GATE-03 (no branch table); Phase 31/32/33 checklist rows (both "CONTINGENT on
P31 GO/HYBRID", undifferentiated); `PITFALLS.md §P5` + per-content-type verdict table ("the transport is
structurally hybrid from day one"; canvas/video "impossible as DOM").

**Recommended fold.** Add an explicit decision→phase table to GATE-03: **NO-GO** → milestone closes, spike
reverted, nothing stranded (already stated — keep); **HYBRID-ONLY / GO** → Phase 32 productionizes *only the
GO-class content classes named in the decision*, Phase 33 (fallback + coexistence + INV) runs in **both**
cases (it is not optional even on the rosiest outcome). State plainly that "full-GO with no fallback" is not
an available outcome per §P5.

---

### MAJOR-4 — The gate measures drift over the chosen lossy posture but can't distinguish "escalate to REL-02" from "NO-GO" — the make-or-break P2 risk is under-instrumented

**What's wrong.** P2 (ordered mutation stream vs lossy mailbox) is, per `PITFALLS.md §Open-Q2`, "arguably
the make-or-break question." The gate measures "mirror drift/desync events over the lossy mailbox + periodic
re-snapshot" — i.e. it tests whether the **REL-01 shortcut** (lossy `Send` + periodic re-snapshot) holds.
But P2's fatal signature is different: a lossless ordered channel under a producer that outruns the consumer
either **buffers unboundedly** or **blocks the CDP loop** or **reset-thrashes**. If REL-01 shows bad drift,
the gate as specified cannot tell whether **(a)** the *approach* is fatal (queue latency/memory grows
monotonically under storm → NO-GO) or **(b)** only the *lossy shortcut* is insufficient and the additive
REL-02 dedicated ordered channel would fix it (→ still GO/HYBRID). Conflating these risks either a false
NO-GO (killing a viable transport over a fixable shortcut) or a false GO (shipping toward an unbounded
queue).

**Basis.** `PITFALLS.md §P2` + `§Open-Q2` (the monotonic-growth-vs-steady-state test); `session.go:229-283`
(both mailboxes verified lossy this pass: `Send` drop-oldest cap-16, `SendFrameEnvelope` latest-wins cap-1);
`REQUIREMENTS.md` REL-01 (Phase 31) vs REL-02 (deferred to Phase 32). The gate data is *supposed* to resolve
the REL-02 fork (`A-v6.0-mailbox-lossy`), so the gate must measure the signal that resolves it.

**Recommended fold.** Extend GATE-02 to measure the **P2 core signal directly**: under a storm SPA held
60 s, plot ordered-delivery latency/backlog for (i) the lossy+re-snapshot POC posture AND (ii) a minimal
bounded-ordered probe — does either reach steady state or grow monotonically? Make the DECISION explicitly
choose among {approach-fatal → NO-GO, REL-01-sufficient → GO/HYBRID as-is, REL-01-insufficient →
GO/HYBRID-with-REL-02}. Emit the REL-02 fork resolution as a typed record at the gate (see MINOR-1).

---

### MAJOR-5 — HYBRID-01 "reuse the v4.0 adaptive detector pattern" conflates a pixel-motion signal with a DOM content-type signal

**What's wrong.** HYBRID-01 says content the DOM path can't render (canvas/WebGL, `<video>`/DRM,
cross-origin iframes, closed shadow DOM) "triggers an automatic pixel-fallback … reusing the v4.0 adaptive
video-mode detector pattern where possible." But the v4.0 detector is a **pixel-motion classifier** — it
consumes `(recent produced-FPS, recent changed-tile-area EWMA)` and hands off to VP8 on sustained
large-area motion. **That signal cannot detect a `<canvas>` or a cross-origin iframe or a closed shadow
root:** a static/blank WebGL canvas has ~zero changed-area yet is 100% unfaithful in DOM, while a
mutation-storm SPA has high change yet is DOM-renderable (just expensive). The fallback trigger HYBRID-01
needs is a **structural DOM content-type detector**, which is orthogonal to the v4.0 motion signal. Only the
hysteresis/anti-flap/server-initiated-handoff *plumbing* is genuinely reusable — the *signal* is new.
Left as written, Phase 33 risks being planned around the wrong detector.

**Basis (code, this pass).** `internal/tile/sink.go:206-235` (`recordChangedArea`/`RecentChangedAreaFraction`
— changed-tile-area EWMA); `internal/server/video_mode.go:14-118` (`videoModeController`: consumes
`(fps, area)`, hysteresis enter/exit, server-initiated `video_mode` message). This is a motion detector,
full stop. `PITFALLS.md §P5b/c/d` (canvas/cross-origin/closed-shadow are structural, not motion, walls).

**Recommended fold.** Reword HYBRID-01: "*a new DOM content-type detector (identifies canvas/WebGL,
`<video>`, cross-origin iframe, closed shadow-DOM subtrees) triggers pixel-fallback; it reuses the v4.0
detector's hysteresis + server-initiated-handoff machinery (`videoModeController`), not its changed-area
signal.*" This keeps the (correct) reuse of the anti-flap plumbing while naming the real, new signal.

---

### MINOR-1 — The gate outcome (and the REL-02 fork resolution) should be TYPED decision records, not just a prose deliverable

**What's wrong.** GATE-03 requires "a committed DECISION deliverable" but does not say it emits a typed
`decision:` record the way every other milestone commitment does (`REQUIREMENTS.md ## Records`:
`D-v6.0-hybrid-expected`, `D-v6.0-additive-fidelity-first`, `O-v6.0-feasibility-gate`,
`A-v6.0-mailbox-lossy`). A prose deliverable is harder to audit and easier to soften later than a typed
record with `status: locked`.

**Recommended fold.** GATE-03 emits a typed `decision:` record (verdict + per-class thresholds/numbers +
which phases it parameterizes) into `## Records`; MAJOR-4's REL-02 fork resolution emits a second typed
record. Closes `O-v6.0-feasibility-gate` and resolves `A-v6.0-mailbox-lossy` with an auditable artifact.

---

### MINOR-2 — Phase 32's success criterion references "faithful mirror of the GO/HYBRID content classes" — the HYBRID classes are exactly the ones Phase 32 can't render yet

**What's wrong.** Phase 32 success reads "`--transport dom` gives a faithful live mirror of the GO/HYBRID
content classes." But the **HYBRID classes are, by definition, the ones that need Phase 33's pixel-fallback**
— Phase 32 alone renders them as blank/garbage. Running Phase 32's `--transport dom` at a canvas page before
Phase 33 exists yields a broken mirror, contradicting the success wording.

**Recommended fold.** Scope Phase 32 success to the **GO-class** content classes only: "faithful mirror of
the GO-class content named in the decision; HYBRID/unfaithful classes are knowingly-degraded until Phase 33
adds fallback." Small wording change; removes an internal contradiction.

---

### MINOR-3 — Right-size the Phase-31 "throwaway spike" — its REQ list is heavy for a gate

**What's wrong.** Phase 31 carries GATE-01/02/03 **plus** minimal DOM-01/03/04, ASSET-01, INPUT-01/02,
REL-01. That is a lot for a "throwaway-grade" slice, and INPUT-02 ("watertight capture-phase suppression of
ALL native interaction") is a *production-hardening* concern, not a measurement prerequisite — the gate only
needs *enough* input to measure interaction fidelity/latency, not bulletproof suppression across every event
type. Overloading the gate risks it quietly becoming Phase 32 and blunting the "cheap to reach NO-GO"
property that justifies the gate-first shape.

**Recommended fold.** In Phase 31, mark INPUT-02 as **"minimal — measurement-sufficient suppression, full
watertightness in Phase 32"** (mirroring how DOM-01/03/04 and ASSET-01 are already flagged "minimal"). Keep
the spike genuinely throwaway.

---

## What the roadmap got RIGHT (so the folds stay targeted, not a rewrite)

- **Gate-first / Phase-11 discipline is correctly applied.** Phase 31 is a real hard gate; 32/33 are
  genuinely contingent; NO-GO is an explicit, honest close with nothing stranded. This is the right shape
  for a feasibility POC and should not be disturbed.
- **P1 (mutation-storm crossover) is a named gate metric.** The central falsifiable number
  (`PITFALLS.md §P1`) is measured in the gate, not asserted or deferred — exactly right.
- **P2 mitigation (REL-01) is IN the gate, and drift is a gate metric.** The lossy-mailbox risk is probed at
  the gate rather than discovered in Phase 32 (MAJOR-4 only sharpens *how* it's measured, not *whether*).
- **ASSET-01 (bare asset proxy) is pulled into Phase 31.** The roadmap correctly recognized the proxy is a
  *functional* prerequisite to render fidelity at all — it's in the gate, not deferred. (This is the "is
  asset-proxy early enough" axis, and the answer is yes.)
- **The additive architecture is genuinely low-blast-radius.** A distinct `dom.Start` producer reusing the
  *transport-agnostic* mailbox (`Send`/`SendFrameEnvelope`), explicitly **NOT** the pixel-shaped `FrameSink`;
  default `ws-binary` + every pixel Sink untouched; no new cgo, both legs. Verified against the real seams
  (`session.go`, `websocket.go`, `config.go`) this pass — the design's seam claims hold. (BLOCKER-2 is about
  *gating* the regression, not about the architecture being wrong.)
- **Sandboxed-iframe rebuild is mandated day-one (DOM-04/UI-02), and the isolation surface is
  enumerated-and-deferred honestly (INV-10)** — matching the v5.0 pastejacking-residual precedent. The
  fidelity-first deferral is disciplined (enumerate, don't sneak in hardening, don't mislabel).
- **The corpus is named, public, and spans the win→loss spectrum** (baseline → canvas/video), including the
  maps WebGL-vs-DOM-tiles A/B that directly probes the hybrid boundary. The folds (MAJOR-1/-2) add missing
  *dimensions*, not a new corpus.

---

## Verdict

**`approve-with-folds`** — conditional on the two BLOCKER folds landing before the co-driver's approval:

- **BLOCKER-1** — pre-register per-content-class GO/NO-GO/HYBRID thresholds (GATE-02a/GATE-03) so the gate
  cannot soft-pass itself.
- **BLOCKER-2** — assert pixel-path no-regression *inside Phase 31* (pixel smoke + both legs) and
  branch-isolate/revert the throwaway spike on NO-GO, so the additive-only directive is protected by the
  phase that first endangers it.

MAJOR-1…5 should be folded (they materially improve what the gate can decide and prevent a mis-planned Phase
33). MINOR-1…3 are cheap correctness/wording improvements. The roadmap's spine — gate-first, additive,
honest NO-GO — is correct and does not need rework.
