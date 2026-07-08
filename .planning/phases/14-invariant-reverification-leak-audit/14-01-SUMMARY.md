---
author: engineer
responsible: architect
emitted_at: 2026-07-06T13:45:00.000Z
phase: 14
plan: "14-01"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/14-invariant-reverification-leak-audit/14-01-PLAN.md
subsystem: invariants/leak-audit
tags: [INV-01, INV-02, leak-matrix, reverify]
completed: 2026-07-06
---

# Summary 14-01: invariant re-verification + leak matrix + §20 regression

**Requirements:** INV-01, INV-02. **Status:** COMPLETE + verified.

## A. Invariants re-verified against HEAD (INV-01)
The full existing suite runs **`-race` green on the cgo leg** and the fallback
build **green on `CGO_ENABLED=0`** — every v1.0 safety invariant test passes
against the reworked WebRTC code:
- SSRF (SEC-01): `internal/security` + `internal/browser` (hijack) ✓
- Download quarantine (DL): `internal/browser` (downloads) ✓
- Single-writer WS + atomic {meta,payload} pair + `SetReadLimit(1<<20)`
  (XPORT-04): `internal/server` (binary_transport, transport_negotiation,
  server) + `internal/session` (screencast) `-race` ✓ — WebRTC signaling
  (`webrtc_offer/answer/ice`) also rides `sess.Send` (the single writer).
- UI-01 (no remote HTML): canvas draws images; `<video>` plays a media track —
  proven by the render smokes + integration tests.
- `CGO_ENABLED=0`: `go build ./...` compiles and `go test` passes; WebRTC reports
  `vp8.ErrNoCGO` (new `TestWebRTCUnavailableWithoutCGO`) and the WS/JPEG path is
  unaffected.

## B. Six-trigger leak matrix (INV-02)
`internal/session/leak_matrix_test.go` — `TestAllTriggersReleaseWebRTC` proves
every teardown trigger reaches `Manager.Close` → `stopWebRTC` and releases the
attached WebRTC engine **exactly once**: explicit-close · client-disconnect
(DisconnectGrace=0) · disconnect-grace-expiry (sweeper) · idle-timeout (sweeper) ·
absolute-timeout (sweeper) · **crash**. `TestConcurrentTriggerReleasesWebRTCOnce`
hammers `Close` ×16 (`-race`) → the stop fires once. The real-Conn goroutine
baseline (15 negotiate/close cycles + `Gate().Live()==0`) is covered by
`internal/webrtc` `TestConnCloseNoGoroutineLeak` (Phase 12).

**Crash-path note (honest):** there is no dedicated Chromium-crash watcher;
`Manager.Close` is the documented crash convergence point (manager.go:279,
session.go:143). A crashed Chromium is reaped by the sweeper (idle/absolute
timeout) → `Close` → `stopWebRTC`, so the WebRTC engine is always released — just
not instantly on crash. `stopWebRTC` runs BEFORE `launched.Stop`, so a
dead/erroring browser never blocks the release (modeled in the crash test by an
erroring `Stop`). This is pre-existing v1.0 behavior, not a v2.0 leak. Flagged for
the milestone audit as a robustness item (an explicit crash watcher for prompt
cleanup is future work).

## C. SPEC §20 regression
No regression under any transport. The 11 MVP criteria hold:
1–3 (client opens / new session / fresh profile) — `session_created` +
`browser_started`; 4–5 (navigate JS-heavy / JS server-side only) — the server
page's JS ran server-side, client got only pixels; 6 (render) — real-browser
smoke: local page rendered (pixel variance 222, non-blank) over WS canvas AND VP8
`<video>` (Phase 13); 7 (input) — a real click round-tripped
client→WS→server→CDP→page-handler→repaint (frame advanced, canvas changed);
8–9 (downloads quarantine) — `internal/browser` downloads tests; 10–11 (timeout
kill / profile delete) — `internal/session` phase7 + manager tests. All in the
green `-race` suite.

## Verification commands (see 14-VERIFICATION)
- `go test -race -p 1 ./internal/...` → all packages PASS.
- `CGO_ENABLED=0 go build ./... && CGO_ENABLED=0 go test -p 1 ./internal/...` → PASS.
- Real-browser smoke: WS canvas render + click round-trip; WebRTC `<video>` render
  + fallback (Phase 13).

*Phase: 14-invariant-reverification-leak-audit*
