---
author: architect
responsible: architect
emitted_at: 2026-07-10T22:00:00.000Z
phase: 38
artifact_kind: context
milestone: v6.1
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-SUMMARY.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md
status: active
---

# Phase 38: Stream Robustness & ADDITIVE-ONLY Re-verification — Context

**Gathered:** 2026-07-10
**Status:** Ready for planning (CLOSES v6.1)

<domain>
## Phase Boundary

Harden **and regression-lock** DOM stream robustness (REL-03/04/05) and re-verify the ADDITIVE-ONLY +
preserve-isolation guardrail (INV-11), closing the v6.1 milestone. Everything is ADDITIVE-ONLY on the
branch-experimental DOM tier — the pixel path, the shared `FrameEnvelope`/`writePump`, and the
`internal/session` mailbox semantics are **byte-for-byte unchanged** (INV-11). Four requirements:

- **REL-03 (reconnect/iframe-flood, regression-lock)** — the Phase-32 LIVE fixes for F-32-reconnect
  (reload → blank mirror; fixed by `dom.Resync` forcing a fresh `FullSnapshot` through the WARM binding +
  the client draining `pending` on Replayer build) and F-32-iframe-flood (cross-origin sub-frames each
  starting their own recorder and flooding the shared `__ggDomEmit` binding; fixed by the top-frame-only
  guard `if (window.self !== window.top) return;` in `bootstrap.go`) must be locked by an **AUTOMATED**
  Go regression against a **LOCAL heavy fixture** in `perf/domgate/corpus` — deterministic, `-p 1`-safe,
  `requireChromium`-guarded — proving no blank, no flicker, no browser accumulation. `bbc.com` stays a
  **MANUAL smoke only** (non-deterministic → never an automated-suite dependency). *(fold red-team F7.)*
- **REL-04 (heavy/churny stability)** — the mirror stays stable under sustained mutation on the
  top-frame-only fix + the REL-02-proven cap-16 drop-oldest control mailbox, with bounded client heap/CPU and
  no flicker; a mutation storm (a NO-GO/pixel-fallback class) **degrades gracefully** (no crash, no wedge).
  The bar is graceful degradation, NOT fidelity (a storm is intrinsically a pixel-fallback class).
- **REL-05 (drift self-heal + error recovery, tuned)** — the REL-01 periodic re-snapshot cadence
  (`defaultResnapshotInterval=5s`, `cfg.Streaming.DomResnapshotInterval`; the fnv64a `FullSnapshot`
  content-hash dedup already bounds the P31 88-re-snapshots/7s identical storm) is tuned, and a client rrweb
  drift-throw (rrweb #1414 — `addEvent` throws on a desynced mirror) triggers a **BOUNDED** re-snapshot
  recovery (debounced + capped) rather than silent degradation; measured `drift=0` sustained on the GO/HYBRID
  corpus with re-snapshot volume bounded on adversarial pages.
- **INV-11 (ADDITIVE-ONLY + preserve-posture SUBSET re-verify)** — the pixel smoke (`ws-binary` + `tile`,
  incl. real-Chromium `TestTileBrowserPixelCorrectVsWSBinary`) stays green, both build legs stay green, and
  the DOM safety posture is preserved on the new paths: INPUT-02 (capture-phase suppression incl. the CLIP-05
  selection change), ASSET-02 (SSRF/scheme/MIME/size bounds on `/proxy` incl. the shared-client per-hop
  redirect re-check + cross-user cache-leak prevention from Phase 35), UI-02 (sandbox no-`allow-scripts`
  inert rebuild incl. the LOAD-01 decompression + CLIP glue). **This is the SUBSET re-verify — NOT the full
  v1–v5 invariant re-verification (INV-09), which remains the deferred merge-gate debt D6.0-1.**

## What is NOT in this phase (scope discipline)

- **NO INV-09 full v1–v5 re-verify** (deferred merge-gate D6.0-1) — this is the ADDITIVE-ONLY + preserve-posture
  SUBSET only.
- **NO Phase-33 pixel-fallback detector** (canvas/WebGL/`<video>`/cross-origin-iframe/closed-shadow-DOM;
  deferred D6.0-1).
- **NO pixel-path change** — ws-binary / tile / WebRTC / ws-base64, the shared `FrameEnvelope` / `writePump`,
  and `internal/session` mailbox semantics stay untouched (INV-11).
- **NO `bbc.com` automated dependency** — live reconnect stays a manual smoke.
- **NO milestone-close work** (security review / docs refresh / audit) — those are the architect-driven close
  AFTER the independent qa gate; this phase does NOT author `38-VERIFICATION.md` (qa owns it).
</domain>

<grounding>
## Grounded starting point (verified against HEAD on `anvil/phase-31-dom-transport-feasibility-gate`)

### The two F-32 defects and their SHIPPED fixes (locking targets)
From `32-VERIFICATION.md` (live findings, both `resolved`):
- **F-32-reconnect** — a reload/reconnect reconnected `status: ready` but with a BLANK mirror. Three
  compounding causes, all fixed: (1) the producer now OUTLIVES a WS disconnect (grace window) and a reconnect
  forces a fresh `FullSnapshot` through the WARM binding via `dom.Resync` (resets the REL-01 dedup + re-runs
  the in-page recorder) instead of re-`Expose`ing (which raced the fresh binding's listener and lost the
  snapshot); (2) the DOM transport navigates ONLY on first connect (`domReconnect` guard in
  `websocket.go`) — re-navigating would reload the page and capture the blank transitional state as the
  client's first snapshot; (3) `web/dom-client.js` drains `pending` on Replayer build (`drainPending()` in
  the `replay.min.js` onload). Verified live: example.com + bbc.com reload → re-render (5 reloads).
