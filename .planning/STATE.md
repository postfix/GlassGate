---
gsd_state_version: 1.0
status: executing
stopped_at: "CHECKPOINT 2026-07-09 — v5.0 Transparent Clipboard Sync KICKED OFF (new-milestone COMPLETE): research (mechanism empirically de-risked vs headless Chromium 149), REQUIREMENTS.md (12 reqs: CLIP/PASTE/COPY/NORM/INV-07/08), ROADMAP.md (phases 27–30), independent roadmap red-team FOLDED (verdict needs-rework → all 2 BLOCKER + 4 MAJOR + 4 MINOR folded; gate_result G-v5.0-roadmap-redteam). Co-driver APPROVED requirements + roadmap. PROJECT.md updated (v4.0 recorded shipped; v5.0 Current Milestone). Now ENTERING AUTONOMOUS phase execution (anvil-autonomous, all remaining phases 27→30)."
last_updated: "2026-07-09T14:30:00.000Z"
last_activity: "2026-07-09 - new-milestone v5.0: intake → research → requirements → roadmap + red-team fold → co-driver approval → PROJECT/STATE update. Entering autonomous execution of phases 27-30."
progress:
  total_phases: 4
  completed_phases: 0
  total_plans: 8
  completed_plans: 0
  percent: 0
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-09)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's
code, storage, and downloads stay entirely inside server-side Chromium — the local endpoint only
sees rendered pixels and sends input.
**Current focus:** **v5.0 Transparent Clipboard Sync** — transparent bidirectional plain-text
clipboard so copy/paste through the gateway is indistinguishable from a native page. Roadmapped +
approved; entering autonomous execution.

## Current Position

Milestone: **v5.0 Transparent Clipboard Sync** — roadmapped + approved (phases 27–30, 12 reqs).
Status: **Executing (autonomous).** new-milestone complete: research (mechanism empirically proven
vs headless Chromium 149), REQUIREMENTS.md + ROADMAP.md written, independent roadmap red-team folded
(needs-rework → all findings folded; `gate_result G-v5.0-roadmap-redteam`), co-driver approved.
Last activity: 2026-07-09 — v5.0 kickoff done; entering the autonomous phase loop (27→30).

## ▶ Next Up

**Autonomous execution of v5.0 phases 27 → 30** (anvil-autonomous). Per phase: discuss→CONTEXT,
plan→PLAN, execute (engineer) → SUMMARY, verify (qa) → VERIFICATION; typed summary back to the
driver; re-read ROADMAP from disk between phases. Pause only on a design fork, a blocker/refusal,
or the milestone-close gate.

**Phase 27 — Clipboard Channel + Local→Remote Paste (3 plans).** Contains the **CLIP-04 pre-build
design-fork gate**: verify shared-mode incognito `BrowserContext`s have INDEPENDENT clipboard buffers
BEFORE the seed path ships; a process-global result is a design fork → PAUSE for the co-driver
(confine clipboard to `process` isolation / clear+re-seed per paste / partition).

**v5.0 phase map:** 27 Clipboard Channel + Local→Remote Paste (CLIP-01..04, PASTE-01/02) · 28
Remote→Local Copy (COPY-01/02) · 29 Bidirectional Hardening: Normalization & Echo (NORM-01/02) · 30
Isolation Regression & Security Gate (INV-07/08).

## Shipped Milestones
- **v1.0 POC** — SHIPPED 2026-07-05 (phases 1–7).
- **v2.0 Streaming Performance & WebRTC** — SHIPPED 2026-07-06 (phases 8–14).
- **v3.0 Session Persistence via Isolated Contexts** — SHIPPED 2026-07-07 (phases 15–20).
- **v4.0 Adaptive Tile Streaming (KasmVNC-inspired)** — SHIPPED 2026-07-08 (phases 21–26). 1 accepted
  v4.1 debt (O26-B). See `MILESTONE-AUDIT.md`.

## v5.0 Decomposition Summary (2026-07-09)

