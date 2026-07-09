---
author: architect
responsible: architect
emitted_at: 2026-07-10T00:05:00.000Z
phase: 31
artifact_kind: context
milestone: v6.0
status: active
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/v6.0/SUMMARY.md
  - .planning/research/v6.0/ARCHITECTURE.md
  - .planning/research/v6.0/PITFALLS.md
  - .planning/research/v6.0/FEATURES.md
  - .planning/research/v6.0/ROADMAP-REDTEAM.md
---

# Phase 31 — DOM-Transport Feasibility Spike & Gate (CONTEXT)

**The keystone of v6.0.** Build a throwaway, branch-isolated end-to-end slice of the Semantic DOM Transport,
measure it on a real SPA corpus against a **pre-registered** rubric, and emit a committed **typed
GO / NO-GO / HYBRID-ONLY decision** that parameterizes or cancels Phases 32–33. Mirrors the Phase-11 WebRTC
gate: decide before committing to a full build; never strand a half-built transport. **NO-GO is an honest,
acceptable close.** Requirements: GATE-01, GATE-01a, GATE-02, GATE-02a, GATE-03 + minimal DOM-01/03/04,
ASSET-01, INPUT-01, INPUT-02(minimal), REL-01.

## Contract (Hoare frame)

**P (assume):** the shipped pixel path (ws-binary default + tile) works; rrweb 2.1.0 live-mirror is real
(SUMMARY, HIGH); the CDP injection precedent (`EvalOnNewDocument`+`Expose`) exists in-repo
(`internal/browser/clipboard.go`); Chromium v149 + go-rod v0.116.2 available; the named public SPA corpus is
network-reachable.

**Q (establish):** a committed, measurement-grounded, **typed** `decision:` record states GO / NO-GO /
HYBRID-ONLY **per content class**, scored against a rubric committed **before** the corpus run; the pixel
path is proven **unregressed** (smoke + both build legs) with the spike branch-isolated; nothing is stranded
on the mainline regardless of outcome.

**wp note:** Phase 32/33 require from Phase 31 exactly (a) the decision + its per-class thresholds, and
(b) the resolved REL-02 fork {approach-fatal→NO-GO | REL-01-sufficient | REL-01-insufficient→REL-02}. Those
two outputs are the phase's whole reason to exist; everything built here is in service of measuring them.

## Locked constraints (from PROJECT/REQUIREMENTS — apply throughout)

- **ADDITIVE-ONLY.** The pixel path stays the default, main, unchanged line. The gate slice is opt-in
  (`--transport dom`) and **branch-isolated on `anvil/phase-31-dom-transport-feasibility-gate`** (project's
  `git.branching_strategy` is `none`, so a dedicated branch is the isolation mechanism); mainline `main`
  never carries dead spike edits. On NO-GO the branch is dropped (or explicitly parked), not merged.
- **FIDELITY-FIRST, ISOLATION-HARDENING DEFERRED.** Sandboxed-iframe rebuild is mandatory day-one
  (`rebuildIntoSandboxedIframe`); the reconstruction attack surface is enumerated, not closed.
- **Both build legs stay buildable** (`go build` + `CGO_ENABLED=0 go build`); no new cgo (rrweb path is
  pure-Go/CDP + client JS).
- **Throwaway quality.** This slice exists to MEASURE, not to ship. Correctness of the *measurement* > code
  polish. Production hardening (watertight input suppression, full asset proxy, reliable channel) is Phase 32.

## In scope (the minimal slice — just enough to measure)

1. **Vendor rrweb 2.1.0** (`@rrweb/record` + `@rrweb/replay`, MIT) into `web/` behind the `//go:embed` list.
2. **`internal/dom` producer** (`dom.Start`): inject rrweb-record via `EvalOnNewDocument` + `page.Expose`
   (`__ggDomEmit`), forward `FullSnapshot`+`IncrementalSnapshot` events to the single-writer mailbox
   (`dom_snapshot` binary `FrameEnvelope`; `dom_mutation` JSON `Send`). Periodic full re-snapshot (REL-01).
3. **`caps.Dom` + `"dom"` transport** + a `case "dom"` fork in `handleWS` (start `dom.Start`, not
   `stream.Start`). Additive to the switch/caps/config only.
