---
author: architect
responsible: architect
emitted_at: 2026-07-05T21:05:00.000Z
phase: 8
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/SUMMARY.md
  - .planning/research/PITFALLS.md
phase_type: implementation
hard_bar: true
security_relevant: false
design_fork: false
---

# Phase 8: Performance Instrumentation & Baseline - Context

**Gathered:** 2026-07-05
**Status:** Ready for planning

<domain>
## Phase Boundary

Instrument the **current base64-JPEG-over-WS render path** with per-stage
performance metrics, capture a **committed, repeatable baseline** that every
v2.0 change is measured against, and produce the **reusable WebRTC-gate
artifacts** (a JPEG-frame corpus, a standalone CPU-ms/frame helper, a published
go/adjust CPU budget). Requirements PERF-01..05.

This phase **only measures** the existing path and builds reusable measurement
machinery. It does **not** change the wire format (Phase 9), the codec
(Phase 10), or add WebRTC (Phases 11-13). Pure-Go, no new runtime deps
(the harness may drive a headless Chromium via the existing Rod dependency).

**The hard bar (why `hard_bar: true`):** the baseline must be *reproducible*
(<10% run-to-run variance after warm-up trim, p50/p95) and *network-honest*
(localhost-valid metrics labeled distinctly from network-dependent ones; every
bandwidth claim cites a `tc netem` run). A baseline that isn't reproducible or
conflates localhost bandwidth with real-link bandwidth is the failure mode this
phase exists to prevent — it is the yardstick every later "faster" claim rests on.

</domain>

<decisions>
## Implementation Decisions

### Metrics Surface (PERF-01, PERF-02)
- **D-01:** Metrics are surfaced **BOTH** ways — a **config-toggled JSON metrics
  endpoint** (a per-session snapshot the workload runner scrapes) **AND** a
  per-session **summary log line** emitted on session end (via
  `internal/log.Event`). The endpoint is the runner's pull target; the log is
  the durable record. *(co-driver decision)*
- **D-02:** Metrics are gated behind a **config toggle, default OFF**, matching
  PERF-01 and the existing `/debug/*` endpoint convention. The endpoint lives
  under `/debug/` (e.g. `GET /debug/metrics` or `/debug/metrics/{session_id}`);
  the planner picks the exact path/JSON shape.
- **D-03:** Per-stage metrics are captured at the instrumentation seams
  identified in `<code_context>`: encoded frame size = `len(e.Data)`; server
  JSON-marshal/base64 CPU = timing around `json.Marshal(msg)` in
  `stream.Start`'s frame callback; send timing + aggregate/per-frame bandwidth =
  the `writePump` `c.Write` point; produced-vs-delivered FPS + latest-wins drop
  count = counters at the frame callback (produced), the rate-limiter skip, and
  the `session.SendFrame` drain-drop (delivered vs dropped).

### Baseline & Fixed Workload (PERF-03)
- **D-04:** The fixed workload is a **hermetic local deterministic-animation
  page** — served locally (embedded/test fixture, **no external network**) so it
  yields reproducible <10% variance and a stable JPEG corpus. A real-site
  scenario (the default start URL) is documented as a **secondary,
  network-dependent** scenario used only where a realistic-content bandwidth
  number under `netem` is wanted. *(co-driver decision)*
- **D-05:** The baseline captures, reported as **p50/p95 after warm-up trim**:
  glass-to-glass latency, bandwidth (netem-labeled), server encode/marshal CPU,
  **client decode CPU**, and frame-drop.
