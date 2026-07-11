---
author: architect
responsible: architect
emitted_at: 2026-07-10T23:55:00.000Z
phase: 36
artifact_kind: context
milestone: v6.1
phase_type: implementation
hard_bar: true
security_relevant: false
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md
status: active
---

# Phase 36: DOM Loading UX & First-Paint — Context

**Gathered:** 2026-07-10
**Status:** Ready for planning

<domain>
## Phase Boundary

Make the DOM-transport load *feel* fast and smooth for the GO/HYBRID content classes, scored baseline→after
against `34-BASELINE.md`. Three levers, all ADDITIVE-ONLY on the branch-experimental DOM tier:

- **LOAD-01** — compress the initial `dom_snapshot` **PAYLOAD ONLY, inside the DOM producer, BEFORE
  `SendFrameEnvelope`** (raw DEFLATE), signaled by a new `enc` field on `domSnapshotMeta` + an additive
  `caps.domDeflate` flag the client acks. The client decompresses. **Envelope-layer + WS `permessage-deflate`
  compression are FORBIDDEN** — the `FrameEnvelope` + the single `writePump` are SHARED with every pixel path,
  so compressing there would change pixel-frame wire bytes and violate INV-11 (locked decision
  `D-v6.1-compress-payload-only`, red-team F9). An old client that never acks `caps.domDeflate` receives
  uncompressed snapshots (server gates on the negotiated cap).
- **LOAD-02** — the client shows an explicit loading state connect→first real paint, and reveals the
  reconstructed mirror **only on the first NON-BLANK snapshot** (kill the blank-then-pop). The
  F-32-reconnect (reconnect forces a fresh FullSnapshot, client drains `pending`) and F-32-iframe-flood
  (top-frame-only recording) fixes stay intact — regression-checked.
- **LOAD-03** — first-paint/reveal latency improves vs the Phase-34 baseline (the DOM paints before all
  subresources resolve — progressive fill without reflow jank). LOAD-03 owns first-paint/reveal;
  assets-settled is ASSET-04's metric (Phase 35) — not double-counted here.

**Contract (Hoare frame):**
- **P (assume):** the Phase-32/34 DOM tier renders the GO/HYBRID classes; the producer emits `{meta,payload}`
  FullSnapshot groups via `sess.SendFrameEnvelope` (dom.go:184); the client rebuilds via rrweb-replay in a
  sandboxed no-`allow-scripts` iframe and exposes `window.__ggDomStats`; Phase-35's `/proxy` cache is shipped
  (assets-settled re-baselines on it, not re-measured here); `34-BASELINE.md` holds the article/heavy-app
  first-paint + snapshot-bytes + wire-ratio yardsticks.
- **Q (establish):** the initial `dom_snapshot` payload is raw-DEFLATE-compressed in the producer under a
  negotiated `caps.domDeflate`, marked with `domSnapshotMeta.enc`; the client decompresses via
  `DecompressionStream('deflate-raw')`; an old client still works uncompressed; the pixel path
  (FrameEnvelope/writePump wire bytes) is byte-for-byte unchanged (INV-11); the client shows a loading state
  and reveals only on the first non-blank snapshot with the F-32 fixes intact; and a measured, deterministic,
  loopback-valid wire-byte ratio + server-CPU delta + first-paint/reveal timing is written to `36-results/`
  baseline→after.

**Non-goals (explicit):** no clipboard (Phase 37); no robustness re-verify (Phase 38); no full v1–v5 INV-09
(deferred D6.0-1); no touching any pixel-path Sink/tile/webrtc/session or the shared `FrameEnvelope`/`writePump`
wire format; NO WS `permessage-deflate`.

</domain>

<decisions>
## Implementation Decisions

All gray areas below are resolved with the recommended/conservative default and documented; none is a genuine
design fork (each is either settled by the locked decisions or has one clearly-best defensible answer that
does not materially change the milestone outcome). No `verdict: design_fork` surfaced.

### Codec + wire format (LOAD-01)
- **D-36-1 (raw DEFLATE, stdlib `compress/flate` ↔ `DecompressionStream('deflate-raw')`).** The producer
  compresses the payload with Go stdlib `compress/flate` (raw DEFLATE — NO zlib/gzip wrapper), pure-Go so it
  compiles on BOTH legs (cgo AND `CGO_ENABLED=0`). The client inflates with `DecompressionStream('deflate-raw')`,
  the matching Web API (raw DEFLATE, no wrapper). `enc = "deflate-raw"` when compressed, empty/absent when not.
  Rejected: gzip (framing overhead, no client win); Brotli (no stdlib encoder, cgo dependency — breaks the
  nocgo leg); a vendored JS inflate lib (`DecompressionStream` is native in the trusted Chromium client).

