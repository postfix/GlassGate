---
gsd_state_version: 1.0
status: active
stopped_at: "CHECKPOINT 2026-07-10 — v6.1 Phase 35 (Asset Proxy Speed, ASSET-03/04/05) CONTEXT GATHERED (anvil-discuss-phase 35) + COMMITTED this session (co-driver-directed). Interactive discuss resolved 5 gray areas (all to recommended defaults): D-35-2 GLOBAL LRU asset cache keyed URL+hash(exact Cookie header) — public/no-cookie assets share one key (cross-session warm-cache win, baseline §6), cookie-bearing key per exact set (no cross-user leak), bypass on Set-Cookie/private|no-store/Vary, ETag revalidation, LRU byte-cap; D-35-3 no/empty Content-Type = sniff-and-restrict (DetectContentType→allowed passive type or 415, replaces today's relay-empty-CT); D-35-4 per-origin cookie cache TTL ~2-3s invalidate on nav/seen-Set-Cookie (amortize per-asset page.Cookies() CDP round-trip); D-35-5/G-35-asset05-fork SW-vs-rewrite REJECT for v6.1 (widens control-plane surface→deferred INV-10), optimize in-place rewrite; D-35-6 deterministic cookie-bearing local fixture proves no-leak/freshness. Also D-35-1 shared keep-alive client + per-hop CheckRedirect SSRF re-check (closes redirect gap, discharges O-v6.1-ssrf-per-hop) — pooling win ALREADY banked (baseline §3), value=SSRF closure; D-35-7 perf/domgate cross-session warm-cache probe + cookie-CDP-call counter. Records ledger-clean. phase_type=implementation, hard_bar/security_relevant/design_fork=true. Phase 34 was ALREADY committed 1107fa6 (prior STATE 'uncommitted' note was stale — corrected). NEXT (co-driver-gated): anvil-plan-phase 35."
last_updated: "2026-07-10T21:15:00.000Z"
last_activity: "2026-07-10 — anvil-discuss-phase 35: 35-CONTEXT.md + 35-DISCUSSION-LOG.md authored (5 gray areas, records ledger-clean) + committed this session; confirmed Phase 34 already committed 1107fa6."
progress:
  total_phases: 5
  completed_phases: 1
  total_plans: 1
  completed_plans: 1
  percent: 20
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-09)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's code,
storage, and downloads stay entirely inside server-side Chromium — the local endpoint only sees rendered
pixels and sends input. **(v6.0 POC explores an ALTERNATIVE local surface — a reconstructed inert DOM
instead of pixels — additive + experimental; it does NOT replace the pixel path.)**
**Current focus:** **v6.1 Phase 34 COMPLETE** (DOM-Transport UX/Perf Baseline, MEAS-03; architect-verified
`passed`, committed-ready + uncommitted). Next is the speed build — Phase 35 (Asset Proxy Speed) then Phase 36
(Loading UX), each scored against the just-committed baseline. The DOM tier stays branch-only, ADDITIVE-ONLY.

## Current Position

**Milestone: v6.1 DOM Transport — Speed, Robustness & Clipboard** — DEFINED, **pending co-driver roadmap
approval**. Making the v6.0 branch-only DOM tier usable for its GO/HYBRID classes: fast subresource loading,
smooth progressive DOM loading/first-paint, working bidirectional clipboard in DOM mode, robust streaming.
Grounded in observed pain running the real `ssbp --transport dom` binary + a code re-read (`/proxy` opens a
fresh client per asset + a per-asset cookie CDP round-trip + no cache; heavy uncompressed initial snapshot;
clipboard suppressed + unwired in `dom-client.js`).

**Authored this session:** `REQUIREMENTS.md` (14 reqs — MEAS-03, ASSET-03/04/05, LOAD-01/02/03, CLIP-05/06/07,
REL-03/04/05, INV-11; 100% mapped to phases 34–38) + `ROADMAP.md` (phases 34–38, Phase Details + Progress
table). An independent roadmap red-team (`G-v6.1-roadmap-redteam`, approve-with-folds, 11 findings) is folded:
programmatic clipboard selection (overlay/`inert`/suppress block native), paste-in needs `--isolation process`,
per-hop redirect SSRF re-check, cookie-scoped cache-leak guard, loopback-valid metrics, payload-only
compression, Service-Worker pre-registered REJECT, local-fixture regression.

**Scope (locked):** UX-focused, ADDITIVE-ONLY, branch-experimental — NOT merged to `main`; the v6.0 merge-gate
hardening (INV-09/INV-10/HYBRID) stays deferred debt (D6.0-1/D6.0-2). All planning artifacts uncommitted
(co-driver drives commits). The v6.0 DOM tier remains on branch `anvil/phase-31-dom-transport-feasibility-gate`.

## ▶ Next Up — Phase 35 CONTEXT gathered → plan Phase 35

**Phase 35 (Asset Proxy Speed, ASSET-03/04/05) CONTEXT GATHERED** (`anvil-discuss-phase 35`, interactive).
Deliverables on disk (UNCOMMITTED): `phases/35-asset-proxy-speed/35-CONTEXT.md` + `35-DISCUSSION-LOG.md`
(records ledger-clean; `design_fork:true` witnessed by `G-35-asset05-fork`).

**Decisions locked (all to recommended defaults):**
- **D-35-1** shared keep-alive `http.Client` on `*Server` + `CheckRedirect` re-applying scheme + `HostIsBlocked`
  per hop (closes the redirect-SSRF gap, discharges `O-v6.1-ssrf-per-hop`). Pooling win ALREADY banked
  (baseline §3 — nil-Transport shares `DefaultTransport` pool) → value = SSRF closure + no per-request alloc.
