---
author: architect
responsible: architect
emitted_at: 2026-07-05T22:20:00.000Z
phase: 9
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/ARCHITECTURE.md
  - .planning/phases/08-performance-instrumentation-baseline/08-VERIFICATION.md
phase_type: implementation
hard_bar: true
security_relevant: false
design_fork: false
---

# Phase 9: Binary Frame Transport (Option B) - Context

**Gathered:** 2026-07-05 (in-band, autonomous run — no genuine design fork)
**Status:** Ready for planning

<domain>
## Phase Boundary

Ship frames as **SPEC §11 Option B** over the single-writer WS: a `frame_meta`
JSON control message (`seq` + server `ts`) immediately followed by a
`MessageBinary` JPEG payload — replacing base64-in-JSON. Introduce the
**`stream.Sink` seam** the source drives (WSBinarySink now; WebRTCSink later),
a forward-compatible **`caps` capability handshake**, client **off-main-thread
decode** (`createImageBitmap(Blob)→drawImage`), and a config/CLI **transport
mode** (`auto`/`ws-binary`/`ws-base64`) with `ws-base64` as the working fallback.
WS-binary becomes the **always-available** path. Requirements XPORT-01..05.

**Hard bar:** the single-writer discipline + latest-wins must survive the wire
change (the `{meta,payload}` pair is written back-to-back in ONE writePump case
and dropped atomically); `SetReadLimit(1<<20)` preserved; the canvas renders
pixel-identically to base64; and the byte/CPU win is **measured against the
frozen Phase-8 baseline**, not asserted.

Not in scope: codec change (Phase 10), WebRTC (11-13). This phase keeps JPEG.

</domain>

<decisions>
## Implementation Decisions

### Sink seam (XPORT-05, ARCHITECTURE.md)
- **D-01:** New **`stream.Sink`** interface — the screencast source calls
  `sink.SendFrame(env)` instead of `sess.SendFrame(b)` directly. Implementations:
  `WSBinarySink` (Option B) and `WSBase64Sink` (Option A / fallback). The seam is
  the Phase-9 deliverable Phases 12-13 reuse: **WS-wire-format ⟂ transport-family**
  (a WebRTCSink slots in without a protocol change). `stream.Start` takes/looks up
  the session's active Sink.

### Wire format + single-writer pairing (XPORT-01, XPORT-04)
- **D-02:** The session's 1-slot latest-wins mailbox changes from `chan []byte` to
  a **`chan frameEnvelope`** (cap 1), where `frameEnvelope{meta []byte, payload
  []byte}` — base64 mode leaves `payload` nil (data inline in `meta`), binary mode
  carries both. `SendFrame` drops the **pair atomically** (drain-and-replace the
  whole envelope; the PERF-02 drop counts the pair).
- **D-03:** `writePump`'s frames case writes `meta` as `MessageText` then, if
  `payload != nil`, `payload` as `MessageBinary` **back-to-back within the SAME
  select case** — no other write interleaved (single-writer preserved). `frame_meta`
  schema: `{type:"frame_meta", seq, ts, format, width, height}` (MessageText); the
  binary payload is the raw JPEG. Base64 mode keeps the existing `{type:"frame", …,
  data}` Option-A message.

### Capability handshake + transport mode (XPORT-05)
- **D-04:** Server advertises a `caps` control message on connect (before/with the
  `status` message): `{type:"caps", binary:true, base64:true, webrtc:false}`. The
  client selects the wire format from caps + its own capability (createImageBitmap
  support). Transport mode is config+CLI: `auto` (prefer binary when both sides
  support it, else base64), `ws-binary`, `ws-base64`. `ws-base64` remains a working
  fallback path. The seam extends to `webrtc:true` (Phase 13) with no protocol change.

### Client decode (XPORT-02)
- **D-05:** On the binary path the client decodes via
  `createImageBitmap(new Blob([buf]))` → `drawImage` (decode off the main thread),
  pairing each `frame_meta` (seq/ts) with the **next** binary message (the writer
  guarantees back-to-back order). Feeds the **same PERF-04 `__ggMetrics` hook**
  (seq/ts/arrival/rendered) so latency stays measurable across the wire change.
  Stale-seq drop + UI-01 (no innerHTML) preserved. Base64 path unchanged.

