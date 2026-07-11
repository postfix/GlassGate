---
author: architect
responsible: architect
emitted_at: 2026-07-11T06:30:00.000Z
phase: close
artifact_kind: milestone-audit
milestone: v7.0
status: locked
verdict: complete_merge_ready
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/PROJECT.md
  - .planning/phases/39-hybrid-fallback-coexistence/39-VERIFICATION.md
  - .planning/phases/40-dos-hardening-latent-fixes/40-VERIFICATION.md
  - .planning/phases/41-reconstruction-security-review/41-SECURITY-REVIEW.md
  - .planning/phases/41-reconstruction-security-review/41-VERIFICATION.md
  - .planning/phases/42-full-invariant-reverification/42-VERIFICATION.md
  - .planning/phases/43-merge-graduation/43-VERIFICATION.md
  - .planning/phases/43-merge-graduation/43-MERGE-RECIPE.md
---

# Milestone Audit — GlassGate v7.0 DOM-Tier Merge-Gate Hardening

**Verdict: COMPLETE — MERGE-READY (co-driver merge pending).** All five v7.0 phases (39–43) are built and
**independently qa-verified** (`G-39/40/41/42/43-verify` all pass); the keystone invariant gate **INV-09 is
GREEN** (`G-42-verify`, discharges `O-v7.0-inv09-before-merge`). The milestone's intent — close every
prerequisite that gates merging the branch-experimental DOM transport tier into `main`, so it graduates to a
first-class **opt-in** (`--transport dom`) main-line coexisting transport — is refined and satisfied. The one
remaining act is the **co-driver-gated `git merge` itself** (the standing "co-driver drives commits/merges"
convention); its recipe is authored + git-reconfirmed read-only (`43-MERGE-RECIPE.md`). This is an honest
completion of the merge-gate hardening: the tier is proven safe + ready to graduate, and the button-press is
the human's.

This audit is grounded in an **independent re-read + git blast-radius check this session** (not the phase
SUMMARYs): `git diff --stat` = **30 tracked files +2547/-662** with **ZERO pixel-transport production files**
in the diff (no `internal/{stream,tile,codec,webrtc,vp8}`; `internal/session/session.go` — the `FrameEnvelope`
owner — and `internal/server/video_mode.go` both UNCHANGED); the only pixel-adjacent edits tree-wide are the
two sanctioned safety fixes (`cmd/ssbp/main.go` FIX-01 `CloseAll`, `internal/browser/hijack.go` F-39
nil-guard). The new DOM-tier components exist on disk (`internal/dom/detect.go`, `internal/server/
hybrid_fallback.go`, `internal/server/dom_resnapshot_limiter.go`, the DOM CSP in `web/browser.html`, producer
sanitization in `internal/dom/dom.go`). The five phase `*-VERIFICATION.md` gate records (each an independent
fresh-context re-run of the FULL suite on BOTH build legs) + `41-SECURITY-REVIEW.md` + the read-only merge
reconfirmation back every claim below.

## Intent vs built system (refinement check)

**Intent (PROJECT/REQUIREMENTS/ROADMAP):** v6.0 concluded the DOM approach HYBRID-ONLY and v6.1 made the
branch tier *usable*, but both stayed branch-only because the merge-gate was never closed — no pixel-fallback
for NO-GO content, no reconstruction-attack-surface security review, two open MEDIUM DoS levers, and the full
invariant suite never re-verified with the DOM tier present. v7.0's intent is to close all of that and let the
tier reach `main` as an **opt-in** transport (ws-binary stays the default; pixel path byte-identical).

**Built system (refinement holds):**
- **Hybrid pixel-fallback + coexistence (HYBRID-01/02/03 → Phase 39).** A server-side NO-GO detector
  (`detect.go`: CDP `DOMSnapshot` node-count divergence — which *pierces* declarative + imperative closed
  shadow DOM, the red-team-F3 win, divergence 200 vs GO 0 — plus an element scan for canvas/WebGL/`<video>`/
  viewport-dominant cross-origin iframe) drives a signal-agnostic boolean `contentGate` hysteresis into an
  F2-safe mid-session DOM→pixel swap (stop-outgoing-first + composed teardown, no producer leak, no
  reconnect). Fail-safe, no false-positive demotion (0/0 on the corpus), hand-off ~2 s.
