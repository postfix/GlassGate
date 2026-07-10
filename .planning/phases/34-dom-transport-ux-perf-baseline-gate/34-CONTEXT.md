---
author: architect
responsible: architect
emitted_at: 2026-07-10T18:45:00.000Z
phase: 34
artifact_kind: context
milestone: v6.1
status: active
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-CONTEXT.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-DECISION.md
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-VERIFICATION.md
---

# Phase 34: DOM-Transport UX/Perf Baseline & Gate — Context

**Gathered:** 2026-07-10
**Status:** Ready for planning

<domain>
## Phase Boundary

Extend the existing `perf/domgate` harness to capture and **commit** a loopback-valid baseline of the
DOM-over-WS experience, per GO/HYBRID content class, so every Phase 35/36 speed/smoothness claim is a scored
baseline→after result rather than an assertion. Satisfies **MEAS-03** and discharges the **`O-v6.1-baseline-gate`**
obligation (baseline MUST land before the ASSET/LOAD speed phases).

**This is a MEASURE-ONLY phase.** It changes no producer/proxy/client *behavior*: the `/proxy` egress path,
the DOM producer, and every pixel path stay byte-for-byte behavior-identical. The only source edits are
**measurement instrumentation** (near-zero-cost counters/hooks) plus a new local corpus fixture and harness
report fields. Optimization is Phases 35 (asset speed) / 36 (loading UX) / 38 (robustness) — explicitly NOT here.

**Contract (Hoare frame):**
- **P (assume):** the Phase-32 DOM tier works on the GO/HYBRID classes (live-hardened vs `ssbp --transport dom`);
  `perf/domgate` already measures steady-state bytes/CPU, interaction, IME, storm P2 backlog-slope, memory×N,
  robustness, and a live Wikipedia run; the DOM producer already tracks `SnapshotEvents`/`SnapshotBytes` via
  `dom.StatsFor(sid)`; the client exposes `window.__ggDomStats`.
- **Q (establish):** a **committed** baseline reports, per GO/HYBRID class, the deterministic loopback signals
  (first-paint; initial-snapshot bytes + wire-byte ratio; subresource waterfall count/bytes/redundant-fetch/
  connection-reuse+TLS-handshake counts; steady-state bytes + server CPU; reload/reconnect outcome) at p50/p95
  with <10% warmed variance, plus a separately-labeled qualitative live `bbc.com` run, plus the clipboard-absent
  "before", plus recorded optimization targets for the two biggest levers.

</domain>

<decisions>
## Implementation Decisions

### Corpus (article-class fixture)
- **D-34-1:** Add a **realistic** local `article.html` fixture to `perf/domgate/corpus/` — real-shaped article
  DOM (prose, headings, inline styles, image/font subresources) sized in the realistic heavy-article range —
  as the **deterministic, loopback-valid** baseline for the HYBRID article class (LOAD-01's main compression
  target). A synthetic-huge fixture was rejected as gameable. The live Wikipedia run + a live `bbc.com` run stay
  as **separate, qualitative, network-dependent** evidence (never variance-bound).

### Subresource-waterfall instrumentation
- **D-34-2:** The waterfall counters (invocations, unique-vs-**redundant** URL, **connection dial vs reuse** via
  `net/http/httptrace`, byte total, TLS-handshake count) are captured **server-side on the `/proxy` path**
  (`internal/server/proxy.go` `handleProxyAsset`) — exact, deterministic, and the *exact code Phase 35 changes*,
  so before/after is honest. This is **instrumentation only** (no egress-behavior change → ADDITIVE-ONLY-clean;
  ASSET-02 bounds untouched). Client `PerformanceResourceTiming` is a **cross-check**, not the source of truth.
- **D-34-2a (seam note):** The proxy is on `*Server`, keyed by `{session_id}` in the path — so the counters live
  in a **parallel per-sid registry mirroring `dom.statsRegistry` / `dom.StatsFor`**, NOT in `session.Metrics()`
  (that is the frame pump). On loopback there is no real TLS, so the TLS-handshake count is a **dial-count proxy**
  and MUST be labeled as such in the report.

### First-paint zero-point (pinned now; LOAD-03 scores against it)
- **D-34-3:** Record **BOTH** first-paint instants: **(a)** client WS-connect → first non-blank snapshot applied
  to the mirror (DOM) / first frame drawn (pixel) — the **headline LOAD-03 metric**, most sensitive to LOAD-01/02;
  and **(b)** session-create/kiosk-nav-start → first paint — the server-render-inclusive instant. Recording both
  future-proofs the comparison (an instant cannot be added later without re-baselining). Reported as a
  localhost-valid latency signal (loopback wall-clock), p50/p95.