### Measured comparison (XPORT-03)
- **D-06:** Reuse the **Phase-8 harness + frozen baseline** (`perf/runner.go`,
  `perf/baseline-08-base64.json`) to record ws-binary vs base64: per-frame bytes
  (~33% base64 overhead removed) + the named CPU it cuts (client decode + server
  JSON-marshal/base64). Numbers recorded as a committed comparison artifact.

### the agent's Discretion
- Exact `stream.Sink` interface signature + where the active Sink lives (session
  field vs server-selected at connect).
- `frameEnvelope` struct placement (session vs stream package).
- Whether base64 mode reuses `frame` or also moves to `frame_meta`+inline (keep
  `frame` for zero client-base64-path change).
- The comparison artifact's path/format under `perf/`.

</decisions>

<disciplines>
## Lenses surfaced for this phase

> **Lenses, not rules.** Downstream agents adopt, refine, or reason past them.

~~~yaml
disciplines:
  - section: "inline"
    name: "forward-compatible-handshake"
    scope:
      - "the caps control message (server advertise + client select)"
      - "internal/server WS connect path"
      - "web/client.js caps handling"
    guidance: "Be liberal in what the handshake accepts: the client ignores unknown caps keys and the server tolerates a client selecting a mode it doesn't offer by falling back to base64 — so adding webrtc:true / codec caps in later phases never breaks an older peer. Advertise; degrade; never hard-fail on an unrecognized field."
    rationale: "XPORT-05 requires the seam to extend to WebRTC (and Phase-10 codecs) WITHOUT a protocol change; a handshake that strictly rejects unknown fields would force a breaking protocol bump at Phase 13. Liberal parsing is what makes the single seam last across phases."
    override_signals:
      - "If capability negotiation ever guards a security/trust boundary (not the case in this localhost POC), strict validation that rejects unknown/forged caps is the right call over liberal tolerance."
~~~

</disciplines>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Requirements & Roadmap
- `.planning/REQUIREMENTS.md` — XPORT-01..05 + milestone invariants (measure-first
  vs the frozen Phase-8 baseline; invariant preservation).
- `.planning/ROADMAP.md` (§ "Phase 9") — success criteria + the 3-plan split.

### Research
- `.planning/research/ARCHITECTURE.md` — the `stream.Sink` seam design; single-writer
  interleave of MessageBinary + MessageText on one writePump.
- `.planning/research/STACK.md` — `coder/websocket` `Conn.Write(ctx, MessageBinary, p)`;
  the `SetReadLimit(1<<20)` (commit 17dbe0c) that MUST survive; client
  `createImageBitmap(Blob)→drawImage`.
