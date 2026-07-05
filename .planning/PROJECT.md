---
author: architect
responsible: architect
emitted_at: 2026-07-05T09:47:11.000Z
phase: null
artifact_kind: project
parent_artifacts:
  - SPEC.md
  - README.md
status: locked
---

# GlassGate

## What This Is

GlassGate is a **proof-of-concept server-side browser gateway** for JS-heavy
websites. The target website runs entirely inside a server-side Chromium
instance controlled by Go via [Rod](https://github.com/go-rod/rod)/CDP. The
local user browser is a **thin terminal**: it receives rendered JPEG frames over
a WebSocket, draws them into a `<canvas>`, and forwards mouse/keyboard/wheel/
resize events back to the server. Target-site JavaScript, cookies, storage,
tracking, and downloads never touch the client.

This is a **demonstration of the interaction model**, not a production security
boundary. It shows the browser lifecycle, the rendering pipeline, input
forwarding, and server-side control over downloads. It runs as a single server
on localhost / a trusted network with anonymous, ephemeral sessions.

## Core Value

**A user browses a JS-heavy site through the thin client and the target site's
executable code, storage, and downloads stay entirely inside server-side
Chromium — the local endpoint only ever sees rendered pixels and sends input.**

If frames stream, input round-trips correctly, and downloads are quarantined
server-side (never auto-reaching the client), the POC has proven its point.

## Requirements

### Validated

(None yet — greenfield. Requirements are hypotheses until the POC ships and the
MVP acceptance criteria in SPEC §20 pass.)

### Active

- [ ] Serve a thin HTML client and create anonymous, routable sessions
- [ ] Launch a fresh, isolated Chromium profile per session via Rod/CDP
- [ ] Stream rendered frames (CDP screencast → JPEG → WebSocket → canvas) with FPS cap + backpressure
- [ ] Forward navigation with server-side URL normalization and scheme allow-listing (http/https only)
- [ ] Forward mouse (move/down/up/wheel) input with 1:1 canvas→viewport coordinate mapping
- [ ] Forward keyboard input (key down/up, text insertion for non-US layouts, basic shortcuts)
- [ ] Track viewport resize and keep frames + click coordinates correct
- [ ] Quarantine downloads server-side (default) or block them; never auto-forward to client
- [ ] Block SSRF: reject private / link-local / metadata IP targets by default (override via dev flag)
- [ ] Enforce session lifecycle: idle / absolute / disconnect-grace timeouts, process kill, profile-dir deletion, orphan cleanup on startup
- [ ] Emit simple structured logs for the defined lifecycle events (no secrets/form contents logged)
- [ ] Support file + CLI configuration (listen addr, chromium path, timeouts, streaming, downloads, security)

### Out of Scope (POC)

- Authentication / multi-user accounts — anonymous sessions only (SPEC §3, §4)
- Container / microVM isolation, syscall filtering, production sandboxing — server is **not** protected from browser compromise (SPEC §3, §4)
- Enterprise policy engine, DLP, malware scanning of quarantined files (SPEC §3)
- WebRTC video streaming — POC uses CDP screencast (SPEC §3, §22)
- Audio support (SPEC §3)
- File upload passthrough, download release-to-client workflow (SPEC §3, §5)
- Clipboard sync beyond POC scope, persistent user profiles, multi-tab UI (SPEC §3)
- Browser crash recovery, cluster/horizontal scaling, egress routing, abuse/rate controls, admin UI (SPEC §3, §21, §22)
- Mobile touch optimization, censorship-resistance hardening (SPEC §3)

## Key Decisions

| Decision | Rationale | Outcome |
| --- | --- | --- |
| Go + Rod + Chromium/CDP | Spec-prescribed stack; Rod is a mature Go CDP driver; Chromium available at `/usr/bin/chromium` | - Pending |
| CDP screencast for rendering (not WebRTC) | Simplest path to a working stream loop; WebRTC is explicit future work | - Pending |
| JPEG frames, quality 60–75, 10–20 FPS cap, drop-when-slow | Responsiveness over perfect delivery; keeps POC bandwidth/CPU sane | - Pending |
| JSON+base64 frames (Option A) first, binary payload (Option B) as perf upgrade | Option A is simplest to get end-to-end; upgrade once loop works | - Pending |
| Ephemeral per-session Chromium profile, deleted on close | No shared cookies/storage/cache; isolation between sessions | - Pending |
| Downloads default = QUARANTINE (server-side), never auto-forward | Protects local endpoint from drive-by downloads | - Pending |
| SSRF private-IP blocking ON by default; `--allow-private-targets` to override | Prevents the remote browser becoming an SSRF tool | - Pending |
| Single server, localhost / trusted network, anonymous sessions | POC is not a production security boundary | - Pending |

## Context

- **Language/toolchain:** Go 1.26.0 (module path `github.com/postfix/GlassGate`).
- **Runtime deps:** Chromium (`/usr/bin/chromium`, also `google-chrome` available); Rod for CDP control; a WebSocket library.
- **Deployment target:** single binary, `127.0.0.1:8080` default, headed or headless Chromium.
- **Authoritative source of truth:** `SPEC.md` — a complete POC spec with a 9-step
  implementation sequence (§19), MVP acceptance criteria (§20), suggested layout
  (§18), and full WebSocket protocol (§11–§13). The roadmap derives from it.
- **Known POC limitations** are accepted up front (SPEC §21): higher latency, no
  audio, non-production screencast, likely keyboard-layout bugs, no server-compromise
  isolation.

## Evolution

This document evolves at phase transitions and milestone boundaries.

**After each phase transition:**
1. Requirements invalidated? → Move to Out of Scope with reason
2. Requirements validated? → Move to Validated with phase reference
3. New requirements emerged? → Add to Active
4. Decisions to log? → Add to Key Decisions
5. "What This Is" still accurate? → Update if drifted

**After each milestone:**
1. Full review of all sections
2. Core Value check — still the right priority?
3. Audit Out of Scope — reasons still valid?
4. Update Context with current state

---
*Last updated: 2026-07-05 after initialization*
