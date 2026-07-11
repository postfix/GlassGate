---
author: architect
responsible: architect
emitted_at: 2026-07-11T01:10:00.000Z
phase: null
artifact_kind: requirements
parent_artifacts:
  - .planning/PROJECT.md
  - .planning/MILESTONE-AUDIT.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-SUMMARY.md
  - .planning/phases/38-stream-robustness-additive-reverify/38-SECURITY-REVIEW.md
  - internal/dom/dom.go
  - internal/server/video_mode.go
  - internal/server/websocket.go
  - internal/session/session.go
  - cmd/ssbp/main.go
status: active
---

# Requirements: GlassGate v7.0 (DOM-Tier Merge-Gate Hardening)

Graduation milestone for the DOM transport. v6.0 proved it feasible (HYBRID-ONLY); v6.1 made it *usable*
for the GO/HYBRID classes. Both were **branch-only, ADDITIVE-ONLY, NOT merged to `main`**. v7.0 closes every
prerequisite that gates merging the branch-experimental DOM tier into `main`, so the DOM tier becomes a
first-class **opt-in** (`--transport dom`) main-line coexisting transport — lifting the ADDITIVE-ONLY /
branch-only constraint that has held since v6.0. **Version v7.0** (major: the DOM tier reaches `main`).

Closes v6.0 deferred debt (HYBRID-01/02, INV-09, INV-10, D6.0-3/4/5) + v6.1 merge-gate debt (SEC-v6.1-1/2).
S30-1 (clipboard copy-out pastejacking) stays OUT — a separate future DLP milestone. An **independent
roadmap red-team** (`G-v7.0-roadmap-redteam`, approve-with-folds, 10 findings) is folded into the
requirements + roadmap below. REQ-IDs continue existing families (HYBRID/INV) + add DOS/MERGE/FIX; phases
continue at **39** (v6.1 ended at 38).

## Why this milestone exists

v6.0/v6.1 deliberately deferred the hard "can this ever reach `main`" questions to stay fidelity-first. The
DOM tier is now usable but strands as permanent branch debt unless the merge-gate is closed. Four gaps block
merge, all documented in `MILESTONE-AUDIT.md` / `38-SECURITY-REVIEW.md`:

1. **No pixel-fallback for NO-GO content.** A DOM-mode session on canvas/WebGL/`<video>`/cross-origin-iframe/
   closed-shadow-DOM produces a broken mirror. Exposing DOM on `main` without transparent fallback ships a
   footgun (D6.0-1 / HYBRID-01/02).
2. **The reconstruction attack surface was never reviewed.** The exfil surface (CSS-exfil, beacons, handler
   attrs, `javascript:`/`data:`, `<meta refresh>`, `<form action>`, SVG, mXSS, `/proxy` egress) is enumerated
   (`31-SUMMARY.md` P7) but only the day-one no-`allow-scripts` sandbox (UI-02) mitigates it (D6.0-2 / INV-10).
3. **Two MEDIUM new-surface DoS levers.** LOAD-01 decompression is size-unbounded (SEC-v6.1-1); `dom_resnapshot`
   has no server-side rate-limit (SEC-v6.1-2).
4. **The invariants were never fully re-verified with the DOM tier present** (only the ADDITIVE-ONLY subset,
   INV-11) — the full v1–v6 re-verify (INV-09) is the deferred merge-gate.

Plus the small latent DOM-tier debts (D6.0-3/4/5) and the graduation itself (the branch `internal/dom`
package still documents itself as an "EXPERIMENTAL, THROWAWAY ... not to ship" spike).

## Locked decisions (apply to the whole milestone)

- **GRADUATION, not additive-only-forever.** v7.0 is the milestone where the DOM tier is allowed to touch
  `main`. But the *user-facing default is unchanged*: `ws-binary` stays the default; the DOM tier is **opt-in**
  via `--transport dom` (`caps.Dom` is advertised only under that operator flag — `websocket.go` — so a runtime
  user cannot stumble into it; a second enable-flag is redundant, red-team F10). The pixel path stays
  **byte-for-byte identical** post-merge (INV-11 continues, now verified ON `main`).
