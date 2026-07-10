---
author: architect
responsible: architect
emitted_at: 2026-07-10T15:45:00.000Z
phase: 32
artifact_kind: verification
milestone: v6.0
status: complete
verdict: pass_with_debt
parent_artifacts:
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-CONTEXT.md
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-PLAN.md
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-SUMMARY.md
---

# Phase 32 — VERIFICATION

**Verdict: `pass_with_debt`.** The DOM transport is productionized for the GO/HYBRID classes and verified
against the hard bar; the pixel path is unregressed. One CONTEXT success criterion (heavy-snapshot material
reduction) is reframed by measurement into a Phase-33 dependency rather than met, and one residual (IME
client-forwarding automated E2E) is carried — both tracked below, neither blocking.

**Assurance grade (honest):** this is an **architect integration-verification** (I integrated the three build
slices, found + fixed a regression, and ran the checks), **NOT an independent qa pass.** The load-bearing
claims were checked against disk + live Chromium runs (below). An independent qa re-run is available on request
before Phase 33.

## Checks performed (evidence, not claims)

| # | Success criterion (CONTEXT) | Check | Result |
|---|---|---|---|
| 1 | ASSET-02 cookie/MIME/SSRF proxy | `go test ./internal/server -run TestProxy` (5 cases: allowed-MIME 200, `text/html`→415, private→403, `u=""`→400, nil-Page no-panic) | **PASS** |
| 1 | ASSET-01 end-to-end | domgate: live Wikipedia infobox images render through `/proxy` (screenshot 253 KB, faithful) | **works** |
| 2 | INPUT-02 no client-nav | domgate interaction (dom): `click rt=102ms echo=true`; rebuilt DOM did not navigate the client; capture-phase suppression armed in `guardMirrorFocus` | **holds** |
| 3 | IME | domgate return-path `你好世界`→correct @113 ms; client `compositionend`→`insert_text` + `keyCode===229` guard added (code + `node --check`) | **return-path PASS; client-forward code-verified** |
| 4 | REL-01 self-heal + drift oracle | `TestSnapshotCoalesce` + `TestSnapshotCoalesceEmptyThenContent`; `DriftCheck` exposed/compiles; domgate storm steady 60/s, drift 0 | **PASS** |
| 5 | Heavy-snapshot material reduction | domgate Wikipedia: slimDOM 3.608 MB (unchanged); measured `inlineStylesheet:false` = 3.390 MB (~6 %) → rejected (marginal + cross-origin fidelity risk) | **NOT met → Phase-33 (debt)** |
| 6 | No pixel regression (ADDITIVE-ONLY) | both build legs exit 0; `TestTileBrowserPixelCorrectVsWSBinary` (real Chromium) PASS; transport-negotiation tests PASS; `go vet ./internal/...` clean; gofmt clean on all changed files | **PASS** |

## Regression caught + fixed this pass (why architect verification earned its keep)

Wave-2 domgate verification caught that the first producer cut (a 500 ms time-based re-snapshot floor)
**blanked the mirror on every class** — it dropped the real post-navigation snapshot that follows the empty
`about:blank` snapshot within 500 ms. Replaced with content-hash dedup (drop only byte-identical repeats);
reconstruction restored to P31 parity and locked by `TestSnapshotCoalesceEmptyThenContent`. A unit-green-only
pass would have shipped a blank mirror.

## Live-server findings (running the real `ssbp` binary vs bbc.com) — one CORRECTED, two FIXED

**F-32-leak — WITHDRAWN (misdiagnosis).** I first reported a server-side Chromium leak (~661 headless mains
/ ~70 GB) as a blocking defect. A bounded controlled reproduction REFUTED it: the shipped `ssbp` server in
the default `shared` isolation runs ONE Chromium for all sessions (3 sessions → 1 pid, per the server log)
and reaps it cleanly on `SIGTERM` (`mains 0`, `total 0`). The ~661 procs / ~70 GB were MY OWN tooling churn —
three full `domgate` corpus runs + the pixel/integration tests + browser-tool opens — not a GlassGate defect.
A latent robustness note remains (D32-4, non-blocking): `cmd/ssbp/main.go` calls only `mgr.Shutdown()`, which
does not close live sessions, so under the non-default `process` isolation a server exit would orphan
per-session browsers (benign under the default `shared` mode).

