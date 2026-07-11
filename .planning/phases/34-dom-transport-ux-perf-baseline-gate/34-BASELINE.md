---
author: architect
responsible: architect
artifact_kind: baseline
phase: 34
milestone: v6.1
status: active
emitted_at: 2026-07-10T20:20:00.000Z
requirements: [MEAS-03]
discharges: [O-v6.1-baseline-gate]
parent_artifacts:
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-PLAN.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-results/domgate-results.json
---

# Phase 34 — DOM-Transport UX/Perf BASELINE (MEAS-03)

**Committed, loopback-valid baseline** of the DOM-over-WS experience per GO/HYBRID content class, so every
Phase 35 (ASSET) / 36 (LOAD) speed claim is scored **baseline → after**, not asserted. Discharges
`O-v6.1-baseline-gate`.

- **Harness:** `perf/domgate` (extended, not rebuilt), `-trials 5`, warmup 2s, window 6s, isolation `shared`,
  chromium `/usr/bin/chromium` v149, `--headless=new`. Raw: `34-results/domgate-results.json` +
  `domgate-summary.txt` + 5 mirror screenshots.
- **Run window:** 2026-07-10 (serial; a co-driver JuiceShop integration scan ran concurrently on the host —
  this inflates the *latency/CPU* CV a little but leaves every deterministic byte/count signal exact).
- **Labeling (per D-v6.1-measure-first-loopback-valid):** the DETERMINISTIC signals below (bytes, fetch
  counts) are loopback-valid and variance-bound. Latency/CPU are localhost wall-clock (bandwidth-unconstrained
  → they *understate* the real-network first-paint win). The `wikipedia`/`bbc` runs are **live, qualitative,
  network-dependent — NOT variance-bound** and excluded from the gate.

## 1. Per-class baseline (DOM, N=5 p50/p95)

| Class | first-paint (WS→snap) p50/p95 ms | initial-snapshot B | steady wireB/s (dom) | srvCPU ms p50 | proxy upstream / redundant |
|---|---|---|---|---|---|
| static-doc      | 46.9 / 98.7  | 60 844  | 0       | 10  | 0 / 0 |
| dashboard       | 27.9 / 32.2  | 2 946   | 1 045   | 40  | 0 / 0 |
| **article** (new) | 54.9 / 95.7 | 33 209 | 0       | 10  | **5 / 0** |
| infinite-scroll | 41.7 / 45.2  | 8 420   | 41 888  | 170 | 0 / 0 |
| heavy-app       | 94.3 / 142.2 | 306 802 | 76 101  | 230 | 0 / 0 |

- **Deterministic signals all pass the variance gate** (`initialSnapshotBytes`, `wireBytesProduced`,
  `proxyUpstreamFetches`, `proxyRedundantFetches`: `VarianceOK=true` every class × transport — the MEAS-03
  gate). CV is exactly 0% / Min==Max for the static-content and count signals; the steady-byte signals of the
  dynamic classes (dashboard/infinite-scroll/heavy-app `wireBytesProduced`, heavy-app `initialSnapshotBytes`)
  vary by ≤0.9% (Min≠Max but well inside the 10% gate). This is the MEAS-03 gate.
- **first-paint CV is elevated this run** (static-doc 45.5%, article 29.8%, heavy-app 23.0%) from concurrent
  host load; it is a latency signal, NOT gated. The p50s are still a usable localhost floor; the honest LOAD
  yardstick is the *snapshot bytes* (below), which compression reduces directly.
- Only `article` has subresources (5 PNGs → 5 `/proxy` upstream fetches). The `<link>` stylesheet is
  **rrweb-inlined server-side** (not a `/proxy` fetch) → 5, not 6. The other four classes are self-contained
  (0 subresources) by design.

## 2. Wire-byte ratios (DOM vs tile, baseline p50)

| Class | snapshot dom/tile | steady dom/tile |
|---|---|---|
| dashboard       | 0.027 | 0.057 |
| infinite-scroll | 0.042 | 1.268 |
| heavy-app       | 3.678 | **5.474** |
| static-doc / article | 0 (degenerate) | 0 (degenerate) |

