---
author: architect
responsible: architect
emitted_at: 2026-07-08T16:40:00.000Z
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

## v2.0 Streaming Performance & WebRTC — SHIPPED 2026-07-06

**Goal:** Cut streaming latency/bandwidth/CPU on a measured, incremental path
(binary WS transport + codec tuning), then land a coexisting **WebRTC** VP8 media
pipeline as the high-performance primary — with the WS transport retained as the
always-available fallback.

**Phases (7, all verified — 8–14):**

8. Performance Instrumentation & Baseline — `internal/metrics` + frozen base64 baseline + WebRTC CPU budget + PERF-04 latency hook.
9. Binary Frame Transport (Option B) — `stream.Sink` seam + `WSBinarySink` + `caps` handshake; ~33% fewer wire bytes; the permanent fallback.
10. Codec Tuning — `internal/codec` jpeg/webp (cgo libwebp, build-tag); measured default = jpeg (webp opt-in).
11. WebRTC Feasibility Gate — JPEG→VP8 transcode measured GO (p95 26.2 ≤ 33.33 CPU-ms/frame); ceiling + cap 4.
12. WebRTC Server Transcode & Lifecycle — `internal/webrtc` per-session pion VP8 track + transcode + keepalive + RTCP + enforced cap + `stopWebRTC`; loopback-decode + leak proven.
13. WebRTC Signaling, Negotiation & Client — server-offer SDP/ICE over the existing WS + Connected-gated sink swap + browser `<video>` + WS fallback + CLI knobs + falsifiable latency (GAP #2).
14. Invariant Re-verification & Leak Audit — v1.0 invariants re-verified (-race, both build legs); six-trigger WebRTC leak matrix; no SPEC §20 regression.

**Requirements:** 20 v2.0 requirements (PERF-01..05, XPORT-01..05, CODEC-01..03, RTC-01..05, INV-01..02), 100% mapped + verified.

**Verdict:** COMPLETE (`MILESTONE-AUDIT.md`) — WebRTC ships end-to-end (real-browser
`<video>` renders live VP8; `--webrtc=false` falls back to the WS canvas), proven by
an in-process pion loopback, a Go-pion-client-over-WS E2E, and a real headless-Chromium
smoke. Both build legs green; `-race` clean.

**Performance (measure-first, `perf/BENCHMARKS.md`):** binary WS ~33% fewer wire bytes;
JPEG→VP8 transcode p95 26.2 ms/frame (< 33.33 budget); WebRTC receiver jitter-buffer
latency ~9 ms/frame @13fps (localhost). Default codec jpeg (webp opt-in).

**Security:** `pass_with_debt` (`MILESTONE-SECURITY-REVIEW.md`) — no blocker; 2 findings
fixed in-milestone (unbounded pre-answer ICE buffer; reconnect Conn-orphan/cap leak),
1 clarified (`--webrtc` help), 3 accepted as SPEC §22 prod hardening (ICE local-IP
disclosure, ICE UDP egress, PLI keyframe amplification).

**Stack added:** `pion/webrtc/v4` v4.2.16 (pure Go) · cgo `libvpx` (VP8) + `libwebp`
(WebP), build-tag isolated so the `CGO_ENABLED=0` WS/JPEG fallback stays shippable.

**Accepted debt carried forward (SPEC §22):** v1.0 debt (SSRF rebinding TOCTOU, WS
Origin check, `/debug` exposure) unchanged · WebRTC ICE local-IP disclosure + UDP
egress (needs SettingEngine IP filter / mDNS / per-session netns) · PLI-flood rate
limiting · no live Chromium-crash watcher (sweeper reaps) · rigorous `tc netem`
cross-transport wall-clock glass-to-glass (shared-clock harness).

## v3.0 Session Persistence via Isolated Contexts — SHIPPED 2026-07-07

**Goal:** Give every session a clean, isolated browser context, and persist per-user
browser state (cookies + per-origin localStorage) to an encrypted SQLite store keyed
by an opaque restore token, so a returning user's session is restored — persistence
off by default (no key → the ephemeral POC posture is unchanged).

**Phases (6, all verified — 15–20):**

15. Isolated Contexts & Origin Tracking — dual-mode isolation (`browser.isolation`
    shared default / process), per-context download quarantine, origin-tracking
    (ISO-04) + the capture/restore hook seam. **Design fork resolved by the
    co-driver**: support both modes, default shared, for resource efficiency
    (overriding the seed's incognito-only intent).
16. State Capture & Restore Mechanics — `browserstate.BrowserState` (all-origin
    cookies + per-origin localStorage) + `browser.Capture`/`Restore`, proven via a
    controlled httptest fixture round-trip into a fresh incognito context.
17. Persistence Integration & Lifecycle — `persistence.Store` seam, graceful
    liveness-gated `captureOnClose`, the `s.ctx`-bound periodic `snapshotLoop`,
    restore-on-create (atomic pre-registration); functional-equivalence E2E proven.
18. Encrypted Persistent Store (SQLite + AES-GCM) — `persistence.SQLiteStore`
    (pure-Go `modernc.org/sqlite`), AES-256-GCM at rest (fresh nonce/record, token
    as AAD), fail-closed key handling, token issue/present (`ggrt` cookie), bounded
    retention (TTL + cap).
19. Persistence Threat Model & Hardening — `docs/persistence-threat-model.md`
    (posture inversion, co-located key, bearer-token theft, nonce management);
    M1-hash-PK hardening (`hash(token)` as the DB primary key); adversarial
    verification (no client/log leak, forged-token scoping, entropy, fail-closed).
20. Invariant Re-verification & Leak Audit — full v1/v2 suite green against v3.0
    HEAD (both build legs); six-trigger leak matrix incl. the named `snapshotLoop`
    goroutine + DB-handle no-leak; no SPEC §20 regression.

**Requirements:** 18 v3.0 requirements (ISO-01..04, STATE-01..04, STORE-01..03,
PSEC-01..04, INV-03..04), 100% mapped + verified.

**Verdict:** COMPLETE (`MILESTONE-AUDIT.md`) — dual-mode isolation ships (shared
default, process selectable); capture/restore round-trips cookies + localStorage
through an encrypted store; persistence is off unless an operator configures a key.
Both build legs green; `-race` clean; full v1/v2 invariant suite re-verified.

**Security:** independent review across every phase (0 HIGH surviving at close) —
MED-1 (shared-mode download size-cap bypass) fixed in Phase 15; H1 (session
fixation via unknown-token adoption) + M1-hash-PK (plaintext replayable token PK)
fixed in Phases 18–19; F1 (unbounded capture/restore Eval → sweeper wedge) fixed
in Phase 17. Milestone-close review (full v3.0 diff): **MILESTONE SOUND**, 0
HIGH/MEDIUM. See `docs/persistence-threat-model.md` for the accepted residual
risks (co-located key, bearer-token theft, shared-mode crash blast radius).

**Stack added:** `modernc.org/sqlite` v1.53.0 (pure-Go, cgo-free) · stdlib
`crypto/{aes,cipher,rand,sha256}`.

**Design fork (resolved, not a deviation):** the original seed specified incognito
contexts as the sole isolation mechanism. During discuss-phase-15 the architect
recommended keeping the existing ephemeral-profile/process-per-session model
(zero rewrite, invariants unchanged). **The co-driver overruled this**: support
BOTH modes, default to `shared` (one process + N incognito contexts) to save
server resources. This grew Phase 15's scope (the shared-mode download-quarantine
fix became load-bearing, not optional) and introduced a new residual risk (shared
crash blast radius), accepted and documented, mitigated by persistence itself
(a crashed session's state is restorable).

**Accepted debt carried forward (SPEC §22):** v1.0 + v2.0 debt unchanged ·
off-host/KMS key management (the persistence key is co-located on the appliance) ·
real authentication/accounts (replacing the opaque restore token) · token binding
(client IP/UA/device) · restore-token/persisted-state management UI · sessionStorage
/IndexedDB persistence · shared-mode crash blast radius (mitigated by persistence,
not eliminated) · cross-Chromium-major-version state portability.

## v4.0 Adaptive Tile Streaming (KasmVNC-inspired) — SHIPPED 2026-07-08

**Goal:** Add a coexisting KasmVNC-inspired adaptive **dirty-tile** transport on the
`session.FrameSink` seam — measured head-to-head against the existing transports and, on the
pinned criteria, made the **default for document content** (clarity + no-freeze the durable win;
bandwidth conditional) — with WebRTC/VP8 reserved for detected video and the WS transports retained
as the escape hatch, every v1/v2/v3 safety invariant preserved.

**Phases (6, all verified — 21–26):**

21. Tile-Transport Measurement Gate — hermetic pure-Go corpus replay measured change-rate + colour-split + encode/decode/hash CPU vs the Phase-11 ceiling; gate ADJUST → build (validated params: 256×256 tiles, threshold 256, mixed PNG/JPEG classifier, near-lossless PNG capture, concurrency cap ~3).
22. Tile Sink Core — `internal/tile.Sink` (decode → 256-tile → FNV-1a-64 diff → ≤256-colour classify → encode changed tiles → bounded LRU dedup cache `dedupCap=512`); decoded-image PNG/JPEG encode (both legs) + optional cgo webp.
23. Wire Format, Client Compositor & Negotiation — one `FrameEnvelope{Meta,Payload}` per frame; `caps.Tile` negotiation + fallback; bounds-checked client compositor; canvas pinned to server dims; WIRE-05 periodic full-tile refresh (drop self-heal). 4 requireChromium E2E.
24. Adaptive Video-Mode Switch — server-driven hysteresis tile↔WebRTC hand-off (real pion `-race`); stays-on-tile on `ErrAtCapacity` (respects the concurrent cap); revert-to-tile with `ForceKeyframe`.
25. Measured Comparison & Default-Transport Decision — `perf/cmd/tilecompare` + committed `perf/tile-comparison.{json,md}`; ratified decision `D-v4.0-transport-default` = tile-as-default (4 pinned criteria met); `config.Defaults` + `configs/ssbp.yaml` flipped auto→tile, escape hatch intact.
26. Invariant Re-verification & Leak Audit — v1/v2/v3 invariants re-verified under the tile default (both legs, `-race`); six-trigger tile leak matrix (video-mode detector reap + dedup-bounded + baseline-cleared + Chromium/DB reclamation); SPEC §20 no regression; O24-1 closed.

**Requirements:** 17 v4.0 requirements (MEAS-01..02, CAP-01, TILE-01..04, WIRE-01..05, ADAPT-01, PERF-06..07, INV-05..06), 100% mapped + verified.

**Verdict:** COMPLETE (`MILESTONE-AUDIT.md`) — tile ships as the shipped default for document
content, measured-and-ratified, with the adaptive WebRTC-on-video hand-off and the WS escape hatch;
all v1/v2/v3 invariants preserved and re-verified. Both build legs green; `-race` clean; the cgo-free
leg streams the tile transport. Phase 26 independent QA `pass_with_debt`.

**Performance / decision (measured, `perf/tile-comparison.{json,md}`):** text SSIM tile 0.9997 ≥
ws-binary 0.9979; partial-repaint changed-tile bytes 92.3% win; no-freeze drop-convergence PASS;
server CPU p95 17.8 ≤ 33.333 ms/frame at cap 3. Honest residual: tile loses bytes on high-motion
(scroll/navigate) — mitigated by the WebRTC hand-off.

**Security:** `tech_debt` (`.planning/phases/26-invariant-reverification-leak-audit/26-SECURITY-REVIEW.md`)
— independent review of the full v4.0 tile diff (phases 21–26); no HIGH/CRITICAL; core isolation
invariant + UI-01 HOLD under the tile default; WIRE-04 manifest bounds-check sanitized, tile decode DoS
bounded (`maxFrameDim=16384` + pinned-dims), dedup cache bounded, transport-selection D-02 enforced,
single-writer intact, SSRF unreachable from the tile path. One new low (S-1, resize/decode memory
amplification) + O26-B (low, DoS-benign) + four info; all accepted/tracked.

**Stack added:** none — the tile transport is pure-Go stdlib (`image/png`, `image/jpeg`, `hash/fnv`,
`container/list`); optional cgo `libwebp` reuses the v2.0 build-tag isolation. The `CGO_ENABLED=0`
leg streams tile unchanged.

**Accepted debt carried forward:**
1. **O26-B (v4.1)** — worst-case full-frame tile envelope Payload > 1 MiB `SetReadLimit` wire budget at
   ≥2560×1440; the shipping browser (no read limit) does not desync — a wire-budget/INV-05-contract gap +
   memory cost, not a functional break. Fix in v4.1: chunked multi-envelope manifest (preferred) / raise
   the tile read limit / cap-downscale the tile-mode viewport (S-1 shares this cap).
2. **Dynamic per-region quality + downscale lever (v4.1)** — deferred per red-team M3 (Out of Scope).
3. v1.0 + v2.0 + v3.0 SPEC §22 debt unchanged — carried forward, no new regression.

**Process hygiene (harness, not product — milestone-close cleanup, does not affect the verdict):**
anvil-cc schema + witness drift (committed 08–25 envelopes predate the current terminal schema;
`ledger witnesses` MISSING/UNWITNESSED per-phase worker gates across 21–26) — migrate faithfully OR fix
validator grandfathering; do NOT run `state reconcile`. Phase-26 artifacts already conform. Plus the
gofmt-version sweep (Go 1.26 re-aligns untouched files) and correcting O26-B's overstated impact wording.


## v5.0 Transparent Clipboard Sync — SHIPPED 2026-07-09

**Goal:** Transparent bidirectional plain-text clipboard so copy/paste through the gateway is
indistinguishable from a native page — text copied inside the isolated page reaches the user's LOCAL OS
clipboard, and local text pastes into the isolated page firing the site's OWN `paste` handler (`isTrusted`).
Pure CDP / pure-Go → both build legs; no OS clipboard binary.

**Phases (4, all qa-verified — 27–30):**

27. Clipboard Channel + Local→Remote Paste — additive `clipboard_paste`/`clipboard_content` pair + 256 KiB
    bound + `clipboard.enabled`/`caps.clipboard` flag; CLIP-04 buffer-isolation gate (resolved Option 1:
    effective only under `process` isolation); client SOLE-paste-driver (suppress forwarded Ctrl+V);
    server grant + seed + DEDICATED Ctrl+V so the site's own paste fires (`isTrusted`).
28. Remote→Local Copy — per-page capture-phase `copy`/`cut` hook + `writeText`/`ClipboardItem` interception
    (modern Copy buttons); client `writeText` to the local OS clipboard (retry-on-focus, UI-01 opaque-string).
29. Bidirectional Hardening — wire normalization (canonical LF / valid-UTF-8 / control-strip / 256 KiB
    rune-safe truncation-with-marker) both directions; self-echo kept suppressed at the JS `__ggClipSeedGuard`
    source + a gesture-bypass one-shot client guard (NO value-equality dedup — would false-positive on re-copy).
30. Isolation Regression & Security Gate — v1–v4 invariants re-verified under clipboard; copy-hook goroutine
    named in the six-trigger leak matrix; cross-session copy isolation E2E; SPEC §20 no-regression;
    pastejacking residual S30-1 recorded as accepted.

**Requirements:** 12 v5.0 requirements (CLIP-01..04, PASTE-01/02, COPY-01/02, NORM-01/02, INV-07/08), 100% mapped + verified.

**Verdict:** COMPLETE — transparent bidirectional plain-text clipboard ships, confined to process isolation,
with every v1–v4 invariant preserved and re-verified. Both build legs green; full suite `-race -p 1` EXIT 0.

**Structural finding (NORM-02):** an echo storm is impossible in the gesture-driven architecture
(client→server paste is gesture-only; server→client copy is event-only; the two clipboards are distinct;
no clipboard-change watcher). The one real self-echo (the paste seed) is suppressed at its JS source.

**Security:** `pass_with_accepted_residual` (`30-SECURITY-REVIEW.md`) — one MEDIUM accepted (S30-1,
copy-out pastejacking: native-equivalent, `text/plain`-only, CLIP-02-capped, logged direction+size = the
DLP seam). No HIGH. DLP/content policy explicitly a future milestone.

**Stack added:** none — the clipboard bridge is pure CDP/Go (go-rod `page.Expose` +
`Page.addScriptToEvaluateOnNewDocument` + `Input.dispatchKeyEvent` + `navigator.clipboard`). The
`CGO_ENABLED=0` leg runs the clipboard path unchanged.

**Accepted debt carried forward:**
1. **S30-1 (future DLP milestone)** — copy-out pastejacking residual; mitigation home = DLP/content-policy
   milestone (changes the transparent contract). Logged direction+size is the attachment seam.
2. v1.0–v4.0 SPEC §22 debt + O26-B (v4.1) unchanged — carried forward, no new regression.

## v6.0 Semantic DOM Transport (Feasibility POC) — CONCLUDED AS POC 2026-07-10

**Goal:** A gate-first *feasibility POC* — can a JS-heavy, interactive SPA be transparently reconstructed on
the thin client by serializing the server-rendered DOM (rrweb-anchored) and streaming mutations, instead of
pushing pixels? Answer with measurement; ADDITIVE-ONLY (pixel path stays the default, main, unchanged line);
fidelity-first, isolation-hardening deferred; honestly conclude GO / NO-GO / HYBRID-ONLY.

**Disposition:** **CONCLUDED AS FEASIBILITY POC (early close, co-driver decision 2026-07-10).** The core
deliverable — the feasibility gate — is complete and answered the question. The contingent Phase 33 (hybrid
pixel-fallback + coexistence + full invariant re-verification + milestone security review) is **deferred as
explicit, accepted, tracked debt to a future DOM-hardening milestone** — NOT shipped. This is an honest
conclusion of a gate-first POC, not a full-transport ship.

**Phases (3 planned — 31–33; 2 built, 1 deferred):**

31. DOM-Transport Feasibility Spike & Gate — COMPLETE. Minimal end-to-end slice (rrweb-record injection →
    single-writer WS → sandboxed-iframe rebuild → `/proxy` asset route) measured on a named public SPA corpus
    against a **pre-registered, git-timestamped rubric**. Verdict `D-31-gate = HYBRID-ONLY`; REL-02 fork
    resolved `REL-01-sufficient` at the gate (60 s storm reached steady state, drift 0). Pixel path proven
    unregressed in-gate (GATE-01a). Branch-isolated.
32. DOM Producer, Asset Proxy & Reliable Delivery — COMPLETE (`G-32-verify: pass_with_debt`, architect
    integration-verification). Productionized the GO/HYBRID classes: cookie/MIME/SSRF-bounded `/proxy`
    (ASSET-02), watertight capture-phase INPUT-02 suppression, client-side IME composition capture, REL-01
    content-hash self-heal + CDP `DOMSnapshot` drift oracle, slimDOM. Live-hardened vs the real `ssbp
    --transport dom` binary: F-32-reconnect (reload→blank) + F-32-iframe-flood (cross-origin ad-iframe
    recorder flood 1206→1) FIXED; F-32-leak correctly WITHDRAWN as a tooling-churn misdiagnosis.
33. Hybrid Fallback, Coexistence & Invariant Re-verification — **DEFERRED (accepted debt D6.0-1).** The
    NEW DOM content-type detector → automatic pixel-fallback for canvas/WebGL/`<video>`/cross-origin-iframe/
    closed-shadow-DOM; `caps`-negotiated coexistence; full v1–v5 invariant re-verification with the DOM tier
    present (INV-09); the milestone security review of the enumerated reconstruction attack surface (INV-10).
    **Prerequisite gate before the DOM tier could ever merge to `main`.**

**Requirements:** 20 v6.0 requirements (GATE-01/01a/02/02a/03, DOM-01..04, ASSET-01/02, INPUT-01/02,
REL-01/02, HYBRID-01/02, INV-09/10). Keystone GATE + GO/HYBRID-class DOM/ASSET/INPUT/REL groups **MET**
(Phases 31–32); HYBRID + INV groups **DEFERRED** (Phase 33). See `REQUIREMENTS.md` traceability +
`MILESTONE-AUDIT.md`.

**Verdict:** CONCLUDED AS POC (`MILESTONE-AUDIT.md`, verdict `concluded_as_poc`) — the transparent-SPA
feasibility question is answered with committed measurement (**HYBRID-ONLY**): DOM transport is a measured
win for low-motion document/text/dashboard/form content (crisp selectable text, find-in-page, tiny bandwidth,
correct sub-300 ms interaction incl. CJK/IME), works-but-heavy for articles/infinite-scroll, and hits
structural walls at canvas/WebGL/video/heavy-churn (→ mandatory pixel-fallback, deferred). Both build legs
green; pixel path unregressed (`TestTileBrowserPixelCorrectVsWSBinary` PASS).

**Branch / merge posture:** the DOM tier lives on `anvil/phase-31-dom-transport-feasibility-gate` and is
**NOT merged to `main`** (ADDITIVE-ONLY). `main` carries the intact, unregressed v1–v5 pixel product. Merge
is gated on the deferred Phase 33 (D6.0-1) + the security review (D6.0-2).

**Security:** DEFERRED as accepted debt (D6.0-2) per the locked FIDELITY-FIRST directive. The reconstruction
attack surface (CSS-exfil, auto-fetch beacons, handler attrs, `javascript:`/`data:` URLs, `<meta refresh>`,
`<form action>`, SVG active content, mXSS, `/proxy` egress) is **enumerated** (`31-SUMMARY.md` + INV-10); the
one mandatory day-one measure — the sandboxed-iframe no-`allow-scripts` rebuild (UI-02) — is built and holds.
No independent milestone-close security audit was run; it is the deferred DOM-hardening milestone's charter.

**Stack added:** none new to Go — the DOM tier is pure-Go/CDP (go-rod `EvalOnNewDocument`+`page.Expose`
injection, the existing single-writer WS + `caps` negotiation, stdlib `net/http` `/proxy`) + a pinned client
`@rrweb/record`/`@rrweb/replay` 2.1.0 bundle. Both build legs (cgo + `CGO_ENABLED=0`) compile and run the DOM
path.

**Accepted debt carried forward:**
1. **D6.0-1 (Phase 33)** — DOM hybrid pixel-fallback + coexistence + full invariant re-verification (INV-09);
   prerequisite before any merge of the DOM tier to `main`. Folds D32-1 (intrinsically heavy HYBRID article
   initial-snapshot → mitigated by coexistence, not a snapshot trick).
2. **D6.0-2 (DOM security review — INV-10)** — enumerated reconstruction attack surface + sanitization / CSP
   / `/proxy`-origin allow-listing; the deferred fidelity-first close (companion to the v5.0 S30-1 DLP home).
3. **D6.0-3 (D32-2)** — client IME composition-forwarding synthetic-event browser UAT (code-verified today).
4. **D6.0-4 (D32-4)** — `cmd/ssbp/main.go` doesn't close live sessions on exit (orphans browsers under the
   non-default `--isolation process`; benign under default `shared`). One-line latent fix.
5. **D6.0-5 (D32-5)** — Service-Worker `/proxy` subresource interception as a candidate for server-side
   `rewriteAssetURLs`; fold into the hardening asset pass (does not solve JS-churn fidelity).
6. v1.0–v5.0 debt unchanged — O26-B (v4.1 chunked-manifest), S30-1 (v5.0 pastejacking → DLP), and the v1–v5
   SPEC §22 carry-forward. No new regression (DOM tier is additive + branch-only).

## v6.1 DOM Transport — Speed, Robustness & Clipboard — COMPLETE (branch-experimental) 2026-07-10

**Goal:** Make the v6.0 branch-only DOM tier *usable* for its GO/HYBRID content classes — fast + safe
subresource loading, smooth progressive DOM loading / first-paint, working bidirectional clipboard in DOM
mode, and robust streaming — UX-focused, **ADDITIVE-ONLY**, branch-experimental (NOT merged to `main`), pixel
path byte-for-byte unchanged (INV-11). The v6.0 merge-gate hardening (INV-09/INV-10/HYBRID) stays deferred debt.

**Phases (5, all qa-verified — 34–38):**

34. DOM-Transport UX/Perf Baseline & Gate — committed loopback-valid baseline (`34-BASELINE.md` + `34-results/`);
    per-class first-paint / snapshot-bytes / subresource waterfall / steady bytes+CPU / reconnect; MEASURE-ONLY,
    prod `/proxy` byte-identical. (`G-34-baseline-gate`)
35. Asset Proxy Speed — shared keep-alive `http.Client` + **per-hop redirect SSRF re-check** (`proxyCheckRedirect`,
    discharges `O-v6.1-ssrf-per-hop`); global cookie-safe LRU cache (key = URL+sha256(exact Cookie), bypass floor,
    ETag revalidation, lock-guarded expiry); sniff-and-restrict empty CT; amortized per-origin cookie fetch
    (TTL+singleflight). Measured 5→0 cross-session redundant, 5→1 cookie-CDP. ASSET-05 SW = pre-registered REJECT.
    (`G-35-verify`; +F-35 revalidate-race gap-closed)
36. DOM Loading UX & First-Paint — payload-only raw-DEFLATE `dom_snapshot` compression (`enc` + `caps.domDeflate`,
    client `DecompressionStream`; envelope/WS compression forbidden = INV-11); loading state + reveal-on-first-non-blank.
    Measured −76%/−94% wire-byte; loopback first-paint latency = noise (qa sign-flip-proven; wire-byte is the
    loopback-valid proxy). (`G-36-verify`)
37. Clipboard in DOM Mode — spike-first-confirmed copy-out via programmatic selection (`caps.dom`, either isolation,
    no layer relaxed) + paste-in reusing the v5.0 `isTrusted` mechanism unchanged (`ClipboardEffective`/process-only,
    inert under `shared`). F-37 silent-dead-paste bug found+fixed+regression-locked. (`G-37-verify`)
38. Stream Robustness & ADDITIVE-ONLY Re-verification (closes) — reconnect + iframe-flood regression-locked
    (qa mutation-proven non-vacuous, `SnapshotEvents` 396-vs-1); storm graceful (cap-16 mailbox); bounded drift
    recovery (`dom_resnapshot`→`dom.Resync`, debounced+capped); F-38 early-debounce bug found+fixed. INV-11 subset
    re-verify: pixel smoke + both legs + full suite green; INPUT-02/ASSET-02/UI-02/INV-07 preserved. (`G-38-verify`)

**Requirements:** 14 v6.1 requirements (MEAS-03, ASSET-03/04/05, LOAD-01/02/03, CLIP-05/06/07, REL-03/04/05,
INV-11), 100% mapped to phases 34–38, all MET + independently qa-verified. INV-09/INV-10 out of scope (deferred
merge-gate D6.0-1/D6.0-2).

**Verdict:** COMPLETE (branch-experimental) (`MILESTONE-AUDIT.md`, verdict `complete`) — the branch DOM tier is
now usable for GO/HYBRID content; each phase engineer-built then independently qa-gated (full suite BOTH legs
re-run). The spine caught three real bugs (F-35 `-race` data race, F-37 silently-dead DOM paste-in, F-38 early
debounce); the two correctness defects were gap-closed with defending tests, theoretical/low-value gaps tracked.
Both build legs green; pixel path byte-identical (`TestTileBrowserPixelCorrectVsWSBinary` PASS both legs).

**Branch / merge posture:** the DOM tier lives on `anvil/phase-31-dom-transport-feasibility-gate` and is **NOT
merged to `main`** (ADDITIVE-ONLY). `main` carries the intact, unregressed v1–v5 pixel product. Merge is gated on
the deferred DOM-tier hardening (INV-09/INV-10 + the two v6.1 MEDIUM DoS items below).

**Security:** `tech_debt` (`38-SECURITY-REVIEW.md`, `G-v6.1-security`) — no CRITICAL/HIGH; core posture holds
(per-hop redirect SSRF closed, cache cross-user/cross-site leak-safe, sniff blocks active content, clipboard gates
airtight, INV-11/INV-07 preserved). Two MEDIUM new-surface DoS levers tracked as merge-gate debt: **SEC-v6.1-1**
(LOAD-01 decompression amplification — unbounded client inflate + server snapshot size) and **SEC-v6.1-2**
(`dom_resnapshot` has no server-side rate-limit; DOM analog of the §22 PLI-flood family). Both bounded to the
attacker's own session, must-fix-before-merge. 3 low/info residuals (public-asset cross-session share = native
CDN-equivalent; text/css+svg = deferred INV-10; `/proxy` DNS-rebind TOCTOU = §22).