- **F-32-iframe-flood** — on bbc.com the mirror flickered render→blank. `EvalOnNewDocument` injects the record
  bootstrap into EVERY document, so cross-origin ad/tracking iframes each started their OWN recorder and
  flooded the shared `__ggDomEmit` binding with FullSnapshots for the WRONG document (1206 snapshots/27s),
  thrashing the client's single-page Replayer. Fixed: `bootstrap.go`'s `recordBootstrapFn` records the TOP
  frame only (`if (window.self !== window.top) return;` at line 37) — rrweb serializes same-origin iframe
  content inline; cross-origin ad iframes are inert placeholders regardless. Verified: 1206 → 1 snapshots,
  body stable at 451,281 B across 8 samples.

### Reliability primitives already present (build on, do not re-invent)
- `internal/dom/dom.go`: `forward` routes FullSnapshots to the frame mailbox + everything else to the cap-16
  control mailbox; the **fnv64a `FullSnapshot` content-hash dedup** (`shouldCoalesceSnapshot`,
  `lastSnapHash`) coalesces a snapshot byte-identical to the last one SENT (bounds the identical-storm);
  `Resync(sess)` (`resetDedup()` + `reinvoke()`) forces a fresh snapshot through the warm binding;
  `defaultResnapshotInterval = 5 * time.Second` (line 65); `Stats.SnapshotEvents`/`MutationEvents`;
  `StatsFor(sid)`; `DriftCheck(page)` (on-demand CDP DOM-node-count oracle, off the hot path).
- `internal/dom/bootstrap.go`: the injected `recordBootstrapFn` — top-frame-only guard,
  `checkoutEveryNms: resnapMs` periodic re-snapshot, in-page batching (40 ms flush / 250-event cap),
  reconnect-safe restart (`window.__ggDomRecStop`).
