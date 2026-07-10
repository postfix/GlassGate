---
author: architect
responsible: architect
emitted_at: 2026-07-10T04:30:00.000Z
phase: close
artifact_kind: milestone-audit
milestone: v6.0
status: locked
verdict: complete
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/PROJECT.md
  - .planning/research/v6.0/SUMMARY.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-DECISION.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-VERIFICATION.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-SUMMARY.md
---

# Milestone Audit — GlassGate v6.0 Semantic DOM Transport (Feasibility POC)

**Verdict: COMPLETE as a feasibility POC, closed at the gate by co-driver decision.** The milestone's stated
intent was to *investigate + measure* whether a DOM-reconstruction transport can transparently replace
pixel streaming for heavy interactive SPAs, gate-first, with GO / NO-GO / HYBRID-ONLY all acceptable
outcomes. It did exactly that: a throwaway, branch-isolated end-to-end slice was built and measured against a
pre-registered rubric, producing a measured **HYBRID-ONLY** verdict. The co-driver, on that answer, chose to
**stop at the gate** — the productionization (Phases 32–33) is deferred to a future milestone. This is the
gate-first discipline working as designed: the feasibility question is answered *before* investing in a full
build, and nothing is stranded.

This audit is grounded in a **re-read of the gate artifacts + a fresh check of the code this session** (both
build legs compile; dom/config/negotiation tests pass; the live-Wikipedia reconstruction screenshot is real;
the raw measurements trace to the DECISION), not in a worker's summary.

## Intent vs delivered (refinement check)

**Intent (PROJECT/REQUIREMENTS):** answer "can DOM streaming be transparent for heavy interactive SPAs?"
with measurement, not assertion; additive-only (pixel path untouched); fidelity-first (isolation deferred);
a hard gate that may honestly conclude GO/NO-GO/HYBRID.

**Delivered:**
- **The answer (D-31-gate, typed, locked):** **HYBRID-ONLY.** Transparent + a genuine win for
  document/text/dashboard/low-motion-form content (crisp *selectable* text + find-in-page pixels can't give;
  dashboard **0.06× tile bandwidth = ~17× win**); structurally impossible for `<canvas>`/WebGL and `<video>`
  (not DOM-serializable → blank), and a clear loss for mutation-storm (63% server CPU, 1.35 MB/s) and
  very-heavy-framework churn (5.5× tile bytes). The headline hypothesis — "transparent for *heavy
  interactive* SPAs" — was **falsified**, exactly as the independent red-team predicted. ✓
- **A working throwaway slice** (branch `anvil/phase-31-dom-transport-feasibility-gate`): rrweb 2.1.0
  injected server-side via the v5.0 clipboard precedent; `FullSnapshot`→binary / incremental→JSON over the
  single-writer mailbox; client `Replayer` live-mode sandboxed-iframe rebuild (UI-02: no target JS
  client-side); a transparent canvas overlay reusing the input path verbatim; a bare `/proxy` asset route.
  It live-mirrored a real Wikipedia article + a fixture corpus. ✓
- **A load-bearing risk resolved (D-31-rel02-fork):** the feared P2 catastrophe (ordered stream vs GlassGate's
  lossy mailbox) **did not occur** — rrweb coalesces to ~60 events/s, so the mailbox never overflows;
  **REL-01 (periodic re-snapshot) is sufficient; REL-02 not needed.** A real design finding, not a guess. ✓
- **Pre-registration held (GATE-02a):** the rubric was committed before the corpus run (git-ordered); the
  decision was scored against it — the gate could not soft-pass itself (the red-team's BLOCKER-1 fold). ✓

**Refinement holds:** the concrete outcome (a measured HYBRID-ONLY verdict + a de-risking slice) satisfies
the abstract intent (answer the feasibility question, gate-first, additive, honest). A POC that concludes
"HYBRID, and here's exactly which content wins/loses and why" *is* the deliverable — not a shipped transport.

## ADDITIVE-ONLY (the co-driver's #1 directive) — held

- **No code shipped to `main`.** The entire spike lives on an unmerged branch; `main` carries only planning +
  the gate-record docs. The default pixel transport (`ws-binary`) and every pixel path are untouched.
- **Pixel no-regression proven in-gate (GATE-01a, the red-team's BLOCKER-2 fold):** both build legs green +
  the caps/negotiation + tile/binary tests pass. The additive dispatch edits (caps struct, transport switch,
  `handleWS`, `client.js`, `config.go`) leave the pixel path behaviorally unchanged.

## Requirements disposition

- **GATE-01/01a/02/02a/03 — MET** (the milestone's core deliverable: the measured, pre-registered,
  pixel-safe, typed gate decision).
- **DOM-01/03/04, ASSET-01, INPUT-01/02(min), REL-01 — MET at throwaway/spike grade** (built + measured on
  the branch; NOT productionized).
- **DOM-02 (full negotiation), ASSET-02, HYBRID-01/02, INV-09/10, REL-02 — DEFERRED** to a future
  productionization milestone (the Phase 32/33 scope). REL-02 is *resolved as not-needed*; the rest await the
  build the co-driver deferred.

## Security posture (folded — no separate review needed at this close)

Nothing shipped to `main`, so there is no new production attack surface to review here. The reconstruction
attack surface the DOM tier *would* re-open is **enumerated + accepted-deferred** in `31-SUMMARY.md` (INV-10):
CSS-exfil / scriptless attacks, auto-fetch beacons, inline handler attrs, `javascript:`/`data:` URLs,
`<meta refresh>`, SVG active content, mXSS, and the `/proxy` egress (spike applies scheme allow-list +
`HostIsBlocked` + size cap, but no origin/MIME/cookie hardening). **A full security-engineer review attaches
to the future productionization milestone, where the DOM tier would actually ship.** The sandboxed-iframe
rebuild (the one mandatory day-one measure) is in place.

## Measurability (anvil-cc sidecar)

- `debt query`: raw_debt=0 normalized=0 (clean).
- Gates left typed records: `G-v6.0-roadmap-redteam` (approve-with-folds, all folded), `D-31-gate`
  (HYBRID-ONLY), `D-31-rel02-fork` (REL-01-sufficient) — the milestone's reasoning is machine-legible, not
  prose theater.
- Honest note: the Phase-31 worker was cancelled at its duration limit *after* committing all deliverables;
  the gate was **architect-verified** against disk, not independently qa-verified. An independent qa pass was
  offered and declined in favor of closing the POC. Graded accordingly.

## Conclusion

v6.0 achieved its purpose: it turned an open architectural question ("DOM streaming instead of pixels —
transparent for heavy SPAs?") into a **measured, evidence-grounded answer (HYBRID-ONLY)** and a de-risking
slice, without disturbing the shipped pixel product. The co-driver's decision to stop at the gate is the
gate-first contract honored. The seed branch + the DECISION/SUMMARY/rubric/measurements are the durable
hand-off for whoever picks up the DOM-transport productionization next. **v6.0 is complete as a feasibility
POC.**