Transparent bidirectional plain-text clipboard bridge riding the existing input/WS seams as an
additive control-message pair (no protocol bump). Pure-CDP / pure-Go → both build legs. Mechanism
empirically proven vs headless Chromium 149 (single context). 4 phases: 27 channel + paste
(seed+dedicated-Ctrl+V, client sole-paste-driver, CLIP-04 buffer-isolation gate) → 28 copy
(per-session copy/cut + writeText hook) → 29 normalization + one-shot self-echo guard → 30 invariant
re-verification + accepted pastejacking residual. Red-team folds: B1 Ctrl+V double-dispatch (sole
paste driver), B2 shared-mode buffer isolation (CLIP-04 gate + contingent design fork), M1 writeText
copy-buttons, M2 dedicated Ctrl+V shape (VK 0x56 no Text), M3 one-shot echo guard, M4 empty-no-op at
P28, + 4 minors. See `REQUIREMENTS.md` (`gate_result G-v5.0-roadmap-redteam`), `ROADMAP.md`.

## Tracked debts / carry-forward (non-blocking)
- **O26-B (v4.1 tracked debt).** Worst-case full-frame tile envelope Payload breaches the 1 MiB
  `SetReadLimit` at ≥2560×1440; shipping browser sets no read limit → no desync. Fix v4.1: chunked
  manifest. Details: `26-SECURITY-REVIEW.md`, `MILESTONE-AUDIT.md`.
- **anvil-cc derivation residual (co-driver directive: don't reconcile).** The anvil-cc STATE
  derivation is scoped/skewed for this project (excludes archived v1.0; reads stale ROADMAP phase
  markers). ROADMAP checkboxes / Progress-table rows / Phase-Details heading for phases 15–26 were
  deliberately LEFT as the co-driver's tracked residual — v5.0 kickoff edits are additive + the
  human-facing Milestones bullet (v4.0→shipped) only. Resolvable by an anvil-cc derivation fix (harness).
- **Carried SPEC §22 debt:** SSRF rebinding TOCTOU · WS Origin check · WebRTC ICE local-IP disclosure ·
  PLI-flood rate limiting · live Chromium-crash watcher · off-host/KMS key mgmt · real auth/accounts ·
  sessionStorage/IndexedDB persistence · shared-mode crash blast radius.

## Test / build conventions (so a fresh phase-runner doesn't rediscover)
- `go test -race -p 1 ./...` on BOTH the cgo and `CGO_ENABLED=0` legs (serialize `-p 1` — a busy
  machine OOMs with many parallel browser tests). `-race` needs cgo; the nocgo leg runs without it.
- Toolchain: Go 1.26, go-rod v0.116.2, cgo (cc/gcc/pkg-config), libwebp 1.5.0, libvpx 1.15.0,
  pion/webrtc/v4. Chromium at `/usr/bin/chromium` (v149, `--headless=new`). `requireChromium(t, cfg)`
  skip-guards browser tests. `xclip`/`xsel`/`Xvfb` present; `wl-copy` ABSENT (irrelevant — clipboard
  is pure-CDP).
- Servers bind EPHEMERAL loopback ports, NEVER `:8080` (occupied). Client on localhost = secure
  context (`navigator.clipboard` available). The tracked `ssbp` binary is always git-dirty (benign,
  never commit); `log/` + `rod-cli.yaml` are unrelated untracked files — never commit them.
- Clipboard seams (v5.0): `internal/server/websocket.go` (`controlMessage`/`readLoop`/`writePump`,
  `session.Send`), `internal/session/{session.go,input.go}` (`Session.Input`/`Send`), `internal/input`
  (CDP `proto.Input*`; NOTE `KeyDown` sets Text+VK=0 for printable keys → NOT a paste accelerator),
  `internal/browser/{shared.go,downloads.go}` (per-`BrowserContextID` scoping), `web/client.js`
  (`send()`, `ws.onmessage` switch, keydown forwarding). Invariants in `docs/ARCHITECTURE.md`
  (#1 single-writer, #7 UI-01).

## Session Continuity
Session 2026-07-09 (this run): ran anvil-new-milestone for v5.0 — intake (co-driver chose Session UX
Expansion → scoped to Clipboard Sync; reframed to transparent/access-gateway, DLP future), research
(2 parallel subagents + in-band architecture; mechanism empirically de-risked), REQUIREMENTS.md +
ROADMAP.md, independent roadmap red-team (needs-rework, all folds applied), co-driver approved reqs +
roadmap, PROJECT/STATE updated. Then anvil-autonomous invoked → entering the phase loop (27→30).