### Negotiation + gating (LOAD-01)
- **D-36-2 (advertise via `caps.domDeflate`, ack via `select_transport{mode:"dom",domDeflate:true}`,
  gate per-snapshot).** The server advertises `caps.domDeflate` (gated by a new config knob
  `Streaming.DomDeflate`, default true). The dom client, on entering DOM mode, feature-detects
  `DecompressionStream('deflate-raw')` and acks its capability by extending the transport-selection message it
  already sends for the other transports. The server records a per-session negotiated flag (a `sync.Map` in the
  `dom` package mirroring `statsRegistry`/`liveProducers`) and the producer reads it per snapshot. **Reset to
  false on every WS (re)connect** so a connection only ever receives compressed bytes AFTER its own client has
  acked — the strictest form of "server gates on the negotiated cap": an old client that never acks always
  gets uncompressed (INV-11 backward-compat); on reconnect the immediate `Resync` snapshot goes uncompressed
  (safe for any client) and subsequent re-snapshots compress once the new client re-acks. The initial (largest)
  snapshot is still compressed in practice because the ack is sent immediately on `caps` while the first real
  FullSnapshot is gated behind the deferred kiosk navigation (≥750 ms later).

### Compression threshold (LOAD-01)
- **D-36-3 (min-payload threshold = 1 KiB; never inflate the wire).** Compress only when the payload is
  `>= 1024 bytes` AND the compressed form is strictly smaller than the input; otherwise send uncompressed
  (`enc` empty). Tiny/incompressible payloads (a near-blank about:blank snapshot) skip the CPU + avoid the
  raw-DEFLATE minimum-overhead ever making the wire larger. The article (33 KB) and heavy-app (307 KB) baseline
  snapshots — the real targets — are far above the floor.

### Loading state + reveal criterion (LOAD-02/03)
- **D-36-4 (lightweight loading overlay in the TRUSTED client; reveal on first non-blank).** The loading state
  is a lightweight CSS spinner/skeleton `<div>` in GlassGate's OWN top-level trusted client document
  (`web/dom-client.js`) — NOT inside the sandboxed no-`allow-scripts` reconstruction iframe, and NOT target-site
  JS (UI-02 preserved). The mirror root is held hidden until reveal; on each rrweb `fullsnapshot-rebuilded` the
  client inspects the rebuilt mirror body and **reveals only when it is non-blank** (has element children or
  non-whitespace text — an about:blank/empty rebuild stays hidden). A last-resort timeout reveals
  unconditionally so a degenerate page never wedges on the spinner. Progressive fill is browser-native: rrweb
  rebuilds the full DOM structure in one shot, then `/proxy` subresources stream into already-laid-out boxes —
  revealing on first non-blank (before subresources settle) IS the progressive fill.

### Measurement (LOAD-01/03) — deterministic + loopback-valid
- **D-36-5 (producer raw-vs-wire byte counters + a `perf/domgate -only load` A/B).** The producer's `Stats`
  gains a raw (pre-compression) snapshot-byte counter alongside the existing wire counter, so the wire-byte
  ratio is exact. `perf/domgate` gains an `-only load` probe mirroring the Phase-35 `-only warmcache` A/B:
  `Streaming.DomDeflate` off (baseline) vs on (after) on the article + heavy-app fixtures, reporting the
  deterministic **wire-byte ratio** (compressed/uncompressed snapshot) + **server-CPU delta** (the gated,
  loopback-valid signals per `D-v6.1-measure-first-loopback-valid`) and the localhost-valid **first-paint/reveal
  timing** (`__ggDomStats`, labeled — understates the real-network win on bandwidth-free loopback). Written to
  `36-results/`. bbc/wikipedia stay qualitative smoke, never variance-bound.

### the agent's Discretion (planner/engineer)
- Exact `Stats` field name for the raw byte counter, the `domgate` result-struct shape/summary wiring, and the
  loading-overlay CSS — engineer choice, consistent with existing conventions.
- The exact async-decompression ordering guard in the client (buffer mutations while a snapshot decode is
  in-flight so snapshot-before-mutation order survives the async `DecompressionStream`).

</decisions>

<disciplines>
## Lenses surfaced for this phase

> **Lenses, not rules.** Each entry is a perspective surfaced for this phase. Downstream agents engage with it:
> adopting, refining, or reasoning past it.