- `web/dom-client.js`: live-mode rrweb Replayer in a sandboxed (`allow-same-origin`, NO `allow-scripts`)
  iframe; `pending` buffer + `drainPending()`; `feedEvent` already CATCHES an `addEvent` throw and counts it
  as `stats.addEventErrors` (the rrweb #1414 drift signature) — but currently only counts it, no recovery;
  `reveal()` on first non-blank snapshot; capture-phase INPUT-02 suppression via `guardMirrorFocus`.
- `internal/server/websocket.go`: `handleWS` DOM fork calls `dom.Resync(sess)` on reconnect (else
  `dom.Start`), navigates only on first connect (`domReconnect` guard); `readLoop` dispatches control
  messages (`select_transport{mode:"dom",domDeflate}` → `dom.SetDeflateNegotiated`); default
  `Sessions.DisconnectGrace = 30s` (so the producer survives a reload).
- `internal/config/config.go`: `Streaming.DomResnapshotInterval` (default `5s`) + `Streaming.DomDeflate`
  (default `true`).

### Harness + test scaffolding
- `perf/domgate` (a `package main` CLI, MANUAL/host-heavy) already has `measureReconnect` (F-32 reconnect,
  grace=30s), `measureStorm` (sustained-mutation backlog verdict), `measureRobustness` (adversarial capture/
  threw/disabled), `measureMemory` (client heap/server RSS by N). Corpus fixtures:
  `static-doc/dashboard/article/infinite-scroll/heavy-app/storm/anti-instrument/interactive/canvas/video/
  cjk-ime`. 34-BASELINE §4 confirms the F-32-reconnect fix HOLDS in the harness (`reSnapshots=1`, no blank),
  and warns Phase 38 that the harness steady-state default `DisconnectGrace=0` closes the session
  synchronously on a WS drop (reconnect structurally impossible) — the reconnect probe uses the production
  30s grace.
- `internal/server` DOM E2E scaffold (the automated-regression home): `requireChromium` (metrics_test.go),
  `newDOMTransportServer` / `clientBrowser` / `openClient` / `waitDOMMirrorText` (clipboard_dom_test.go,
  tile_integration_test.go, indicator_integration_test.go), and the raw-WS harness (`dialRaw`, `writeCtl`,
  `readCapsMsg`, `fakeLaunch`) in transport_negotiation_test.go / dom_deflate_test.go.
</grounding>

<decisions>
## Gray-area defaults (grounded; overridable at plan-time)

- **D-38-1 — REL-03 automated regression lives in `internal/server` as a `requireChromium` browser E2E**
  (the established DOM-E2E home; reuses `newDOMTransportServer`/`clientBrowser`/`openClient`), NOT in the
  `perf/domgate` CLI (that stays the MANUAL heavy harness). It loads a **LOCAL heavy fixture added to
  `perf/domgate/corpus`** (per the locked REL-03 wording), served via the test's own httptest probe server.
- **D-38-2 — the iframe-flood lock is a NEW corpus fixture `reconnect-iframe-heavy.html`** carrying a heavy
  top-level DOM (so it is a "heavy fixture") + several `srcdoc` same-origin sub-frames + several genuinely
  **cross-origin** sub-frames (via a `%SUBFRAME_BASE%` placeholder the test substitutes with a SECOND
  loopback origin, mirroring `article.html`'s `%ASSET_BASE%` convention). The top-frame-only guard is
  ORIGIN-AGNOSTIC (`window.self !== window.top`), so srcdoc sub-frames exercise it identically to cross-origin
  ad iframes; the cross-origin frames make the reproduction faithful to the exact F-32 scenario.
- **D-38-3 — the iframe-flood assertion is server-side + behavioral: `dom.StatsFor(sid).SnapshotEvents` stays
  `<= 3` over a bounded window** (a static heavy page produces exactly 1 initial snapshot; identical periodic
  re-snapshots coalesce via the fnv64a dedup) — removing the guard would make each of N sub-frames emit a
  distinct FullSnapshot → count jumps to `1 + N`. Corroborated by per-frame checks on the SERVER page
  (top frame `__ggDomRecording === true`; srcdoc sub-frames have the bundle injected but `__ggDomRecording
  !== true`, proving the guard held) and by the client mirror staying non-blank + body-stable (no flicker).
- **D-38-4 — "no browser accumulation" is the in-process, deterministic signal `len(mgr.List())` staying at
  1 across N reconnect cycles with the SAME `sess.ID`** (shared isolation = one Chromium reused; a client
  reload reuses the session, never a new `Create`). This is more robust than a host-global `pgrep` count
  (racy, and we are `-p 1` serial anyway); the operator-facing `pgrep -fc chromium == 0` after-each-run
  check is enforced OUTSIDE the suite by the runner.
- **D-38-5 — drift self-heal is EVENT-DRIVEN recovery added as the complement to the TIME-DRIVEN periodic
  re-snapshot.** A client `addEvent` throw (drift) requests a fresh snapshot from the server via a new
  `{type:"dom_resnapshot"}` control message → `readLoop` calls `dom.Resync(sess)` (reuses the SHIPPED
  reconnect recovery path). It is BOUNDED client-side: **debounced (min 1500 ms between requests)** and
  **capped (≤ 4 requests per rolling 30 s window)**, so a continuously-drifting adversarial page cannot storm
  the server; the budget resets on a clean `fullsnapshot-rebuilded` (drift healed). Values are client-side
  constants in `dom-client.js` (the recovery is a client behavior; no config knob needed).
- **D-38-6 — the REL-01 periodic cadence stays `5 s` (no `config.go` change).** The tuning finding is that the
  fnv64a content-hash dedup already bounds the identical-snapshot storm (an identical periodic re-snapshot is
  coalesced), so a shorter cadence is unnecessary and a longer one delays self-heal; `5 s` is confirmed
  adequate and the NEW lever is the bounded event-driven recovery (D-38-5), which heals faster than waiting up
  to a full interval. `cfg.Streaming.DomResnapshotInterval` remains the operator escape hatch.
- **D-38-7 — REL-04/05 evidence is captured by BOUNDED automated Go tests (deterministic, `-p 1`,
  requireChromium), not a heavy `perf/domgate` sweep.** A storm test (bounded ~3 s on `storm.html`) proves
  graceful degradation (session alive, bounded client heap, no wedge, cap-16 mailbox holds); a bounded
  drift-recovery test proves debounced/capped requests. The `perf/domgate` `measureStorm`/`measureRobustness`/
  `measureReconnect` probes remain the MANUAL richer measurement (and 34-BASELINE §4 already recorded the
  reconnect PASS). This keeps the host safe (the storm/mutation workloads are the most host-stressful in the
  repo).
- **D-38-8 — new client→server control message `dom_resnapshot` is additive + forward-compatible:** a session
  with no live DOM producer (`dom.Resync` returns false) is a safe no-op; a non-dom transport never sends it;
  the message needs no new `controlMessage` field. INV-11 preserved (pixel paths never see it).
- **D-38-9 — thresholds:** storm-window `= 3 s`; client-heap ceiling `= 256 MiB` (generous — the cap-16
  mailbox bounds server→client backlog, and the inert mirror holds one DOM); drift-debounce `= 1500 ms`;
  drift-window-cap `= 4 / 30 s`; iframe-flood snapshot bound `<= 3`; reconnect cycles `= 3`. All are
  documented and adjustable if the plan surfaces a tighter/looser real bound.
</decisions>

<success_criteria>
## What must be TRUE at the close (goal-backward)

1. **REL-03 locked:** an automated `requireChromium`, `-p 1`-safe, deterministic Go regression against the
   local heavy corpus fixture reproduces + locks BOTH F-32 conditions — reconnect re-syncs to a fresh
   non-blank snapshot (no blank, client drains `pending`) across N cycles; a page with cross-origin +
   srcdoc sub-frames keeps `SnapshotEvents <= 3` (top-frame-only holds, no flood, no flicker); no browser/
   session accumulation. `bbc.com` documented as a MANUAL smoke.
2. **REL-04 proven:** sustained mutation stays stable (cap-16 drop-oldest mailbox holds, bounded client heap,
   no flicker); a mutation storm degrades gracefully (no crash/wedge) — recorded by a bounded automated test.
3. **REL-05 tuned:** the 5 s cadence + fnv64a dedup keep re-snapshot volume bounded; a client drift-throw
   triggers a BOUNDED (debounced + capped) `dom_resnapshot` recovery via `dom.Resync`; `drift=0` on GO/HYBRID
   recorded (`addEventErrors == 0`).
4. **INV-11 re-verify (the close):** the FULL suite passes BOTH legs — cgo `go test -race -p 1 ./...` +
   nocgo `CGO_ENABLED=0 go test -p 1 ./...` — with the pixel smoke green and per-invariant (pixel / INPUT-02 /
   ASSET-02 / UI-02) test citations in `38-SUMMARY.md`; both build legs + `gofmt`/`vet`/`node --check` clean;
   INV-09 explicitly noted deferred (D6.0-1).
5. **Hygiene:** everything UNCOMMITTED; branch/`main` unchanged; no strays staged; `anvil-cc debt query` clean;
   serial browser runs with `pgrep -fc chromium == 0` after each.
</success_criteria>

*Context gathered: 2026-07-10 by architect (engineer build span, closing phase).*