- **DOM wins big on low-motion** (dashboard steady ≈ 6% of tile). **DOM loses on heavy churn** (heavy-app
  steady ≈ 5.5× tile) — the expected HYBRID result (D-31 gate). static-doc/article ratios are degenerate: both
  transports go to ~0 steady bytes for static content and tile has no "snapshot-bytes" concept, so the ratio
  is 0/0 — read `initialSnapshotBytes` for those instead.

## 3. Subresource waterfall (`/proxy`, full profile — live arms)

| Class | requests | upstream | redundant | dials | reused | TLS | bytesRelayed |
|---|---|---|---|---|---|---|---|
| wikipedia-live | 59 | 59 | 0 | **2** | **57** | 6 | 877 220 |
| bbc-live       | 71 | 71 | 0 | **4** | **67** | 8 | 2 636 498 |

- **KEY FINDING (folds the Wave-1 discovery):** connection reuse is **ALREADY saturated**. `/proxy`'s
  `&http.Client{}` has a nil `Transport`, so it inherits `http.DefaultTransport`'s process-wide keep-alive
  pool → same-host subresources are **reused, not re-dialed** (wikipedia 57/59, bbc 67/71 reused). **Adding a
  shared keep-alive Transport is NOT the Phase-35 lever** — that win is already banked. (Loopback TLS-handshake
  is a dial-count proxy per D-34-2a; these live arms are the honest TLS evidence: 6 and 8 real handshakes.)

## 4. Reconnect outcome (D-34-4, F-32 re-render)

| Transport | outcome | blank | reSnapshots | reconnect-redundant | addEventErrors |
|---|---|---|---|---|---|
| dom (article)  | **pass** | false | 1 | 0 | 0 |
| tile (article) | pass | false | — | 0 | 0 |

- **The F-32-reconnect fix HOLDS** under the production-default 30s disconnect grace: reload → WS reconnect →
  fresh `FullSnapshot` applied (`reSnapshots=1`), no blank, no apply-error spike. Confirms Phase-32's live
  finding in the harness.
- **Measurement note (important for Phase 38):** the harness `harnessConfig` uses `DisconnectGrace=0` for the
  steady-state probes (immediate reap, no browser accumulation). With grace=0 `websocket.go` closes the session
  *synchronously* on the WS drop, so reconnect is structurally impossible — the reconnect probe therefore runs
  its rig with the **production default 30s grace**. A grace=0 run mis-reports reconnect as `fail/blank`; that
  is a harness-config artifact, not a product regression.
- **`reconnect-redundant=0`:** the immediate reload re-fetches nothing through `/proxy` — the `Cache-Control:
  private, max-age=60` on `/proxy` responses lets the client HTTP-cache absorb a within-window reload. This
  **re-scopes** the ASSET redundant-fetch lever (see §6).

## 5. Clipboard-absent "before" (Phase-37 baseline)

`copyOut=false  pasteIn=false  method=structural` — in dom/`shared` mode the mirror is a sandboxed rrweb
rebuild: `caps.clipboard=false` (client `__ggClipboard.enabled=false`), `window.__ggDomClient` exposes no
copy/paste/writeText method, and a best-effort overlay Ctrl+C leaves the client clipboard unpopulated
(`navigator.clipboard.readText()` permission-blocked in headless → structural assertion stands). This is the
honest Phase-37 "before": DOM-mode clipboard is entirely absent.

## 6. RECORDED OPTIMIZATION TARGETS (SC3 — the two biggest deterministic levers)

**Lever 1 — initial-snapshot bytes → LOAD (Phase 36).**
- Baseline (deterministic, cv=0%): article **33 209 B**, heavy-app **306 802 B**; live wikipedia **3.59 MB**,
  bbc **761 KB**.
