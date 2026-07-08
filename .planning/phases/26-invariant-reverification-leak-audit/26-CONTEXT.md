---
author: architect
responsible: architect
emitted_at: 2026-07-08T13:00:00.000Z
phase: 26
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/25-measured-comparison-default-decision/25-VERIFICATION.md
  - .planning/phases/20-invariant-reverification-leak-audit/20-VERIFICATION.md
  - SPEC.md
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 26: Invariant Re-verification & Leak Audit — Context

**Gathered:** 2026-07-08 (in-band, autonomous run). Requirements **INV-05, INV-06**. The final v4.0 phase:
prove every v1.0+v2.0+v3.0 safety invariant survived the tile-transport rework **now that tile is the shipped
DEFAULT** for document content (Phase-25 decision `D-v4.0-transport-default`), and that a tile-transport session
leaks nothing — including the two tile-specific resources (the per-session dedup cache and the per-attach diff
baseline) — across all six teardown triggers. No design fork (this phase VERIFIES; the design was ratified in 25).

<domain>
## Phase Boundary

This phase VERIFIES; it builds/extends test + audit machinery, not features. It is the milestone's regression
gate before close, mirroring the v2.0 Phase-14 / v3.0 Phase-20 pattern — extended for the tile surface and the
tile-as-default posture change.

### Grounded facts (verified against HEAD, 2026-07-08)

- **Tile is now the DEFAULT transport** for document content: `config.Defaults()` + `configs/ssbp.yaml` ship
  `Streaming.Transport = "tile"` (Phase 25). Connect forces the tile Sink (`internal/server/websocket.go:121-123`
  → `Server.newTileSink` → `tile.NewSink`); ws-binary/ws-base64/auto remain the explicit escape hatch; a
  server-driven adaptive detector hands off to WebRTC on detected video (Phase 24).
- **Invariants to re-verify (INV-05)** — each must hold under the tile default path:
  single-writer WS (`-race`), no remote HTML in the client DOM (UI-01), download quarantine (DL), SSRF guard
  (SEC-01), `SetReadLimit(1<<20)`, WebRTC coexistence + WS fallback, session isolation + encrypted persistence.
  Plus: **both build legs** (default cgo + `CGO_ENABLED=0`) compile and stream (the tile encode path has a
  cgo-free leg — `internal/tile/encode_nowebp.go` — and an optional cgo webp leg — `encode_webp.go`).
- **Tile Sink leak surface (INV-06):** the Sink is per-session, installed via `session.SetSink` (an
  `atomic.Pointer[FrameSink]`), holding no goroutines of its own — it is GC-eligible when the session is
  released. Its two mutable resources are:
    - the **per-session bounded dedup cache** (`internal/tile/cache.go`: `dedupCache`, LRU, `dedupCap = 512`) —
      already proven memory-bounded at the unit level by `TestDedupCacheBoundedViaSink`;
    - the **per-attach diff baseline** (`internal/tile/sink.go`: `baseline map[image.Point]uint64`, `nil` on
      construct/refresh/`ForceKeyframe` — a fresh/reconnected attach always gets a full-tile frame, never a stale
      partial) — proven reset by `TestForceKeyframeResetsBaseline` / `TestSinkPeriodicRefreshCadence`.
- **Tile-path goroutine to reap (INV-06):** the connect path starts a ctx-bound **video-mode detector**
  goroutine when tile is forced AND WebRTC is enabled (`websocket.go:174-175`,
  `startVideoModeDetector(ctx, …)`) — the v4.0 analog of v3.0's `snapshotLoop`. It must return to baseline
  across all six triggers.
- **Six-trigger convergence:** all six teardown triggers (explicit-close, client-disconnect-immediate,
  disconnect-grace-expiry, idle-timeout, absolute-timeout, crash) converge on `Manager.Close`
  (`internal/session/leak_matrix_test.go` `triggerCases`); the existing v2/v3 matrices
  (`leak_matrix_test.go`, `leak_matrix_persistence_test.go`) prove WebRTC-engine release + `snapshotLoop` reap +
  DB-handle release across all six. The tile variant extends this convergence proof to the tile session.
