---
phase: "24"
plan: "01"
author: qa
responsible: qa
artifact_kind: verification
status: complete
verdict: pass_with_debt
parent_artifacts:
  - .planning/phases/24-adaptive-video-mode-switch/24-01-PLAN.md
  - .planning/phases/24-adaptive-video-mode-switch/24-01-SUMMARY.md
  - .planning/phases/24-adaptive-video-mode-switch/24-CONTEXT.md
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
---

# Phase 24 Plan 01 — VERIFICATION (Adaptive Video-Mode Switch, ADAPT-01)

**Verdict: PASS_WITH_DEBT.** The core is complete, correct, and independently
reproduced from clean; both ROADMAP Phase-24 success criteria are demonstrably
TRUE; every phase-24 test is genuine (non-tautological) and green on **both build
legs**; the ledger has **0 fail-level** findings. The single residual is the
plan's *best-effort* client-reaction browser E2E, which was not written — a
**minor, tracked verification debt** (remediation owner: architect), not a
correctness gap. Evidence + adjudication below.

This is an INDEPENDENT judgement: verdict formed from code inspection + a
from-clean test reproduction, not from trusting the SUMMARY.

---

## 1. Build / vet / test — both legs, reproduced uncached

| Check | Result |
|---|---|
| `gofmt -l` (all 14 phase-24 files) | **clean** (exit 0) |
| `go build ./...` | **exit 0** |
| `CGO_ENABLED=0 go build ./...` | **exit 0** |
| `go vet ./internal/...` | **exit 0** |
| `go test -race -p 1 -count=1` (metrics, tile, config, session, server) | **5 packages ok** (137s) |
| `CGO_ENABLED=0 go test -p 1 -count=1` (same 5) | **5 packages ok** (72s) |

Targeted `-v` confirms the new tests actually EXECUTE (not silently skipped):
all 10 `TestVideoMode*` (unit + `-race` handoff + ErrAtCapacity), `TestRecorderRecentProducedFPS`,
`TestChangedArea{RiseAndDecay,ExcludesForcedRefresh,PartialDelta}`, `TestVideoMode{Defaults,ValidationRejectsInversions(6 subtests),FlagsOverride}`,
and `TestShippedConfigParses` — all **PASS**. The only `t.Skip` in scope is a
benign shipped-config-existence guard (`configs/ssbp.yaml` present → it ran).

## 2. Completeness sweep (post-cancellation)

`go build`+`go vet` clean on both legs ⇒ no unused, dangling, or half-edited Go
symbols left by the worker cancellation. No `TODO`/`FIXME`/dead code in the
phase-24 files. `web/client.js` `handleVideoMode`/`ensureWebRTC`/`fallbackToWS`/
`handleWebRTCOffer` are a coherent, complete unit (dispatch wired at the WS
message switch `case "video_mode"`), not a partial edit.

## 3. Hysteresis controller (`internal/server/video_mode.go`) — the crux

- **Enter requires BOTH** `fps ≥ EnterFPS AND area ≥ EnterArea` held ≥ `EnterDwell`
  (`observe` L131–137); **exit on EITHER** `fps < ExitFPS OR area < ExitArea` held
  ≥ `ExitDwell` (L142–148). Separate enter/exit thresholds + dwell = real
  hysteresis, and `config.Load` **enforces** `EnterFPS>ExitFPS`, `EnterArea>ExitArea`,
  dwells>0 (config.go L497–508). ✓
- **Callbacks invoked WITHOUT the lock:** `c.mu.Unlock()` at L153 precedes
  `onEnter()` (L159); `Unlock()` at L177 precedes `onExit()` (L179). No deadlock
  when a callback synchronously tears down the Conn (which re-enters via
  `notifyClosed`). ✓