**Stack added:** none new — pure-Go stdlib (`compress/flate`, `crypto/sha256`, `container/list`, `net/http`
keep-alive) + Web-native client APIs (`DecompressionStream`, `caretRangeFromPoint`/`Range`, `navigator.clipboard`);
the v5.0 clipboard mechanism reused unchanged. Both build legs (cgo + `CGO_ENABLED=0`) compile + run the DOM path.

**Accepted debt carried forward:**
1. **DOM-tier merge-gate** (prerequisite before any merge to `main`): D6.0-1 (Phase 33 hybrid fallback +
   coexistence + INV-09 full re-verify), D6.0-2 (INV-10 reconstruction-surface security review), **SEC-v6.1-1**
   (decompression-amplification bound), **SEC-v6.1-2** (`dom_resnapshot` server-side rate-limit); D6.0-3/4/5 unchanged.
2. **v6.1 info residuals** — F-QA-36-1 (client-JS async-ordering + theoretical concurrent-inflate ordering,
   unreachable + REL-01 self-heals), F-QA-36-2 (no 36-PLAN; CONTEXT was plan-of-record), F-QA-38-1 (REL-05 cap-path
   coverage, blocked on absent JS unit harness), F-QA-38-2 (pre-existing gofmt drift in two v6.1-untouched files).
