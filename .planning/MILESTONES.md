---
author: architect
responsible: architect
emitted_at: 2026-07-05T20:00:00.000Z
phase: null
artifact_kind: milestones
parent_artifacts:
  - .planning/MILESTONE-AUDIT.md
  - .planning/MILESTONE-SECURITY-REVIEW.md
  - .planning/ROADMAP.md
status: locked
---

# Milestones: GlassGate

Ledger of shipped milestones. Newest last. See `MILESTONE-AUDIT.md` /
`MILESTONE-SECURITY-REVIEW.md` for the most recent close.

## v1.0 POC — Server-Side Browser Gateway — SHIPPED 2026-07-05

**Goal:** Prove the interaction model — a JS-heavy site runs entirely inside
server-side Chromium (Go/Rod/CDP); the local browser is a thin terminal that
receives rendered JPEG frames over a WebSocket and forwards input back. Target
code, storage, and downloads never touch the client.

**Phases (7, all verified):**

1. Transport & Session Skeleton — HTTP + WS single-writer + session registry + thin client + config + slog.
2. Per-Session Browser Lifecycle — Rod launch, isolated ephemeral profiles, kill+cleanup, `/debug` endpoints.
3. Navigation & SSRF Safety — URL normalize + scheme allow-list + browser-path SSRF guard (adversarially proven).
4. Rendering Pipeline — CDP screencast, mandatory frame-ack, FPS cap, latest-wins backpressure, canvas render.
5. Input — mouse/keyboard/resize via raw CDP, 1:1 coords, non-US insert_text, Ctrl+L intercept.
6. Downloads — Browser-domain quarantine/block, metadata-only client notify, no auto-forward.
7. Cleanup Reliability & Hardening — sweeper (idle/absolute/grace), orphan sweep, ctx-bound goroutines, leak audit.

**Requirements:** 28 v1 requirements, 100% mapped (each to exactly one phase), all verified.

**Verdict:** COMPLETE (all 11 SPEC §20 MVP acceptance criteria verified against the code).

**Security:** `pass_with_debt` — 1 accepted medium (SSRF rebinding TOCTOU), 2 accepted low
(WS Origin check disabled, `/debug` exposes `profile_dir`). All documented as
localhost/trusted-network POC posture (SPEC §4, §7); production hardening is SPEC §22.

**Stack:** Go 1.26 · `go-rod/rod` v0.116.2 · `coder/websocket` v1.8.15 · `oklog/ulid/v2` v2.1.1 · `yaml.v3` · stdlib `flag` + `slog`.

**Accepted debt carried forward (SPEC §22 future work):**
1. SSRF rebinding TOCTOU (medium) — resolve-and-dial proxy or per-session netns.
2. WS Origin check (low) — enforce when a deployment surface is defined.
3. `/debug` `profile_dir` exposure (low) — omit or gate behind auth when deployed.
4. Binary frame transport (Option B) — perf upgrade over base64 → **scheduled in v2.0**.
5. Clipboard sync — SPEC §2/§21/§22.
6. Production hardening — container/microVM isolation, auth, DLP, malware scan, WebRTC, audio, upload, crash recovery, clustering.

**Post-close increments (committed after audit):** kiosk mode (`GET /` → session, `--start-url`),
client physical-resolution + DPR rendering, browser-window CSS viewport mirroring. These
hardened usability toward an appliance shape; they do not change the v1.0 verdict.
