---
author: architect
responsible: architect
emitted_at: 2026-07-10T22:15:00.000Z
phase: 38
plan: 38-PLAN
artifact_kind: plan
milestone: v6.1
phase_type: implementation
hard_bar: true
security_relevant: true
parent_artifacts:
  - .planning/phases/38-stream-robustness-additive-reverify/38-CONTEXT.md
status: active
---

# Phase 38 — PLAN (Stream Robustness & ADDITIVE-ONLY Re-verification)

Single build span (engineer), closing v6.1. ADDITIVE-ONLY on the DOM tier; pixel path / shared envelope /
session mailbox untouched (INV-11). Steps are ordered; each ends green before the next.

## Step 1 — Corpus fixture (REL-03 locking substrate)
`perf/domgate/corpus/reconnect-iframe-heavy.html`: a heavy top-level DOM (`<h1 id="hdr">` + a large
node list) + several `srcdoc` same-origin sub-frames + several cross-origin sub-frames via a
`%SUBFRAME_BASE%` placeholder (test substitutes a 2nd loopback origin). Sets `window.__fixtureReady = true`.
Static (no server-side mutation) so `SnapshotEvents` is driven only by the initial snapshot + coalesced
periodic re-snapshots.

## Step 2 — Server: `dom_resnapshot` control message (REL-05 recovery seam)
`internal/server/websocket.go` `readLoop`: add `case "dom_resnapshot"` → `dom.Resync(sess)` (guarded to the
dom transport; a producer-less session is a safe no-op via Resync's false return). No new `controlMessage`
field. Additive + forward-compatible (D-38-8).

## Step 3 — Client: bounded drift-recovery (REL-05)
`web/dom-client.js`:
- Add `driftRecoveryRequests` to `stats`; add a `resnapshotRequester` callback + `setResnapshotRequester(fn)`
  to `window.__ggDomClient`.
- In `feedEvent`'s existing `addEvent`-throw `catch` (the rrweb #1414 drift signature), call
  `maybeRequestResnapshot()`: debounced (min 1500 ms between requests) + capped (≤ 4 / rolling 30 s window),
  budget reset on a clean `fullsnapshot-rebuilded` (drift healed). Constants documented.
`web/client.js`: in the DOM rung of `handleCaps`, wire
`window.__ggDomClient.setResnapshotRequester(function(){ send({ type: "dom_resnapshot" }); });`.
Cadence decision (D-38-6): keep 5 s; no `config.go` change.

## Step 4 — Automated tests (`internal/server/dom_robustness_test.go`, requireChromium, `-p 1`, serial)
- `TestDOMStreamRobustnessRegression` (REL-03): load the heavy iframe fixture (2nd origin substituted) →
  wait non-blank mirror (`hdr`) → assert `SnapshotEvents <= 3` over a bounded window (top-frame-only holds) +
  per-frame server-page corroboration (top `__ggDomRecording===true`; srcdoc sub-frames not recording) +
  mirror body stable (no flicker) → reload the client 3× → each reconnect re-syncs non-blank,
  `addEventErrors == 0`, `snapshotsApplied >= 1` → `len(mgr.List()) == 1` + same `sess.ID` throughout
  (no accumulation).
- `TestDOMResnapshotControlNoProducer` (REL-05, non-browser, fakeLaunch): a `dom_resnapshot` on a
  producer-less session is a safe no-op (readLoop routing + Resync graceful-false), no panic.
- `TestDOMDriftRecoveryBounded` (REL-05, browser): after render, monkeypatch `window.__ggDomReplayer.addEvent`
  to throw, feed ~15 mutations synchronously via `__ggDomClient.mutation(...)` → assert `addEventErrors`
  climbed but `driftRecoveryRequests` stayed BOUNDED (debounced, ≤ 2) and the server saw a bounded Resync
  (SnapshotEvents delta small).
- `TestDOMStormGracefulDegradation` (REL-04, browser): `storm.html`, bounded ~3 s → session alive (mirror doc
  accessible, `snapshotsApplied >= 1`), client heap `< 256 MiB`, no wedge (mutations/snapshots advancing),
  `addEventErrors == 0` (drift-free under storm — cap-16 mailbox absorbs the churn).

## Step 5 — Build + hygiene gates
`go build ./...` + `CGO_ENABLED=0 go build ./...`; `gofmt -l` clean; `go vet ./internal/... ./perf/...`;
`node --check web/dom-client.js` + `web/client.js`. Run the new tests serially (cgo `-race -p 1` + nocgo
`-p 1`), `pgrep -fc chromium == 0` after each browser run.

## Step 6 — INV-11 full re-verify + docs/handoff
Run the FULL suite BOTH legs (`go test -race -p 1 ./...` + `CGO_ENABLED=0 go test -p 1 ./...`). Update
`docs/ARCHITECTURE.md` (DOM robustness posture). Author `38-SUMMARY.md` (REL-03/04/05 evidence + the INV-11
per-invariant test-citation table + typed records). Flip ROADMAP Phase 38 `[ ]`→`[x]`; update `STATE.md`
(v6.1 build phases COMPLETE, milestone-close next). Do NOT author `38-VERIFICATION.md` (qa owns it).

## Acceptance
The `38-CONTEXT.md` success criteria, verbatim.

*Plan authored 2026-07-10 by architect.*
