---
author: architect
responsible: architect
emitted_at: 2026-07-10T17:00:00.000Z
phase: close
artifact_kind: milestone-audit
milestone: v6.0
status: locked
verdict: concluded_as_poc
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/PROJECT.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-DECISION.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-VERIFICATION.md
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-VERIFICATION.md
---

# Milestone Audit — GlassGate v6.0 Semantic DOM Transport (Feasibility POC)

**Verdict: CONCLUDED AS FEASIBILITY POC (early close — co-driver decision, 2026-07-10).** The milestone's
**core deliverable — the feasibility gate — is complete and answered the central question with
measurement.** Phase 31 produced a committed, pre-registered-rubric-scored **`HYBRID-ONLY`** verdict; Phase
32 productionized the DOM tier for the GO/HYBRID content classes. The co-driver elected to conclude v6.0
here rather than build the contingent Phase 33 (hybrid pixel-fallback + coexistence + full invariant
re-verification + milestone security review). **Phase 33 is deferred as explicit, accepted, tracked debt to
a future DOM-hardening milestone (D6.0-1 below), NOT silently dropped.** This is a legitimate honest
conclusion for a gate-first POC — the feasibility question is settled; the transport is built, branch-
isolated, and never merged to `main`. It is **not** a claim that the full v6.0 roadmap shipped.

This audit is grounded in a **re-read of the DOM subsystem code this session** (not the phase SUMMARYs):
`internal/dom/{dom,bootstrap}.go`, `internal/server/{routes,proxy,websocket}.go` — confirming the DOM tier
is present, additive, and `main`-untouched — plus a fresh compile of **both build legs** (cgo + `CGO_ENABLED=0`
`go build ./...`, both green) and a re-read of `31-DECISION.md` (GATE-03) and `32-VERIFICATION.md` (G-32-verify).

## Intent vs built system (refinement check)

**Intent (PROJECT/REQUIREMENTS):** a *feasibility POC* — can a JS-heavy, interactive SPA be transparently
reconstructed on the thin client by serializing the server-rendered DOM (rrweb-anchored) and streaming
mutations, instead of pushing pixels? Answer the question with measurement, gate-first, ADDITIVE-ONLY, and
honestly conclude GO / NO-GO / HYBRID-ONLY without stranding a half-built transport.

**Built + measured (re-read this session):**
- **The gate (GATE-01/01a/02/02a/03 — the keystone) is COMPLETE.** A minimal end-to-end vertical slice
  (rrweb-record injection → single-writer WS → sandboxed-iframe rebuild → `/proxy` asset route) was measured
  on the named public SPA corpus (baseline / dashboard / live Wikipedia / infinite-scroll / heavy-framework /
  mutation-storm / canvas / video / anti-instrumentation) against a **pre-registered, git-timestamped rubric**
  (`31-RUBRIC.md` committed *before* the results). Verdict `D-31-gate = HYBRID-ONLY`, matching the research
  expectation: **GO** for static-doc / dashboard / low-motion forms; **HYBRID** for real articles + infinite-
  scroll (works + crisp selectable text, heavy initial snapshot); **NO-GO → pixel-fallback** for heavy-
  framework churn / mutation-storm / canvas-WebGL / video (structural walls). Pixel path proven unregressed
  in-gate (GATE-01a). ✓
- **The REL-02 CRITICAL fork was resolved AT the gate** (`D-31-rel02-fork = REL-01-sufficient`): under a 60 s
  storm the ordered stream reached **steady state** (produced == delivered ≈ 60 ev/s, backlog slope ~0,
  `driftDrops = 0`, `addEventErrors = 0`) — rrweb coalesces mutations to ~one IncrementalSnapshot/frame, so
  the lossy cap-16 mailbox never overflows. The feared unbounded-queue desync did not materialize; no
  dedicated `Session.SendDOM()` channel was needed. ✓
- **Phase 32 productionized the GO/HYBRID classes** (`G-32-verify = pass_with_debt`): cookie-bearing,
  MIME/SSRF-bounded `/proxy` (ASSET-02); watertight capture-phase INPUT-02 suppression; client-side IME
  `compositionend`→`insert_text`; REL-01 content-hash snapshot dedup + CDP `DOMSnapshot` drift oracle; slimDOM.
  Live-hardened against the real `ssbp --transport dom` binary: **F-32-reconnect** (reload→blank) and
  **F-32-iframe-flood** (cross-origin ad-iframe recorder flood, 1206→1 snapshots) both FIXED and verified
  live (bbc.com holds 451 KB stable across reloads); the earlier **F-32-leak** report was correctly WITHDRAWN
  as a tooling-churn misdiagnosis (shared isolation = 1 Chromium, reaped on SIGTERM). ✓