3. v1.0–v6.0 debt unchanged — O26-B (v4.1 chunked-manifest), S30-1 (v5.0 pastejacking → DLP), the v1–v5 SPEC §22
   carry-forward. No new regression (DOM tier additive + branch-only).

## v7.0 DOM-Tier Merge-Gate Hardening — COMPLETE (MERGE-READY) 2026-07-11

**Goal:** Close every prerequisite that gates merging the branch-experimental DOM transport tier into `main`,
so it graduates to a first-class **opt-in** (`--transport dom`) main-line coexisting transport — lifting the
ADDITIVE-ONLY / branch-only constraint held since v6.0. `ws-binary` stays the default; the pixel path stays
byte-for-byte identical (INV-11).

**Phases (5, all built + independently qa-verified — 39–43):**

39. Hybrid Fallback & Coexistence — server-side NO-GO detector (`internal/dom/detect.go`: CDP `DOMSnapshot`
    node-count divergence pierces declarative+imperative closed shadow DOM, F3; + element scan for
    canvas/WebGL/`<video>`/viewport-dominant cross-origin iframe) → F2-safe mid-session DOM→pixel swap
    (`internal/server/hybrid_fallback.go`, stop-outgoing-first + composed teardown, no leak, no reconnect) →
    signal-agnostic boolean `contentGate` hysteresis; fail-safe, 0 false-pos/0 false-neg (`G-39-verify`).
