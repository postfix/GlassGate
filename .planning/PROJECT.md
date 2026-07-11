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

## Current Milestone: v7.0 DOM-Tier Merge-Gate Hardening — COMPLETE (MERGE-READY) 2026-07-11

**Goal:** Close every prerequisite that gates merging the branch-experimental DOM transport tier into `main`,
so it graduates to a first-class **opt-in** (`--transport dom`) main-line coexisting transport — lifting the
ADDITIVE-ONLY / branch-only constraint held since v6.0. `ws-binary` stays the default; the pixel path stays
byte-for-byte identical (INV-11 re-verified on `main`). Closes v6.0 deferred debt (HYBRID-01/02, INV-09,
INV-10, D6.0-3/4/5) + v6.1 merge-gate debt (SEC-v6.1-1/2).

**Target features (phases 39–43):**
- **Hybrid pixel-fallback + coexistence (HYBRID-01/02/03)** — server-side NO-GO detector (canvas/WebGL/
  `<video>`/cross-origin-iframe/closed-shadow-DOM via a CDP node-count-divergence oracle) → transparent
  mid-session DOM→pixel fallback → `caps`-negotiated coexistence; hysteresis-guarded, fail-safe, no
  false-positive demotion.
- **DoS bounds + latent fixes (DOS-01/02, FIX-01/02/03)** — bounded decompression (cap ≥ 8 MB, over-cap →
  pixel fallback); non-blocking `dom_resnapshot` rate-limit; `cmd/ssbp/main.go` session-close on exit; IME
  UAT; typed Service-Worker `/proxy` decision.
- **Reconstruction attack-surface security review + mitigations (INV-10)** — independent review of the exfil
  surface + the detector's injected probes → sanitization / CSP / `/proxy`-origin allow-list; fail-safe.
- **Full invariant re-verification (INV-09)** — the verify gate: full v1–v6 invariants + six-trigger ×
  DOM-goroutine leak matrix, both build legs; GREEN before merge.
- **Merge to `main` (MERGE-01)** — commit + resolve 6 `.planning/*.md` conflicts (code auto-clean); reconcile
  the package-wide "throwaway/experimental" framing; merge branch→`main` (co-driver-gated).

**Scope (locked, co-driver 2026-07-11):** GRADUATION — the DOM tier reaches `main` as OPT-IN; `ws-binary`
stays the default; pixel path byte-identical (INV-11). An independent roadmap red-team (`G-v7.0-roadmap-redteam`,
approve-with-folds, 10 findings) is folded. Corrected merge ground-truth (F1, verified): `main` = 590be32
(v6.0 POC close), diverged at `72ac7cb`; code merge auto-clean, 6 `.planning/*.md` conflicts (take-branch),
not a fast-forward, branch must be committed first. S30-1 stays a separate future DLP milestone.

**Status:** COMPLETE — MERGE-READY (2026-07-11). All 5 phases (39–43) built + INDEPENDENTLY qa-verified
(`G-39/40/41/42/43-verify` pass); INV-09 GREEN; 2 HIGH exfil vectors mitigated (INV-10); INV-11 held (pixel
byte-identical). The DOM tier is graduation-ready as opt-in; the `git merge` to `main` is the co-driver's
remaining gated act (`.planning/phases/43-merge-graduation/43-MERGE-RECIPE.md`). UNCOMMITTED (co-driver drives commits/merges).

## Completed Milestone (branch-experimental): v6.1 DOM Transport — Speed, Robustness & Clipboard — COMPLETE 2026-07-11

**Goal:** Make the v6.0 branch-only DOM transport actually usable for the GO/HYBRID content classes it won —
fast subresource (banner/ad/image/font) loading, smooth progressive DOM loading + first-paint, working
bidirectional clipboard in DOM mode, and robust streaming under reconnect / heavy sites. Driven by observed
pain running the real `ssbp --transport dom` binary (co-driver, 2026-07-10).

**Target features:**
- **Asset-proxy speed** — shared keep-alive transport, a bounded server-side cache with conditional
  revalidation, amortized per-asset cookie fetch, and (decided at plan-time) optional Service-Worker
  interception. (Current `/proxy` opens a fresh client per asset + a per-asset cookie CDP round-trip + no cache.)
