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

## Last Shipped Milestone: v6.0 Semantic DOM Transport (Feasibility POC) (2026-07-10)

**Goal:** Investigate + build a **proof-of-concept DOM-reconstruction transport.** The server-side
Chromium still renders/runs the JS-heavy site; instead of streaming pixels, a serializer captures the
fully-computed DOM as inert semantic HTML/CSS and streams incremental mutations to the thin client,
which rebuilds a live-looking (script-free) DOM. Input still forwards to the server; the server's real
browser reacts; mutations stream back. **Central question: can this be done transparently for heavy,
interactive SPAs?**

**Target features (POC):**
- Server-side DOM serialization + incremental mutation streaming (rrweb-anchored: rrweb-snapshot +
  MutationObserver), riding the existing WS + input-forwarding seams.
- Thin-client DOM rebuild — rrweb runs client-side as OUR trusted reconstruction code; target-site JS
  never executes client-side.
- A **NEW negotiated transport tier** measured head-to-head against the pixel paths (fidelity,
  bandwidth, interaction-latency, and what breaks on real SPAs).
- A hard **feasibility gate** before committing to a full build — the milestone may honestly conclude
  **GO / NO-GO / HYBRID-ONLY** rather than strand a half-built transport.

**HARD CONSTRAINT (co-driver, 2026-07-09) — existing work stays the main path.** The pixel-streaming
line (ws-binary / tile / WebRTC, the entire v1–v5 architecture) remains the **default, main, untouched**
path. The DOM transport is **strictly additive / opt-in / experimental** — no removal, no regression, no
default-switch — until the feasibility gate proves it works. This is the project's locked
coexisting-transport discipline (v2.0 WebRTC, v4.0 tile), applied strictly.

**Framing decision (co-driver, 2026-07-09) — fidelity-first, isolation secondary.** The POC prioritizes
answering the transparent-SPA-fidelity question. Sanitization / isolation hardening of the reconstruction
attack surface is a **deliberately deferred follow-up**: DOM reconstruction is a weaker boundary than
pixels (re-injected markup vs opaque frames); the POC acknowledges + enumerates that gap rather than
closing it. This diverges from GlassGate's shipped pixel-only isolation identity, accepted for the POC.

**Status:** **SHIPPED as a feasibility POC — closed at the gate 2026-07-10.** Measured verdict:
**HYBRID-ONLY** — DOM streaming is transparent + a genuine win for document / text / dashboard / low-motion
content (crisp *selectable* text + find-in-page; dashboard ~17× less bandwidth than tile), **structurally
impossible** for `<canvas>`/WebGL + `<video>`, and a loss for mutation-storm / heavy-framework SPAs. The
"transparent for *heavy interactive* SPAs" hypothesis was **falsified** (as the independent red-team
predicted). Phase 31 (the gate) delivered + verified; the throwaway slice lives on
`anvil/phase-31-dom-transport-feasibility-gate` (unmerged — ADDITIVE-ONLY; `main`'s pixel path untouched +
unregressed). **Productionization (Phases 32–33) DEFERRED to a future milestone** by co-driver decision. A
load-bearing finding: the feared lossy-mailbox desync did not occur (rrweb coalesces to ~60 ev/s → REL-01
sufficient, REL-02 not needed). See `phases/31-dom-transport-feasibility-gate/31-DECISION.md`, `MILESTONE-AUDIT.md`.

## Shipped Milestone: v5.0 Transparent Clipboard Sync (2026-07-09)

**Goal:** Add **transparent, bidirectional, plain-text clipboard sync** so copy/paste through
GlassGate is indistinguishable from a native web page. GlassGate is an **access gateway**: clipboard
is expected user-intent data flow, gated only by the web platform's own rules (user gesture + secure
context), never invented friction. Pure-CDP / pure-Go → ships in both build legs.