**F-32-reconnect — FIXED.** The real defect the live run exposed: a client reload/reconnect to a
`--transport dom` session reconnected with `status: ready` but a BLANK mirror. Three compounding causes:
(1) `handleWS` re-ran `dom.Start` on reconnect → a re-`Expose`d `__ggDomEmit` binding whose event listener
was not warm when the immediate `record()` `FullSnapshot` fired → snapshot lost server-side (`firstSnapAt=0`);
(2) the kiosk nav re-fired on reconnect → reloaded a heavy page → the resync captured the blank transitional
state as the client's FIRST snapshot (rrweb liveMode won't rebuild away from it); (3) the client never
re-drained `pending` when the Replayer finished loading. **Fix:** the DOM producer now OUTLIVES a disconnect
and a reconnect forces a fresh `FullSnapshot` through the WARM binding (`dom.Resync`, resetting the REL-01
dedup); the DOM transport navigates ONLY on the first connect; the client drains `pending` on Replayer build.
Verified live (screenshot-confirmed): example.com AND bbc.com reload → re-render every time — bbc.com held
**447,825 B on 5 consecutive reloads** at `firstSnap≈160ms`, with no browser accumulation (shared mode,
sessions reuse one process).

**F-32-iframe-flood — FIXED.** Live on bbc.com the mirror *flickered* (rendered, then blanked, repeatedly).
Cause: `EvalOnNewDocument` injects the record bootstrap into EVERY document, so BBC's many cross-origin ad/
tracking iframes each started their OWN recorder and flooded the shared `__ggDomEmit` binding with
FullSnapshots for the WRONG document (1206 snapshots in 27 s), thrashing the client's single-page Replayer
into a flickering blank. **Fix:** the bootstrap records the TOP frame only (`if (window.self !== window.top)
return;`) — rrweb already serializes same-origin iframe content inline; cross-origin ad iframes are inert
placeholders regardless. Verified: bbc.com snapshot count **1206 → 1**, body **stable at 451,281 B across 8
one-second samples** (no flicker). Fidelity is inert-DOM quality (JS-driven responsive layout differs, since
target JS never runs client-side — the expected HYBRID-class result, not a regression).

## Debt / residuals (tracked, non-blocking)

- **D32-1 (→ Phase 33):** the HYBRID article-class initial snapshot is *intrinsically* heavy (DOM-dominated,
  not removable overhead); slimDOM is fidelity-neutral-but-negligible and the CSS lever is marginal (~6 %) +
  cross-origin-risky. The real mitigation is Phase-33 coexistence/pixel-fallback, not a Phase-32 snapshot
  trick. This is the measured reason the gate rated the class HYBRID, not GO.
- **D32-2 (qa/UAT):** the client `compositionend`→`insert_text` forwarding is verified by code review +
  `node --check`; the domgate harness drives `insert_text` directly, so a synthetic-composition-event E2E
  would close the automated gap. Recommend a browser UAT.
- **D32-3 (hygiene, pre-existing):** `internal/config/config.go` + `perf/domgate/*` show Go-1.26 gofmt drift
  but are UNMODIFIED by this phase; left untouched to avoid unrelated churn.
- **D32-4 (robustness, non-blocking):** `cmd/ssbp/main.go` closes the sweeper via `mgr.Shutdown()` but does
  not close live sessions on exit. Benign under the default `shared` isolation (Shutdown reaps the one shared
  Chromium), but under `--isolation process` a server exit would orphan per-session browsers. Fix: close all
  live sessions before/around `Shutdown` in `main.go`. Surfaced while (correctly) refuting F-32-leak.

