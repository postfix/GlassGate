---
author: architect
responsible: architect
emitted_at: 2026-07-10T18:10:00.000Z
phase: null
artifact_kind: requirements
parent_artifacts:
  - .planning/PROJECT.md
  - .planning/MILESTONE-AUDIT.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-DECISION.md
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-VERIFICATION.md
  - docs/ARCHITECTURE.md
  - internal/server/proxy.go
  - web/dom-client.js
  - internal/dom/dom.go
status: active
---

# Requirements: GlassGate v6.1 (DOM Transport — Speed, Robustness & Clipboard)

Continues the v6.0 Semantic DOM Transport (concluded as a feasibility POC, verdict HYBRID-ONLY,
`MILESTONE-AUDIT.md`). v6.0 answered *can* the DOM be transported; v6.1 makes the branch-only DOM tier
**actually usable** for the GO/HYBRID content classes it won on. Grounded in observed pain from running the
real `ssbp --transport dom` binary (co-driver, 2026-07-10) + a re-read of `internal/server/proxy.go`,
`internal/dom/dom.go`, `web/dom-client.js`. An **independent roadmap red-team** (`G-v6.1-roadmap-redteam`,
approve-with-folds, 11 findings) is folded into the requirements below. REQ-IDs continue existing families
(ASSET/CLIP/REL/INV) + add MEAS/LOAD; phases continue at **34** (v6.0 ended at 33).

## Why this milestone exists

Running the DOM transport live surfaced three concrete usability failures, all confirmed in code:

1. **Subresource (banner/ad/image/font) loading is slow.** `/proxy` (`handleProxyAsset`) builds a **fresh
   `http.Client` per request** (no keep-alive/connection reuse → a TLS handshake per remote asset), does a
   **per-asset `page.Cookies()` CDP round-trip**, and keeps **no server-side dedup cache** (only a 60 s
   client `Cache-Control`, no ETag revalidation).
2. **DOM loading over WS is "weird".** The heavy initial `dom_snapshot` (Wikipedia ~3.6 MB, uncompressed) +
   the rrweb-replay bootstrap gives a blank-then-pop first paint, assets trickling in afterward; no loading
   state, no progressive reveal.
3. **Copy-paste does not work in DOM mode.** `web/dom-client.js` capture-phase-**suppresses** `paste`/`cut`/
   `beforeinput`, marks the reconstruction iframe **`inert`**, and puts a transparent input-capture canvas
   **overlay on top** — so native text-selection AND clipboard are blocked by construction; v5.0's clipboard
   is wired only into the pixel-path `client.js` and is process-isolation-only.

Plus the broader ask: **optimise the speed and robustness of the DOM transport over WebSocket.**

## Locked decisions (apply to the whole milestone)

- **UX-FOCUSED, BRANCH-EXPERIMENTAL (co-driver, 2026-07-10).** Scope = speed + loading UX + clipboard +
  robustness of the DOM tier. The tier stays opt-in (`--transport dom`) on branch `anvil/phase-31-…`; it is
  **NOT merged to `main`** this milestone. The merge-gate hardening — full v1–v5 invariant re-verification
  (INV-09), the reconstruction-attack-surface security review (INV-10), and canvas/video pixel-fallback
  (HYBRID-01/02) — remains **deferred debt (D6.0-1/D6.0-2)**, explicitly OUT OF SCOPE.
- **ADDITIVE-ONLY.** Every pixel path (`ws-binary` default, `tile`, WebRTC, `ws-base64`) stays byte-for-byte
  unchanged. This is load-bearing for compression (see LOAD-01): the `FrameEnvelope` + `writePump` are
  **shared** with the pixel paths, so envelope-layer or WS `permessage-deflate` compression is FORBIDDEN.