**Target features:**
- Local→remote paste: local clipboard text seeds the isolated page + a **real, dedicated Ctrl+V**
  fires the site's own `paste` handler (`isTrusted`) — not `Input.insertText`, not the printable-key helper.
- Remote→local copy: a per-session in-page `copy`/`cut` **+ `writeText`** hook forwards the selection
  over the single-writer pump; the client writes the local OS clipboard.
- Transparent UX: on by default, no dialogs; the client is the **sole paste driver** (suppresses the
  forwarded Ctrl+V, never Ctrl+C).
- Correctness guardrails: LF / UTF-8-rune-safe / empty-no-op normalization, a one-shot self-echo guard,
  a bounded wire payload, and re-verification that clipboard preserves every v1–v4 invariant.
- Shared-mode clipboard-buffer isolation verified (CLIP-04 pre-build gate); DLP / rich / image = future.

**Status:** Decomposed 2026-07-09 (phases 27–30, 12 requirements) — an independent roadmap red-team
pre-mortem (2 BLOCKER + 4 MAJOR + 4 MINOR) is folded (`gate_result G-v5.0-roadmap-redteam`). See
`REQUIREMENTS.md` + `ROADMAP.md`. **SHIPPED + CLOSED 2026-07-09** — all 4 phases qa-verified (`gate_result G-28/G-29/G-30-verify: passed`); security review + archaeologist docs + MILESTONE-AUDIT done; `debt=0`. 1 accepted residual (S30-1 pastejacking → future DLP milestone). **Next milestone not yet started.**

## Shipped Milestone: v4.0 Adaptive Tile Streaming (KasmVNC-inspired) (2026-07-08)

**Goal:** A coexisting **adaptive tile transport** — content-classified dirty-rectangle tile encoding —
as the primary path for document content (crisp text, no-freeze), reserving VP8/WebRTC for detected
video; pure-Go, both build legs.

**Delivered:** dirty-tile `FrameSink` (decode→tile→hash→diff→classify→encode changed tiles, bounded
dedup cache), ≤256-colour lossless/lossy classifier, near-lossless capture, per-frame N-tile envelope
plus canvas partial-redraw compositor + `caps` negotiation, bounded-staleness periodic refresh,
adaptive tile↔WebRTC video-mode hand-off (hysteresis, cap-aware), a measured default-transport
decision, and the v1–v3 invariants re-verified + six-trigger leak audit under the tile path.
Requirements: MEAS/CAP/TILE/WIRE/ADAPT/PERF/INV, 17 of 17 met. One accepted v4.1 tracked debt (O26-B
full-frame envelope > 1 MiB at ≥1440p). See `MILESTONES.md`, `MILESTONE-AUDIT.md`.

## Shipped Milestone: v3.0 Session Persistence via Isolated Contexts (2026-07-07)

**Goal:** Give every session a clean, isolated browser context with an instant full
wipe on close, while persisting per-user browser state (cookies + per-origin
localStorage) to a database so a returning user's session can be **restored**.

**Delivered:**
- **Dual-mode isolation** per session — config-selectable `browser.isolation`:
  `shared` (default; one Chromium process + one incognito `BrowserContext` per
  session, resource-efficient) or `process` (one dedicated process per session, the
  v1/v2 model, stronger crash isolation). **Fork resolved by the co-driver during
  discuss-phase-15**: support both, default shared, to save server resources — a
  material change from the original "incognito context only" seed intent, traded
  for resource efficiency with the crash-blast-radius risk documented + mitigated
  by persistence.
- State capture/restore (`BrowserState`: cookies + per-origin localStorage) with the
  navigate-before-localStorage ordering, via the error-returning API.
- DB-backed persistent store (pure-Go SQLite), state blob keyed by an opaque
  **restore token** (256-bit `crypto/rand`, `hash(token)` as the DB primary key).
- At-rest security: AES-256-GCM (fresh nonce per record, token as AAD), key
  out-of-band + fail-closed, a full threat model (`docs/persistence-threat-model.md`),
  and adversarial verification (no client/log leak, forged-token scoping, entropy).