- **MERGE GROUND TRUTH (corrected — red-team F1).** `main` is at **590be32** ("v6.0 milestone close: SHIPPED
  as feasibility POC"), diverged from the branch at `72ac7cb`; it carries 3 `.planning/*` v6.0-close doc
  commits and **no code** since the fork. Merging the branch → `main` therefore auto-resolves the **code**
  cleanly but produces **6 `.planning/*.md` content conflicts** (MILESTONE-AUDIT / MILESTONES / PROJECT /
  REQUIREMENTS / ROADMAP / STATE), resolved **take-branch** (the branch history is the superset). It is **NOT**
  a fast-forward. The branch's v6.1+v7.0 work must be **committed** before any merge. (The old "main hasn't
  diverged since v5.0, merge is trivially clean" premise was factually false.)
- **MERGE IS CO-DRIVER-GATED.** The actual `git merge` (and its conflict resolution) is a co-driver action
  (the standing "co-driver drives commits/merges" convention). Phase 43 delivers the *merge-readiness proof* +
  docs + the resolution recipe; the merge button-press is the co-driver's.
- **FAIL-SAFE, never a silent hole (red-team F3/F10).** Where the DOM path cannot guarantee fidelity or
  safety, it FALLS BACK to pixels — it NEVER serves a silently-incomplete mirror or an unsanitized
  reconstruction. A serializer-blind subtree (undetected NO-GO), or an INV-10 mitigation that is
  unavailable/errors at session start, forces pixel fallback with a user-visible affordance.
- **NO FALSE-POSITIVE FALLBACK.** The detector must be conservative + hysteresis-guarded: a GO/HYBRID page
  (e.g. the Wikipedia 3.6 MB baseline — the one real live public HYBRID proof) is NEVER demoted to pixels. A
  false fallback is a fidelity regression, forbidden.
- **SECURITY REVIEW IS A GATE.** INV-10 is independent (security-engineer span: threat-modeler →
  security-auditor), lands real mitigations, and no unmitigated HIGH/CRITICAL survives to merge.
- **Pure-Go / CDP + client JS — both build legs green. No new cgo.** Every prior invariant preserved and
  re-verified with the DOM tier present.

## v7.0 Requirements

### HYBRID — automatic pixel-fallback & coexistence (delivers v6.0-deferred HYBRID; D6.0-1)
- [ ] **HYBRID-01**: A DOM-mode session that hits a NO-GO content class — `<canvas>`/WebGL, `<video>`,
  cross-origin iframe, or closed shadow DOM — is DETECTED server-side and the session transparently FALLS
  BACK to the pixel transport (no user action, no manual reconnect). **Detection uses the SERVER's
  renderer-level CDP access (a `DOMSnapshot.captureSnapshot` flattened-node-count vs rrweb-serialized-node-count
  divergence — the `DriftCheck` mechanism already present in `dom.go`), NOT solely an in-page `attachShadow`
  hook** — because DECLARATIVE closed shadow DOM (`<template shadowrootmode="closed">`) is parser-created and
  never calls `attachShadow`, so a page-JS hook provably misses it (red-team F3). The CDP-divergence signal
  catches ALL serializer-blind subtrees regardless of declarative/imperative. The residual detectability gap
  is DOCUMENTED and the posture is **FAIL-SAFE-to-pixel** (a suspected-but-unclassifiable blind subtree →
  pixel fallback + a user-visible "reconstruction incomplete → on pixel fallback" affordance), never a silent
  hole.
- [ ] **HYBRID-02**: DOM and pixel transports COEXIST under one `caps` negotiation (`ws-binary` stays the
  default; `--transport dom` selects DOM WITH pixel-fallback available). A NO-GO detection swaps the active
  producer/sink **mid-session without dropping the session or requiring a client reconnect**. **The swap MUST
  invoke the OUTGOING producer's stop BEFORE starting the incoming one, and MUST NOT route both teardowns
  through `Session.SetStreamStop`'s single overwriting slot** (`session.go` L356–372 stores into one field;
  a second `SetStreamStop` silently drops the DOM producer's teardown → rrweb binding/script/ticker leak +
  two producers on one mailbox — red-team F2). The client-side Replayer→canvas teardown/re-init is net-new
  (both `dom-client.js` and `client.js` already load on `browser.html`, and the tile↔video surface-switch is
  the precedent).
- [ ] **HYBRID-03**: The DOM→pixel hand-off is HYSTERESIS-guarded so a borderline page never flaps. **Extract
  the signal-agnostic hysteresis CORE from the v4.0 `videoModeController` (enter-dwell + latch + no-flap) and
  drive it with a BOOLEAN content-class signal + its OWN dwell knob — do NOT overload `videoModeController`'s
  `(fps, area)` `observe` shape or the `video_mode_*` config** (which `config.Load` validates unconditionally
  and which is motion-typed — red-team F8). Revert policy is EXPLICIT: because NO-GO content is sticky
  (a `<canvas>`/`<video>` does not leave the page), pixel→DOM re-evaluation happens **on navigation**, not
  mid-page. Hand-off cost + false-positive/negative rate are MEASURED on the `perf/domgate` corpus
  (loopback-valid); SC tests BOOLEAN detection sequences, not synthetic fps/area.