- Target: payload-only `dom_snapshot` compression (deflate; `enc` field + `caps.domDeflate`, **no** envelope/WS
  compression per D-v6.1-compress-payload-only) → score the **wire-byte reduction ratio** on these exact
  snapshots and the first-paint/reveal improvement (most visible on the live arms / real networks, where
  loopback's bandwidth-free first-paint understates the win). Suggested bar: ≥50% snapshot-byte reduction on
  the article + heavy-app snapshots.

**Lever 2 — `/proxy` per-subresource overhead → ASSET (Phase 35).**
- Baseline (deterministic): article **5** upstream fetches/session; connection reuse **already saturated**
  (§3); steady + reconnect redundant-fetch **0** (client Cache-Control absorbs immediate reloads).
- Because pooling is already banked and immediate-reload re-fetch is client-cached, the real Phase-35 win is
  **NOT** connection reuse and **NOT** reconnect re-fetch. It is: (a) eliminate the **per-asset cookie CDP
  round-trip** (`page.Cookies` per fetch) + the fresh-`http.Client`-per-request allocation; (b) a **server-side
  asset cache** for the cases client caching does *not* cover — cross-session, cache-cold/expired, `no-cache`/
  `Vary`/`Set-Cookie` assets. Score: Phase 35 adds a **cross-session / warm-cache** probe (a second session
  loading the same article), which today re-fetches all 5 upstream; the target is server-cache drives that
  cross-session redundant-upstream toward 0 and eliminates the per-asset cookie round-trip. (Phase 35
  re-baselines that specific cross-session signal — it is not in this single-session baseline.)

## Records

```yaml
evidence:
  record_author: architect
  accountable_owner: architect
  evidence_producer: perf/domgate
  commissioned_by: architect
  id: E-34-baseline
  subject_ref: .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-results/domgate-results.json
  kind: benchmark
  issuance:
    kind: substrate_issued
  warrant:
    kind: benchmark_measured
    scope:
      - perf/domgate
      - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-results/domgate-results.json
    rationale: >
      perf/domgate -trials 5, warmup 2s / window 6s, shared isolation, chromium v149 headless=new, loopback
      corpus (static-doc/dashboard/article[new]/infinite-scroll/heavy-app) dom vs tile + live qualitative
      wikipedia/bbc arms + reconnect + clipboard-absent probes. Deterministic signals variance-gate PASS
      (initialSnapshotBytes/wireBytesProduced/proxyUpstreamFetches/proxyRedundantFetches varianceOk=true all
      classes; exact cv=0/Min==Max for static+count signals, dynamic steady-byte signals cv<=0.9% inside the
      10% gate). article first-paint p50 54.9ms, snapshot 33209B, 5 /proxy upstream, 0 redundant. Connection
      reuse already saturated (live 57/59, 67/71). Reconnect dom PASS (reSnapshots=1). Clipboard-absent
      recorded (copyOut/pasteIn=false). Live wikipedia snapshot 3.59MB / bbc 761KB (network-dependent, labeled).
  freshness:
    status: fresh
    checked_against: HEAD
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-34-baseline-gate
  kind: implementation_gate
  gates_subject: O-v6.1-baseline-gate
  evaluator: architect
  verdict: pass
  status: accepted
  method:
    - "committed loopback-valid baseline on disk (34-BASELINE.md + 34-results/) with variance-bound deterministic signals per GO/HYBRID class"
    - "labeled qualitative bbc/wikipedia arm; clipboard-absent Phase-37 before; optimization targets for the two biggest deterministic levers"
  evidence_refs:
    - E-34-baseline
```

```yaml
obligation:
  record_author: architect
  accountable_owner: architect
  id: O-v6.1-baseline-gate
  subject_ref: .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-PLAN.md
  statement: >
    A committed, loopback-valid DOM-transport UX/perf baseline (MEAS-03) MUST exist before the ASSET (35) and
    LOAD (36) speed phases so their wins are scored baseline->after. Discharged: 34-BASELINE.md + 34-results/
    produced (see gate G-34-baseline-gate); the co-driver commits them.
  owner: architect
  created_by: architect
  kind: verification
  severity: high
  authority_basis: REQUIREMENTS.md O-v6.1-baseline-gate (open) + ROADMAP O-v6.1-baseline-gate ordering
  status: discharged
```

*Baseline authored 2026-07-10 (architect). Leave uncommitted — the co-driver drives commits.*