- Invariant re-verification + six-trigger leak audit under both isolation modes +
  the save/restore path.

**Locked decisions (v3.0, as shipped):**
- **Identity = restore-token, no accounts** — persistence keyed by an opaque bearer token,
  not user accounts/login; real auth stays deferred (SPEC §22); anonymous-POC posture holds.
- **Isolation = dual-mode, default shared** (revised from the original seed's
  incognito-only intent — co-driver decision, 2026-07-06).
- **Storage = SQLite (pure-Go driver) + app-level AES-256-GCM** (key out-of-band via
  env/file) — keeps the `CGO_ENABLED=0` fallback shippable; encryption is mandatory.
- **Breadth = cookies + per-origin localStorage**; sessionStorage + IndexedDB deferred.
- **Rod error-returning API** (not `Must*`), matching `internal/browser`.
- **Persistence OFF by default** — no key configured means no store, no token, no
  capture; the v1/v2 ephemeral posture is unchanged unless an operator opts in.

Requirements: `REQUIREMENTS.md` (ISO / STATE / STORE / PSEC / INV), 18 of 18 met.
See `MILESTONES.md`, `MILESTONE-AUDIT.md`, `docs/persistence-threat-model.md`.

**Shipped:** v1.0 POC (2026-07-05) · v2.0 Streaming Performance & WebRTC (2026-07-06) ·
v3.0 Session Persistence via Isolated Contexts (2026-07-07) · v4.0 Adaptive Tile Streaming (2026-07-08) · v5.0 Transparent Clipboard Sync (2026-07-09).
See `MILESTONES.md`.

## Requirements

### Validated

All 28 v1 POC requirements shipped + verified in **v1.0** (2026-07-05); the 11 SPEC
§20 MVP acceptance criteria pass. Sessions & lifecycle, rendering/streaming,
navigation + SSRF safety, input forwarding, server-side download quarantine,
structured logging, and file/CLI config are validated against the code.

All **20 v2.0 requirements** (PERF-01..05, XPORT-01..05, CODEC-01..03, RTC-01..05,
INV-01..02) shipped + verified in **v2.0** (2026-07-06) — see `REQUIREMENTS.md`
traceability + `MILESTONE-AUDIT.md`: perf instrumentation + committed baseline,
binary WS transport (~33% fewer bytes), codec tuning (jpeg default / webp opt-in),
the coexisting WebRTC VP8 pipeline (primary + WS fallback, measured ~9 ms/frame
receive latency), and the v1.0 invariants re-verified across the rework (both build
legs, `-race`).

All **18 v3.0 requirements** (ISO-01..04, STATE-01..04, STORE-01..03, PSEC-01..04, INV-03..04)
shipped + verified in **v3.0** (2026-07-07): dual-mode session isolation (default shared) + origin
tracking, cookie + per-origin-localStorage capture/restore, an encrypted (AES-256-GCM) pure-Go
SQLite store keyed by an opaque restore token (persistence off by default), a persistence threat
model, and the v1.0/v2.0 invariants re-verified across the rework (both build legs, `-race`).

All **17 v4.0 requirements** (MEAS-01..02, CAP-01, TILE-01..04, WIRE-01..05, ADAPT-01, PERF-06..07,
INV-05..06) shipped + verified in **v4.0** (2026-07-08): the adaptive tile transport (dirty-tile
classifier + compositor + negotiation + bounded-staleness refresh), adaptive video-mode hand-off, a
measured default-transport decision, and the v1–v3 invariants re-verified + six-trigger leak audit
under tile (both build legs, `-race`). One accepted v4.1 tracked debt (O26-B).