- **MEASURE-FIRST, LOOPBACK-VALID.** Every speed claim is a measured baseline→after result. Because the
  corpus is loopback (no TLS handshake, transfer dominated by copy/serialization — Phase-31 caveat "wire
  bytes only valid as loopback ratios"), speed metrics are **deterministic loopback-valid counters/ratios**
  (connection-reuse count, TLS-handshake count, redundant-fetch count, wire-byte ratio, server-CPU delta,
  first-paint), NOT wall-clock latency. Network-dependent latency (a live `bbc.com` smoke) is **qualitative
  evidence, not a variance-bound metric**.
- **FIDELITY-FIRST, ISOLATION NOT WEAKENED.** Optimizations preserve the existing DOM safety posture
  (INPUT-02, ASSET-02, UI-02) and **must not widen** the reconstruction attack surface. Where an
  optimization touches the SSRF/egress boundary (the shared-client refactor), it must **preserve or close**
  the boundary, never loosen it (see INV-11 / ASSET-03).
- **Pure-Go / CDP + client JS — both build legs green.** No new cgo.

## v6.1 Requirements

### MEAS — measure-first baseline & gate (keystone; runs before the speed build)
- [x] **MEAS-03**: A committed DOM-transport UX/perf baseline + instrumentation on the named GO/HYBRID corpus
  (reusing `perf/domgate`), reported as **loopback-valid deterministic** signals per class: glass-to-first-
  paint; initial-snapshot bytes + wire-byte ratio; subresource waterfall (count / total bytes / redundant-
  fetch count / connection-reuse + TLS-handshake count); steady-state bytes + server CPU; reload/reconnect
  re-render outcome. p50/p95, <10% warmed variance for the deterministic signals; a live `bbc.com` latency
  run is captured separately and labeled network-dependent/qualitative (NOT variance-bound). The
  clipboard-absent state is recorded as the Phase-37 "before". A recorded optimization target for the two
  biggest deterministic levers (redundant-fetch count / assets-settled, first-paint) precedes the speed build.
  *(fold F5.)*

### ASSET — subresource proxy speed (pain #1)
- [ ] **ASSET-03**: `/proxy` reuses a single shared, keep-alive `http.Client`/`http.Transport` (HTTP/1.1
  keep-alive + HTTP/2, tuned idle/max-conns-per-host) instead of a fresh client per request. **The shared
  client MUST set `CheckRedirect` that re-applies the scheme allow-list + `security.HostIsBlocked` on EVERY
  redirect hop** (the current handler checks only the initial target, so a redirect to a metadata/loopback
  host bypasses SSRF — a pre-existing gap the refactor must close, not inherit), and a missing/empty upstream
  Content-Type is treated conservatively (not blindly relayed). Measured by **connection-reuse / TLS-handshake
  count** vs baseline (loopback-valid), not latency; timeout/size caps intact. *(folds F4, F5.)*
- [ ] **ASSET-04**: A **bounded server-side asset cache** eliminates redundant re-fetches. **Cache key MUST
  include a hash of the exact `Cookie` header sent (or be strictly per-session)** — never origin-only — to
  prevent one user's authenticated private asset leaking to another. Caching is **bypassed** when the upstream
  response carries `Set-Cookie`, `Cache-Control: private|no-store`, or `Vary`; cross-boundary-redirect results
  are not stored without re-validation (ties to ASSET-03). Upstream ETag/Last-Modified conditional
  revalidation; LRU byte/entry cap. The per-asset `page.Cookies()` CDP round-trip is **amortized** with an
  **explicit invalidation hook** (short per-origin TTL AND invalidate on navigation / on a seen `Set-Cookie`)
  — not an unbounded cache. Measured by **redundant-fetch count eliminated** (loopback-valid); the cookie
  correctness path is validated by a **cookie-bearing local fixture** (the loopback corpus has no cookies) or,
  failing that, a manual real-origin check labeled qualitative. No cross-site cookie leak (v6.0 property
  re-checked). *(folds F2, F3.)*
- [ ] **ASSET-05** *(design fork — typed decision at plan-time; **pre-registered likely outcome = REJECT for
  v6.1**)*: evaluate a Service-Worker subresource interception → `/proxy` (D6.0-5) vs optimizing the in-place
  server-side URL rewrite. **In-place rewrite is the safe default.** A SW registered on the GlassGate origin
  is a **persistent, origin-wide interceptor of the control plane** (`/ws`, `/browser`, `/static`, and every
  session's `/proxy`) that outlives the session → it **widens the client attack surface**, which is deferred
  INV-10 territory. Adopt for v6.1 ONLY if it measurably wins AND its scope is correctly specified (exclusions
  are fetch-handler pass-through allow-list logic, `/ws` is auto-exempt as a non-navigation upgrade, plus a
  registration/unregister lifecycle bound to the session) AND it is **gated behind the deferred INV-10 review**
  — otherwise REJECT and optimize the rewrite. Typed decision either way. *(fold F8.)*

### LOAD — first-paint & progressive-load UX (pain #2)
- [ ] **LOAD-01**: The initial `dom_snapshot` is compressed **at the DOM-producer layer — the payload bytes
  ONLY, before `SendFrameEnvelope`** — signaled by a new `enc` field on `domSnapshotMeta` + an additive
  `caps.domDeflate` flag; the client decompresses (e.g. `DecompressionStream`). **Envelope-layer compression
  and WS `permessage-deflate` are FORBIDDEN** (the `FrameEnvelope` + `writePump` are shared with every pixel
  path → they would change pixel-frame wire bytes, violating INV-11). Measured by **wire-byte ratio +
  server-CPU delta** on the heavy corpus (loopback-valid); both build legs; an old client (no `domDeflate`)
  still works. *(fold F9, F5.)*
- [ ] **LOAD-02**: The client shows an explicit **loading state** connect → first real paint (skeleton /
  progress), and the mirror reveal is gated on the first non-blank snapshot — replacing the blank-then-pop
  transition. No regression to the F-32-reconnect / F-32-iframe-flood fixes.
- [ ] **LOAD-03**: **First-paint / reveal latency** improves vs the MEAS-03 baseline (the DOM paints before
  all subresources resolve; progressive fill without reflow jank). LOAD-03 owns **first-paint/reveal**;
  **assets-settled is ASSET-04's metric** (avoid double-counting) — where Phase 36 reports assets-settled it
  re-baselines after Phase 35. *(fold F6.)*

### CLIP — clipboard in DOM mode (pain #3)
- [ ] **CLIP-05** *(copy-out; **spike-first** — a design fork RESOLVED at plan-time)*: the user can select
  text in the reconstructed mirror and copy it to the LOCAL OS clipboard. The naive "native selection of the
  inert text" is **physically blocked** by three layers (the input-capture canvas overlay on top, the iframe
  `inert` flag, and the capture-phase suppress handlers) — so the resolution is **programmatic selection**:
  parent JS (allow-same-origin) uses `caretRangeFromPoint` + `Range` + `getSelection()` inside the mirror
  document driven by the overlay's pointer gestures, plus a Ctrl/Cmd-C interception that calls
  `navigator.clipboard.writeText`. The overlay-relaxation path is **rejected** (it would regress INPUT-02).
  UI-02 is preserved (no client-side target JS; parent reads inert text only). **Copy-out works under EITHER
  isolation mode** (client-side, no server buffer). A spike precedes the build. *(fold F1, F11.)*
- [ ] **CLIP-06** *(paste-in)*: local clipboard text pastes into the server's REAL page — reusing the v5.0
  mechanism (permission grant + `writeText` seed + a dedicated real Ctrl+V so the site's own `paste` fires
  `isTrusted`) — wired into the DOM transport / `dom-client.js`. **This path is gated by `ClipboardEffective =
  clipboard.enabled && isolation=="process"`**, so its E2E proof MUST run under `--isolation process` (the
  domgate harness default is `shared`, where `caps.clipboard=false` drops paste); the Phase-37 rig adds that
  config, and its interaction with D6.0-4 (process-mode orphaned-browser-on-exit debt) is noted. *(fold F11.)*
- [ ] **CLIP-07** *(guardrails)*: DOM-mode clipboard honors the existing contract — the v5.0 CLIP-04
  process-isolation constraint governs any server-clipboard-buffer-touching path (**DOM paste-in is inert by
  design under the default `shared` isolation**; copy-out, being client-side, is unaffected and does not touch
  the buffer); LF / UTF-8-rune-safe / 256 KiB normalization both directions; no self-echo; `caps`-advertised
  so a non-clipboard client no-ops. *(fold F11.)*

### REL — DOM stream robustness (the "robustness" ask)
- [ ] **REL-03**: Reconnect/reload robustness is hardened **and regression-locked** beyond the Phase-32 live
  fixes via an **automated regression against a LOCAL heavy fixture** (in `perf/domgate/corpus`) that
  reproduces the F-32-reconnect + F-32-iframe-flood conditions (deterministic, `-p 1`-safe, requireChromium-
  guarded) — no blank, no flicker, no browser accumulation. A **live `bbc.com` run stays a manual smoke**
  (non-deterministic → never an automated-suite dependency). *(fold F7.)*
- [ ] **REL-04**: Heavy/churny-site stability — the mirror stays stable under sustained mutation with bounded
  client heap/CPU and no flicker (building on the top-frame-only injection fix + the REL-02-proven cap-16
  drop-oldest control mailbox); a mutation storm (a NO-GO/pixel-fallback class) degrades gracefully and never
  crashes or wedges the DOM session.
- [ ] **REL-05**: Drift self-heal + error recovery is tuned — the REL-01 periodic re-snapshot cadence is
  tuned (the P31 anti-instrumentation 88-re-snapshots/7 s inefficiency), and a client rrweb drift-throw
  (#1414) triggers a bounded re-snapshot recovery rather than silent degradation; measured `drift=0` sustained
  on the GO/HYBRID corpus with re-snapshot volume bounded on adversarial pages.

### INV — guardrails (ADDITIVE-ONLY subset; full re-verify remains deferred)
- [ ] **INV-11**: ADDITIVE-ONLY preserved — every pixel path is byte-for-byte unchanged and a pixel smoke test
  (`ws-binary` + `tile`, incl. real-Chromium `TestTileBrowserPixelCorrectVsWSBinary`) + BOTH build legs stay
  green; and every v6.1 optimization preserves the DOM safety posture, re-verified explicitly for the new
  paths: **INPUT-02** (native-nav suppression, incl. the CLIP-05 selection change); **ASSET-02** (SSRF/scheme
  /MIME/size bounds on `/proxy` — including the shared-client **per-hop redirect re-check** (F4), the
  **cross-user cache-leak prevention** (F2), and conservative no-Content-Type handling); **UI-02** (sandboxed
  no-`allow-scripts` inert rebuild; no client-side target JS incl. the LOAD-01 decompression + any CLIP glue).
  **NOTE:** this is the ADDITIVE-ONLY + preserve-existing-posture SUBSET only — NOT the full v1–v5 invariant
  re-verification (INV-09), which remains the deferred merge-gate (D6.0-1). *(folds F2, F4.)*

## Future Requirements (deferred — unchanged from v6.0's deferred set)

- **The DOM-tier merge-gate (D6.0-1/D6.0-2):** full v1–v5 invariant re-verification with the DOM tier present
  (INV-09); the reconstruction-attack-surface milestone security review + sanitization/CSP/proxy-origin
  allow-listing (INV-10) — **the home for any adopted Service-Worker interceptor (ASSET-05)**; and the
  canvas/WebGL/`<video>`/cross-origin/closed-shadow-DOM pixel-fallback + `caps` coexistence (HYBRID-01/02).
  The prerequisite before the DOM tier could merge to `main`.
- **Rich-media DOM fidelity**; **per-subtree hybrid granularity**; **DOM as a default / auto-negotiated tier**;
  **cross-origin-iframe DOM capture** — all still gated on the merge-gate + proof.

## Out of Scope (v6.1)

- Merging the DOM tier to `main`, and the merge-gate hardening (INV-09/INV-10/HYBRID-01/02).
- Widening the reconstruction attack surface — a Service-Worker interceptor (ASSET-05) is REJECTED for v6.1
  unless gated behind the deferred INV-10 review.
- Sanitization / CSP hardening beyond **preserving** the current posture.
- Rich media / canvas / WebGL / video transparently via DOM (the deferred pixel-fallback boundary).
- Altering or regressing any pixel transport (ADDITIVE-ONLY).
- All prior POC out-of-scope items (auth/accounts, container/microVM isolation, audio, upload, crash recovery,
  clustering — SPEC §3/§4/§21/§22).

## Traceability

Each REQ maps to exactly one phase (continuing at 34):
- MEAS-03 → Phase 34
- ASSET-03, ASSET-04, ASSET-05 → Phase 35
- LOAD-01, LOAD-02, LOAD-03 → Phase 36
- CLIP-05, CLIP-06, CLIP-07 → Phase 37
- REL-03, REL-04, REL-05, INV-11 → Phase 38

## Records

```yaml
decision:
  id: D-v6.1-ux-branch-experimental
  statement: >
    v6.1 makes the v6.0 branch-only DOM tier usable — asset-load speed, loading UX/first-paint, working
    bidirectional clipboard in DOM mode, and stream robustness — for the GO/HYBRID content classes. It stays
    UX-focused and branch-experimental: NOT merged to main. The merge-gate hardening (INV-09, INV-10,
    HYBRID-01/02) remains deferred debt (D6.0-1/D6.0-2), out of scope.
  basis: co-driver intake 2026-07-10 (observed pain running ssbp --transport dom + scope decision); grounded in proxy.go / dom.go / dom-client.js
  owner: architect
  status: locked
```

```yaml
decision:
  id: D-v6.1-measure-first-loopback-valid
  statement: >
    Every speed claim is a measured baseline->after result on deterministic LOOPBACK-VALID signals
    (connection-reuse/TLS-handshake count, redundant-fetch count, wire-byte ratio, server-CPU delta,
    first-paint), NOT wall-clock latency (the corpus is loopback: no TLS handshake, transfer copy-dominated).
    A live bbc.com run is qualitative network-dependent evidence, never a variance-bound metric.
  basis: red-team F5/F6; Phase-31 measurement-honesty caveats (perf/domgate loopback; wire bytes = loopback ratios)
  owner: architect
  status: locked
```

```yaml
decision:
  id: D-v6.1-compress-payload-only
  statement: >
    LOAD-01 compresses ONLY the dom_snapshot payload inside the DOM producer (before SendFrameEnvelope),
    signaled by a domSnapshotMeta enc field + an additive caps.domDeflate flag; client decompresses.
    Envelope-layer compression and WS permessage-deflate are FORBIDDEN because the FrameEnvelope + single
    writePump are shared with every pixel path (would change pixel wire bytes -> INV-11 violation).
  basis: red-team F9; internal/dom/dom.go SendFrameEnvelope + internal/server/websocket.go shared writePump
  owner: architect
  status: locked
```

```yaml
obligation:
  id: O-v6.1-baseline-gate
  statement: >
    A committed, loopback-valid DOM-transport UX/perf baseline (MEAS-03) MUST exist before the ASSET (35) and
    LOAD (36) speed phases so their wins are scored (baseline->after) against deterministic signals, not asserted.
  owner: architect
  status: discharged
  discharged_by: G-34-baseline-gate  # Phase 34, 2026-07-10; 34-BASELINE.md + 34-results/ committed-ready
```

```yaml
obligation:
  id: O-v6.1-ssrf-per-hop
  statement: >
    The shared /proxy http.Client (ASSET-03) MUST re-apply the scheme allow-list + security.HostIsBlocked on
    every redirect hop (CheckRedirect), and the asset cache (ASSET-04) MUST key on the exact Cookie header
    (no cross-user leak) and bypass on Set-Cookie/private/no-store/Vary. Verified under INV-11.
  owner: architect
  status: open
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-v6.1-roadmap-redteam
  kind: design_gate
  gates_subject: roadmap-v6.1
  evaluator: independent-roadmap-red-team (task subagent V61RoadmapRedTeam)
  verdict: approve-with-folds
  status: accepted
  method:
    - "independent adversarial pre-mortem of the phases 34-38 draft, code-grounded against proxy.go/dom.go/dom-client.js/websocket.go"
    - "11 findings (9 MAJOR + 1 MINOR + 1 INFO) ALL folded into REQUIREMENTS + ROADMAP before co-driver approval"
    - "F1/F11 clipboard: programmatic selection (caretRangeFromPoint+Range+writeText) not native (overlay+inert+suppress block it) -> CLIP-05 spike-first; paste-in needs --isolation process (ClipboardEffective) -> CLIP-06"
    - "F2/F3 cache: key on exact Cookie header + bypass on Set-Cookie/private/Vary + explicit cookie invalidation + cookie-bearing fixture -> ASSET-04"
    - "F4 SSRF: shared client CheckRedirect re-checks scheme+HostIsBlocked per hop; no-CT conservative -> ASSET-03/INV-11"
    - "F5/F6 measurability: loopback-valid counters/ratios not latency; split assets-settled(35) vs first-paint(36) -> MEAS-03/ASSET-03/LOAD-01/LOAD-03"
    - "F8 SW: pre-register REJECT for v6.1 (widens control-plane origin surface -> deferred INV-10); in-place rewrite default -> ASSET-05"
    - "F9 compression: payload-only in producer + enc field + caps.domDeflate; forbid envelope/WS compression -> LOAD-01"
    - "F7 REL-03 automated regression on a LOCAL fixture (bbc.com manual smoke only); F10 Phase-38 soft dep on 37"
  evidence_refs:
    - agent://V61RoadmapRedTeam
    - local://v6.1-roadmap-draft.md
```