4. **Client `web/dom-client.js`**: a `handleCaps`/`handleMessage` DOM branch → `rebuildIntoSandboxedIframe`
   + live `addEvent`; canvas dormant. **Minimal** capture-phase suppression of native interaction
   (measurement-sufficient, not watertight — INPUT-02 minimal). Input reused unchanged (raw coords →
   server hit-test, INPUT-01).
5. **Bare `/proxy/{session}?u=` asset route** (ASSET-01, minimal): browser-mediated fetch inside the hijack
   guard where cheap; `security.HostIsBlocked` + size cap on any bare-Go fallback. Enough that pages render.
6. **Pre-registered rubric** (`31-RUBRIC.md`, committed BEFORE the corpus run — GATE-02a) fixing per-class
   GO/NO-GO/HYBRID thresholds.
7. **Measurement harness + corpus run** (GATE-02) capturing per content class: initial-snapshot weight +
   glass-to-first-paint vs pixel; steady-state bytes + server-CPU vs tile/pixel; mutation-storm crossover;
   interaction+IME latency/echo; memory ×N under shared isolation; the P2 ordered-delivery-under-storm
   signal (steady vs monotonic, both lossy+re-snapshot and a bounded-ordered probe); rrweb robustness on
   an anti-instrumentation + a very-heavy-framework page.
8. **Pixel-path no-regression check in-gate** (GATE-01a): a pixel smoke test (`ws-binary` + `tile`) + both
   build legs green, asserted BEFORE the decision.
9. **Typed DECISION** (`31-DECISION.md` + a `decision:` record): GO/NO-GO/HYBRID per class scored against
   the rubric + the decision→phase table + the resolved REL-02 fork.

## Out of scope (deferred to Phase 32/33 or the hardening milestone)

- Watertight native-interaction suppression across every event type (Phase 32).
- Production asset proxy (origin allow-list, MIME/size hardening, full auth-cookie coverage) — Phase 32.
- Reliable ordered `Session.SendDOM()` channel — only if the gate's P2 signal proves REL-01 insufficient
  (REL-02, Phase 32).
- Automatic pixel-fallback / hybrid detector — Phase 33.
- Closing the reconstruction attack surface (sanitization/CSP) — the deferred hardening milestone.

## Corpus (named, public — the GATE-02 test set)

baseline (Wikipedia/MDN) · news SPA (Guardian/Reddit) · infinite scroll (X/LinkedIn) · productivity
(Notion/Linear) · canvas (Figma/Excalidraw) · video (YouTube) · maps (Google Maps WebGL **vs** a Leaflet
DOM-tiles A/B) · live dashboard (a status page / ticker) · CJK/IME stress · **anti-instrumentation page**
(redefines `MutationObserver`/`defineProperty` before rrweb) · **very-heavy framework app**. A documented
minimum gate subset is acceptable if the full set is impractical, provided it spans the win→loss spectrum +
the two adversarial pages.

## Success criteria (the hard bar — Q made checkable)

1. The slice mirrors a real page's DOM to the client live (sandboxed-iframe rebuild), with input
   round-tripping to the server — demonstrated on ≥1 baseline + ≥1 heavy SPA.
2. `31-RUBRIC.md` (pre-registered thresholds) is committed BEFORE the corpus run; the corpus measurements
   are captured + committed.
3. The pixel path is proven unregressed (pixel smoke + both build legs green) with the spike branch-isolated.
4. `31-DECISION.md` + a typed `decision:` record score per-class GO/NO-GO/HYBRID against the rubric, include
   the decision→phase table, and resolve the REL-02 fork — all measurement-grounded (no soft pass).

## Notes / risks carried in

- The two CRITICAL risks (P1 mutation-storm, P2 lossy-mailbox-vs-ordered-stream) are measured IN this gate,
  not deferred. A monotonically-growing P2 backlog under storm for BOTH postures = NO-GO input.
- rrweb runs in the hostile target realm; the anti-instrumentation page tests whether common patterns can
  silently defeat capture (a fidelity finding, not the deferred isolation surface).
- Live public-site measurement is inherently noisy; report p50/p95 with warm-up trim (the project's
  measure-first convention) and label localhost-valid (CPU/latency) vs network-dependent (bandwidth).