All **12 v5.0 requirements** (CLIP-01..04, PASTE-01..02, COPY-01..02, NORM-01..02, INV-07..08) shipped +
verified in **v5.0** (2026-07-09): a transparent bidirectional plain-text clipboard bridge (writeText seed
+ dedicated real Ctrl+V paste; injected copy/cut + writeText hook; process-isolation-only, inert under
shared), LF/UTF-8/bounded normalization + one-shot echo guard, and the v1–v4 invariants re-verified (both
build legs, `-race`, six-trigger leak matrix, SPEC §20). 1 accepted residual (S30-1 pastejacking → future
DLP milestone).

### Active

**v6.0 Semantic DOM Transport (Feasibility POC)** — CLOSED at the gate 2026-07-10 as a feasibility POC.
GATE-01/02/03 MET (measured HYBRID-ONLY decision, `D-31-gate`); DOM/ASSET/INPUT/REL met at throwaway-spike
grade on the seed branch; HYBRID-01/02 + INV-09/10 + full productionization DEFERRED to a future milestone.
No new production code on `main`. See `phases/31-dom-transport-feasibility-gate/31-DECISION.md`, `MILESTONE-AUDIT.md`.

**Active:** none — v6.0 closed as a POC; the next milestone is not yet started.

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
- Real authentication / user accounts / login — v3.0 persistence uses an opaque restore token, **not** accounts (SPEC §22 stays future work)
- sessionStorage + IndexedDB persistence — v3.0 persists cookies + per-origin localStorage only (deferred)

## Key Decisions

