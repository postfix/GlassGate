---
author: engineer
responsible: architect
emitted_at: 2026-07-10T03:10:00.000Z
phase: 31
artifact_kind: decision
milestone: v6.0
status: complete
gate: GATE-03
parent_artifacts:
  - .planning/phases/31-dom-transport-feasibility-gate/31-CONTEXT.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-RUBRIC.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-results/domgate-results.json
  - .planning/REQUIREMENTS.md
---

# Phase 31 — DOM-Transport Feasibility DECISION (GATE-03)

**Aggregate directional verdict: `HYBRID-ONLY`** — matching the pre-registered
research expectation exactly. The Semantic DOM Transport is a genuine, measured
**win** for low-motion document / text / dashboard / form content, a clear
**loss** for mutation-storm / animation-heavy / very-heavy-framework content, and
hits **structural walls** at `<canvas>`/WebGL and `<video>` that mandate
pixel-fallback. It is **NOT a NO-GO** (the document-end classes work and win with
crisp selectable text, tiny bandwidth, and correct interaction) and **NOT a
full-GO** (canvas/video/storm are structural losses). The pixel path is proven
unregressed and the spike is branch-isolated.

All numbers below are from the committed corpus run
(`31-results/domgate-results.json`, `31-results/domgate-summary.txt`), scored
against the **pre-registered** thresholds in `31-RUBRIC.md` (committed
2026-07-10T01:38 — *before* the results at 2026-07-10T01:54, git-timestamped).
Labels: **localhost-valid** (CPU / latency / sizes / mutation rate);
**network-dependent** (wire bytes — used only as DOM-vs-tile RATIOS on loopback).

## What was proven live (acceptance evidence — not a claim)

- **Live public baseline (Wikipedia "Cat"):** fully reconstructed DOM in the
  sandboxed iframe — logo, search, article body with live links, and the
  taxonomy infobox photos fetched **through `/proxy`** (ASSET-01 working).
  Screenshot: `31-results/mirror-wikipedia.png`. Initial snapshot 3.6 MB,
  first paint 1.26 s.
- **Interactive fixture:** reconstruction + click round-trip verified end-to-end
  (`clicks: 0` → `clicks: 1` after a client-dispatched click forwarded through
  the real input path). Screenshot: `31-results/mirror-interactive.png`. The
  rebuilt button did NOT navigate the client — the overlay captured the click and
  the SERVER page owned behavior (INPUT-01 + INPUT-02 both hold).
- **Static doc + heavy app:** `31-results/mirror-static-doc.png` (90 KB),
  `mirror-heavy-app.png` (62 KB) — real reconstructed content.

## Per-class scoring against the pre-registered rubric

| Class | D1 storm cost | D2 bytes vs tile | D3 first-paint / initSnap | D4 drift | Class verdict |
|---|---|---|---|---|---|
| **static-doc** (baseline) | 0 rec/s (GO) | 0 vs 0; DOM adds selectable text (win) | 1.23× / 79 KB (GO) | 0 (GO) | **GO** |
| **dashboard** (low-motion) | 1 rec/s (GO) | 1.1 KB/s vs 18.3 KB/s = **0.06× (WIN)** | 1.02× / 21.8 KB (GO) | 0 (GO) | **GO** |
| **wikipedia-live** (real article) | 0 rec/s (GO) | 0 steady (win) | 1.26 s abs / **3.6 MB initSnap (D3 NO-GO weight)** | 0 (GO) | **HYBRID** (works + crisp, but heavy initial snapshot) |
| **infinite-scroll** (moderate) | ~50 rec/s (GO) | 43.6 KB/s vs 23.5 KB/s = **1.86× (HYBRID)** | 0.99× / 27 KB (GO) | 0 (GO) | **HYBRID** |
| **heavy-app** (very-heavy framework) | ~120 rec/s (HYBRID) | 76 KB/s vs 13.9 KB/s = **5.5× (NO-GO)** | 1.03× / 326 KB (HYBRID) | 0 (GO) | **NO-GO for pure DOM → pixel-fallback the churning region** |
| **storm** (JS mutation storm) | **~12 000 node-rec/s + 63% server CPU (NO-GO)** | 1.35 MB/s vs 880 KB/s = 1.54×, absolute LOSS | 0.9× / 0.9 KB | 0 (GO) | **NO-GO (the loss end, as predicted)** |
| **canvas** (WebGL/2D) | n/a | 0 vs 316 KB/s but **BLANK** (D9 wall) | — | — | **NO-GO → pixel-fallback mandatory** |
| **video** | n/a | 0 vs 20.7 KB/s but **BLANK** (D9 wall) | — | — | **NO-GO → pixel-fallback mandatory** |
| **anti-instrument** (adversarial) | captured; drift 0; errors 0 (D8 GO) | — | — | 0 | **captured** — rrweb survived the sabotage (doc-start injection wins the race) |