40. DoS Hardening & Latent Fixes — 8 MiB decompression cap both tiers (over-cap → pixel fallback; Wikipedia
    passes, 64 MiB bomb aborts; DOS-01), NON-BLOCKING per-connection `dom_resnapshot` token-bucket
    (`dom_resnapshot_limiter.go`; DOS-02), `Manager.CloseAll` on exit (FIX-01), IME composition UAT (FIX-02),
    typed SW `/proxy` REJECT (FIX-03) (`G-40-verify`).
41. Reconstruction Attack-Surface Security Review & Mitigations (INV-10) — independent 19-row enumeration; **2
    HIGH exfil vectors mitigated** (CSS-exfil, `<object data>` beacon) via a load-bearing DOM-only CSP
    (`web/browser.html`) + producer sanitization (`internal/dom/dom.go`), proven non-vacuous (clientHits
    1→0); fail-safe; UI-02 re-proven; F-39 fixed (`G-41-review`, `G-41-verify`).
42. Full Invariant Re-verification & Leak Audit (INV-09) — full v1–v6 suite re-verified with the DOM tier
    present, both legs (0 FAIL/0 SKIP); six-trigger leak matrix clean (all DOM-tier goroutines reaped); SPEC
    §20 no regression (`G-42-verify`; **INV-09 GREEN**, discharges `O-v7.0-inv09-before-merge`).