| Decision | Rationale | Outcome |
| --- | --- | --- |
| Go + Rod + Chromium/CDP | Spec-prescribed stack; Rod is a mature Go CDP driver; Chromium at `/usr/bin/chromium` | Validated (v1.0) |
| CDP screencast for rendering (not WebRTC) in v1.0 | Simplest path to a working stream loop | Validated (v1.0); WebRTC added in v2.0 as coexisting primary |
| JPEG frames, quality 60–75, 10–20 FPS cap, drop-when-slow | Responsiveness over perfect delivery | Validated (v1.0); codec/quality revisited in v2.0 |
| JSON+base64 frames (Option A) first, binary payload (Option B) as perf upgrade | Option A simplest end-to-end; upgrade once loop works | Validated (v1.0 = Option A); Option B scheduled in v2.0 |
| Ephemeral per-session Chromium profile, deleted on close | No shared cookies/storage/cache; isolation between sessions | Validated (v1.0) |
| Downloads default = QUARANTINE (server-side), never auto-forward | Protects local endpoint from drive-by downloads | Validated (v1.0) |
| SSRF private-IP blocking ON by default; `--allow-private-targets` to override | Prevents the remote browser becoming an SSRF tool | Validated (v1.0); rebinding TOCTOU accepted debt (SPEC §22) |
| Single server, localhost / trusted network, anonymous sessions | POC is not a production security boundary | Validated (v1.0) |
| **v2.0** WebRTC COEXISTS with WS transport (not replace) | WebRTC = high-perf primary; WS binary = robust fallback | Locked (v2.0) |
| **v2.0** Measure-first: baseline→after on every perf change | "Faster" must be a measured result, not a claim | Locked (v2.0) |
| **v2.0** cgo is acceptable (VP8/H264/WebP encoders) | User decision; removes the pure-Go-static-binary constraint | Locked (v2.0) |
| **v2.0** WebRTC = server-side JPEG→VP8 transcode (CDP emits jpeg/png only; pion is transport-only) | Research-verified; correctness GO, gated on per-session CPU | Locked (v2.0) |
| **v3.0** Session persistence keyed by an opaque **restore token** (no user accounts/login) | Stays within the anonymous-POC posture; real auth stays SPEC §22 future work | Locked (v3.0) |
| **v3.0** Dual-mode isolation: `shared` (one process, N incognito contexts, default) or `process` (one process per session) | Co-driver overrode incognito-only for resource efficiency (discuss-phase-15); crash-blast-radius risk documented + mitigated by persistence | Locked (v3.0) |
| **v3.0** Persistence = **SQLite (pure-Go driver) + app-level AES-256-GCM** at rest | Credential-bearing store must be encrypted; pure-Go keeps the `CGO_ENABLED=0` fallback shippable | Locked (v3.0) |
| **v3.0** Persist **cookies + per-origin localStorage** only | Core of the persistence goal; sessionStorage (ephemeral) + IndexedDB (async/large) deferred | Locked (v3.0) |
| **v4.0** Adaptive tile transport COEXISTS (new negotiated tier; ws-binary/ws-base64/WebRTC retained) | KasmVNC-style content-classified dirty-tile encoding is the right tool for document/text content; coexisting-transport discipline (v2.0) | Planned (v4.0) |
| **v4.0** Durable wins = clarity + no-freeze; bandwidth conditional (folded from red-team) | CDP already repaint-gates whole frames + VP8 P-frames already region-diff → the tile bandwidth win is real only on partial-repaint; clarity (lossless text) + no-freeze always hold | Planned (v4.0) |
| **v4.0** Near-lossless capture for the tile path (folded from red-team) | The current q70 JPEG capture is itself lossy — PNG re-encode recovers no crispness and JPEG ringing misroutes text to the lossy branch | Planned (v4.0) |
| **v4.0** Tile transport is pure-Go → ships in BOTH build legs | JPEG/PNG decode+encode+hash are stdlib; unlike VP8/WebP (cgo), tile can be the strong default even in the `CGO_ENABLED=0` binary | Planned (v4.0) |
| **v4.0** Measure-first gate includes encode/decode/hash CPU (folded from red-team) | The one genuinely-new cost (mandatory full-frame decode + per-tile hash + PNG encode) must be gated before build, Phase-11-style | Planned (v4.0) |
| **v5.0** Transparent bidirectional plain-text clipboard (access-gateway parity; DLP deferred) | Copy/paste must be indistinguishable from a native page; the platform's own gesture/secure-context is the only gate, no invented friction | Shipped (v5.0) |
| **v5.0** Pure-CDP / pure-Go clipboard mechanism (setPermission + writeText seed + dedicated Ctrl+V; injected copy/writeText hook) | No OS clipboard binary → ships in both build legs; empirically proven vs headless Chromium 149 | Shipped (v5.0) |
| **v5.0** Client is the sole paste driver (suppress forwarded Ctrl+V, never Ctrl+C) | Avoids double-dispatch of the forwarded keydown + the server's seeded Ctrl+V (red-team B1) | Shipped (v5.0) |
| **v6.0** DOM-reconstruction transport POC is ADDITIVE-ONLY; pixel paths stay the default main line | Co-driver: do not remove/regress the proven v1–v5 pixel transport before the DOM approach is proven; coexisting-transport discipline (v2/v4) | POC (v6.0) |
| **v6.0** Fidelity-first, isolation-hardening deferred (co-driver) | De-risk the hard transparent-SPA-fidelity question first; the reconstruction attack surface is weaker than pixels and its hardening is a scoped follow-up | POC (v6.0) |
| **v6.0** rrweb-anchored serialize/rebuild + mutation stream; a hard feasibility gate before full build | Canonical OSS engine for DOM↔JSON + MutationObserver streaming; gate-before-build avoids stranding a half-built transport (Phase-11 discipline) | POC (v6.0) |
| **v6.0** Feasibility gate = HYBRID-ONLY; productionization (Phases 32/33) deferred (co-driver) | DOM streaming wins for document/text/dashboard + is impossible for canvas/video + loses on heavy-SPA churn; the POC answered the question, so stop at the gate | Shipped-as-POC (v6.0) |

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
*Last updated: 2026-07-10 — v6.0 Semantic DOM Transport SHIPPED as a feasibility POC, closed at the gate (HYBRID-ONLY; Phases 32/33 deferred; spike on an unmerged branch, `main` pixel path untouched). v1.0–v5.0 shipped; v6.0 POC complete. Next milestone not yet started.*