- **DoS bounds + latent fixes (DOS-01/02, FIX-01/02/03 → Phase 40).** An 8 MiB decompression cap on both
  tiers (over-cap → the Phase-39 pixel fallback; Wikipedia 3.6 MB passes, a 64 MiB bomb aborts); a
  per-connection NON-BLOCKING token-bucket on `dom_resnapshot` (drop-not-sleep, readLoop never wedges);
  `Manager.CloseAll` on exit (no orphaned Chromium); a real IME composition UAT; a typed REJECT of the
  Service-Worker `/proxy` option.
- **Reconstruction attack-surface security review + mitigations (INV-10 → Phase 41).** An independent 19-row
  enumeration; **two HIGH exfil vectors found and MITIGATED** (CSS-exfil; `<object data>` beacon) via a
  load-bearing DOM-only CSP + producer sanitization, proven NON-VACUOUS (clientHits 1→0, with an independent
  clean-room proof that sandbox-alone does NOT block passive beacons — the CSP is load-bearing). Fail-safe,
  UI-02 re-proven, GO/HYBRID fidelity intact.
- **Full invariant re-verification (INV-09 → Phase 42).** The full v1–v6 suite re-verified with the DOM tier
  present, both legs (0 FAIL/0 SKIP); the six-trigger leak matrix clean incl. every DOM-tier goroutine; SPEC
  §20 no regression; default stays ws-binary.
- **Graduation (MERGE-01 → Phase 43).** The package's "throwaway/experimental" self-documentation reconciled
  to shipped-opt-in (`D-43-plumbing-retain` — DriftCheck is now production; measurement plumbing retained);
  `docs/ARCHITECTURE.md` + the flag help state the graduated status + known gaps + fail-safe; the merge recipe
  is git-reconfirmed (6 `.planning/*.md` take-branch conflicts + code clean + not-ff).

## Requirements disposition (11/11 MET + independently qa-verified)

| REQ | Phase | Gate | Disposition |
|---|---|---|---|
| HYBRID-01 (NO-GO detector) | 39 | G-39-verify | MET |
| HYBRID-02 (mid-session swap + coexistence) | 39 | G-39-verify | MET (F2-safe) |
| HYBRID-03 (hysteresis) | 39 | G-39-verify | MET |
| DOS-01 (decompression cap) | 40 | G-40-verify | MET (8 MiB; over-cap→pixel) |
| DOS-02 (resnapshot rate-limit) | 40 | G-40-verify | MET (non-blocking) |
| FIX-01 (main.go session-close) | 40 | G-40-verify | MET |
| FIX-02 (IME UAT) | 40 | G-40-verify | MET |
| FIX-03 (SW `/proxy` decision) | 40 | G-40-verify | MET (typed REJECT) |
| INV-10 (reconstruction review + mitigations) | 41 | G-41-verify | MET (2 HIGH mitigated, 0 unmitigated HIGH/CRITICAL) |
| INV-09 (full invariant re-verify) | 42 | G-42-verify | MET (GREEN, both legs) |
| MERGE-01 (graduate to main) | 43 | G-43-verify | MERGE-READY (recipe reconfirmed; co-driver executes the merge) |

## Invariant survival (honest)

INV-11 (ADDITIVE-ONLY) held **milestone-wide**: the `git diff` contains no pixel-transport production file and
no change to `session.go` (FrameEnvelope) or `video_mode.go`; the pixel smoke `TestTileBrowserPixelCorrectVsWSBinary`
PASSES on both legs at every phase. The **two sanctioned pixel-adjacent edits** are safety fixes, not
behavior changes: `hijack.go` (F-39, a nil guard — only the previously-panicking nil path changes) and
`main.go` (FIX-01, graceful session-close on exit). Both were smoke-re-verified. INV-09's full v1–v6 suite
(single-writer `-race`, SSRF incl. `/proxy`+per-hop, quarantine, isolation+cross-session, UI-01/UI-02,
persistence, clipboard) is green with the DOM tier present.

## Security disposition (INV-10 = the deferred merge-gate review, now DONE)

`41-SECURITY-REVIEW.md` (independent, `G-41-review` + `G-41-verify` both pass): **no unmitigated HIGH/CRITICAL.**
The two HIGH passive-exfil vectors (CSS-exfil, `<object data>` beacon) are mitigated by an always-on DOM-only
CSP + producer sanitization (defense-in-depth), fail-safe to pixel. The v6.1 merge-gate MEDIUMs SEC-v6.1-1/2
are **CLOSED** by DOS-01/02. Accepted low/info residuals: `/proxy` DNS-rebind TOCTOU (carried §22 debt,
unchanged); detector element-scan evasion (F-41-6, fidelity-only — a blank canvas, NOT an exfil/isolation
bypass; UI-02 + CSP hold regardless); obfuscated-scheme producer short-circuit (no impact — the no-`allow-scripts`
sandbox is authoritative); CSP `unsafe-inline` on the trusted GlassGate top-doc only.