Cross-cutting dimensions:
- **D5 P2 ordered-delivery (CRITICAL):** 60 s storm → **`steady`** (producedRate 60
  events/s == deliveredRate 60 events/s; backlog slope −0.0/s; final backlog 0;
  `driftDrops = 0` on EVERY class; `addEventErrors = 0` everywhere). The feared
  unbounded-queue catastrophe **did not materialize**: rrweb coalesces DOM
  mutations into ~one `IncrementalSnapshot` event per animation frame (~60/s),
  so the control mailbox never overflows even under a 200-node/frame storm. The
  storm's cost is **bandwidth + CPU (P1)**, not desync (P2/P3). → **D5 = REL-01
  sufficient.**
- **D6 interaction + IME (pass/fail):** click return 102 ms, type return 207 ms,
  CJK IME commit return 115 ms — all **< 300 ms and echo-correct** → **GO (pass)**.
  Return-path fidelity is excellent; the client→server uplink is transport-agnostic
  (same as pixels) and excluded. (Caveat: client-side IME *composition capture* is
  not implemented in the POC client — `insert_text` drove the return-path probe;
  Phase-32 client work.)
- **D7 memory ×N (shared isolation):** on the worst-case heavy-app fixture (~5 000
  nodes), server RSS grows ~**226 MB/session (DOM)** vs ~177 MB/session (tile) —
  DOM ≈ 1.28× pixel; the ~49 MB DOM-specific delta is the retained mirror + id-map
  (P6 confirmed). Both are in the D7 "heavy" band **because the fixture is heavy**;
  DOM is heavier than pixel and scales with DOM-size × sessions, so it caps
  concurrency for heavy pages — a **HYBRID caution**, not a standalone NO-GO.
- **D8 robustness:** both adversarial pages `captured` with 0 errors; REL-01
  re-snapshot fired (self-heal available). Observation: the sabotaged page drove
  an unusually high re-snapshot count (88 over 7 s) — capture *survives* but is
  *inefficient* under anti-instrumentation; a Phase-32 tuning note, not a gate
  failure.
- **Measurement honesty notes:** the injected `longtask` observer read 0 on every
  class (rrweb serialization is spread across sub-50 ms frames, so no single
  >50 ms "long task" fires) — the P1 signal is the **server-browser CPU %** (63%
  for the storm), not long-task count. Chrome quantizes `performance.memory` (10 MB
  floor), so client heap is a weak signal; **server RSS** is the memory measure.

## Typed decision records

```yaml
decision:
  id: D-31-gate
  kind: feasibility_gate
  statement: >
    The Semantic DOM Transport feasibility gate resolves HYBRID-ONLY, matching the
    pre-registered research expectation. Measured on a corpus spanning the win->loss
    spectrum plus two adversarial pages and a live Wikipedia baseline, scored against
    the pre-registered 31-RUBRIC.md thresholds.
  verdict: HYBRID-ONLY
  per_class:
    static-doc: GO          # 0 steady bytes, crisp selectable text, first-paint 1.23x pixel
    dashboard: GO           # 1.1 KB/s vs tile 18.3 KB/s (0.06x) — bandwidth win
    forms-low-motion: GO    # interaction+IME correct, small diffs (interactive fixture)
    wikipedia-article: HYBRID   # works + crisp, but 3.6 MB initial snapshot (heavy inlined CSS)
    infinite-scroll: HYBRID     # 1.86x tile bytes; local scroll + selectable text upside
    heavy-app-framework: NO-GO  # 5.5x tile steady bytes on churning re-renders -> pixel-fallback
    mutation-storm: NO-GO       # ~12k node-records/s, 63% server CPU, 1.35 MB/s -> pixel-fallback
    canvas-webgl: NO-GO         # structural wall: not DOM-serializable (blank) -> pixel-fallback
    video: NO-GO                # structural wall: DOM cannot carry frames -> pixel-fallback
  cross_cutting:
    ordered_delivery_P2: steady           # 60s storm: produced==delivered, drift 0, no monotonic growth
    interaction_IME: pass                 # click 102ms, type 207ms, CJK 115ms, all echo-correct (<300ms)
    memory_xN: hybrid-caution             # DOM ~226MB/session vs tile ~177MB (heavy fixture); scales with DOM-size x N
    rrweb_robustness: captured            # both adversarial pages captured, 0 errors, self-heal fired
    pixel_no_regression: pass             # ws-binary + tile E2E green + both build legs green
  basis: .planning/phases/31-dom-transport-feasibility-gate/31-results/ (committed raw); 31-RUBRIC.md (pre-registered)
  owner: architect
  status: locked
```