~~~yaml
disciplines:
  - section: "inline"
    name: "additive-only-shared-pump"
    scope:
      - "internal/dom/dom.go (compress BEFORE SendFrameEnvelope)"
      - "internal/server/websocket.go (caps + readLoop; NOT writePump)"
    guidance: >
      Compression is payload-only inside the DOM producer. The FrameEnvelope struct + the single writePump are
      SHARED with every pixel transport, so touching either — or adding WS permessage-deflate — changes pixel
      wire bytes and violates INV-11. Prove pixel-byte-identity with git diff --stat + the pixel smoke test.
    rationale: >
      The locked D-v6.1-compress-payload-only decision (red-team F9) exists precisely because the naive place
      to compress (the envelope / the socket) is the ONE place that is load-bearing for every pixel path.
    override_signals:
      - "None — this is a locked constraint, not a preference. A path that needs envelope/WS compression is blocked, not chosen."
  - section: "inline"
    name: "measure-first-loopback-valid"
    scope:
      - "perf/domgate -only load (wire-byte ratio + server-CPU delta + reveal timing)"
    guidance: >
      The gated LOAD-01 signals are the deterministic wire-byte ratio + server-CPU delta on the heavy corpus.
      First-paint/reveal is a localhost-valid latency signal (loopback is bandwidth-free → it UNDERSTATES the
      real-network win) reported baseline→after but not variance-gated. bbc/wikipedia stay qualitative.
    rationale: >
      Per D-v6.1-measure-first-loopback-valid: loopback transfer is copy-dominated, so wall-clock latency is not
      a variance-bound metric; the honest, repeatable LOAD yardstick is the byte ratio + CPU delta.
    override_signals:
      - "A signal is disclosed as localhost-valid latency and kept qualitative rather than presented as a gated variance-bound number."
  - section: "inline"
    name: "backward-compat-old-client"
    scope:
      - "the caps.domDeflate negotiation + per-snapshot gate"
    guidance: >
      An old client that never negotiated caps.domDeflate MUST still render — the server sends it uncompressed.
      Gate compression on the per-session negotiated flag, defaulting false, reset on each connect.
    rationale: >
      LOAD-01 is additive and forward-compatible; a client that predates the flag ignores the caps key and never
      acks, so it must transparently keep working.
    override_signals:
      - "None — a compressed payload sent to a non-acking client is a correctness bug, not a tradeoff."
~~~

</disciplines>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Requirements & locked decisions (v6.1)
- `.planning/REQUIREMENTS.md` — **LOAD-01/02/03** (the phase bar); the **ADDITIVE-ONLY** constraint (lines
  ~54-57); **INV-11** (ADDITIVE-ONLY subset + preserve INPUT-02/ASSET-02/UI-02); the locked decision
  **`D-v6.1-compress-payload-only`** (payload-only in producer; forbid envelope/WS compression — red-team F9)
  and **`D-v6.1-measure-first-loopback-valid`**; the folded `gate_result G-v6.1-roadmap-redteam` (F9
  compression, F5/F6 measurability).
- `.planning/ROADMAP.md` §"Phase 36" — Goal + the 3 Success Criteria.

### Baseline this phase scores against
- `.planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md` — article initial-snapshot
  **33 209 B**, heavy-app **306 802 B** (cv=0%); §6 "Lever 1 — initial-snapshot bytes → LOAD (Phase 36)":
  payload-only compression, suggested bar ≥50% snapshot-byte reduction on article + heavy-app; first-paint p50s
  (localhost floor); reconnect dom PASS (reSnapshots=1). `34-CONTEXT.md` — `__ggDomStats` first-paint hook
  (D-34-3), the `{meta,payload}` snapshot seam.
- `.planning/phases/35-asset-proxy-speed/35-SUMMARY.md` — the just-shipped `/proxy` cache (assets-settled
  re-baselines on it here; do NOT double-count). The `AssetProxy.CacheEnabled` A/B is the pattern to mirror for
  the LOAD A/B.

### Code seams
- `internal/dom/dom.go` — `domSnapshotMeta` @71 (add `Enc`); the snapshot pump @~182-186 where
  `sess.SendFrameEnvelope` is called (compress the payload BEFORE this; keep the REL-01 dedup hash on the
  UNCOMPRESSED payload — content identity); `Stats` @92 (add a raw-byte counter); `liveProducers`/`statsRegistry`
  `sync.Map` registry pattern to mirror for the per-session negotiated flag; the producer `stop` (delete the
  flag entry).
