---
gsd_state_version: 1.0
status: milestone_closed
stopped_at: "CHECKPOINT 2026-07-08 — v4.0 Adaptive Tile Streaming (KasmVNC-inspired) SHIPPED (build + close COMPLETE). All 26 phases done. Phase 26 independent QA pass_with_debt. Close done: security review = tech_debt (no HIGH/CRITICAL; isolation invariant + UI-01 hold under the tile default; 26-SECURITY-REVIEW.md); docs/ARCHITECTURE.md + docs/benches.md refreshed + .planning/codebase/MAP.md created + self-audit clean; MILESTONE-AUDIT.md verdict COMPLETE (17/17 reqs); MILESTONES.md ledger updated (v4.0 SHIPPED). measure debt=0. One accepted v4.1 tracked debt: O26-B (full-frame tile envelope > 1 MiB SetReadLimit contract at >=2560x1440; browser has no read limit → no desync; fix = chunked manifest). NOT committed (co-driver drives commits). Remaining: co-driver commit of the uncommitted Phase-25 + Phase-26 working tree; optional milestone-close hygiene (anvil-cc schema+witness migration — do NOT state reconcile; gofmt sweep; O26-B impact-wording correction); next milestone not yet started."
last_updated: "2026-07-08T16:45:00.000Z"
last_activity: "2026-07-08 - Autonomous run: drove Phase 26 (discuss→plan→execute→verify, QA pass_with_debt) then the v4.0 milestone close (security review tech_debt + docs/map refresh + MILESTONE-AUDIT COMPLETE + ledger). v4.0 SHIPPED. Uncommitted."
progress:
  total_phases: 26
  completed_phases: 26
  total_plans: 26
  completed_plans: 26
  percent: 100
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-07)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's code, storage, and downloads stay entirely inside server-side Chromium — the local endpoint only sees rendered pixels and sends input.
**Current focus:** **v4.0 Adaptive Tile Streaming (KasmVNC-inspired) — SHIPPED 2026-07-08** (tile is the shipped default transport for document content; adaptive WebRTC hand-off on detected video; WS transports as the escape hatch). No next milestone started.

## Current Position

Milestone: **v4.0 Adaptive Tile Streaming (KasmVNC-inspired) — SHIPPED (build + close COMPLETE, 26/26 phases).** v1.0, v2.0, v3.0 also SHIPPED.
Status: **v4.0 CLOSED.** Phase 26 independently QA-verified (pass_with_debt); security review tech_debt (no HIGH/CRITICAL; core isolation invariant + UI-01 hold under the tile default); docs + `.planning/codebase/MAP.md` refreshed; MILESTONE-AUDIT verdict COMPLETE (17/17 requirements); MILESTONES.md updated. Full `-race` suite green (18 pkgs, no races), both build legs, cgo-free tile stream. One accepted v4.1 tracked debt (O26-B). **Uncommitted — the co-driver drives all commits.**
Last activity: 2026-07-08 — autonomous run drove Phase 26 + the v4.0 close; v4.0 shipped.

## ▶ Next Up (fresh context — see RESUME.md for the full handoff)

**v4.0 is shipped and closed.** No milestone is in progress. Remaining is co-driver-driven bookkeeping + optional cleanup:
1. **Co-driver commit** of the uncommitted working tree — Phase 25 (harness+baseline, tile-as-default config flip + transport-pin test adjustments) AND Phase 26 (A–E test files + `web/client.js` telemetry) + the close artifacts (this STATE, RESUME, MILESTONE-AUDIT, MILESTONES, docs, .planning/codebase, 26-* phase files).
2. **Optional milestone-close hygiene** (non-blocking): the anvil-cc schema + witness migration (item 4 below — do NOT `state reconcile`); the gofmt-version sweep (item 3); correcting O26-B's overstated impact wording + the `websocket.go:71-74`/`envelope.go:53-54` doc imprecision.
3. **v4.1 (when scoped):** O26-B chunked-manifest full-frame bound + the S-1 render-area cap; dynamic per-region quality + downscale lever (deferred per red-team M3).
4. **New milestone:** run `anvil-new-milestone` when the next milestone's intent is defined.

**Tracked items / accepted debt (post-ship):**
1. ✅ DONE — O24-1 (client video_mode regression test) — closed by Phase-26 deliverable E.
2. **O26-B (v4.1 tracked debt, co-driver accepted).** Worst-case full-frame tile envelope Payload breaches
   the 1 MiB `SetReadLimit` contract at ≥2560×1440 (1114 KiB) / 3840×2160 (2506 KiB); fits ≤1080p (632 KiB).
   Non-blocking: the shipping browser sets no read limit → no desync; binds only the Go test-client/spec
   contract (a wire-budget/INV-05-contract gap + memory cost). Fix v4.1: chunked manifest (preferred) / raise
   the tile read limit / cap-downscale the tile-mode viewport (S-1 shares this cap). Also correct the finding's
   overstated impact wording. Details: `26-SECURITY-REVIEW.md`, `26-01-SUMMARY.md`, `MILESTONE-AUDIT.md`.