### DOS — new-surface DoS bounds (v6.1 merge-gate MEDIUMs)
- [ ] **DOS-01** *(=SEC-v6.1-1)*: The DOM snapshot decompression path is bounded by a **CONCRETE cap tied to
  the measured baseline** — server snapshot build + client `DecompressionStream` output ≤ **N MB where N ≥ the
  measured Wikipedia 3.6 MB snapshot + margin (target ~8 MB)** — so a legitimate large snapshot (Wikipedia,
  the live HYBRID proof) still passes while a hostile compression-bomb DOM (inflates ≫ N) is rejected (red-team
  F6; a 1 MiB-class cap like `proxyMaxBytes` would reject Wikipedia = a forbidden false-positive fallback). An
  over-cap snapshot **degrades to HYBRID-01 pixel fallback**, not a bare error/OOM. Falsifiable SC: Wikipedia
  passes; a synthetic bomb is rejected without unbounded heap.
- [ ] **DOS-02** *(=SEC-v6.1-2)*: `dom_resnapshot` is rate-limited server-side (not only client-debounced) via
  a per-session limiter on the readLoop `dom.Resync` path (`websocket.go` ~L621). **The limiter MUST be
  NON-BLOCKING** — over-budget → SKIP/drop the `dom.Resync` and continue reading (debug-log), NEVER block/sleep
  the readLoop (which also serves `select_transport`/input/resize/webrtc-signaling; a blocking limiter would
  stall all control+input under flood = a self-inflicted DoS — red-team F7). SC: a resnapshot flood yields
  bounded `dom.Resync` invocations with input/control latency unaffected (extends `TestDOMDriftRecoveryBounded`).

### FIX — latent DOM-tier fixes (D6.0-3/4/5)
- [ ] **FIX-01** *(=D6.0-4)*: `cmd/ssbp/main.go` closes live sessions on exit (around `mgr.Shutdown()`) — no
  orphaned per-session browsers under `--isolation process`. SC: a process-count check after exit.
- [ ] **FIX-02** *(=D6.0-3)*: Client IME composition-forwarding (`compositionend`→`insert_text`) verified by a
  synthetic composition-event browser UAT in DOM mode (currently code-verified only).
- [ ] **FIX-03** *(=D6.0-5, plan-time DECISION)*: A TYPED decision (adopt / reject) on Service-Worker `/proxy`
  subresource interception vs. the current server-side `rewriteAssetURLs`. Now that INV-10 is IN scope, the SW
  option's control-plane-origin-surface concern can be adjudicated: adopt IF it measurably wins AND its scope
  is INV-10-cleared, else a pre-registered REJECT (as ASSET-05 was). Typed decision either way.

### INV — reconstruction security review & full invariant re-verification (delivers v6.0-deferred INV)
- [ ] **INV-10**: An INDEPENDENT milestone security review of the reconstruction attack surface — enumerated
  from `31-SUMMARY.md` P7 (CSS-exfil, auto-fetch beacons, handler attrs, `javascript:`/`data:` URLs,
  `<meta refresh>`, `<form action>`, SVG active content, mXSS, `/proxy` egress) **PLUS the Phase-39 hybrid
  detector's injected probes as new injected surface** (can a hostile page evade the detector — hide a canvas
  to force-stay-DOM — or weaponize it — force-flap DOM↔pixel, subvert the shadow probe? — red-team F9) →
  each vector tested against the live reconstruction → MITIGATED (DOM sanitization at the producer and/or a CSP
  on the reconstruction iframe and/or `/proxy`-origin allow-listing). Mitigations FAIL-SAFE (unavailable/errors
  → refuse DOM, fall back to pixel). Findings route UP by severity; NO unmitigated HIGH/CRITICAL survives to
  merge; MEDIUM/low tracked with a typed disposition; GO/HYBRID fidelity not regressed by a mitigation; UI-02
  preserved + RE-PROVEN.