- **ADDITIVE-ONLY held throughout.** The DOM tier is a new opt-in `--transport dom` / `caps.Dom` /
  `case "dom"` fork; every pixel path (`ws-binary` default, tile, WebRTC) is byte-for-byte unchanged;
  `TestTileBrowserPixelCorrectVsWSBinary` (real Chromium) PASS; both build legs green. The tier lives on
  `anvil/phase-31-dom-transport-feasibility-gate` and is **not merged to `main`**. ✓

**Refinement holds for the POC's actual contract:** the concrete work satisfies the abstract intent *of a
feasibility POC* — the transparent-SPA question is answered with committed measurement (HYBRID-ONLY), the
build was gated before commitment, nothing is stranded on `main`, and the pixel path is unregressed. The
refinement does **not** extend to the full transport (hybrid fallback + coexistence + re-verified invariants)
— that is the deferred scope, called out plainly below.

## Requirements disposition

| Group | REQs | Status |
|---|---|---|
| **GATE** (feasibility gate — keystone) | GATE-01, 01a, 02, 02a, 03 | **MET** (Phase 31; `D-31-gate` HYBRID-ONLY, `D-31-rel02-fork` REL-01-sufficient) |
| **DOM** (transport mechanism) | DOM-01..04 | **MET** (Phase 32; productionized for GO/HYBRID) |
| **ASSET** (subresource proxy) | ASSET-01, 02 | **MET** (Phase 32; cookie/MIME/SSRF-bounded `/proxy`) |
| **INPUT** (targeting + suppression) | INPUT-01, 02 | **MET** (Phase 31 minimal → Phase 32 watertight) |
| **REL** (ordered-stream reliability) | REL-01, 02 | **MET** (REL-01 built; REL-02 resolved not-needed at the gate) |
| **HYBRID** (pixel-fallback + coexistence) | HYBRID-01, 02 | **DEFERRED** → Phase 33 (D6.0-1) |
| **INV** (invariant re-verify + surface) | INV-09, 10 | **DEFERRED** → Phase 33 (D6.0-1) |

Keystone + GO/HYBRID-class transport requirements met; the contingent hardening/coexistence group (HYBRID +
INV) is the deferred scope.

## Invariant survival (status — honest)

The **pixel-path no-regression SUBSET was verified** (GATE-01a + Phase 32): `ws-binary` + `tile` pixel smoke
green, `TestTileBrowserPixelCorrectVsWSBinary` PASS, both build legs green, no SPEC §20 regression on the
pixel path. The **full v1–v5 invariant re-verification WITH the DOM tier present (INV-09)** — single-writer
under `-race` across the DOM producer, SSRF boundary including the new `/proxy` egress, the six-trigger
teardown matrix including the rrweb injection + `bindingCalled` pump goroutine — **was scheduled for Phase 33
and is NOT done.** It is deferred debt (D6.0-1), acceptable here **only because the DOM tier is opt-in and
never merged to `main`**: the shipped, default pixel product on `main` carries none of this surface.

## Security disposition (deferred as accepted debt)

Per the locked **FIDELITY-FIRST** directive (`D-v6.0-additive-fidelity-first`), the milestone security review
(INV-10) enumerates — but does not close — the DOM reconstruction attack surface, and was scheduled for
Phase 33. On this early close it is **deferred as accepted, tracked debt (D6.0-2)**. The surface is already
**enumerated** in `31-SUMMARY.md` and the INV-10 requirement: CSS-exfil, auto-fetch beacons, handler
attributes, `javascript:`/`data:` URLs, `<meta refresh>`, `<form action>`, SVG active content, mXSS, and the
`/proxy` egress. The one mandatory day-one isolation measure — the **sandboxed-iframe, no-`allow-scripts`
rebuild (UI-02: target JS never runs client-side)** — was built and holds (verified in Phase 31/32). No
independent milestone-close security audit was run; that audit + the sanitization/CSP/origin-allow-listing
hardening it would drive are the deferred DOM-hardening milestone's charter. Acceptable **only** under
branch-isolation: this surface exists on the feature branch, not on `main`.