- **`onEnter` returns bool → stay-on-tile latch, no storm:** on false
  (ErrAtCapacity / disabled / no-cgo) `unavailable=true` (L168); a latched tile
  state with motion still high returns early WITHOUT re-invoking `onEnter`
  (L120–130), so no per-frame negotiation storm; the latch clears only when motion
  settles below the exit band (re-arming a fresh episode). ✓ (ADAPT-01 #2)
- **`notifyClosed` re-arms** on unexpected teardown: modeVideo→modeTile + resets
  dwell timers, idempotent in tile state (L190–198); the detector-driven exit sets
  tile state BEFORE closing the Conn, so the resulting `notifyClosed` is a no-op
  (no double-handle). ✓
- **Tests are GENUINE** (`video_mode_test.go`, injected clock, real assertions):
  blip(0.6s<1s dwell)→enters=0; sustained→enters=1/exits=0; settle→enters=1/exits=1;
  in-band oscillation (5↔9fps, 0.2↔0.4 area)→no enter/no exit; enter-needs-both
  (high-fps-low-area AND low-fps-high-area each stay tile, both-high→enter);
  unavailable→enters=1 over 5s then =2 after settle+new episode (no storm + re-arm);
  exit-on-area-alone; notifyClosed→tile+idempotent+exits=0. Non-tautological. ✓

## 4. Signals

- **Recent-window produced-FPS is SINK-INDEPENDENT** (verified from the call
  site, not the SUMMARY): `RecordProduced` is invoked at
  `internal/stream/screencast.go:148` (the CDP screencast callback), NOT from any
  sink, feeding a bucketed sliding-window (`producedWindow`, ~1 s, decays to 0 on
  settle). It therefore keeps updating across the tile→webrtc sink swap, which the
  exit detector relies on. ✓
- **Changed-area EWMA on DELTA frames ONLY** (`sink.go` L153–158): forced full
  frames (fresh attach / keyframe / periodic WIRE-05 refresh) are **excluded**
  (their all-tiles-changed is a retransmit, not motion); a no-change delta feeds
  0.0 (the settle observation). Proven by `TestChangedAreaExcludesForcedRefresh`. ✓
- **Metrics-off-by-default fix** (`manager.go` L310–311): a **live** recorder is
  forced when `Transport=="tile" && WebRTC.Enabled`; otherwise `RecentProducedFPS`
  would be a no-op returning 0 and the detector would never fire — a silent
  correctness bug, correctly closed. `TestRecorderRecentProducedFPS` proves the
  no-op recorder returns 0 while the live one is >0. ✓

## 5. Hand-off wiring

- `onEnter` triggers `sig.start()` **server-side directly** (video_mode.go L258),
  never a client `select_transport`. ✓
- **D-02 anti-steal EXISTS:** `readLoop` rejects client `select_transport{webrtc}`
  on a forced-tile session (websocket.go L433–444) — logs + ignores; only non-tile
  transports call `sig.start()`. ✓
- `onExit` closes the Conn via `sess.StopWebRTC()` → `onClosed` reverts the tile
  sink + `ForceKeyframe()` (webrtc_signal.go L249–254). ✓
- **The server-side `-race` handoff integration test is REAL, not stubbed**
  (`video_mode_handoff_test.go`, cgo): a live pion answerer + an in-process
  mailbox relay complete an actual offer→answer→ICE→**Connected** negotiation; the
  test then asserts the active sink swaps to `*webrtc.Sink`, drives settle, and
  asserts revert to `*tile.Sink`, plus the exact `video_mode{true,video}` and
  `video_mode{false,canvas}` messages. **PASS.** ✓

## 6. ErrAtCapacity (ROADMAP criterion 2)

`TestVideoModeErrAtCapacityStaysTile` fills the **real** WebRTC concurrent-session
gate to capacity, drives 5 s of sustained video motion through the real
`signaler.start()` + controller, and asserts: state stays `modeTile`;
`gate.Live()` unchanged (**no new Conn minted / no storm**); no
`video_mode{active:true}` sent (silent stay-on-tile, no error). Runs on **both
legs** (the capacity check precedes any cgo VP8 build). **PASS + genuine.** ✓

## 7. Client display switch (`web/client.js`) — code inspection

`handleVideoMode(msg)`: `active:true`→`ensureWebRTC()` (prepares the PC so the
incoming server offer is answered; display flips to `<video>` via `showVideo()` on
connect); `active:false`→`fallbackToWS()` (video→hidden, canvas→block, PC torn
down). `preVideoTransport` restores **tile** (not ws-binary) on revert. The client
only **ANSWERS** a server offer (`handleWebRTCOffer`, ordering-robust lazy PC),
**never initiates** on tile (D-02). `showVideo()` keeps the canvas `display:block`
(the UAT mouse-input fix) so input isn't swallowed. UI-01 holds (the `<video>`
plays the server's VP8 of rendered pixels; no DOM injection). Correct + complete. ✓
Regression check: Phase-13 opt-in tests use transport `auto` (not `tile`), so the
D-02 tile-only reject does not touch them — confirmed by the green server package
on both legs.

## 8. Adjudication — the flagged missing browser E2E

**Decision: NOT a correctness/verification gap that blocks; it is a minor tracked
debt → `pass_with_debt`.**

Why the client switch is adequately verified WITHOUT the browser E2E:
1. The **authoritative half** (the server making the decision + performing the
   swap/revert) is proven end-to-end by a **real WebRTC `-race` negotiation** test
   (§5), including the exact `video_mode` control messages the client keys off.
2. The client's reaction reuses the **already-shipped, UAT-verified Phase-13**
   WebRTC display code (`ensureWebRTC`/`showVideo`/`fallbackToWS`, incl. the
   canvas-stays-`display:block` fix). The genuinely NEW client code is only the
   ~6-line `handleVideoMode` dispatch + the `preVideoTransport` tile-restore.
3. The full VP8-media-displayed path across nested headless Chromium is
   **environment-limited regardless** (documented Phase-13/UAT ICE/media
   fragility); a browser E2E could at best inject `video_mode` and observe a
   telemetry/display toggle — modest incremental assurance over §5 + inspection.

Why it is nonetheless a (minor) residual: the NEW client glue
(`handleVideoMode` dispatch, `preVideoTransport` restore, ordering-robust offer
handling) has **no executing regression test** — only code inspection. The plan
listed a best-effort `requireChromium` E2E; it wasn't produced. Neither ROADMAP
success criterion depends on the client display toggle (both are server-side), and
the E2E was explicitly scoped *best-effort* — so this does not fail the gate, but
recording it as tracked debt keeps the ledger honest.

**Recommended debt:** a lightweight client-reaction test (inject
`video_mode:true/false`; assert PC-prep + canvas↔video display toggle + tile
restore via a telemetry flag — no real VP8 media needed), or the deferred browser
E2E. Owner: **architect** (route-up per the GAPS-ROUTE-UP protocol).

## 9. Ledger

`anvil-cc ledger validate --raw`: **113 findings, all `warn` level**
(`no_records_section` on SUMMARY/CONTEXT/research artifacts, pre-existing across
phases 17–24). **0 fail-level, 0 new fail-level.** ✓

---

## ROADMAP Phase-24 success criteria — both TRUE

1. **TRUE** — Sustained near-cap FPS over large changed-area → hand-off to
   WebRTC/VP8; settle → revert to tile; hysteresis prevents flapping. Proven by
   the hysteresis unit suite (blip/sustained/settle/oscillation/enter-needs-both)
   + the live `-race` tile→WebRTC negotiation→swap→revert integration test.
2. **TRUE** — `webrtc.ErrAtCapacity` → session stays on tile, stable, no failure,
   no flap, no storm; "WebRTC unavailable" is a latched-stable per-episode state.
   Proven by `TestVideoModeErrAtCapacityStaysTile` (real gate fill) on both legs.

---

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G24-1
  kind: phase_verification
  gates_subject: phase-24-adaptive-video-mode-switch
  evaluator: qa
  verdict: pass_with_debt
  status: proposed
  remediation_owner: architect
  method:
    - gofmt/go build/go vet clean, both legs (cgo + CGO_ENABLED=0)
    - go test -race -p 1 (cgo) + CGO_ENABLED=0 go test -p 1, 5 packages ok, reproduced from clean
    - code inspection of the hysteresis controller, signals, hand-off wiring, D-02 reject, and web/client.js
    - anvil-cc ledger validate --raw (0 fail-level)
  evidence_refs:
    - E24-1
    - E24-2
    - E24-3
  pass_with_debt_details:
    accepted_debt:
      - "O24-1: the plan's best-effort client-reaction browser E2E (web/client.js handleVideoMode canvas<->video on the server video_mode message) was not written — the NEW client glue has no executing regression test, only code inspection"
    acceptance_basis: "server side of the switch proven by the -race live-negotiation handoff test; client reuses the shipped/UAT-verified Phase-13 WebRTC display code; both ROADMAP criteria are server-side and TRUE; E2E was explicitly scoped best-effort with a documented nested-Chromium media limit — a minor verification residual, not a correctness gap"
```

```yaml
obligation:
  record_author: qa
  accountable_owner: qa
  id: O24-1
  subject_ref: web/client.js
  statement: >
    Add an executing regression test for the client display switch reaction
    (inject video_mode:true/false; assert PC-prep + canvas<->video toggle +
    preVideoTransport tile restore via a telemetry flag, no real VP8 media
    required), or the deferred requireChromium browser E2E.
  owner: architect
  created_by: qa
  kind: verification
  severity: low
  authority_basis: 24-01-PLAN.md Verification (best-effort requireChromium E2E) + SUMMARY flagged follow-up
  status: open
```

```yaml
evidence:
  record_author: qa
  evidence_producer: go test
  commissioned_by: qa
  accountable_owner: qa
  id: E24-1
  subject_ref: phase-24-adaptive-video-mode-switch
  kind: test
  issuance:
    kind: substrate_issued
  warrant:
    kind: test_pass
    scope:
      - internal/server (go test -race -p 1)
      - internal/metrics
      - internal/tile
      - internal/config
      - internal/session
    rationale: >
      cgo -race run of all five packages ok (137s), including the video_mode
      hysteresis unit suite, the live-negotiation tile->WebRTC handoff/revert
      integration test, and the ErrAtCapacity stay-on-tile integration test.
  freshness:
    status: fresh
    checked_against: working tree (unstaged phase-24 changes)
```

```yaml
evidence:
  record_author: qa
  evidence_producer: go test
  commissioned_by: qa
  accountable_owner: qa
  id: E24-2
  subject_ref: phase-24-adaptive-video-mode-switch
  kind: test
  issuance:
    kind: substrate_issued
  warrant:
    kind: test_pass
    scope:
      - CGO_ENABLED=0 go test -p 1 (5 packages)
    rationale: >
      cgo-free leg of all five packages ok (72s); the pure-Go detector,
      signals, config validation, and ErrAtCapacity stay-on-tile hold with no
      WebRTC cgo dependency.
  freshness:
    status: fresh
    checked_against: working tree (unstaged phase-24 changes)
```

```yaml
evidence:
  record_author: qa
  evidence_producer: qa
  commissioned_by: qa
  accountable_owner: qa
  id: E24-3
  subject_ref: internal/server/video_mode.go
  kind: manual_review
  issuance:
    kind: peer_authored
  warrant:
    kind: manual_review_attested
    scope:
      - internal/server/video_mode.go
      - internal/server/webrtc_signal.go
      - internal/server/websocket.go
      - internal/metrics/metrics.go
      - internal/tile/sink.go
      - internal/session/manager.go
      - web/client.js
    rationale: >
      Line-level inspection confirmed: enter needs BOTH signals for EnterDwell,
      exit on EITHER for ExitDwell, separate config-enforced thresholds;
      callbacks invoked lock-free; onEnter=false latches unavailable with no
      retry storm; notifyClosed re-arms; RecordProduced (thus RecentProducedFPS)
      is sink-independent (stream/screencast.go); changed-area EWMA excludes
      forced-full frames; live recorder forced on tile+webrtc; D-02 rejects
      client select_transport{webrtc} on forced-tile; client only answers,
      restores tile on revert, preserves UI-01.
  freshness:
    status: fresh
    checked_against: working tree (unstaged phase-24 changes)
```
