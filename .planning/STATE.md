---
gsd_state_version: 1.0
status: active
stopped_at: "CHECKPOINT 2026-07-10 — v6.0 PHASE 31 COMPLETE (DOM feasibility gate). Verdict HYBRID-ONLY, verified + committed. Gate record on main (1a510f6); throwaway spike CODE on branch anvil/phase-31-dom-transport-feasibility-gate (kept, NOT merged — ADDITIVE-ONLY). rrweb 2.1.0 slice live-mirrored Wikipedia + fixtures; pre-registered rubric scored; both build legs green; pixel no-regression pass; REL-02 fork → REL-01-sufficient. AT THE GATE PAUSE (co-driver-gated): proceed with contingent Phases 32 (productionize GO/HYBRID classes) + 33 (pixel-fallback for canvas/video/storm/heavy-framework)?"
last_updated: "2026-07-10T04:10:00.000Z"
last_activity: "2026-07-10 - Phase 31 DOM feasibility gate COMPLETE: HYBRID-ONLY (measured, verified). At the co-driver gate pause on whether to run contingent Phases 32-33."
progress:
  total_phases: 3
  completed_phases: 1
  total_plans: 0
  completed_plans: 0
  percent: 0
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-09)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's code,
storage, and downloads stay entirely inside server-side Chromium — the local endpoint only sees rendered
pixels and sends input. **(v6.0 POC explores an ALTERNATIVE local surface — a reconstructed inert DOM
instead of pixels — additive + experimental; it does NOT replace the pixel path.)**
**Current focus:** **v6.0 Semantic DOM Transport (Feasibility POC)** — can a JS-heavy, interactive SPA be
transparently reconstructed on the thin client by serializing the server-rendered DOM + streaming
mutations (rrweb-anchored), instead of pushing pixels? Kicking off; research-first.

## Current Position

Milestone: **v6.0 Semantic DOM Transport (Feasibility POC)** — **Phase 31 (feasibility gate) COMPLETE; at
the co-driver gate pause.**
Status: **Gate resolved `HYBRID-ONLY`** (measured + architect-verified). A throwaway, branch-isolated
end-to-end DOM slice (rrweb 2.1.0) live-mirrored a real Wikipedia page + a fixture corpus; scored against
the pre-registered rubric (`31-RUBRIC.md`); pixel path proven unregressed; the REL-02 fork resolved →
REL-01-sufficient. Gate record on `main` (`1a510f6`); spike CODE kept on
`anvil/phase-31-dom-transport-feasibility-gate` (NOT merged — ADDITIVE-ONLY). Artifacts:
`phases/31-dom-transport-feasibility-gate/` (31-DECISION.md typed `D-31-gate` + SUMMARY + VERIFICATION +
results incl. `mirror-wikipedia.png`).
Last activity: 2026-07-10 — Phase 31 gate = HYBRID-ONLY; verified; paused for the co-driver decision.

## ▶ Next Up — co-driver gate decision (HYBRID-ONLY)

Per the decision→phase table (both run on a non-NO-GO outcome), pending co-driver go-ahead:
1. **Phase 32 — productionize the DOM tier for the GO/HYBRID classes** (static-doc / dashboard / low-motion
   forms / article / infinite-scroll): watertight INPUT-02 suppression, hardened `/proxy` (cookie-bearing
   browser-mediated fetch), client-side IME composition capture, initial-snapshot weight reduction
   (slimDOM/captureAssets). REL-01 only (REL-02 not needed per the gate).
2. **Phase 33 — pixel-fallback + coexistence + invariant re-verification**: a NEW DOM content-type detector
   routes NO-GO subtrees (canvas/WebGL, video, mutation-storm, heavy-framework churn) to the shipped
   tile/VP8 path; `caps`-negotiated coexistence with `ws-binary` default unchanged; full v1–v5 invariant
   re-verification (both legs, `-race`, six-trigger leak matrix, SSRF incl. `/proxy`, SPEC §20); the
   enumerated reconstruction attack surface (INV-10) into the milestone security review.

**Gate headline:** GO = static-doc/dashboard/forms (dashboard **0.06× tile bandwidth**, crisp selectable
text); HYBRID = articles (3.6 MB initial snapshot) / infinite-scroll (1.86× tile); NO-GO→pixel-fallback =
heavy-framework (5.5×), mutation-storm (63% CPU), canvas/WebGL + video (structural walls).

**Locked v6.0 constraints (apply to the whole milestone):**
- **ADDITIVE-ONLY.** The pixel path (ws-binary / tile / WebRTC) stays the default main line — no removal, no
  regression, no default-switch until the DOM approach is proven (co-driver directive, 2026-07-09).
- **Fidelity-first, isolation-hardening deferred.** The reconstruction attack surface is enumerated, not
  closed, in this milestone.
- **Feasibility gate before full build.** The milestone may honestly conclude GO / NO-GO / HYBRID-ONLY.