3. ✅ DONE — gofmt-version sweep applied (`gofmt -w` on the 10 drifted untouched files; 0 residual drift; both build legs green).
4. **anvil-cc schema drift — ✅ MIGRATED (2026-07-08).** The 08–25 SUMMARYs gained `subsystem`/`tags`/`completed`
   (faithful per-phase values + dates from the ROADMAP), the 12–22/26 VERIFICATIONs gained a `verdict:` key
   (backfilled from the recorded verdict; 21→pass_with_debt, 26→pass_with_debt), the 26-VERIFICATION
   `gate_result` was fixed to the §5 schema (`debt:` → `pass_with_debt_details`), and footers were added.
   **integrity 57→4; `ledger validate` 0 fails; `anvil-continue` no longer fail-closes (exit 0, warnings).**
   RESIDUAL (4 high `state-divergence` WARNINGS, non-blocking): the anvil-cc derivation is scoped/skewed for
   this project — derived `total_phases=19` (excludes v1.0's 1–7 as archived), `total_plans=33` (actual
   plan-file count), `completed_phases=8` (stale ROADMAP markers + absent typed close-gate records). STATE
   keeps the project's honest whole-project convention (26/26); it is NOT reconciled to the skewed derived
   numbers (co-driver directive) and no close-gate witnesses were fabricated. This residual is an anvil-cc
   derivation/witness-convention mismatch, not a STATE error — resolvable only by an anvil-cc derivation fix
   (harness, out of scope). Phase-26 artifacts + all migrated envelopes conform to the current schema.

## v4.0 Decomposition Summary (2026-07-07)

New coexisting **adaptive tile transport** (KasmVNC-inspired dirty-tile encoding) plugged into the
`session.FrameSink` seam. Durable wins reframed (red-team M2) to **clarity + no-freeze**; bandwidth
is conditional (CDP already repaint-gates; the win is on partial-repaint frames). Pure-Go → both
build legs. 6 phases: 21 measurement gate → 22 tile Sink core → 23 wire format + client compositor
+ negotiation → 24 video-mode switch → 25 measured comparison + default decision → 26 invariant
re-verification + leak audit. Red-team folds: CAP-01 near-lossless capture (B1), MEAS-02 encode-CPU
gate (B2), WIRE-05 bounded-staleness refresh (B3), per-attach baseline + keyframeForcer (M1),
value-prop reframe (M2), dynamic-quality deferred to v4.1 (M3), WebRTC-cap-aware fallback (M4),
numeric gates (M5), decoded-image tile encoder (M6). See `REQUIREMENTS.md`, `ROADMAP.md`
(gate_result G-v4.0-roadmap-redteam), `MILESTONE-AUDIT.md` (v4.0 close).

## Shipped Milestones
- **v1.0 POC** — SHIPPED 2026-07-05 (phases 1–7).
- **v2.0 Streaming Performance & WebRTC** — SHIPPED 2026-07-06 (phases 8–14).
- **v3.0 Session Persistence via Isolated Contexts** — SHIPPED 2026-07-07 (phases 15–20).
- **v4.0 Adaptive Tile Streaming (KasmVNC-inspired)** — SHIPPED 2026-07-08 (phases 21–26). Tile is the default transport for document content; adaptive WebRTC-on-video hand-off; WS escape hatch. 1 accepted v4.1 debt (O26-B). See `MILESTONE-AUDIT.md`.

## Session Continuity
Session 2026-07-08 (fresh context, autonomous run — this run): resumed via anvil-continue (integrity gate red =
deferred anvil-cc schema drift, tracked item 4 — surfaced, not papered over), confirmed Phase 26 as the only
incomplete phase via roadmap analyze, drove Phase 26 end-to-end (architect CONTEXT+PLAN, engineer A-E EXECUTE,
independent QA PASS_WITH_DEBT; finding O26-B), then ran the v4.0 milestone close (co-driver approved) — security
review (tech_debt), archaeologist docs + .planning/codebase/MAP.md + self-audit, MILESTONE-AUDIT (COMPLETE) +
MILESTONES ledger. v4.0 SHIPPED. Uncommitted (co-driver drives commits).
Prior session (2026-07-08): resumed via anvil-continue, executed Phase 25 end-to-end — 25-01 comparison harness +
committed baseline (engineer build → independent QA PASS), 25-02 default-transport decision ratified by the
co-driver (tile-as-default) → engineer flip → independent QA PASS. Uncommitted.
Earlier session (2026-07-08): autonomous run drove v4.0 phases 21-24 (each discuss→plan→execute→verify→commit,
with independent QA + gap-routing), planned Phase 25, and paused for a context clear. Commit trail in RESUME.md.