### Reconnect outcome + clipboard "before" shape
- **D-34-4:** Reload/reconnect is recorded as a **labeled pass/fail outcome** (no-blank / no-flicker, reusing the
  F-32-reconnect + F-32-iframe-flood conditions) **+ a re-snapshot count** — NOT a timing metric (Phase 38 owns
  reconnect *hardening*; loopback reconnect timing is noisy and would imply a variance-bound signal that isn't).
  The Phase-37 clipboard-absent "before" is recorded as a **failed copy-out + paste-in assertion** (proves the
  before-state honestly, not a prose note).

### the agent's Discretion
- Exact report JSON field names/shape and how the new signals thread through `report.go` / `main.go`'s corpus
  list — planner/engineer choice, consistent with the existing `ClassResult` conventions.
- Where the article fixture's subresources are sized/sourced (as long as it is realistic, deterministic, and
  loopback-served like the other corpus pages).
- The exact `httptrace` wiring and the per-sid proxy-stats registry lifecycle (mirror `dom.StatsFor`).

</decisions>

<disciplines>
## Lenses surfaced for this phase

> **Lenses, not rules.** Each entry is a perspective surfaced for this phase. Downstream agents engage with it:
> adopting, refining, or reasoning past it. Divergence-with-reasoning is a successful interaction.

~~~yaml
disciplines:
  - section: "inline"
    name: "non-perturbing-measurement"
    scope:
      - "perf/domgate/* (new first-paint hook, waterfall counters, report fields)"
      - "internal/server/proxy.go handleProxyAsset (httptrace counters)"
      - "web/dom-client.js __ggDomStats (first-paint hook)"
    guidance: >
      The instrumentation that establishes the baseline must not measurably perturb the numbers it freezes.
      Prefer atomic counters and a single first-paint timestamp read over per-event synchronous work or a
      heavy hook in the hot path — a costly probe biases the very baseline every later phase is scored against.
    rationale: >
      This is a measure-first keystone: the baseline is the yardstick for Phases 35/36. Observer effect here
      does not just add noise — it silently miscalibrates every downstream win/loss judgement.
    override_signals:
      - "The added overhead is explicitly measured and either negligible relative to the signal or subtracted from the reported number (then it is characterized, not hidden)."
      - "A signal is only obtainable via a slightly costlier probe (e.g. a CDP round-trip) AND that cost is disclosed and held constant across the baseline and every after-run so the delta stays valid."
~~~

</disciplines>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Requirements & locked decisions (v6.1)
- `.planning/REQUIREMENTS.md` — **MEAS-03** (the phase's whole bar: signals, variance, loopback-valid labeling,
  clipboard-absent before, optimization targets); the three locked `decision:` records
  **D-v6.1-measure-first-loopback-valid** (deterministic loopback counters/ratios, NOT wall-clock latency; live
  runs qualitative), **D-v6.1-compress-payload-only**, **D-v6.1-ux-branch-experimental**; the open obligation
  **O-v6.1-baseline-gate** (baseline before 35/36).
- `.planning/ROADMAP.md` §"Phase 34" — the three Success Criteria (per-class signal set; separate labeled
  bbc.com run + clipboard "before"; optimization targets — "optimization, not a feasibility GO/NO-GO").

### Measurement-honesty precedent (v6.0)
- `.planning/phases/31-dom-transport-feasibility-gate/31-CONTEXT.md` — the measurement-honesty caveats: loopback
  wire bytes are valid **only as ratios**; live public-site measurement is noisy → p50/p95 with warm-up trim,
  label localhost-valid (CPU/latency/sizes) vs network-dependent (bandwidth).
- `.planning/phases/31-dom-transport-feasibility-gate/31-DECISION.md` — `D-31-gate` HYBRID-ONLY per-class
  verdict; defines which classes are GO (static-doc/dashboard/low-motion form) vs HYBRID (article/infinite-scroll)
  — i.e. the corpus classes this baseline must span.
- `.planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-VERIFICATION.md` — the F-32-reconnect +
  F-32-iframe-flood fixes the reconnect outcome (D-34-4) must confirm still hold; the D32-* residuals.

### Code the harness extends / instruments
- `perf/domgate/main.go`, `measure.go`, `measure_extra.go`, `report.go`, `proc.go`, `fixtures.go`,
  `corpus/*.html` — the existing throwaway harness + local corpus this phase EXTENDS (do not rebuild). Existing
  `measureClass` (steady-state bytes/CPU), `measureStorm` (P2 backlog slope), `measureMemory`, `measureRobustness`,
  live-Wikipedia arm, `ClassResult`/`Report`, `writeReport`, `p50/p95` + warm-up-trim conventions.