- **DOM loading UX** — compressed initial snapshot, a loading state (no blank-then-pop), progressive first-paint.
- **Clipboard in DOM mode** — copy real selectable text out of the mirror to the local clipboard + paste local
  text into the server's real page (reusing the v5.0 `isTrusted` mechanism). (Currently suppressed + unwired.)
- **Stream robustness** — reconnect + heavy-site stability + drift self-heal/recovery, regression-locked.
- **Measure-first** — a committed DOM-transport UX/perf baseline; every speed claim measured baseline→after.

**Scope (locked, co-driver 2026-07-10):** UX-focused + **BRANCH-EXPERIMENTAL** — ADDITIVE-ONLY (every pixel
path unchanged), the DOM tier stays opt-in on branch `anvil/phase-31-dom-transport-feasibility-gate` and is
**NOT merged to `main`**. The merge-gate hardening (INV-09 full invariant re-verify, INV-10 reconstruction-
attack-surface security review, HYBRID pixel-fallback) stays **deferred debt (D6.0-1/D6.0-2)**, out of scope;
the existing isolation posture (INPUT-02 / ASSET-02 / UI-02) is preserved, not weakened.

**Status:** COMPLETE (branch-experimental) 2026-07-11 — all 5 phases (34–38) built + INDEPENDENTLY qa-verified
(`G-34/35/36/37/38` pass); close authored (security review `tech_debt` no CRITICAL/HIGH, docs refresh,
MILESTONE-AUDIT verdict `complete`, MILESTONES entry). ADDITIVE-ONLY held; pixel path byte-identical; NOT
merged to `main`. UNCOMMITTED (co-driver drives commits). Merge gated on the deferred hardening
(INV-09/INV-10 + SEC-v6.1-1/2 + D6.0-1).

## Concluded Milestone (POC, branch-only): v6.0 Semantic DOM Transport (Feasibility POC) — CONCLUDED 2026-07-10

**Disposition:** CONCLUDED AS A FEASIBILITY POC (early close, co-driver decision 2026-07-10). The gate-first
question — *can heavy interactive SPAs be reconstructed transparently by streaming the server-rendered DOM
instead of pixels?* — is **answered with committed, pre-registered-rubric-scored measurement: HYBRID-ONLY.**

**What it proved (Phases 31–32):** DOM transport is a measured win for low-motion document / text / dashboard
/ form content (crisp selectable text, find-in-page, tiny steady-state bandwidth, correct sub-300 ms
interaction incl. CJK/IME), works-but-heavy for articles / infinite-scroll, and hits structural walls at
canvas/WebGL/video/heavy-churn (→ mandatory pixel-fallback). The DOM tier was built + productionized for the
GO/HYBRID classes (rrweb-record injection, `caps.Dom` / `--transport dom` fork, `dom_snapshot`/`dom_mutation`
wire, sandboxed-iframe client rebuild, cookie/MIME/SSRF-bounded `/proxy`, watertight INPUT-02 suppression,
client-side IME capture, REL-01 self-heal + CDP drift oracle), then live-hardened against the real
`ssbp --transport dom` binary (reconnect-blank + cross-origin-iframe-flood defects fixed).

**Deferred (accepted, tracked debt):** Phase 33 — DOM hybrid pixel-fallback + coexistence + full v1–v5
invariant re-verification (INV-09) + the reconstruction-attack-surface milestone security review (INV-10) —
is the **prerequisite gate before the DOM tier could merge to `main`** (D6.0-1 / D6.0-2; `MILESTONE-AUDIT.md`).

**Posture:** ADDITIVE-ONLY held — the DOM tier lives on branch `anvil/phase-31-dom-transport-feasibility-gate`
and is **NOT merged to `main`**; the shipped v1–v5 pixel product on `main` is intact and unregressed. Full
record: `MILESTONES.md` + `MILESTONE-AUDIT.md`.

## Last Shipped Milestone: v5.0 Transparent Clipboard Sync (2026-07-09)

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