## Deferred scope — accepted, tracked debt (carried forward)

- **D6.0-1 (Phase 33 — DOM hybrid fallback, coexistence & invariant re-verification).** The mandated-on-
  every-non-NO-GO contingent phase (`31-DECISION.md` decision→phase table) is unbuilt: (a) HYBRID-01 — the
  NEW DOM content-type detector routing canvas/WebGL, `<video>`/DRM, cross-origin iframes, closed shadow DOM
  to an automatic pixel-fallback (reusing ONLY the v4.0 `videoModeController` hysteresis, NOT its motion
  signal — MAJOR-5); (b) HYBRID-02 — `caps`-negotiated coexistence with `ws-binary` staying the default; (c)
  INV-09 — full v1–v5 invariant re-verification with the DOM tier present. **Prerequisite before any merge of
  the DOM tier to `main`.** Also folds D32-1 (intrinsically heavy HYBRID article initial-snapshot — the real
  mitigation is coexistence, not a snapshot trick; measured CSS lever only ~6%, rejected).
- **D6.0-2 (DOM tier milestone security review — INV-10).** The enumerated reconstruction attack surface +
  sanitization/CSP/`/proxy`-origin-allow-listing hardening; the deferred fidelity-first close. Companion to
  the v5.0 S30-1 DLP-milestone deferral.
- **D6.0-3 (D32-2, qa/UAT).** Client `compositionend`→`insert_text` IME forwarding is code + `node --check`
  verified; a synthetic-composition-event browser UAT would close the automated gap.
- **D6.0-4 (D32-4, robustness).** `cmd/ssbp/main.go` closes only the sweeper (`mgr.Shutdown()`), not live
  sessions, on exit → orphans per-session browsers under the non-default `--isolation process` (benign under
  the default `shared`). One-line fix, latent.
- **D6.0-5 (D32-5, design option).** Service-Worker subresource interception → `/proxy` as a candidate
  replacement for server-side `rewriteAssetURLs` (uniform dynamic-asset coverage, no hot-path URL walk); fold
  into the Phase-33/hardening asset pass. Does NOT solve JS-churn fidelity.
- **Prior debt unchanged** — O26-B (v4.1 chunked-manifest), S30-1 (v5.0 pastejacking → DLP milestone), and
  the v1–v5 SPEC §22 carry-forward. No new regression to any of them (DOM tier is additive + branch-only).

## Measurability (anvil-cc sidecar)

- `state json` reports v6.0 `verifying` at `percent:100` over a **skewed derivation** (the known,
  co-driver-accepted anvil-cc derivation residual — it reads stale ROADMAP markers + a project-scoped phase
  set). Trust these authored artifacts + git over the derived command (STATE.md tracked debt).
- Typed records backing this close: `D-31-gate` (HYBRID-ONLY) + `D-31-rel02-fork` (REL-01-sufficient) locked
  in `31-DECISION.md`; `G-31-*` gate + `G-32-verify` (pass_with_debt) in the phase VERIFICATIONs; the folded
  `G-v6.0-roadmap-redteam` in REQUIREMENTS.md. The deferred scope is captured as D6.0-1..5 above.
- KB coverage remains architect-seat-only for this single-agent harness run (an honest team-that-learns gap,
  same as v4.0/v5.0).

## Conclusion

**v6.0 is concluded as a feasibility POC.** Its central question — *can heavy interactive SPAs be
reconstructed transparently by streaming the server-rendered DOM instead of pixels?* — is **answered with
committed, pre-registered-rubric-scored measurement: HYBRID-ONLY.** DOM transport is a real, measured win for
low-motion document / text / dashboard / form content (crisp selectable text, find-in-page, tiny steady-state
bandwidth, correct sub-300 ms interaction incl. CJK/IME), works-but-heavy for articles / infinite-scroll, and
hits structural walls at canvas/WebGL/video/heavy-churn that mandate pixel-fallback. The transport is built,
productionized for the GO/HYBRID classes, branch-isolated, and never merged to `main` — the shipped pixel
product is fully intact and unregressed. The contingent hardening phase (Phase 33: hybrid fallback +
coexistence + full invariant re-verification + the milestone security review) is **deferred as explicit,
accepted, tracked debt (D6.0-1/D6.0-2), the prerequisite gate before the DOM tier could ever merge to `main`.**
This is an honest early close of a gate-first POC, not a claim that the full v6.0 transport shipped.