```yaml
decision:
  id: D-31-rel02-fork
  kind: design_fork_resolution
  fork: REL-02 {approach-fatal->NO-GO | REL-01-sufficient | REL-01-insufficient->REL-02}
  resolution: REL-01-sufficient
  statement: >
    Periodic full re-snapshot (REL-01) is SUFFICIENT; no dedicated reliable-ordered
    Session.SendDOM() channel (REL-02) is required. Measured: the 60s storm reached
    STEADY state (producedRate == deliveredRate == ~60 events/s, backlog slope
    ~0/s), driftDrops == 0 on every class, and addEventErrors == 0 everywhere. rrweb
    coalesces DOM mutations into ~one IncrementalSnapshot per animation frame, so the
    lossy cap-16 control mailbox never overflows even under a 200-node/frame storm —
    the P2 mismatch the mailbox was feared to trigger does not occur at the event
    granularity rrweb actually emits. The only class where delivery could strain is
    the mutation-storm class, which is a pixel-fallback (NO-GO) class regardless. The
    outcome is neither approach-fatal (no desync observed) nor REL-01-insufficient
    (no monotonic backlog growth on any content class we want).
  basis: 31-results/domgate-results.json (storm.samples, per-class driftDrops/addEventErrors)
  owner: architect
  status: locked
```

## Decision -> phase table (GATE-03 / MAJOR-3)

Because the aggregate is HYBRID-ONLY (a non-NO-GO outcome), **both** contingent
phases run, scoped by the per-class verdicts above:

| Outcome | Action |
|---|---|
| **NO-GO classes** (mutation-storm, very-heavy-framework churn, canvas/WebGL, video) | Handled by **Phase 33** pixel-fallback (the NEW DOM content-type detector — HYBRID-01 — routes these subtrees to the shipped tile/VP8 path). Canvas/video are structural walls (D9), so a fallback is mandatory, not optional. |
| **GO classes** (static-doc, dashboard, low-motion forms) | **Phase 32** productionizes the DOM tier for these classes (watertight INPUT-02 suppression, hardened asset proxy with cookie-bearing browser-mediated fetch, client-side IME composition capture). |
| **HYBRID classes** (Wikipedia-style articles, infinite-scroll) | **Phase 32** for the DOM parts + **Phase 33** fallback for the heavy/canvas subtrees; the heavy initial-snapshot weight (Wikipedia 3.6 MB) is a Phase-32 optimization target (slimDOM / captureAssets / lazy CSS). |
| **Phase 33 (pixel-fallback + coexistence + INV re-verify)** | Runs in BOTH cases (mandatory — canvas/video are structural walls; "full-GO with no fallback" is not an available outcome). |
| **REL-02** | NOT triggered (D-31-rel02-fork = REL-01-sufficient). |

**Branch disposition:** the spike stays on `anvil/phase-31-dom-transport-feasibility-gate`.
On this HYBRID-ONLY outcome the branch is **kept** (not dropped) as the seed for
Phase 32/33 productionization; it is NOT merged to `main` until the hardening
phases complete (ADDITIVE-ONLY — `main` never carries the experimental tier
prematurely). The pixel path on `main` is untouched and unregressed.