## Shipped Milestones
- **v1.0 POC** — SHIPPED 2026-07-05 (phases 1–7).
- **v2.0 Streaming Performance & WebRTC** — SHIPPED 2026-07-06 (phases 8–14).
- **v3.0 Session Persistence via Isolated Contexts** — SHIPPED 2026-07-07 (phases 15–20).
- **v4.0 Adaptive Tile Streaming (KasmVNC-inspired)** — SHIPPED 2026-07-08 (phases 21–26). 1 accepted v4.1
  debt (O26-B). See `MILESTONE-AUDIT.md`.
- **v5.0 Transparent Clipboard Sync** — SHIPPED 2026-07-09 (phases 27–30), COMMITTED `2d4138f`. 1 accepted
  residual (S30-1 pastejacking → future DLP milestone). See `MILESTONE-AUDIT.md`.

## Tracked debts / carry-forward (non-blocking)
- **O26-B (v4.1 tracked debt).** Worst-case full-frame tile envelope Payload breaches the 1 MiB
  `SetReadLimit` at ≥2560×1440; shipping browser sets no read limit → no desync. Fix v4.1: chunked manifest.
  Details: `26-SECURITY-REVIEW.md`, `MILESTONE-AUDIT.md`.
- **S30-1 pastejacking residual (v5.0, accepted → future DLP milestone).** A malicious isolated page can put
  text on the local clipboard on copy. Native-equivalent, text/plain-only, CLIP-02-capped, logged. Mitigation
  home: the deferred DLP/content-policy milestone.
- **anvil-cc derivation residual (co-driver directive: don't reconcile).** The anvil-cc STATE derivation is
  scoped/skewed for this project (excludes archived v1.0; reads stale ROADMAP phase markers) — e.g. it still
  reports v5.0 `verifying` though v5.0 is CLOSED + committed. Trust the authored artifacts (STATE/PROJECT/
  MILESTONE-AUDIT) over the derived command. Resolvable by an anvil-cc derivation fix (harness).
- **Carried SPEC §22 debt:** SSRF rebinding TOCTOU · WS Origin check · WebRTC ICE local-IP disclosure ·
  PLI-flood rate limiting · live Chromium-crash watcher · off-host/KMS key mgmt · real auth/accounts ·
  sessionStorage/IndexedDB persistence · shared-mode crash blast radius.

## Test / build conventions (so a fresh phase-runner doesn't rediscover)
- `go test -race -p 1 ./...` on BOTH the cgo and `CGO_ENABLED=0` legs (serialize `-p 1` — a busy machine OOMs
  with many parallel browser tests). `-race` needs cgo; the nocgo leg runs without it.
- Toolchain: Go 1.26, go-rod v0.116.2, cgo (cc/gcc/pkg-config), libwebp 1.5.0, libvpx 1.15.0,
  pion/webrtc/v4. Chromium at `/usr/bin/chromium` (v149, `--headless=new`). `requireChromium(t, cfg)`
  skip-guards browser tests. `xclip`/`xsel`/`Xvfb` present; `wl-copy` ABSENT.
- Servers bind EPHEMERAL loopback ports, NEVER `:8080` (occupied). Client on localhost = secure context. The
  tracked `ssbp` binary is always git-dirty (benign, never commit); `log/` + `rod-cli.yaml` + `rod/` are
  unrelated untracked files — never commit them.
- Transport/streaming seams (relevant to v6.0): the v2 Phase-9 `stream.Sink` interface + the v4 `caps`
  negotiation are where a new transport tier plugs in; `internal/server/websocket.go` (single-writer pump,
  `controlMessage`/`readLoop`/`writePump`), `internal/session` (`Session.Input`/`Send`), `internal/input`
  (CDP `proto.Input*`), `web/client.js` (`send()`, `ws.onmessage` switch, keydown forwarding), and the
  screencast producer (`internal/session`) that currently hands each JPEG frame to the active Sink.
  Injected-JS mechanism precedent: `Page.addScriptToEvaluateOnNewDocument` + go-rod `page.Expose` (used by the
  v5.0 clipboard copy hook — the same mechanism rrweb-record would use). Invariants in `docs/ARCHITECTURE.md`.
- **v6.0 rule: ADDITIVE-ONLY.** A DOM tier is added alongside the pixel Sinks; the pixel path stays default +
  unchanged until the feasibility gate proves the DOM approach.

## Session Continuity
Session 2026-07-09 (this run): ran anvil-new-milestone for v6.0. First committed the v5.0 ship (`2d4138f`,
62 files, excluding benign strays ssbp/log/rod-cli.yaml/rod/). Co-driver chose a **DOM-streaming feasibility
POC** (serialize the server-rendered DOM → inert semantic HTML/CSS → stream mutations → thin-client rebuild)
as an alternative to pixel streaming, to test whether heavy interactive SPAs can be reconstructed
transparently. Confirmed framing: rrweb-anchored; **ADDITIVE-ONLY** (co-driver interjection: do not remove/
regress the proven pixel path until the new approach works); **fidelity-first, isolation-hardening deferred**.
Grounded the landscape (rrweb serialize/rebuild/mutation-stream; RBI DOM-reconstruction vs pixel-pushing).
Updated PROJECT.md. NEXT: research-first → REQUIREMENTS → ROADMAP.
