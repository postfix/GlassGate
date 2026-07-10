---
author: architect
responsible: architect
emitted_at: 2026-07-09T22:55:00.000Z
phase: null
artifact_kind: requirements
parent_artifacts:
  - .planning/PROJECT.md
  - .planning/research/v6.0/SUMMARY.md
  - .planning/research/v6.0/STACK.md
  - .planning/research/v6.0/FEATURES.md
  - .planning/research/v6.0/ARCHITECTURE.md
  - .planning/research/v6.0/PITFALLS.md
  - .planning/codebase/MAP.md
  - SPEC.md
status: closed
---

# Requirements: GlassGate v6.0 (Semantic DOM Transport — Feasibility POC)

> **CLOSED 2026-07-10 — v6.0 shipped as a feasibility POC (stopped at the gate).** Gate verdict:
> **HYBRID-ONLY** (`D-31-gate`). GATE-01/01a/02/02a/03 MET; DOM/ASSET/INPUT/REL met at throwaway-spike grade
> (branch `anvil/phase-31-dom-transport-feasibility-gate`, unmerged); **HYBRID-01/02 + INV-09/10 + full
> productionization DEFERRED** to a future milestone (`O-v6.0-feasibility-gate` discharged). See
> `phases/31-dom-transport-feasibility-gate/31-DECISION.md`, `MILESTONE-AUDIT.md`.

Derived from the co-driver intake (2026-07-09) and the source-verified v6.0 feasibility research
(`.planning/research/v6.0/` — STACK/FEATURES/ARCHITECTURE/PITFALLS/SUMMARY, four parallel researchers,
architect-synthesized; the integration seams independently re-verified against the real code). v1.0–v5.0
are validated and archived in git history; see `MILESTONES.md`. REQ-IDs use fresh categories (GATE / DOM /
ASSET / INPUT / REL / HYBRID) and continue the `INV` series from v5.0 (→ 09/10).

## Why this milestone exists

Through v1–v5 GlassGate streams **pixels**: server-side Chromium renders/runs the site and ships
JPEG/tile/VP8 frames to a thin client that draws them to a canvas. The co-driver wants to investigate a
fundamentally different local surface: **serialize the server-rendered DOM into inert semantic HTML/CSS and
stream incremental mutations** to the client, which reconstructs a live-looking (script-free) DOM. The open
question is whether this can be done **transparently for heavy, interactive SPAs**. This milestone is a
**feasibility POC** that answers that question with measurement, not assertion.

## What "feasibility POC" means here (read before scoping)