- `internal/server/websocket.go` — `caps` struct @34 (add `DomDeflate`); the caps handshake send @119 (advertise
  it); the `case "dom":` connect fork @149 (reset the negotiated flag); `controlMessage` @389 + `readLoop`
  `case "select_transport"` @557 (record the client's ack). **DO NOT** touch `writePump` @329.
- `web/dom-client.js` — `canDecompress()` feature-detect + export; `applySnapshot` @244 (decode per `meta.enc`
  via `DecompressionStream`, with an async ordering guard); a loading overlay + reveal-on-first-non-blank in
  `start()`/the `fullsnapshot-rebuilded` handler; new `__ggDomStats` fields (reveal instant, decode errors).
- `web/client.js` — `handleCaps` dom arm @307 (ack `domDeflate` on `select_transport{mode:"dom"}`);
  `stashDomSnapshot` @576 (thread `enc` into the stashed meta).
- `internal/config/config.go` — `StreamingConfig` @112 + `Defaults()` @319 (add `DomDeflate bool`, default true).
- `perf/domgate/*` — mirror `measure_warmcache.go` / `-only warmcache` for a `-only load` A/B; `report.go`
  (`Report`/result struct + summary); `measure.go` `domStats` (add the reveal field).
- `docs/ARCHITECTURE.md` — the "Experimental DOM Transport" section (@190) — document the `enc`/`domDeflate`
  payload compression + loading-state, explicitly noting envelope/WS compression is forbidden.

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- The `{meta,payload}` FrameEnvelope seam (dom.go:184) — compressing only `payload` leaves the envelope shape
  (Meta text + Payload binary) and the writePump byte-for-byte unchanged; INV-11 holds by construction.
- The per-session `sync.Map` registries (`dom.statsRegistry`/`StatsFor`, `dom.liveProducers`) — the precedent
  for the per-session negotiated-deflate flag.
- The Phase-35 `AssetProxy.CacheEnabled` config knob + `perf/domgate -only warmcache` A/B — the exact pattern
  for the `Streaming.DomDeflate` knob + `-only load` A/B.
- `web/dom-client.js` `pending` buffer + `fullsnapshot-rebuilded` handler — extend for the async decode ordering
  guard + the reveal gate.

### Established Patterns
- **Forward-compatible caps** — additive bool fields; an old client ignores unknown keys and never acks (→
  uncompressed). Same discipline as `caps.tile`/`caps.clipboard`/`caps.dom`.
- **Client transport-selection ack** — the client already sends `select_transport{mode:...}` for tile/binary;
  the dom arm currently returns without one. Extend it to `select_transport{mode:"dom",domDeflate:<supported>}`.
- **Measure-first labeling** — deterministic loopback-valid (byte ratio, CPU delta) vs localhost-valid latency
  (first-paint/reveal) vs network-dependent qualitative (bbc/wikipedia).

### Integration Points
- `internal/dom` producer forward closure (dom.go:138) — the single place the FullSnapshot payload is built +
  hashed + sent; the compression gate lives here, after the REL-01 dedup decision.
- `internal/server/websocket.go` readLoop select_transport — the negotiated-flag setter.
- `web/dom-client.js` applySnapshot / start — decode + loading state + reveal.

</code_context>

<specifics>
## Specific Ideas

- Grounded in the co-driver's observed pain running `ssbp --transport dom`: a **blank-then-pop** DOM load and a
  heavy uncompressed initial snapshot (Wikipedia ~3.6 MB, bbc ~761 KB — 34-BASELINE §1). LOAD-01 shrinks the
  snapshot wire bytes; LOAD-02 kills the blank flash; LOAD-03 reveals structure before subresources settle.
- The compression win is most visible on the live arms / real networks (loopback is bandwidth-free and
  understates first-paint); the deterministic, honest loopback yardstick is the **snapshot wire-byte ratio**,
  which 34-BASELINE §6 explicitly recorded as the Phase-36 lever.

</specifics>

<deferred>
## Deferred Ideas

- **Clipboard in DOM mode** (Phase 37 / CLIP-05/06/07) — copy-out programmatic selection + paste-in; independent
  of this phase.
- **Stream robustness + ADDITIVE-ONLY re-verify** (Phase 38 / REL-03/04/05, INV-11 full) — local-fixture
  reconnect regression, heavy-churn stability, drift self-heal tuning, the full ADDITIVE-ONLY re-verify.
- **assets-settled optimization** — ASSET-04's metric (Phase 35, shipped); this phase re-baselines it if
  reported but does not re-optimize it (no double-counting).
- **Compressing the incremental mutation stream** — the control-mailbox `dom_mutation` messages are small and
  go on the JSON control channel, not the snapshot binary channel; compressing them is out of scope (LOAD-01 is
  the initial `dom_snapshot` payload).

*No scope creep surfaced — discussion stayed within the LOAD-01/02/03 boundary + the locked ADDITIVE-ONLY
constraint.*

</deferred>

## Records

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-36-1
  subject_ref: internal/dom/dom.go
  statement: >
    LOAD-01 compresses the dom_snapshot payload with raw DEFLATE (Go stdlib compress/flate, pure-Go both legs),
    marked domSnapshotMeta.enc="deflate-raw"; the client inflates with DecompressionStream('deflate-raw').
  author: architect
  chosen: raw DEFLATE via compress/flate <-> DecompressionStream('deflate-raw')
  why: >
    Pure-Go (compiles on cgo AND CGO_ENABLED=0), the native matching Web decode API, no vendored lib, no wrapper
    overhead. Grounded in the locked D-v6.1-compress-payload-only.
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: gzip
      reason: extra framing overhead, no client-side win over raw DEFLATE
    - alternative: Brotli
      reason: no Go stdlib encoder -> a cgo dependency that breaks the CGO_ENABLED=0 leg
    - alternative: vendored JS inflate library
      reason: DecompressionStream is native in the trusted Chromium client
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-36-2
  subject_ref: internal/server/websocket.go
  statement: >
    The server advertises caps.domDeflate (gated by config Streaming.DomDeflate, default true); the dom client
    feature-detects DecompressionStream('deflate-raw') and acks via select_transport{mode:"dom",domDeflate:true};
    the producer gates payload compression on a per-session negotiated flag reset to false on every WS connect.
  author: architect
  chosen: advertise-via-caps + ack-via-select_transport + per-snapshot per-session gate, reset-on-connect
  why: >
    "Server gates on the negotiated cap": a connection compresses ONLY after ITS client acks, so an old client
    (never acks) always gets uncompressed (INV-11 backward-compat). The ack is sent immediately on caps while the
    first real snapshot is nav-gated, so the initial (largest) snapshot is still compressed in practice.
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: monotonic flag never reset (once any client acks, stay compressed)
      reason: a theoretical old-client reconnect to a new-client session could receive un-decodable bytes; reset-on-connect is strictly correct
    - alternative: negotiate at the WS URL / subprotocol
      reason: changes the connection surface for all clients; the caps+select_transport channel already exists and is forward-compatible
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-36-3
  subject_ref: internal/dom/dom.go
  statement: >
    Compress a dom_snapshot payload only when it is >= 1024 bytes AND the compressed form is strictly smaller
    than the input; otherwise send uncompressed (enc empty).
  author: architect
  chosen: 1 KiB min-payload threshold + never-inflate-the-wire guard
  why: >
    Skips CPU on tiny/near-blank snapshots and guarantees the wire never grows from raw-DEFLATE minimum
    overhead; the real targets (article 33 KB, heavy-app 307 KB) are far above the floor.
  status: locked
  dependency_scope: local_only
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-36-4
  subject_ref: web/dom-client.js
  statement: >
    LOAD-02 shows a lightweight loading overlay in the trusted top-level client document (NOT the sandboxed
    reconstruction iframe, NOT target JS - UI-02) from connect, and reveals the mirror only on the first
    non-blank snapshot (rebuilt body has element children or non-whitespace text); a last-resort timeout reveals
    unconditionally so a degenerate page never wedges on the spinner.
  author: architect
  chosen: trusted-client skeleton overlay + reveal-on-first-non-blank (rebuilt-body content check) + timeout fallback
  why: >
    Eliminates the blank-then-pop; keeps the decompression + loading-state code in GlassGate's own trusted layer
    per UI-02; progressive fill is browser-native (structure rebuilt first, /proxy subresources stream after).
  status: locked
  dependency_scope: local_only
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-36-5
  subject_ref: perf/domgate
  statement: >
    The producer Stats tracks raw (pre-compression) vs wire snapshot bytes; perf/domgate gains an -only load A/B
    (Streaming.DomDeflate off=baseline vs on=after on article + heavy-app) reporting the deterministic
    loopback-valid wire-byte ratio + server-CPU delta and the localhost-valid first-paint/reveal timing, written
    to 36-results/.
  author: architect
  chosen: producer raw-vs-wire byte counters + a -only load A/B mirroring Phase-35 -only warmcache
  why: >
    The gated LOAD-01 signal is the deterministic wire-byte ratio + CPU delta (D-v6.1-measure-first-loopback-valid);
    first-paint/reveal is localhost-valid latency (understates the real-network win), reported not gated.
  status: locked
  dependency_scope: cross_role
```

*Context gathered: 2026-07-10*