## Records

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G-32-verify
  kind: phase_verification
  gates_subject: phase-32-dom-producer-asset-proxy-reliable-delivery
  evaluator: architect
  verdict: pass_with_debt
  status: accepted
  method:
    - ran go build both legs + go vet ./internal/... + gofmt on changed files (clean)
    - ran go test -race -p 1 on internal/dom, internal/config, internal/input, and internal/server TestProxy
    - ran real-Chromium TestTileBrowserPixelCorrectVsWSBinary (pixel no-regression) — PASS
    - ran the perf/domgate harness end-to-end (local corpus + live Wikipedia) to confirm reconstruction, proxy, input-echo, IME return-path, storm-steady
    - caught + fixed the time-floor blank-mirror regression; locked with TestSnapshotCoalesceEmptyThenContent
  evidence_refs:
    - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-SUMMARY.md
  remediation_owner: architect
```

```yaml
finding:
  record_author: architect
  accountable_owner: architect
  id: F-32-leak
  subject_ref: ssbp --transport dom server-side Chromium session lifecycle
  finder: architect
  kind: implementation_defect
  severity: high
  statement: >
    WITHDRAWN — misdiagnosis. First reported as a server browser-reaping leak (~661 headless mains / ~70GB).
    A bounded controlled reproduction REFUTED it: shared isolation (the default) runs ONE Chromium for all
    sessions (3 sessions -> 1 pid) and reaps it cleanly on SIGTERM. The mass chromium was the author's own
    tooling churn (3 domgate corpus runs + integration tests + browser automation), not a GlassGate defect.
    Superseded by F-32-reconnect (the real bug) + D32-4 (latent process-mode shutdown note).
  disposition: resolved
  evidence_refs:
    - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-VERIFICATION.md
```

```yaml
finding:
  record_author: architect
  accountable_owner: architect
  id: F-32-reconnect
  subject_ref: internal/dom Resync/warm-binding + internal/server/websocket.go dom-fork nav-once + web/dom-client.js pending-drain
  finder: architect
  kind: implementation_defect
  severity: high
  statement: >
    A client reload/reconnect to a --transport dom session reconnected (status ready) with a BLANK mirror.
    Causes: (1) handleWS re-ran dom.Start on reconnect -> re-Exposed binding raced the immediate snapshot and
    lost it server-side; (2) kiosk nav re-fired on reconnect -> reloaded a heavy page -> resync captured the
    blank transitional state as the client's first snapshot (rrweb liveMode won't rebuild away); (3) client
    never re-drained pending when the Replayer built. FIXED: producer outlives disconnect + reconnect forces a
    fresh FullSnapshot through the warm binding (dom.Resync, dedup reset); DOM transport navigates only on the
    first connect; client drains pending on Replayer build. Verified live on example.com + bbc.com (5 reloads).
  disposition: resolved
  evidence_refs:
    - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-VERIFICATION.md
```

```yaml
finding:
  record_author: architect
  accountable_owner: architect
  id: F-32-iframe-flood
  subject_ref: internal/dom/bootstrap.go recordBootstrapFn (per-document injection into sub-frames)
  finder: architect
  kind: implementation_defect
  severity: high
  statement: >
    On a heavy site (bbc.com) the DOM mirror flickered render->blank. EvalOnNewDocument injects the record
    bootstrap into every document, so cross-origin ad/tracking iframes each started a recorder and flooded the
    shared __ggDomEmit binding with FullSnapshots for the wrong document (1206 snapshots/27s), thrashing the
    client Replayer. FIXED: the bootstrap records the TOP frame only (window.self !== window.top guard); rrweb
    serializes same-origin iframe content inline anyway. Verified: snapshot count 1206 -> 1, body stable at
    451,281 B across 8 samples, no flicker.
  disposition: resolved
  evidence_refs:
    - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-VERIFICATION.md
```

*Phase: 32-dom-producer-asset-proxy-reliable-delivery*
*Verification authored 2026-07-10 by architect (integration-verification; independent qa re-run available).*