## Process integrity (how v7.0 was built)

Kicked off via `anvil-new-milestone` (requirements + roadmap authored in-band), gated by an **independent
roadmap red-team** (`G-v7.0-roadmap-redteam` = approve-with-folds, 10 findings ALL folded — incl. the
**verified F1** correction of a false merge-cleanliness premise and the **F4** split of the verify gate from
the merge). Then driven by `anvil-autonomous`: each phase in a fresh-context build span → an **independent
fresh-context qa gate** that re-ran the FULL suite on BOTH legs and adversarially re-derived the verdict from
code. The spine did real work — it independently confirmed the CSP is load-bearing via a clean-room
experiment (not the builder's self-report), confirmed the F2 teardown-order + the decompression-bomb abort +
the non-blocking limiter are non-vacuous, and re-derived INV-09 from a full both-legs re-run + a six-trigger
leak matrix. Gaps/findings routed UP to the architect (F-39 routed from Phase 39 → adjudicated + fixed in
Phase 41; the SW option adjudicated as a typed REJECT). No design forks or blockers required a co-driver
pause during execution. One operational event: the Phase-39 build span hit the ~65-min subagent cap right
after writing its SUMMARY — the work + artifacts were complete and the independent gate confirmed the suite
actually passes.

## Deferred scope / accepted tracked debt (carried forward)

- **v7.0 non-blocking residuals (comment/doc/test-coverage only — none affects behavior):**
  `F-QA-41-1` (commit a CSP-off regression-lock to pin the load-bearing property — currently structurally +
  empirically proven); `F-QA-42-1` (add a DOM-named six-trigger reap test — reaping holds structurally +
  empirically); `F-QA-43-1` (`internal/dom/dom.go:271` runtime log string still reads "(EXPERIMENTAL spike)");
  `F-QA-43-2` (stale throwaway-framing comments the F5 sweep missed — notably `web/vendor/rrweb/PROVENANCE.md`
  "bundles never reach main", now contradicted by the graduation — trivial co-driver cleanup at merge). Plus
  the pre-existing gofmt drift on two v7.0-UNCHANGED test files (`dialogs_test.go`, `clipboard_norm_test.go`).
- **DOM-tier fidelity residuals (decision-backed, accepted):** closed-shadow subtree < 40 nodes below the
  detection divergence margin (bounded; fail-safe posture holds; D-39); peripheral cross-origin iframe not a
  NO-GO (D-39-cross-origin-viewport-frac, avoids false-positive demotion); one-way DOM→pixel swap per
  connection (D-39-one-way-swap; pixel→DOM re-evaluated on navigation).
- **Carried §22 / prior debt (unchanged):** `/proxy` DNS-rebind TOCTOU, WS Origin check, WebRTC ICE local-IP,
  PLI-flood rate-limit, off-host/KMS key mgmt, real auth/accounts, sessionStorage/IndexedDB persistence,
  shared-mode crash blast radius, O26-B (v4.1 tile chunked-manifest), S30-1 (v5.0 pastejacking → DLP milestone).

## The remaining co-driver act (MERGE-01 button-press)

Per `43-MERGE-RECIPE.md` (git-reconfirmed read-only, NOT executed): (1) commit the branch work (v6.1 close +
all v7.0; strays `ssbp`/`domgate`/`log/`/`rod-cli.yaml`/`rod/`/`.smtc-cache/` excluded); (2) merge branch →
`main` resolving the **6 `.planning/*.md` conflicts take-branch** (MILESTONE-AUDIT/MILESTONES/PROJECT/
REQUIREMENTS/ROADMAP/STATE) — the CODE auto-resolves clean (`main`=590be32 has no code since the `72ac7cb`
fork; not a fast-forward; `docs/BACKLOG.md` is one-sided → no 7th conflict); (3) post-merge: both legs +
pixel smoke green on `main`.

## Conclusion

v7.0 refines and satisfies the milestone intent: the DOM transport tier is hardened to merge-quality —
transparent pixel-fallback for NO-GO content, bounded DoS surface, an independent reconstruction security
review with the two HIGH exfil vectors mitigated, and the full v1–v6 invariant suite re-verified with the tier
present — and reconciled to shipped-opt-in status with a reconfirmed merge recipe. ws-binary stays the
default; the pixel path is byte-identical. **COMPLETE — MERGE-READY;** the `git merge` to `main` is the
co-driver's remaining, gated act.