- **1 MB envelope bound (carried tracked observation #2):** `packEnvelope` puts a full frame's every tile in ONE
  `FrameEnvelope` so the capacity-1 latest-wins mailbox drops whole frames atomically; a full-tile frame must fit
  the client `SetReadLimit(1<<20)`. `TestFullFrameEnvelopeWithinReadLimit` proves this ONLY at the default
  1366×768 viewport (~319 KiB worst-case). A large resized viewport (the client pins its canvas to the server
  device dims) has NOT been bounded — a worst-case high-entropy full frame scales ~linearly with pixel count, so
  a 4K viewport (~7.9× the pixels) plausibly BREACHES 1 MiB. This is a real INV-05 (`SetReadLimit`) gap to
  measure and resolve here.
- **O24-1 (carried debt, Phase-24 QA):** the ~6 lines of new client `video_mode` display-switch glue
  (`web/client.js:206-208` `handleVideoMode`) have no executing regression test (server side fully proven; the
  client reuses the tested Phase-13 WebRTC display). Close it with a client-reaction test before ship.

### In scope (1 plan, 26-01)

1. **26-01 — Invariant re-verification (tile default) + six-trigger tile leak matrix + §20 regression + the two
   carried debts.** Delegated to the engineer (executor) then independently verified by qa (verifier). Five
   deliverables:

   - **A. Invariant re-verification (INV-05), under the tile DEFAULT path.** Re-run the v1/v2/v3 invariant
     suites against HEAD with `Streaming.Transport = "tile"` in force: SSRF (`internal/security` +
     `internal/browser/hijack_integration`), download quarantine (`internal/browser/downloads_integration` +
     shared-mode variant), single-writer WS + atomic Meta/Payload pair + `SetReadLimit` (`internal/server`),
     UI-01 no-remote-HTML, WebRTC coexistence + WS fallback (`internal/webrtc` + `internal/stream` + the tile↔
     WebRTC hand-off), session isolation + encrypted persistence (both isolation modes; persistence off default
     AND on). ADD a tile-path variant asserting each still holds when the active Sink is a `tile.Sink`. Both
     build legs compile; a `CGO_ENABLED=0` smoke streams the tile transport (stdlib PNG/JPEG path; webp/WebRTC
     unavailable cgo-free).

   - **B. 1 MB full-frame envelope bound at large viewports (INV-05 / tracked obs #2).** Extend the worst-case
     full-frame bound test across a viewport range (at least 1366×768, 1920×1080, 2560×1440, 3840×2160):
     measure the worst-case (high-entropy → all-JPEG-q70) full-tile `FrameEnvelope` Payload + Meta size and
     determine the viewport ceiling under which it stays `< 1<<20`. If realistic viewports stay under, assert the
     bound and document the ceiling. **If a realistic viewport BREACHES 1 MiB, that is a `finding` (INV-05 gap)
     routed UP to the architect** — do NOT paper over it; the remediation (raise the tile read limit / split a
     full frame across envelopes / cap the tile-mode viewport) is an architect decision, possibly a co-driver
     fork.

   - **C. Six-trigger tile leak matrix (INV-06), under the tile path.** After N tile-transport sessions: the
     video-mode detector goroutine (`startVideoModeDetector`) is reaped (0 alive) + goroutines return to baseline
     across all six triggers incl. crash; Chromium-process + DB-handle counts return to baseline (subsumed by /
     extending the v2/v3 matrices); the per-session dedup cache stays bounded at `dedupCap` (re-cite / exercise
     `TestDedupCacheBoundedViaSink` in the session context) and the per-attach diff baseline is empty on a fresh
     attach and reset on `ForceKeyframe` (re-cite the tile unit proofs, tied to the reconnect/hand-off path).
     In-process (fake launcher + `runtime.NumGoroutine` + a detector stack-frame scan) for reliability; a
     real-browser pprof/pgrep pass (cgo, skip w/o Chromium) confirms Chromium reclamation for a smaller N.

   - **D. SPEC §20 MVP regression, under the tile default.** The 11 v1.0 acceptance criteria still pass with
     tile as the default transport (persistence off default AND on), and under the escape-hatch transports
     (auto/ws-binary/ws-base64 + webrtc when enabled) — no regression from the default flip.

   - **E. O24-1 — client `video_mode` display-switch regression test.** A `requireChromium` Go E2E test
     (there is no JS test harness) that loads the real client, injects `video_mode:true` then `video_mode:false`
     over the WS, and asserts the PC-prep + canvas↔video display toggle + tile-restore via a client telemetry
     flag (e.g. a `window.__gg*` state field) — **no real media**. Closes tracked debt O24-1.

### Out of scope
- Any new feature or transport. Dynamic per-region quality / downscale lever (v4.1, Out of Scope).
- Re-opening the ratified default-transport decision (`D-v4.0-transport-default`).
- Carried v1/v2/v3 SPEC §22 debt (SSRF rebinding TOCTOU, WS Origin check, WebRTC ICE local-IP disclosure, live
  Chromium-crash watcher, off-host/KMS, real auth) — documented future work, not this phase.
- The anvil-cc schema migration (STATE tracked item #4) and the repo-wide gofmt-version drift (obs #3) — both are
  **milestone-close** activities handled after this phase's verify gate, not inside 26-01.

## The bar (hard)
- Every INV-05 invariant has a passing assertion tied to HEAD **under the tile default path**; `-race` clean on
  the affected packages; both build legs compile + the cgo-free leg streams the tile transport.
- The full-frame envelope 1 MiB bound is measured across the viewport range with an explicit ceiling; either
  asserted safe for realistic viewports OR a typed `finding` routed up if breached.
- The six-trigger tile leak matrix returns to baseline for goroutines (incl. the video-mode detector),
  Chromium processes, and DB handles; the dedup cache is bounded and the diff baseline is cleared on attach.
- No SPEC §20 regression under tile default (persistence off/on) or the escape-hatch transports.
- O24-1 closed by an executing `requireChromium` client-reaction test (skip-guarded w/o Chromium).
- A typed `gate_result` (pass) recorded in 26-VERIFICATION; a typed `finding` for any residual (esp. the 1 MiB
  bound if breached).
</domain>

*Phase: 26-invariant-reverification-leak-audit*