The research converged (all four researchers, evidence-grounded) on a **HYBRID-ONLY** directional verdict:
DOM transport is a genuine win for crisp low-motion document/text/dashboard content (and delivers what
pixels cannot — selectable/copyable text, find-in-page, tiny bandwidth, local scroll/hover) and a clear
loss for video/canvas/animation-heavy SPAs; "transparent for *heavy interactive* SPAs" is the hypothesis
**most likely to be falsified**. Therefore v6.0 is built **gate-first**: a minimal end-to-end slice is
measured against a real SPA corpus and produces a **GO / NO-GO / HYBRID-ONLY decision BEFORE any full
build**. A NO-GO at the gate is an honest, acceptable outcome that closes the milestone without stranding a
half-built transport (the project's "Phase-11" discipline).

## Locked decisions (apply to the whole milestone)

- **ADDITIVE-ONLY (co-driver hard directive, 2026-07-09).** The pixel path (ws-binary / tile / WebRTC)
  stays the DEFAULT, MAIN, UNCHANGED line — no removal, no regression, no default-switch — until the DOM
  approach is proven. The DOM tier is a new, opt-in (`--transport dom`), experimental transport. Same
  coexisting-transport discipline as v2.0 (WebRTC) and v4.0 (tile).
- **FIDELITY-FIRST, ISOLATION-HARDENING DEFERRED (co-driver).** The POC prioritizes the transparent-SPA
  fidelity question. The reconstruction attack surface is **enumerated and accepted-and-deferred** (a
  future hardening/DLP-class milestone), NOT closed in v6.0. The sandboxed-iframe rebuild posture is the
  one mandatory day-one isolation measure (it is free).
- **rrweb 2.1.0 anchor, injection route (Approach A).** Inject `@rrweb/record` server-side via the existing
  `Page.addScriptToEvaluateOnNewDocument` + `page.Expose` precedent (`internal/browser/clipboard.go`);
  reconstruct client-side with `@rrweb/replay` live mode. CDP `DOMSnapshot.captureSnapshot` is kept only as
  an out-of-band fidelity/drift oracle, not the primary capture.
- **Pure-Go / CDP + client JS — both build legs stay green.** No new cgo; `go build` and
  `CGO_ENABLED=0 go build` both compile and run the DOM path.
- **Gate before full build.** The milestone may honestly conclude GO / NO-GO / HYBRID-ONLY; the contingent
  requirements below are gated on a GO/HYBRID decision (GATE-03).

## v6.0 Requirements

### GATE — feasibility measurement + decision (the keystone; the milestone's core deliverable)
- [ ] **GATE-01**: A minimal end-to-end DOM-transport vertical slice exists — inject rrweb-record → forward
  `FullSnapshot`+`IncrementalSnapshot` events over the WS → client live-rebuild in a sandboxed iframe →
  bare asset proxy — built ONLY as far as needed to measure (explicitly not production quality). The slice
  is **branch-isolated (or fully reverted on NO-GO)** so the mainline pixel-path dispatch code is never left
  carrying dead spike edits (BLOCKER-2 fold — protects ADDITIVE-ONLY in the phase that first endangers it).
- [ ] **GATE-01a** *(ADDITIVE-ONLY guard, inside the gate phase — BLOCKER-2)*: because the slice edits
  shared pixel-path dispatch (the `caps` struct + advertisement, the transport `switch`, the `stream.Start`
  call site, `client.js` `handleCaps`/`handleMessage`, the `config.go` transport switch), Phase 31 asserts
  the DEFAULT pixel path still streams unregressed — a **pixel smoke test (`ws-binary` + `tile`) passes AND
  both build legs are green** — BEFORE the DECISION is recorded (compile-green is necessary, not sufficient).
- [ ] **GATE-02a** *(pre-registered rubric — commit BEFORE the corpus run — BLOCKER-1)*: a committed rubric
  fixes the per-content-class **GO / NO-GO / HYBRID thresholds** before any measurement — mutation
  records/sec + server long-task ceiling; steady-state bytes/CPU-vs-tile ceiling; glass-to-first-paint-vs-
  pixel ceiling; max tolerable drift events/min under the lossy mailbox + re-snapshot; interaction/IME echo
  correctness pass/fail. Seeded from research (PITFALLS §P1/§P4/§P6). The DECISION is scored against this
  rubric; any post-hoc threshold change is itself a recorded decision with rationale (so the gate cannot
  soft-pass itself).
- [ ] **GATE-02**: The slice is measured on a named public SPA corpus — baseline · news SPA · infinite
  scroll · productivity · canvas · video · maps [WebGL vs DOM-tiles A/B] · live dashboard · CJK/IME · **an
  anti-instrumentation / self-defending page (redefines `MutationObserver`/`defineProperty` before rrweb)**
  · **a very-heavy real framework app** (MAJOR-2) — capturing per content class:
  - initial-snapshot weight + glass-to-first-paint vs the pixel path; steady-state bytes + server-CPU vs
    tile/pixel; the mutation-storm crossover;
  - **interaction correctness + latency (MAJOR-1):** input→first-server-change latency, and local-echo vs
    JS-coupled-effect desync pass/fail on the CJK/IME + a typing-heavy page;
  - **memory vs session count (MAJOR-1):** server RSS + client heap at 1 vs N concurrent DOM sessions under
    the default `shared` isolation, vs the pixel path;
  - **the P2 ordered-delivery signal directly (MAJOR-4):** under a 60 s storm SPA, ordered-delivery
    latency/backlog for BOTH the lossy+re-snapshot POC posture AND a minimal bounded-ordered probe — does
    either reach steady state or grow monotonically;
  - **rrweb robustness (MAJOR-2):** on the adversarial/heavy pages, did rrweb capture faithfully, get
    disabled, or throw — and did the periodic re-snapshot recover.
- [ ] **GATE-03**: A committed DECISION deliverable — emitted as a **typed `decision:` record** in
  `## Records` (MINOR-1), not prose only — scores GATE-02 against the GATE-02a rubric and states
  GO / NO-GO / HYBRID-ONLY **per content class**, with an explicit decision→phase table (MAJOR-3):
  - **NO-GO** → the milestone closes at the gate; the spike is reverted; nothing stranded.
  - **GO or HYBRID-ONLY** → Phase 32 productionizes ONLY the GO-class content classes named in the
    decision, and **Phase 33 (pixel-fallback + coexistence + INV) runs in BOTH cases** — "full-GO with no
    fallback" is NOT an available outcome (canvas/video are structural walls, PITFALLS §P5).
  - The DECISION also resolves the REL-02 fork (MAJOR-4) as a second typed record:
    {approach-fatal → NO-GO | REL-01 sufficient | REL-01 insufficient → REL-02}.

### DOM — the transport mechanism *(minimal under GATE-01; hardened only if GATE-03 = GO/HYBRID)*
- [ ] **DOM-01**: An additive `internal/dom` producer injects pinned `@rrweb/record` (2.1.0) into the
  server-side page via `EvalOnNewDocument`+`Expose` and forwards rrweb events to the single-writer mailbox.
  No new cgo; both build legs compile.
- [ ] **DOM-02**: A new negotiated transport — additive `caps.Dom` advertisement + a `"dom"` config
  transport value + a `case "dom"` fork in `handleWS` that starts the DOM producer instead of the pixel
  screencast. Every pixel transport path is byte-for-byte unchanged.
- [ ] **DOM-03**: Wire messages `dom_snapshot` (initial full snapshot, binary `FrameEnvelope.Payload`) +
  `dom_mutation` (incremental, JSON `Send`), dispatched by a new client `handleMessage`/`handleCaps` arm;
  the canvas render path untouched.
- [ ] **DOM-04**: The client reconstructs via rrweb `rebuildIntoSandboxedIframe` + live-mode `addEvent`;
  target-site JS never executes client-side (UI-02).

### ASSET — subresource proxy *(functional requirement; minimal under GATE-01, hardened if GO/HYBRID)*
- [ ] **ASSET-01**: Reconstructed-DOM subresource URLs (`img`/`font`/stylesheet/CSS `url()`/`srcset`) are
  rewritten server-side to a per-session route `GET /proxy/{session_id}?u=<abs-url>`; the client never
  fetches the target origin directly. rrweb-inlined CSS is not re-proxied.
- [ ] **ASSET-02**: The proxy fetch is browser-mediated (stays inside the existing `hijack.go` SSRF guard +
  rides session cookies); the bare-Go fallback independently applies `security.HostIsBlocked` + the scheme
  allow-list + a size cap.

### INPUT — targeting + native-interaction suppression
- [ ] **INPUT-01**: The existing input path (mouse/keyboard/wheel/resize → CDP `proto.Input*` → real server
  page) is REUSED UNCHANGED; DOM mode binds the same handlers to the reconstruction container with a 1:1
  client→viewport coord map; the server hit-tests RAW coordinates (no element-refs).
- [ ] **INPUT-02**: The DOM glue capture-phase-suppresses ALL native interaction inside the reconstruction
  (click/submit/key/drag/wheel/…) so a rebuilt `<a>`/`<form>` never navigates the *client*; the
  reconstruction is a display + hit-test target only. *(Phase 31: MINIMAL — measurement-sufficient
  suppression; full watertightness across every event type is Phase 32, MINOR-3.)*

### REL — reliability of an ordered stream over a lossy mailbox (the P2 CRITICAL risk)
- [ ] **REL-01**: The DOM tier self-heals against silent mailbox drops via a periodic full rrweb
  re-snapshot (reusing the tile WIRE-05 refresh discipline); a documented drift check (the CDP `DOMSnapshot`
  oracle) validates the mirror against server truth.
- [ ] **REL-02** *(contingent design fork — RESOLVED AT THE GATE by GATE-02's P2 measurement + GATE-03's
  typed record, not deferred — MAJOR-4)*: if periodic re-snapshot proves insufficient under heavy SPAs, an
  additive dedicated reliable-ordered `Session.SendDOM()` channel is added — touching none of the existing
  `Send`/`SendFrameEnvelope`/`Sink` seams. (If the P2 signal grows monotonically for BOTH postures, the
  outcome is NO-GO, not REL-02.)

### HYBRID — pixel-fallback + coexistence *(contingent on GATE-03 = HYBRID/GO)*
- [ ] **HYBRID-01**: Content the DOM path cannot render faithfully (canvas/WebGL, `<video>`/DRM,
  cross-origin iframes, closed shadow DOM) triggers an automatic pixel-fallback (per-subtree where feasible,
  else whole-page) via a **NEW DOM content-type detector** (identifies those subtrees structurally) that
  reuses ONLY the v4.0 `videoModeController` hysteresis + server-initiated-handoff plumbing — **not** its
  pixel changed-area/motion signal, which cannot detect a static canvas or a cross-origin iframe (MAJOR-5).
- [ ] **HYBRID-02**: DOM transport coexists as an opt-in tier negotiated via `caps`; the default transport
  (`ws-binary`) and every pixel path remain the default and unchanged.

### INV — invariant re-verification + guardrails
- [ ] **INV-09**: Every v1–v5 invariant is re-verified with the DOM tier present — single-writer under
  `-race`; SSRF boundary including the new `/proxy` egress; download quarantine; session isolation;
  idempotent six-trigger teardown including the rrweb injection + `bindingCalled` pump goroutine; BOTH
  build legs (`CGO_ENABLED=0` + cgo); no SPEC §20 regression. *(The pixel-path no-regression SUBSET — a
  pixel smoke test + both legs — is pulled forward into Phase 31 as GATE-01a, BLOCKER-2; the full
  re-verification is Phase 33.)*
- [ ] **INV-10**: The DOM tier's UI-02 posture (inert markup only, sandboxed-iframe rebuild, no client-side
  target JS) holds, and the enumerated reconstruction attack surface (CSS-exfil, auto-fetch beacons,
  handler attributes, `javascript:`/`data:` URLs, `<meta refresh>`, `<form action>`, SVG active content,
  mXSS, the `/proxy` egress) is documented as accepted-and-deferred in the milestone security review
  (fidelity-first: enumerate, don't close).

## Future Requirements (deferred)

- **Isolation hardening of the DOM tier** — sanitization (strip handler attrs / `javascript:`+`data:` URLs
  / meta-refresh / dangerous CSS), CSP on the reconstruction iframe, `/proxy` origin allow-listing bound to
  `sess.VisitedOrigins()`, content-type/MIME allow-listing. The whole deferred hardening/DLP-class milestone.
- **Rich-media DOM fidelity** beyond pixel-fallback (canvas-over-WebRTC rrweb plugin, MSE/EME handling).
- **Per-subtree hybrid granularity** beyond the POC's coarse fallback.
- **DOM transport as a default / auto-negotiated tier** — only after the gate + hardening prove it.
- **Cross-origin-iframe DOM capture** (per-frame rrweb injection) beyond pixel-fallback.

## Out of Scope (v6.0)

- Closing the reconstruction attack surface (see Future — this is the fidelity-first deferral).
- Making DOM the default or removing/altering any pixel transport (ADDITIVE-ONLY).
- Rich media / canvas / WebGL / video transparently via DOM (these are the pixel-fallback boundary).
- DLP / content policy over the reconstructed DOM (future milestone; also the v5.0 S30-1 home).
- All prior POC out-of-scope items (auth/accounts, container/microVM isolation, audio, upload passthrough,
  crash recovery, clustering — SPEC §3/§4/§21/§22).

## Traceability

(Filled by the roadmap — each REQ maps to exactly one phase.)

## Records

```yaml
decision:
  id: D-v6.0-hybrid-expected
  statement: >
    v6.0 is a gate-first feasibility POC of a Semantic DOM Transport. Research converged on a HYBRID-ONLY
    directional verdict (DOM wins for low-motion document/text/dashboard content; loses for
    video/canvas/animation-heavy SPAs; "transparent for heavy interactive SPAs" is the hypothesis most
    likely to be falsified). The build is gated: a measured GO/NO-GO/HYBRID decision precedes any full
    build; NO-GO is an acceptable milestone outcome.
  basis: .planning/research/v6.0/SUMMARY.md (four source-cited researchers; seams re-verified vs real code)
  owner: architect
  status: locked
```

```yaml
decision:
  id: D-v6.0-additive-fidelity-first
  statement: >
    Two co-driver hard directives govern the milestone. ADDITIVE-ONLY: the pixel path stays the default,
    main, unchanged line; the DOM tier is opt-in/experimental until proven. FIDELITY-FIRST: prioritize the
    transparent-SPA fidelity question; the reconstruction attack surface is enumerated and
    accepted-and-deferred, not closed (sandboxed-iframe rebuild is the one mandatory day-one measure).
  basis: co-driver intake + interjection 2026-07-09; .planning/PROJECT.md Key Decisions v6.0
  owner: architect
  status: locked
```

```yaml
obligation:
  id: O-v6.0-feasibility-gate
  statement: >
    The feasibility gate (GATE-01/02/03) MUST produce a committed, measurement-grounded GO/NO-GO/HYBRID
    decision on the named SPA corpus BEFORE any contingent phase (full DOM/ASSET/REL/HYBRID build) begins.
    Contingent requirements are cancelled or parameterized by that decision.
  owner: architect
  status: open
```

```yaml
assumption:
  id: A-v6.0-mailbox-lossy
  statement: >
    Both existing single-writer mailboxes are lossy (Send drops oldest cap-16; SendFrameEnvelope latest-wins
    cap-1) — correct for pixels, fatal for an ordered mutation stream (one dropped mutation silently
    desyncs). REL-01 mitigates via periodic re-snapshot self-heal; REL-02 is the escalation if the gate
    proves that insufficient. Verified against internal/session/session.go this pass.
  owner: architect
  status: open
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-v6.0-roadmap-redteam
  kind: design_gate
  gates_subject: roadmap-v6.0
  evaluator: independent-roadmap-red-team (task subagent)
  verdict: approve-with-folds
  status: accepted
  method:
    - "independent adversarial pre-mortem of the phases 31-33 draft (code-grounded, seams verified this pass)"
    - "2 BLOCKER + 5 MAJOR + 3 MINOR findings — ALL folded into REQUIREMENTS + ROADMAP before co-driver approval"
    - "B1 pre-registered per-class GO/NO-GO/HYBRID rubric -> GATE-02a; B2 pixel no-regression inside the gate + branch-isolated/reverted spike -> GATE-01/01a; M1 interaction+IME latency/echo + memory-xN metrics -> GATE-02; M2 adversarial + very-heavy-framework corpus + rrweb-robustness metric -> GATE-02; M3 decision->phase table, Phase 33 fallback mandatory on every non-NO-GO -> GATE-03; M4 P2 ordered-delivery signal measured in-gate + REL-02 fork resolved at gate -> GATE-02/REL-02; M5 NEW DOM content-type detector (not the v4.0 motion signal) -> HYBRID-01; MINOR-1 typed decision records -> GATE-03; MINOR-2 Phase-32 success scoped to GO-class; MINOR-3 INPUT-02 minimal-in-gate"
  evidence_refs:
    - .planning/research/v6.0/ROADMAP-REDTEAM.md
    - agent://V6RoadmapRedTeam
```