The **v6.0 Semantic DOM Transport (Feasibility POC)** milestone **concluded HYBRID-ONLY** (2026-07-10, early
POC close): the keystone feasibility gate (GATE) + the GO/HYBRID-class DOM/ASSET/INPUT/REL requirements were
built + verified (Phases 31–32; DOM tier branch-only, additive, NOT merged to `main`); the contingent HYBRID
(pixel-fallback + coexistence) + INV (invariant re-verify + security review) requirements are **deferred as
accepted, tracked debt** (Phase 33 → D6.0-1/D6.0-2). DOM transport is a measured win for low-motion
document/text/dashboard/form content and hits structural walls at canvas/WebGL/video/heavy-churn. See
`MILESTONE-AUDIT.md` + `MILESTONES.md`.

The **v6.1 DOM Transport — Speed, Robustness & Clipboard** milestone is **COMPLETE (branch-experimental)**
(2026-07-11, phases 34–38, all qa-verified; verdict `complete`). The v6.0 branch-only DOM tier is now usable
for its GO/HYBRID classes: fast + SSRF-safe cookie-aware asset proxy (ASSET-03/04/05), payload-only snapshot
compression + reveal-on-first-non-blank first-paint (LOAD-01/02/03), bidirectional DOM-mode clipboard
(CLIP-05/06/07), and regression-locked stream robustness (REL-03/04/05); ADDITIVE-ONLY re-verified (INV-11).
Security `tech_debt` (no CRITICAL/HIGH; two MEDIUM DoS levers SEC-v6.1-1/2 → merge-gate). Branch-only, NOT
merged to `main`. See `MILESTONE-AUDIT.md` + `MILESTONES.md`.

### Active

**None active — v7.0 DOM-Tier Merge-Gate Hardening COMPLETE (MERGE-READY) 2026-07-11.** All 11 requirements
(HYBRID-01/02/03, DOS-01/02, FIX-01/02/03, INV-10, INV-09, MERGE-01) MET + independently qa-verified across
phases 39–43. The DOM tier is hardened + reconciled to shipped-opt-in; INV-09 GREEN, 2 HIGH exfil vectors
mitigated, INV-11 held. **Awaiting the co-driver:** execute the merge to `main` (`43-MERGE-RECIPE.md`: commit
branch + resolve 6 `.planning/*.md` take-branch conflicts + merge), then the next-milestone direction.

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
| **v6.1** DOM tier hardened for USABILITY, staying branch-experimental (not merged to `main`) | Co-driver: make the POC-proven DOM tier actually usable (speed / loading UX / clipboard / robustness) before spending the merge-gate hardening; ADDITIVE-ONLY preserved | Planned (v6.1) |
| **v6.1** Measure-first for every speed claim (a committed DOM UX/perf baseline precedes the speed build) | "Faster/smoother" must be a measured baseline→after result (Phase-8/11/21 discipline), not an assertion | Planned (v6.1) |
| **v6.1** Merge-gate hardening (INV-09 re-verify, INV-10 security review, HYBRID pixel-fallback) stays deferred debt | Usability wins ship first; the full invariant re-verify + attack-surface review remain the prerequisite before any `main` merge (D6.0-1/D6.0-2) | Deferred (v6.1) |
| **v7.0** DOM tier GRADUATES to `main` as an opt-in coexisting transport (merge-gate hardening) | Close the deferred merge-gate (HYBRID pixel-fallback, INV-09 re-verify, INV-10 security review, SEC-v6.1-1/2 DoS bounds) so the DOM investment reaches `main`; `ws-binary` stays default, pixel path byte-identical (INV-11) | In progress (v7.0) |
| **v7.0** Merge is co-driver-gated; DOM fails safe to pixel on any fidelity/mitigation gap (red-team F1/F3/F10) | main=590be32 diverged at 72ac7cb → 6 `.planning/*.md` conflicts take-branch, code clean, commit-first; a silently-broken mirror or unsanitized reconstruction is never served | In progress (v7.0) |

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
*Last updated: 2026-07-11 — **v7.0 DOM-Tier Merge-Gate Hardening COMPLETE (MERGE-READY)** (all 5 phases 39–43 independently qa-verified; INV-09 GREEN; INV-10 2 HIGH mitigated; INV-11 held; graduated to shipped-opt-in). The `git merge` branch→`main` is the co-driver's remaining gated act (`43-MERGE-RECIPE.md`). UNCOMMITTED. v1.0–v5.0 + v6.0-close docs on `main` (main=590be32); v6.1 + v7.0 on branch `anvil/phase-31-dom-transport-feasibility-gate`.*
