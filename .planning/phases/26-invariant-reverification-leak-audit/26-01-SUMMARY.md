---
phase: "26"
plan: "26-01"
name: Invariant Re-verification & Leak Audit (tile default) + carried debts
subsystem: tile-transport / test-and-audit machinery
tags:
  - INV-05
  - INV-06
  - tile-default
  - leak-audit
  - regression-gate
  - O24-1
  - finding-O26-B
author: engineer
responsible: architect
artifact_kind: summary
status: locked
completed: 2026-07-08
parent_artifacts:
  - .planning/phases/26-invariant-reverification-leak-audit/26-01-PLAN.md
  - .planning/phases/26-invariant-reverification-leak-audit/26-CONTEXT.md
---

# Phase 26 Plan 26-01 — SUMMARY (Invariant Re-verification & Leak Audit, INV-05/INV-06)

**Verdict: EXECUTE COMPLETE.** All five deliverables (A–E) implemented with sharp, non-vacuous
assertions; both build legs compile; `go clean -testcache && go test -race -p 1 ./...` is green
(cgo leg) and the `CGO_ENABLED=0` subset is green without `-race`; gofmt-clean on every touched
file. Deliverable **B surfaced a real INV-05 gap (finding O26-B):** the worst-case full-frame tile
envelope BREACHES the client `SetReadLimit(1<<20)` at ≥ 2560×1440. Measured, not papered over —
routed UP to the architect. Proposed gate: **`pass_with_debt`** (B's bound is accepted-and-tracked).

## What was built, per deliverable

### A. Invariant re-verification under the tile DEFAULT path (INV-05)
`internal/session/invariant_reverify_tile_test.go` (**new**, `package session_test`). With a real
`tile.Sink` installed as the active Sink (`sess.SetSink(tile.NewSink(sess, …))` — the connect-time
posture of a forced-tile session), re-asserts the transport-TOUCHING invariants:
- **Single-writer WS** (`TestInvariantReverifyTileSingleWriterMailbox`): the tile Sink is the active
  writer, routes frames into the single-writer mailbox (`sess.Frames()`), and spawns **zero**
  goroutines of its own — `runtime.NumGoroutine` stays at baseline across 40 `SendFrame` calls (a
  second writer would show up here); a fresh full frame reaches the mailbox as a `tile_frame`.
- **Full-tile frame survives `SetReadLimit`** (`TestInvariantReverifyTileFullFrameReadLimit`): a
  worst-case high-entropy full frame at the default 1366×768 packs Payload (319 KiB) and Meta each
  well under 1 MiB.
- **tile↔WebRTC hand-off preserves the WS fallback**
  (`TestInvariantReverifyTileWebRTCHandoffPreservesWSFallback`): `SetSink` swaps atomically
  (tile → webrtc-stub → tile); the revert-on-WebRTC-close seam (webrtc_signal.go `onClosed`:
  `SetSink(prev)` + `ForceKeyframe`) restores tile streaming into the single-writer mailbox.

The TRANSPORT-AGNOSTIC invariants are **cited, not duplicated** (they are unchanged by the tile
default and re-run green under it): SSRF/SEC-01 (`internal/security` + `internal/browser`
hijack_integration + `invariant_reverify_test.go`), download quarantine/DL (`downloads_integration`
+ `invariant_reverify_test.go`), UI-01 no-remote-HTML (client.js textContent grep), session
isolation + encrypted persistence (`spec20_regression_test.go`, both isolation modes, persistence
off AND on). The file is pure-Go (no cgo) and runs in the `CGO_ENABLED=0` leg — it doubles as the
**cgo-free tile-stream smoke** (stdlib PNG/JPEG encode path).

### B. 1 MiB full-frame envelope bound at large viewports (INV-05 / tracked obs #2)
`internal/tile/envelope_test.go` — added `highEntropyFrame` +
`TestFullFrameEnvelopeWithinReadLimitLargeViewports` (table 1366×768 / 1920×1080 / 2560×1440 /
3840×2160). Each viewport builds a worst-case high-entropy full frame (every tile >256 colours →
the JPEG-q70 branch, the largest realistic per-tile wire bytes — a >256-colour tile is never
PNG-encoded), packs it through the real `Sink.SendFrame`/`packEnvelope` full path, and measures
`len(Payload)` + `len(Meta)`.

| Viewport | Tiles | Payload | Meta | Fits `SetReadLimit` (1024 KiB)? |
|---|---|---|---|---|
| 1366×768 | 18 | **319.1 KiB** | 1.4 KiB | ✅ |
| 1920×1080 | 40 | **632.4 KiB** | 3.0 KiB | ✅ |
| 2560×1440 | 60 | **1113.8 KiB** | 4.5 KiB | ❌ breach +89.8 KiB |
| 3840×2160 | 135 | **2506.4 KiB** | 10.1 KiB | ❌ breach +1482.4 KiB |

**Explicit ceiling:** the worst-case full frame fits 1 MiB **through 1920×1080** and **breaches at
≥ 2560×1440**. The test hard-asserts the bound where it holds (`safeTileViewportHeight = 1080`; a
regression that pushed 1080p over 1 MiB FAILS) and the Meta manifest at every viewport; it records
the breach at 2560×1440/3840×2160 as **finding O26-B** (loud `t.Logf`, routed up) — it does NOT
force-cap the viewport and does NOT weaken the limit. See the `finding` block below.

### C. Six-trigger tile leak matrix (INV-06)
Approach taken (the plan's permitted OR): **internal/server reap-proof + six-trigger
convergence-cite + a real-browser Chromium-reclamation pass** (no separate in-`session`
tile-detector variant — the video-mode detector is a `internal/server` construct, so a clean
in-`session` variant is not tractable; the convergence-cite closes the matrix).
- `internal/server/video_mode_reap_test.go` (**new**) `TestVideoModeDetectorGoroutineReaped`: the
  video-mode detector goroutine (`startVideoModeDetector` → `videoModeDriver.run`) **exits on ctx
  cancel** — 25 start/cancel cycles return `NumGoroutine` to baseline and leave **no
  `videoModeDriver.run` frame** in a full stack dump. Cgo-free (both legs).
- **Convergence-cite:** the detector ctx is a **child of `sess.Context()`**
  (`websocket.go: ctx, cancel := context.WithCancel(sess.Context())`); all six teardown triggers
  converge on `Manager.Close` → `sess.Context()` cancel (`leak_matrix_test.go` `triggerCases` +
  `TestAllTriggersReleaseWebRTC`), so that single cancel reaps the detector on EVERY trigger —
  unit reap-proof + six-trigger convergence, the v2.0 pattern.
- **dedup bounded / baseline cleared (re-cited unit proofs):** `internal/tile`
  `TestDedupCacheBoundedViaSink` (cache ≤ `dedupCap`=512) and `TestForceKeyframeResetsBaseline` /
  `TestSinkPeriodicRefreshCadence` (diff baseline nil on fresh attach + reset on `ForceKeyframe` /
  periodic refresh) — tied to the reconnect + WebRTC-revert (`ForceKeyframe`) paths.
- `internal/session/leak_matrix_tile_test.go` (**new**) `TestTileSessionChromiumReclamation`:
  real-browser (requireChromium) pass — 4 create/close cycles of a `Streaming.Transport="tile"`
  session leave **no Chromium process alive** (pid dead after Close) and **no procs under the
  session root** (Chromium returns to baseline). DB-handle release is proven by the persistence
  suite (`TestSQLiteStoreCloseReleasesDBHandle`).

### D. SPEC §20 MVP regression under the tile default
`internal/session/spec20_regression_test.go` — added `TestSpec20RegressionTileDefault` and threaded
a `transport` parameter through `spec20Manager`/`spec20AssertCriteria` (existing callers pass `""` =
config default, semantics unchanged). It anchors `config.Defaults().Streaming.Transport == "tile"`
(so the sibling MVP suite already exercises the 11 criteria under tile) and re-runs the full
11-criterion gate with tile pinned **explicitly**, persistence **OFF and ON**. Escape-hatch
transports are cited, not re-run: `transport_negotiation_test.go`, `binary_transport_test.go`,
`tile_integration_test.go`, and `config` `TestValidTransportModesAccepted`/`TestInvalidTransportIsError`.

### E. O24-1 — client `video_mode` display-switch regression test
`internal/server/video_mode_client_test.go` (**new**, requireChromium E2E, mirrors the
`tile_integration_test.go` harness) + a minimal `window.__ggVideoMode` telemetry hook in
`web/client.js` `handleVideoMode` (UI-01 preserved — object-field writes only, no
innerHTML/outerHTML/insertAdjacentHTML/document.write). It loads the real client on a tile session
and injects the **exact** wire shape the detector emits —
`{"type":"video_mode","active":true,"surface":"video"}` then `{"active":false,"surface":"canvas"}`
(confirmed against `video_mode.go` `videoModeMsg` and `client.js`: the field is **`active`**, not
`enabled`) — asserting via telemetry + live styles:
- ENTER (`active:true`) → client PREPARES a PeerConnection (`pcReady`, D-02 answer-only);
- EXIT (`active:false`) → client reverts to tile + tears the PeerConnection down (`pcReady` false),
  canvas `display:block`, `<video>` `display:none` (tile-restore).
No real media. **Closes tracked debt O24-1.** The test EXECUTES under Chromium (not skipped).

## Evidence (exact commands + results)

- `go build ./...` → exit 0; `CGO_ENABLED=0 go build ./...` → exit 0.
- `go clean -testcache && go test -race -p 1 ./...` (cgo leg) → **all packages `ok`**, no FAIL, no
  data races. Tail: `internal/browser ok`, `internal/server 25.822s ok`, `internal/session 60.141s
  ok`, `internal/tile 74.013s ok`, `internal/webrtc 7.250s ok`, `perf …` ok — 18 test packages ok.
- `CGO_ENABLED=0 go test -p 1 ./internal/{config,security,session,server,stream,tile,persistence}`
  → all `ok` (no `-race`; session 56.7s, server 23.0s, tile 5.0s).
- `gofmt -l` on all six touched Go files → prints nothing (clean). `web/client.js` is JS (gofmt N/A);
  UI-01 grep confirms no forbidden DOM sinks introduced.
- Deliverable B measured table (above) via
  `go test -run TestFullFrameEnvelopeWithinReadLimitLargeViewports -v ./internal/tile/`.
- Deliverable E executes (not skipped):
  `--- PASS: TestVideoModeClientDisplaySwitch (1.46s)` — `canvas=block, video=none, PC torn down`.

## Deviations (all justified)

1. **A is `package session_test` (external), not `package session`.** `internal/tile` imports
   `internal/session`, so a `package session` file cannot import `tile` (import cycle). The external
   test package breaks the cycle and is the idiomatic Go resolution; it uses exported session APIs
   only.
2. **Wire field is `active`, not `enabled`.** The assignment text loosely said `enabled`; the plan
   instructed to confirm the exact shape by reading the code. `video_mode.go` `videoModeMsg` and
   `client.js` `handleVideoMode` both use `active` — E uses `active`.
3. **C approach = server reap-proof + convergence-cite (+ real-browser Chromium pass)**, not a
   standalone in-`session` six-trigger tile-detector matrix (the detector lives in `internal/server`;
   an in-`session` variant is not clean). This is the plan's explicitly-permitted OR.
4. **gofmt** was run on the single touched file `spec20_regression_test.go`; this also normalized a
   pre-existing missing trailing newline on its last line — within per-phase gofmt scope, not a
   repo-wide sweep.

## Invariants preserved

Single-writer WS (tile Sink adds no writer, `-race` clean); `SetReadLimit` bound holds ≤1080p
(finding O26-B above); UI-01 (client.js edits are object-field writes only — no remote HTML sink);
WebRTC coexistence + WS fallback (SetSink swap + revert); session isolation + encrypted persistence
(SPEC §20 off/on); both build legs compile + the cgo-free leg streams the tile transport; the
video-mode detector goroutine is reaped across all six triggers; dedup cache bounded; diff baseline
cleared on attach; Chromium + DB handles return to baseline. No product feature added; no new
transport; no commit; no schema migration; no repo-wide gofmt.

## Proposed typed gate_result

```yaml
gate_result:
  phase: "26"
  plan: "26-01"
  verdict: pass_with_debt
  basis: >
    All five deliverables (A–E) implemented with sharp, falsifiable assertions. Full -race cgo
    suite green (18 pkgs ok, no races) from a clean test cache; CGO_ENABLED=0 subset green; both
    build legs compile; gofmt-clean on every touched file. INV-05 invariants re-verified under the
    tile default path; INV-06 six-trigger detector-goroutine reap proven (reap-proof +
    child-of-session-ctx convergence) with dedup bounded + baseline cleared + real-browser Chromium
    reclamation; SPEC §20 no regression (tile pinned, persistence off/on); O24-1 closed by an
    executing requireChromium client-reaction E2E.
  debt:
    - O26-B  # worst-case full-frame envelope breaches SetReadLimit at >=2560x1440 (see finding)
```

## Finding (routed to the architect)

```yaml
finding:
  id: O26-B
  requirement: INV-05
  severity: medium
  status: open_tracked
  title: Worst-case full-frame tile envelope breaches the client SetReadLimit(1<<20) at large viewports
  detail: >
    packEnvelope puts a full frame's every tile in ONE FrameEnvelope; the client reads Meta and
    Payload each under SetReadLimit(1<<20). A worst-case high-entropy full frame (every tile
    >256 colours -> JPEG-q70) scales ~linearly with pixel count. Measured Payload: 1366x768 =
    319 KiB, 1920x1080 = 632 KiB (both fit), 2560x1440 = 1114 KiB (breach +90 KiB), 3840x2160 =
    2506 KiB (breach +1482 KiB). The client pins its canvas to the SERVER device dims, so a QHD/4K
    monitor produces a full frame the client's Read would reject. Confirmed by
    internal/tile TestFullFrameEnvelopeWithinReadLimitLargeViewports (safeTileViewportHeight=1080).
  impact: >
    On a >=2560x1440 tile session the FIRST full frame (and every periodic WIRE-05 refresh / post-
    keyframe / reconnect full frame) exceeds the 1 MiB read limit; the client Read fails and the
    connection desyncs on the full frame. Delta frames are unaffected (only changed tiles). Not a
    security regression; a functional INV-05 (SetReadLimit) gap at large viewports.
  remediation_options:  # architect decision, possibly a co-driver fork
    - Raise the tile-mode client SetReadLimit above the measured 4K worst case.
    - Split a full frame across multiple FrameEnvelopes (chunked manifest) so each stays < 1 MiB.
    - Cap the tile-mode server viewport (downscale) so a full frame stays under the limit.
  decision: deferred_to_architect
```

*Phase: 26-invariant-reverification-leak-audit*