- `.planning/research/PITFALLS.md` — Pitfall 3 (single-writer), Pitfall 5 (invariant
  regression — re-verify, don't assume), Pitfall 4 (measurement validity).

### SPEC
- `SPEC.md` §11 (WebSocket frame protocol — Option A vs Option B), §14.5
  (backpressure / latest-wins).

### Phase-8 artifacts to reuse (the yardstick)
- `perf/baseline-08-base64.json` + `perf/BASELINE.md` — the FROZEN baseline to
  measure ws-binary against.
- `perf/runner.go`, `perf/extract.go` — the capture harness to re-run for the comparison.
- `.planning/phases/08-performance-instrumentation-baseline/08-VERIFICATION.md` —
  **finding F8-client-decode-timer-floor (advisory):** substantiate the XPORT-03
  client-decode-CPU reduction with a **floor-robust probe** (aggregate over the run
  / cross-origin-isolated context), since per-frame `performance.now()` sits at the
  ~0.1ms timer floor and a sub-ms improvement would be indistinguishable from noise.

### In-repo code (the targets)
- `internal/session/session.go` — `frames chan []byte` (→ `chan frameEnvelope`),
  `SendFrame` (atomic pair drop), `Send`, `Metrics()`.
- `internal/server/websocket.go` — `writePump` frames case (meta+payload pair),
  `handleWS` connect (caps + status send), `SetReadLimit(1<<20)` at line 54.
- `internal/stream/screencast.go` — the `sess.SendFrame(b)` call site (→ Sink),
  `frameMessage` + `seq`/`ts`.
- `web/client.js` — `binaryType="arraybuffer"` (set), the message listener (drops
  non-string today), `drawFrame`, the `__ggMetrics` hook.
- `internal/config/config.go` — add the transport-mode setting + `--transport` flag.
- `internal/metrics/metrics.go` — `RecordSent`: with meta+payload the frame is TWO
  writes; count both writes' bytes for bandwidth (payload is the "frame").

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- The **1-slot latest-wins mailbox** pattern (`frames chan`, `SendFrame`
  drain-and-replace) — extend it to carry the `{meta,payload}` envelope, keeping
  the exact drop semantics (now atomic on the pair).
- The **connect status send** (`sess.Send(statusMessage{…})` at `handleWS:71`) — the
  `caps` message is sent the same way, just before status.
- The **Phase-8 metrics recorder + harness** — reused wholesale for the XPORT-03
  before/after comparison (no new measurement code, just a ws-binary capture run).
- `client.js` already sets `ws.binaryType = "arraybuffer"` — the binary branch just
  needs a handler (today `if (typeof ev.data !== "string") return;` drops it).

### Established Patterns
- **Single-writer `writePump`** — the ONLY writer; the meta+payload pair goes out in
  ONE select case, no interleave. This is the load-bearing invariant of XPORT-04.
- **Latest-wins** — responsiveness over delivery; the pair is dropped atomically so
  a client never sees a meta without its payload (or vice versa).
- **Config precedence** defaults→YAML→flags (add `transport` + `--transport`).
- **PERF-04 latency hook** is transport-agnostic by design (Phase 8) — the binary
  path drives the same `__ggMetrics` sink.

### Integration Points
- `stream.Start` → `stream.Sink` (the source no longer calls `sess.SendFrame`
  directly).
- `handleWS` connect → send `caps`; select the active Sink per negotiated mode.
- `writePump` frames case → dual write (MessageText meta, MessageBinary payload).
- `metrics.RecordSent` → account both writes' bytes (bandwidth correctness).

### Scope-risk grounding (direct read, 2026-07-05)
- `frames` is `chan []byte` cap 1 (session.go:72,125); changing its element type
  touches `SendFrame` (session.go:177), `Frames()` accessor, `writePump`
  (websocket.go frames case), and the `stream.Start` producer — a bounded, known
  blast radius (single-package + the pump).
- `SetReadLimit(1<<20)` lives at `handleWS:54` and (Go client) `perf/runner.go:231` —
  both MUST be preserved (XPORT-04). A >32 KiB frame must survive E2E.

</code_context>

<specifics>
## Specific Ideas

- The `caps` message + transport-mode negotiation is the **exact seam Phase 13
  flips to `webrtc:true`** — build it forward-compatible now (see the discipline).
- The ws-binary vs base64 comparison must cite the **frozen** Phase-8 baseline (same
  workload), and honor advisory F8 for the client-decode metric.

</specifics>

<deferred>
## Deferred Ideas

- Codec change / WebP (Phase 10 — this phase keeps JPEG).
- WebRTC transport family (Phases 11-13 — the Sink seam is built to accept it, but
  no WebRTC code here).
- Input-over-DataChannel (out of scope — input stays on the WS).

</deferred>

## Records

~~~yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F8-client-decode-timer-floor
  severity: info
  subject_ref: XPORT-03
  statement: "Per-frame client-decode timing via performance.now() is at the ~0.1ms browser timer floor; a sub-ms Phase-9 client-decode improvement could be indistinguishable from timer noise."
  evidence: ".planning/phases/08-performance-instrumentation-baseline/08-VERIFICATION.md"
  recommendation: "Phase 9 substantiates the XPORT-03 client-decode CPU reduction with a floor-robust probe (aggregate over the run, or a cross-origin-isolated context)."
  status: carried_forward
  blocking: false
~~~

---

*Phase: 09-binary-frame-transport*
*Context gathered: 2026-07-05*