43. Merge to `main` & Graduation (closes) — package framing reconciled to shipped-opt-in (`D-43-plumbing-retain`),
    `docs/ARCHITECTURE.md` + flag help updated (graduated + known gaps + fail-safe), merge recipe
    git-reconfirmed (6 `.planning/*.md` take-branch conflicts + code clean + not-ff) (`G-43-verify`).

**Requirements:** 11 v7.0 requirements (HYBRID-01/02/03, DOS-01/02, FIX-01/02/03, INV-10, INV-09, MERGE-01),
100% mapped to phases 39–43, all MET + independently qa-verified.

**Verdict:** COMPLETE — MERGE-READY (`MILESTONE-AUDIT.md`, verdict `complete_merge_ready`). The DOM tier is
hardened to merge-quality and reconciled to shipped-opt-in; the one remaining act is the **co-driver-gated
`git merge` to `main`** (recipe in `43-MERGE-RECIPE.md`). Both build legs green throughout; pixel smoke
`TestTileBrowserPixelCorrectVsWSBinary` PASS both legs every phase.

**Branch / merge posture:** built on `anvil/phase-31-dom-transport-feasibility-gate`; the merge to `main`
(`main`=590be32) is prepared but NOT executed (co-driver drives merges/commits). Post-merge the DOM tier
becomes an opt-in main-line transport; `ws-binary` stays the default; INV-11 pixel byte-identity re-verified
on `main` per the recipe.