- `internal/dom/dom.go` — `domSnapshotMeta` + `sess.SendFrameEnvelope` (the {meta,payload} pair); the producer
  `Stats` (`SnapshotEvents`, `SnapshotBytes`) already track **initial-snapshot bytes**, exposed via
  `dom.StatsFor(sid)` — the existing seam for the snapshot-bytes + wire-ratio signal, and the registry pattern to
  mirror for the proxy counters.
- `internal/server/proxy.go` — `handleProxyAsset` (the `/proxy/{session_id}?u=` egress path); the counter seam
  for the subresource waterfall (D-34-2). ASSET-02 bounds (scheme allow-list + `security.HostIsBlocked`, MIME
  allow-list, `proxyMaxBytes`/`proxyFetchTimeout`) MUST stay behavior-identical — instrumentation only.
- `web/dom-client.js` — `window.__ggDomStats` (the harness's out-of-band client stats surface, UI-01-safe); the
  first-paint hook (D-34-3) extends it.
- `internal/metrics/metrics.go` + `internal/session/session.go` — `Counts.BytesSentTotal`, `Snapshot`,
  `Session.Metrics()` (the **frame pump** metrics; the pixel/steady-state wire-byte baseline via
  `pixelWireBytes`). NOTE: this is NOT where the proxy counters belong (see D-34-2a).
- `docs/ARCHITECTURE.md` — invariants + the "Experimental DOM Transport" section (INPUT-02 / ASSET-02 / UI-02
  posture the phase must preserve).

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- `perf/domgate` — a working DOM-vs-pixel measurement harness with `measureClass`/`measureStorm`/`measureMemory`/
  `measureRobustness`, a corpus loader, a live-Wikipedia arm, `ClassResult`/`Report`, `writeReport`, and the
  measure-first p50/p95 + warm-up-trim helpers. Phase 34 adds signals, a fixture, and report fields — it does not
  start over.
- `dom.StatsFor(sid)` + the producer `Stats{SnapshotEvents, SnapshotBytes, ...}` — initial-snapshot bytes are
  ALREADY counted server-side; the wire-byte ratio is derivable against `pixelWireBytes(sess)`.
- `window.__ggDomStats` — the established out-of-band client-stats channel the harness reads via `readDomStats`;
  the first-paint timestamp hook lands here.

### Established Patterns
- **`sync.Map` per-sid stats registry** (`dom.statsRegistry` → `dom.StatsFor`) — the precedent to mirror for a
  new per-session `/proxy` counter registry (proxy is `*Server`-scoped, keyed by `{session_id}` in the path).
- **`{meta, payload}` pair over the single-writer pump** — snapshot bytes = `len(meta)+len(payload)` (dom.go:186).
- **Measure-first reporting** — p50/p95, warm-up trim, `localhost_valid` vs network-dependent labeling
  (`internal/metrics` `LocalhostValid`; `perf/domgate` summary). The new signals follow the same labeling.

### Integration Points
- `internal/server/proxy.go` `handleProxyAsset` → `net/http/httptrace` `GotConn.Reused` for connection-reuse +
  a per-sid redundant-URL/dial/handshake counter registry (measurement-only).
- `web/dom-client.js` → a first-paint timestamp on `window.__ggDomStats` (WS-connect→first-non-blank).
- `perf/domgate/corpus/` → new `article.html`; `main.go` corpus list + `report.go`/`ClassResult` → the new
  first-paint / snapshot-bytes+ratio / waterfall / reconnect-outcome / clipboard-before fields; a labeled
  qualitative `bbc.com` arm alongside the existing Wikipedia arm.

</code_context>

<specifics>
## Specific Ideas

- Grounded in the co-driver's **observed pain** running the real `ssbp --transport dom` binary (2026-07-10):
  slow subresource loading (fresh `http.Client` per asset + per-asset cookie CDP round-trip + no cache), a
  blank-then-pop DOM load, and no DOM-mode clipboard. Phase 34 turns each pain into a **committed number** so
  the fix is scored, not asserted.
- The `bbc.com` live run is the co-driver's own reference site — keep it as the qualitative smoke.
- Wikipedia (~3.6 MB uncompressed snapshot) is the canonical heavy-article example motivating LOAD-01; the new
  local `article.html` is its deterministic stand-in.

</specifics>

<deferred>
## Deferred Ideas

- **All optimization** — connection-reuse/cache/cookie-amortization (Phase 35 ASSET), snapshot compression +
  loading state + progressive first-paint (Phase 36 LOAD), drift/reconnect hardening (Phase 38 REL). Phase 34
  measures the *before*; it changes no behavior.
- **Reconnect re-render timing metric** — a Phase-38 concern; recorded here only as a pass/fail outcome +
  re-snapshot count (D-34-4).
- **ASSET-05 Service-Worker fork** (pre-registered REJECT) and **CLIP-05 programmatic-selection spike** — design
  forks belonging to discuss-phase 35 / 37, not this baseline phase.

*No scope creep surfaced — discussion stayed within the measure-only boundary.*

</deferred>

## Records

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-34-1
  subject_ref: perf/domgate/corpus/article.html
  statement: >
    The HYBRID article class gets a realistic local article.html fixture as its deterministic loopback-valid
    baseline (LOAD-01's main compression target; corpus currently has only a live Wikipedia arm).
  author: architect
  chosen: >
    Add a realistic-shaped article.html (prose/headings/inline styles/image+font subresources, realistic heavy
    range) to perf/domgate/corpus/; keep live Wikipedia + bbc.com as separate qualitative network-dependent runs.
  why: >
    A deterministic, repeatable article baseline is required to score the LOAD-01 compression win baseline->after;
    a realistic shape keeps the ratio generalizable.
  status: locked
  dependency_scope: local_only
  rejected_alternatives:
    - alternative: reuse heavy-app.html + the live Wikipedia run for the article class
      reason: leaves the article-class deterministic signal absent (a live run is never variance-bound)
    - alternative: a synthetic-huge fixture sized to exaggerate the compression lever
      reason: gameable; the win would not generalize to real article DOM
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-34-2
  subject_ref: internal/server/proxy.go
  statement: >
    The subresource-waterfall counters (invocations, redundant-URL, connection dial-vs-reuse, bytes,
    TLS-handshake dial-count proxy) are captured server-side on the /proxy path as measurement-only instrumentation.
  author: architect
  chosen: >
    Instrument handleProxyAsset with net/http/httptrace (GotConn.Reused) counters in a per-sid registry mirroring
    dom.statsRegistry/dom.StatsFor (NOT session.Metrics, which is the frame pump); client PerformanceResourceTiming
    is a cross-check only; TLS-handshake count is a loopback dial-count proxy, labeled as such.
  why: >
    /proxy is the exact code Phase 35 (ASSET) changes, so server-side counters give an honest before/after; it is
    instrumentation only (no egress-behavior change -> ADDITIVE-ONLY-clean; ASSET-02 bounds intact).
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: client-side only (PerformanceResourceTiming / CDP Network), proxy.go untouched
      reason: cannot observe server-side connection reuse (the ASSET-03 lever) directly -> weakens the yardstick
  required_postcondition:
    - the /proxy egress behavior (scheme allow-list + HostIsBlocked, MIME allow-list, proxyMaxBytes/timeout) is byte-for-byte unchanged
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-34-3
  subject_ref: web/dom-client.js (__ggDomStats first-paint hook)
  statement: >
    The glass-to-first-paint zero-point is pinned now because LOAD-03 (Phase 36) is scored against this baseline.
  author: architect
  chosen: >
    Record BOTH instants: (a) client WS-connect -> first non-blank snapshot applied / first frame drawn (headline
    LOAD-03 metric); (b) session-create/kiosk-nav-start -> first paint (server-render-inclusive). Reported as a
    localhost-valid latency signal, p50/p95.
  why: >
    An instant cannot be added later without re-baselining; recording both future-proofs the Phase-36 comparison.
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: WS-connect -> first non-blank only
      reason: forces a re-baseline if Phase 36 later needs the server-render component
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-34-4
  subject_ref: perf/domgate (reconnect outcome + clipboard-before recording)
  statement: >
    Reload/reconnect and the Phase-37 clipboard-absent "before" are recorded as outcomes/assertions, not timing metrics.
  author: architect
  chosen: >
    Reconnect = a labeled pass/fail outcome (no-blank/no-flicker, reusing the F-32-reconnect + F-32-iframe-flood
    conditions) + a re-snapshot count; clipboard-absent = a recorded FAILED copy-out + paste-in assertion.
  why: >
    Phase 38 owns reconnect hardening and loopback reconnect timing is noisy (a timing metric would imply a
    variance-bound signal that isn't); a failed clipboard assertion proves the before-state honestly.
  status: locked
  dependency_scope: local_only
  rejected_alternatives:
    - alternative: also record a reconnect re-render timing metric
      reason: a Phase-38 concern; noisy on loopback; risks implying a variance-bound signal
```

---

*Phase: 34-dom-transport-ux-perf-baseline-gate*
*Context gathered: 2026-07-10*