- **D-35-2** GLOBAL LRU asset cache on `*Server`, key = URL + hash(exact Cookie header): public/no-cookie
  assets share one key (cross-session warm-cache win, baseline §6), cookie-bearing key per exact set (no
  cross-user leak); bypass on `Set-Cookie`/`Cache-Control private|no-store`/`Vary`; ETag revalidation; LRU byte-cap.
- **D-35-3** empty upstream Content-Type = **sniff-and-restrict** (`DetectContentType` on ≤512 B prefix →
  allowed passive image/font type or 415) — replaces today's relay-empty-CT.
- **D-35-4** per-origin cookie-header cache TTL ~2-3 s, invalidate on nav + seen `Set-Cookie` (amortize the
  per-asset `page.Cookies()` CDP round-trip).
- **D-35-5 / G-35-asset05-fork** ASSET-05 SW-vs-rewrite = **REJECT for v6.1** (control-plane-origin SW widens
  client surface → deferred INV-10); optimize the in-place URL rewrite.
- **D-35-6** cookie correctness proven vs a **deterministic cookie-bearing local fixture** (no-leak/bypass/freshness).
- **D-35-7** `perf/domgate` gains a cross-session warm-cache probe + a cookie-CDP-call counter; scored
  baseline→after on deterministic loopback-valid counts (NOT latency).

**Committed this session (co-driver-directed):** Phase 35 CONTEXT (`35-CONTEXT.md` + `35-DISCUSSION-LOG.md`)
plus this STATE update. Phase 34 was found **already committed** at `1107fa6` (the prior "uncommitted" note
was stale — corrected). **NEXT (co-driver-gated):** `anvil-plan-phase 35`.

**Ordering (O-v6.1-baseline-gate — DISCHARGED):** baseline landed; Phases 35/36 score baseline→after.
Phase 37 (clipboard) independent of 35/36; Phase 38 (robustness + ADDITIVE-ONLY re-verify) closes, soft dep on 37.

## Shipped Milestones
- **v1.0 POC** — SHIPPED 2026-07-05 (phases 1–7).
- **v2.0 Streaming Performance & WebRTC** — SHIPPED 2026-07-06 (phases 8–14).
- **v3.0 Session Persistence via Isolated Contexts** — SHIPPED 2026-07-07 (phases 15–20).
- **v4.0 Adaptive Tile Streaming (KasmVNC-inspired)** — SHIPPED 2026-07-08 (phases 21–26). 1 accepted v4.1
  debt (O26-B). See `MILESTONE-AUDIT.md`.
- **v5.0 Transparent Clipboard Sync** — SHIPPED 2026-07-09 (phases 27–30), COMMITTED `2d4138f`. 1 accepted
  residual (S30-1 pastejacking → future DLP milestone). See `MILESTONE-AUDIT.md`.
- **v6.0 Semantic DOM Transport (Feasibility POC)** — CONCLUDED AS POC 2026-07-10 (phases 31–32 built +
  committed on branch `698163f`; Phase 33 deferred as accepted debt D6.0-1/D6.0-2). Gate verdict HYBRID-ONLY;
  DOM tier branch-only, NOT merged to `main`. See `MILESTONE-AUDIT.md`.

## Tracked debts / carry-forward (non-blocking)
- **O26-B (v4.1 tracked debt).** Worst-case full-frame tile envelope Payload breaches the 1 MiB
  `SetReadLimit` at ≥2560×1440; shipping browser sets no read limit → no desync. Fix v4.1: chunked manifest.
  Details: `26-SECURITY-REVIEW.md`, `MILESTONE-AUDIT.md`.
- **S30-1 pastejacking residual (v5.0, accepted → future DLP milestone).** A malicious isolated page can put
  text on the local clipboard on copy. Native-equivalent, text/plain-only, CLIP-02-capped, logged. Mitigation
  home: the deferred DLP/content-policy milestone.
- **v6.0 DOM-tier deferred hardening (accepted → future DOM-hardening milestone).** D6.0-1: Phase 33 —
  automatic pixel-fallback (canvas/WebGL/`<video>`/cross-origin-iframe/closed-shadow-DOM detector) + `caps`
  coexistence + full v1–v5 invariant re-verification (INV-09). D6.0-2: the reconstruction-attack-surface
  milestone security review (INV-10; surface enumerated in `31-SUMMARY.md`). D6.0-3: client IME composition-
  forward browser UAT (code-verified). D6.0-4: `cmd/ssbp/main.go` doesn't close live sessions on exit
  (orphans browsers under non-default `--isolation process`; one-line fix). D6.0-5: Service-Worker `/proxy`
  interception design option. **Prerequisite before the DOM tier could merge to `main`.** See `MILESTONE-AUDIT.md`.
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

Session 2026-07-10 (close + kickoff): grounded state (Phase 32 was already COMMITTED `698163f`, correcting
the stale "uncommitted" note); surfaced that v6.0 was still open (Phase 33 unbuilt) when anvil-new-milestone
was invoked. Co-driver chose **close v6.0 early as a feasibility POC** (record deferred Phase 33 as accepted
debt). Authored the abbreviated close: MILESTONE-AUDIT (verdict concluded_as_poc, HYBRID-ONLY), MILESTONES
v6.0 entry, ROADMAP (31/32 done, 33 deferred), PROJECT (concluded-milestone record + Validated + Active
cleared), REQUIREMENTS disposition banner + resolved obligation/assumption, docs/ARCHITECTURE Experimental
DOM Transport section. Re-grounded in code: both build legs compile; DOM tier present + additive + main-
untouched. NEXT: gather the new milestone goal from the co-driver → REQUIREMENTS → ROADMAP.