- **D-06 (agent's discretion):** The baseline is stored as **committed
  machine-diffable JSON** (later phases diff against it programmatically) **plus**
  a short human-readable summary. Repo path under `perf/` (planner confirms the
  exact path + JSON schema).

### Latency Hook (PERF-04)
- **D-07:** The server stamps `seq` (already present in `stream.Start`) **plus a
  server timestamp** into frame metadata (`frameMessage` gains a timestamp
  field); the client reports render-time latency via **rAF** at `drawFrame`'s
  `img.onload`, echoing the seq/timestamp. The hook is **transport-agnostic** by
  design so the WebRTC path (RTP-timestamp→rAF or webrtc-internals) can drive the
  same sink later.

### Measurement Rigor & Harness (PERF-05)
- **D-08:** The harness supports `tc netem` (delay/loss/rate) and **labels every
  metric** localhost-valid (CPU/latency) vs network-dependent (bandwidth).
- **D-09:** Client decode CPU + glass-to-glass latency (which require a real
  browser rendering frames) are captured by driving a **headless Chromium via
  Rod** (already a dependency) that loads `/browser/{id}` and reads the
  `client.js` rAF/decode hooks; a **Go WS measurement client** captures
  server-side CPU/bandwidth/FPS/drop. Any Go measurement client preserves
  `SetReadLimit(1<<20)` (forward-looking for XPORT-04). *(co-driver decision)*
- **D-10:** Phase 8 emits the three **reusable gate artifacts**: (a) a committed
  **JPEG-frame corpus** captured from the fixed workload; (b) a **standalone
  CPU-ms/frame helper** (warm-up trim + percentiles) **decoupled from the live
  stream** so Phase 11 can run it without a browser; (c) a **published go/adjust
  CPU budget**.
- **D-11:** The published CPU budget's **target concurrent-WebRTC-session count
  is 4** (co-driver decision, this 16-core host). The **per-session
  CPU-ms/frame ceiling is derived** from that target + a CPU-utilization
  headroom so 4 sessions' JPEG→VP8 transcode fits within a bounded CPU slice at
  the FPS cap, leaving headroom for the 4 Chromium instances + Go + OS. The
  concrete ms/frame threshold is computed in plan 08-03 from the measured
  current cost (see assumption **A8-1**).

### the agent's Discretion
- New `internal/metrics` package (created in 08-01).
- Exact metrics endpoint path + JSON schema.
- Warm-up trim window + percentile algorithm (lives in the CPU-ms/frame helper).
- Baseline JSON schema + exact repo location under `perf/`.
- The CPU-utilization headroom fraction used to derive the ms/frame ceiling
  (default assumption: budget the aggregate transcode to ≈2 physical cores across
  the 4 sessions; revisable at the Phase 11 gate — see A8-1).

</decisions>

<disciplines>
## Lenses surfaced for this phase

> **Lenses, not rules.** Each entry below is a perspective surfaced for this
> phase. Downstream agents engage with these lenses: adopting, refining, or
> reasoning past them. Divergence-with-reasoning is a successful interaction.

~~~yaml
disciplines:
  - section: "inline"
    name: "low-perturbation-instrumentation"
    scope:
      - "internal/metrics"
      - "internal/stream/screencast.go frame callback"
      - "internal/server/websocket.go writePump"
    guidance: "The metric probes must be cheap enough not to distort the very baseline they measure (the observer effect). In the per-frame hot path use a monotonic clock and atomic counters; avoid per-frame allocation and avoid logging per frame. Aggregate, percentile, and log/serve off the hot path (session end / on scrape)."
    rationale: "This phase's output is trusted numbers. If instrumentation adds material per-frame overhead, the base64 baseline is inflated and every later 'faster' comparison inherits the error — self-defeating for a measure-first milestone."
    override_signals:
      - "A specific metric genuinely requires a costlier probe (e.g. a syscall-level CPU read per frame) — then accept the overhead but measure and annotate it so the number stays honest rather than silently biased."
  - section: "inline"
    name: "decoupled-gate-artifacts"
    scope:
      - "the JPEG corpus"
      - "the standalone CPU-ms/frame helper (PERF-05)"
    guidance: "Design the corpus + CPU-ms/frame helper to run standalone — no live CDP stream, no browser, no running server — so the Phase 11 feasibility gate can drive them directly and cheaply against the published budget."
    rationale: "Phase 11 must measure JPEG→VP8 transcode cost against this budget in isolation before committing the WebRTC build; a helper welded to the live stream forces Phase 11 to stand up the whole pipeline just to microbench a codec."
    override_signals:
      - "If full standalone decoupling would duplicate encode logic that must not drift from the live path, share a thin common encode core instead of copying it — correctness/consistency beats total decoupling."
~~~

</disciplines>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Requirements & Roadmap
- `.planning/REQUIREMENTS.md` — PERF-01..05 (the acceptance criteria) and the
  milestone invariants (measure-first + stable frozen reference; invariant
  preservation).
- `.planning/ROADMAP.md` (§ "Phase 8") — success criteria + the 3-plan split
  (08-01 metrics; 08-02 latency hook + netem harness + labeling; 08-03 workload
  runner + baseline + corpus + CPU-ms/frame helper + published budget).

### Research
- `.planning/research/SUMMARY.md` — CDP `startScreencast` is jpeg/png-only (why
  WebRTC needs server transcode); measure-first rationale; Phase 8 gates Phase 11.
- `.planning/research/PITFALLS.md` — Pitfall 4 (measurement validity: localhost
  is invalid for bandwidth → `tc netem`; account for GC/warm-up; fixed scripted
  workload); Pitfall 1 (transcode-cost trap → the CPU-ms/frame gate); Pitfall 5
  (invariant regression — don't break single-writer while instrumenting).
- `.planning/research/STACK.md`, `.planning/research/ARCHITECTURE.md` — forward
  context (the `stream.Sink` seam Phase 9 introduces; `coder/websocket`
  MessageBinary; `SetReadLimit(1<<20)`).

### SPEC (authoritative)
- `SPEC.md` §11 (WebSocket frame protocol — Option A now, Option B later),
  §14.5 (Screencast Streamer — backpressure / latest-wins semantics the
  FPS/drop metrics observe), §16 (Logging shape `{event, session_id, …, ts}`),
  §17 (Configuration model), §20 (MVP Acceptance Criteria — must not regress).

### In-repo code (the instrumentation targets)
- `internal/stream/screencast.go` — `Start()` frame callback: `seq`,
  `frameMessage`, `json.Marshal(msg)` (the marshal+base64 CPU seam), rate limiter.
- `internal/server/websocket.go` — `writePump` single writer (send timing +
  aggregate-bandwidth point); preserve the single-writer discipline.
- `internal/session/session.go` — `SendFrame` latest-wins drain-drop (PERF-02
  drop counter); `Frames()`/`Outbound()` mailboxes.
- `web/client.js` — `drawFrame`/`img.onload` (PERF-04 client render point + rAF
  hook; client decode-CPU probe).
- `internal/config/config.go` — `Config`/`Defaults`/`Load` (add the metrics
  toggle; precedence defaults→YAML→flags).
- `internal/server/routes.go` — `routes()` + `handleDebugSessions` (pattern for
  the metrics endpoint).
- `internal/log/log.go` — `Event()` (structured-log surface for the session-end
  summary).

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **`stream.Start` frame callback** already owns `seq atomic.Uint64` (line ~101)
  and builds `frameMessage` — reuse `seq` for PERF-04; add a timestamp field.
- **`session.SendFrame`** already implements the latest-wins drain-and-replace —
  that drain **is** the PERF-02 drop event; add a counter there.
- **`log.Event(logger, event, attrs…)`** — ready-made JSON structured-log surface
  for the D-01 session-end summary.
- **`/debug/*` routes + `handleDebugSessions`** — a working template for a
  config-gated JSON endpoint (the metrics endpoint mirrors this shape).
- **`config.Defaults()` + `Load` precedence** — add a metrics/observability
  toggle here (one nested struct per top-level YAML key).
- **Rod** (already a dependency) — drives the headless-Chromium client harness
  in D-09 (no new dep).

### Established Patterns
- **Single-writer `writePump`** (Pitfall 3): the ONLY writer of the socket.
  Instrumentation reads counters / records timings — it MUST NOT introduce a
  second writer or block the pump.
- **Latest-wins 1-slot mailbox** (SPEC §14.5): the drop semantics the FPS/drop
  metrics observe.
- **slog JSON records** shaped `{event, session_id, …, ts}` (SPEC §16).
- **Config**: one nested struct per top-level YAML key; runnable on defaults alone.

### Integration Points
- New **`internal/metrics`** package consumed by `stream` (per-frame record),
  `server` (send/bandwidth + the endpoint), and `session` (drop counter).
- Metrics endpoint registered in `server.routes()`.
- Metrics config block added to `config.Config` + `Defaults()`.
- Client-side latency/decode hooks added to `web/client.js`, read by the Rod harness.

### Scope-risk grounding (direct read, 2026-07-05)
- Confirmed **`internal/metrics` does NOT exist yet** — new package, no collision.
- Confirmed `seq`, `frameMessage`, `SendFrame`, `writePump`, `drawFrame` are all
  present exactly as described above (read from source, not assumed).

</code_context>

<specifics>
## Specific Ideas

- The **JPEG corpus** is a set of representative frames captured from the fixed
  deterministic workload — sized to feed Phase 11's transcode microbench, not the
  whole session.
- The **latency hook is transport-agnostic**: the same client rAF sink is driven
  by the WS path now and the WebRTC path later (no rewrite for Phase 13).
- The **published budget is a decision artifact**, not just a number: target
  concurrency = 4 + a derived per-session CPU-ms/frame ceiling, framed so Phase 11
  reads it as a go/adjust threshold.

</specifics>

<deferred>
## Deferred Ideas

- **Adaptive bitrate / dynamic quality-FPS** — explicitly out of scope this
  milestone (REQUIREMENTS "Out of Scope").
- **Actual binary transport, codec tuning, WebRTC transcode** — Phases 9/10/11-13;
  Phase 8 only measures the current base64 path + builds reusable machinery.
- **Prometheus/OpenTelemetry metrics export** — over-engineered for a localhost
  POC; a config-gated JSON endpoint + structured logs suffice. Revisit only if a
  real ops surface is ever in scope.

</deferred>

## Records

~~~yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D8-cpu-budget-concurrency
  subject_ref: PERF-05
  statement: "The published go/adjust CPU budget targets 4 concurrent WebRTC sessions on the v2.0 host (16-core 7950X3D); the per-session CPU-ms/frame ceiling is derived from this target."
  author: architect
  basis: "Co-driver decision during Phase 8 discuss (2026-07-05): 4 = conservative POC target leaving generous per-session headroom for the JPEG→VP8 transcode."
  status: locked
~~~

~~~yaml
assumption:
  record_author: architect
  accountable_owner: architect
  id: A8-1
  subject_ref: D-11
  statement: "The JPEG→VP8 transcode for 4 concurrent sessions fits within the derived CPU headroom (aggregate transcode ≈2 physical cores at the FPS cap) on this host."
  author: architect
  why_unverifiable_now: "Phase 8 measures only the current JPEG-passthrough cost; the actual JPEG→VP8 transcode cost is not measured until the Phase 11 feasibility spike."
  expires:
    kind: phase_id
    value: "11"
  fallback_if_invalidated: "Phase 11 'adjust' tunes the per-session CPU-ms/frame ceiling and/or the concurrent-session cap; it never cancels WebRTC delivery (locked in ROADMAP/REQUIREMENTS)."
  status: confirmed
~~~

---

*Phase: 08-performance-instrumentation-baseline*
*Context gathered: 2026-07-05*