**Security:** the deferred INV-10 reconstruction-attack-surface review is DONE (`41-SECURITY-REVIEW.md`,
`G-41-review`/`G-41-verify` pass): **no unmitigated HIGH/CRITICAL** — 2 HIGH exfil vectors mitigated
(load-bearing CSP + producer sanitization); the v6.1 merge-gate MEDIUMs SEC-v6.1-1/2 CLOSED by DOS-01/02;
low/info residuals accepted (DNS-rebind TOCTOU §22, detector-evasion fidelity-only, CSP unsafe-inline top-doc).

**Stack added:** none new — pure-Go/CDP + web-native (`DOMSnapshot` divergence oracle, `DecompressionStream`
output cap, a CSP `<meta>`/attribute on the reconstruction iframe, producer attribute/URL sanitization). Both
build legs compile + run the DOM path.

**Accepted debt carried forward:**
1. **v7.0 non-blocking residuals** (comment/doc/test-coverage only): F-QA-41-1 (CSP-off regression-lock),
   F-QA-42-1 (DOM-named reap test), F-QA-43-1 (`dom.go:271` log string), F-QA-43-2 (stale throwaway comments
   incl. `web/vendor/rrweb/PROVENANCE.md`) + pre-existing gofmt on 2 unchanged test files — trivial merge-time
   cleanup.
2. **DOM fidelity residuals (decision-backed):** closed-shadow <40-node detection margin, peripheral
   cross-origin iframe not-NO-GO, one-way DOM→pixel swap (nav re-evaluated).
3. v1.0–v6.1 debt unchanged — O26-B (v4.1 chunked-manifest), S30-1 (v5.0 pastejacking → DLP), the §22
   carry-forward. No new regression (INV-11 held; DOM tier additive + opt-in).