- [ ] **INV-09**: The FULL v1–v6 safety-invariant suite is re-verified with the DOM tier PRESENT + reachable —
  single-writer WS (`-race`), SSRF (incl. `/proxy` + per-hop redirect), download quarantine, session isolation
  + cross-session leak, UI-01/UI-02, persistence, clipboard, ADDITIVE-ONLY pixel byte-identity (INV-11) — plus
  the six-trigger leak matrix INCLUDING every DOM-tier goroutine (rrweb injection, `bindingCalled` pump,
  resnapshot ticker, the Phase-39 hybrid detector, the Phase-40 limiter) — counts return to baseline across all
  six teardown triggers incl. crash; green on BOTH build legs; SPEC §20 no regression. This is the **verify
  GATE** that must pass GREEN before the Phase-43 merge (red-team F4 — decoupled from the graduation so a late
  leak does not block the milestone close with no seam).

### MERGE — graduation to `main`
- [ ] **MERGE-01**: The hardened DOM tier is MERGED into `main` (co-driver-gated) as an opt-in coexisting
  transport, gated on INV-09 GREEN. Merge-readiness is PROVEN + the recipe is documented:
  - **Commit** the outstanding branch work (v6.1 close + v7.0) first; **resolve the 6 `.planning/*.md`
    content conflicts take-branch**; confirm the code merge auto-resolves clean (red-team F1).
  - **Reconcile the package-wide "throwaway/experimental" framing** to shipped status (red-team F5 — it is
    NOT a one-line header swap): the `internal/dom/dom.go` header ("EXPERIMENTAL, THROWAWAY ... exists ONLY to
    MEASURE ... not to ship. On a NO-GO decision the whole spike branch is dropped"); a TYPED decision on the
    measurement plumbing (`Stats`/`statsRegistry`/`RegisterStats`/`StatsFor`/`DriftCheck` + `perf/domgate`) —
    retain-as-shipped-diagnostics or remove; the per-symbol "throwaway" comments (`rewriteAssetURLs`) + the
    `websocket.go`/`config.go` "EXPERIMENTAL Phase-31" tags + the REL-01 "open measured question" framing.
  - **Fail-safe on `main`** (red-team F10): if an INV-10 mitigation is unavailable/errors at session start the
    session refuses DOM + falls back to pixel; the `--transport dom` flag help + `docs/ARCHITECTURE.md` state
    the newly-graduated status + known gaps (closed-shadow-DOM residual, hybrid fallback).
  - Pixel path default + byte-identical (INV-11) verified on a merge-preview of `main`; both legs build+pass;
    post-merge both legs green on `main` + pixel smoke (`TestTileBrowserPixelCorrectVsWSBinary`) PASS.

## Future Requirements (deferred)
- **Rich-media DOM fidelity** (canvas/WebGL/video transparently via DOM — the pixel-fallback boundary is the
  accepted answer); **per-subtree hybrid granularity**; **DOM as a default / auto-negotiated tier** (v7.0 keeps
  it opt-in); **cross-origin-iframe DOM capture**.
- **DLP / content-policy milestone** — the home for S30-1 (v5.0 clipboard copy-out pastejacking) + any
  content-policy hardening beyond the INV-10 reconstruction mitigations.

## Out of Scope (v7.0)
- Making DOM the DEFAULT transport — it graduates as **opt-in** only.
- Transparent rich-media (canvas/WebGL/video) via DOM — the pixel-fallback boundary is the shipped answer.
- S30-1 clipboard pastejacking (separate DLP milestone).
- Altering or regressing any pixel transport (ADDITIVE-ONLY holds through the merge; INV-11 re-verified on `main`).
- All prior POC out-of-scope items (auth/accounts, container/microVM isolation, audio, upload, crash recovery,
  clustering — SPEC §3/§4/§21/§22).

## Traceability

Each REQ maps to exactly one phase (continuing at 39):
- HYBRID-01, HYBRID-02, HYBRID-03 → Phase 39
- DOS-01, DOS-02, FIX-01, FIX-02, FIX-03 → Phase 40
- INV-10 → Phase 41
- INV-09 → Phase 42
- MERGE-01 → Phase 43

## Records

```yaml
decision:
  id: D-v7.0-graduation
  statement: >
    v7.0 closes the DOM-tier merge-gate (HYBRID pixel-fallback + coexistence, the reconstruction-surface
    security review + mitigations, the two v6.1 DoS bounds, the full v1-v6 invariant re-verify) and graduates
    the DOM tier to main as an OPT-IN (--transport dom) coexisting transport. ws-binary stays the default; the
    pixel path stays byte-identical (INV-11 re-verified on main). NOT making DOM the default; rich-media stays
    pixel-fallback; S30-1 stays a separate DLP milestone.
  basis: co-driver next-milestone decision 2026-07-11 (DOM merge-gate hardening, v7.0, merge-to-main); grounded in MILESTONE-AUDIT.md + 38-SECURITY-REVIEW.md merge-gate debt
  owner: architect
  status: locked
```

```yaml
decision:
  id: D-v7.0-fail-safe-fallback
  statement: >
    The DOM path fails safe: a serializer-blind/undetectable NO-GO subtree, or an INV-10 mitigation that is
    unavailable/errors at session start, forces pixel fallback (with a user-visible affordance) rather than a
    silently-incomplete mirror or an unsanitized reconstruction. Detection is conservative + hysteresis-guarded
    so a GO/HYBRID page (Wikipedia 3.6 MB) is NEVER falsely demoted.
  basis: red-team F3/F6/F10; internal/dom/dom.go DriftCheck (CDP DOMSnapshot node-count oracle); 31-SUMMARY declarative-closed-shadow-DOM gap
  owner: architect
  status: locked
```

```yaml
decision:
  id: D-v7.0-merge-ground-truth
  statement: >
    main = 590be32 (v6.0 POC close), diverged from the branch at 72ac7cb; main carries 3 .planning/* v6.0-close
    doc commits and NO code since the fork. Merging branch->main auto-resolves the CODE clean but yields 6
    .planning/*.md content conflicts (MILESTONE-AUDIT/MILESTONES/PROJECT/REQUIREMENTS/ROADMAP/STATE), resolved
    take-branch. NOT a fast-forward. Branch v6.1+v7.0 work must be committed first. (Corrects the false
    "main has not diverged since v5.0" premise.)
  basis: red-team F1, verified — git rev-parse main=590be32; merge-base=72ac7cb; git merge-tree main HEAD reports 6 .planning/*.md CONFLICTs, code clean
  owner: architect
  status: locked
```

```yaml
obligation:
  id: O-v7.0-inv09-before-merge
  statement: >
    INV-09 (full v1-v6 invariant re-verify + six-trigger leak matrix incl. every DOM-tier goroutine, both legs,
    SPEC §20) MUST pass GREEN (Phase 42) before the Phase-43 merge to main. The merge is decoupled from the
    verify gate so a late leak blocks only the merge, not the milestone close.
  owner: architect
  status: open
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-v7.0-roadmap-redteam
  kind: design_gate
  gates_subject: roadmap-v7.0
  evaluator: independent-roadmap-red-team (task subagent V70RoadmapRedTeam)
  verdict: approve-with-folds
  status: accepted
  method:
    - "independent adversarial pre-mortem of the phases 39-42 draft, code-grounded against dom.go/video_mode.go/websocket.go/session.go/proxy.go/main.go + git ground-truth"
    - "10 findings (6 MAJOR + 2 MINOR + 2 INFO) ALL folded into REQUIREMENTS + ROADMAP before co-driver approval"
    - "F1 (verified): main=590be32 not v5.0; merge yields 6 .planning/*.md conflicts, code clean; branch uncommitted -> MERGE-01 recipe + D-v7.0-merge-ground-truth"
    - "F2: mid-session swap must stop-then-set (single-slot SetStreamStop overwrite leaks the DOM producer) -> HYBRID-02"
    - "F3: attachShadow hook misses DECLARATIVE closed shadow DOM; use CDP DOMSnapshot node-count divergence + fail-safe -> HYBRID-01"
    - "F4: split over-stuffed Phase 42 into INV-09 verify-gate (42) + MERGE-01 graduation (43), 43 gated on 42 green"
    - "F5: throwaway framing is package-wide (header+Stats+statsRegistry+DriftCheck+rewriteAssetURLs+EXPERIMENTAL tags+perf/domgate) -> MERGE-01 enumerated reconciliation + typed plumbing decision"
    - "F6: DOS-01 concrete cap >= Wikipedia 3.6 MB + margin (~8 MB); over-cap -> pixel fallback not error -> DOS-01"
    - "F7: DOS-02 limiter NON-BLOCKING (readLoop drop-not-sleep) -> DOS-02"
    - "F8: extract signal-agnostic hysteresis core; boolean content signal + own dwell; nav-only revert (NO-GO sticky) -> HYBRID-03"
    - "F9: INV-10 enumeration adds the Phase-39 detector's injected probes; keep 41-after-39 -> INV-10"
    - "F10: opt-in flag IS the guard (no extra flag); require DOM fail-safe on mitigation failure + document maturity -> MERGE-01"
  evidence_refs:
    - agent://V70RoadmapRedTeam
    - local://v7.0-milestone-draft.md
```
