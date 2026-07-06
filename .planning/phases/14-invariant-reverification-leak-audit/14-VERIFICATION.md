---
author: qa
responsible: architect
emitted_at: 2026-07-06T13:50:00.000Z
phase: 14
artifact_kind: verification
status: passed
parent_artifacts:
  - .planning/phases/14-invariant-reverification-leak-audit/14-CONTEXT.md
  - .planning/phases/14-invariant-reverification-leak-audit/14-01-SUMMARY.md
---

# Phase 14 Verification — Invariant Re-verification & Leak Audit

**Verdict: PASSED.** The final v2.0 phase; independently re-run both build legs +
a real-browser §20 smoke.

## Success criteria (ROADMAP Phase 14)
1. **v1.0 invariants re-verified against the reworked code; `-race`;
   `CGO_ENABLED=0` compiles + streams.** ✓ — `go test -race -p 1 ./internal/...`
   ALL packages PASS (browser 10.7s, input 4.7s, server 13.9s, session 10.2s,
   stream 10.0s, security, webrtc 7.2s, codec, config, metrics, vp8);
   `CGO_ENABLED=0 go build ./...` + `go test -p 1 ./internal/...` PASS (WS/JPEG
   fallback intact; WebRTC → `vp8.ErrNoCGO`).
2. **Six-trigger leak matrix returns to baseline across transports incl. crash.**
   ✓ — `TestAllTriggersReleaseWebRTC` (explicit/disconnect/grace/idle/absolute/
   crash → `Manager.Close`→`stopWebRTC` exactly once),
   `TestConcurrentTriggerReleasesWebRTCOnce` (`-race`, ×16), real-Conn goroutine
   baseline + `Gate().Live()==0` (`TestConnCloseNoGoroutineLeak`, Phase 12). The WS
   transports share the same trigger→Close teardown (transport-agnostic).
3. **No SPEC §20 regression under any transport.** ✓ — green suite (v1.0 behavior
   tests re-run) + real-browser smoke (WS canvas render + click round-trip; WebRTC
   `<video>` render + `--webrtc=false` fallback).

## Commands (independently run)
- `go test -race -p 1 ./internal/...` → all PASS (62.9s).
- `CGO_ENABLED=0 go build ./...` → exit 0; `CGO_ENABLED=0 go test -p 1 ./internal/...`
  → all PASS (42.6s).
- `go test -count=1 -race -run 'AllTriggers|ConcurrentTrigger|WebRTCStop' ./internal/session/`
  → PASS; `CGO_ENABLED=0 go test ./internal/webrtc/...` → PASS.
- Real-browser: local interactive page renders over WS (variance 222) + click
  advances a frame + changes the canvas (input round-trip); WebRTC `<video>`
  renders live content + fallback (Phase 13 evidence).

## Finding (routed to milestone audit / security review)
- **F14-1 (low, pre-existing, non-blocking):** no dedicated Chromium-crash watcher
  wires process death → `Manager.Close`; `Close` is the documented crash
  convergence point and the sweeper (idle/absolute timeout) reaps a crashed
  session → `Close` → `stopWebRTC`. The WebRTC engine is always released, just not
  instantly on crash. An explicit crash watcher for prompt cleanup is future work
  (carry to v2.0 close / SPEC §22).

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: architect
  id: G-14-invariant-reverification-leak-audit
  kind: verification_gate
  gates_subject: phase-14-invariant-reverification-leak-audit
  evaluator: go-test-race-both-legs+real-browser-smoke
  verdict: pass
  status: accepted
  method:
    - "full suite go test -race -p 1 ./internal/... PASS (all v1.0 invariant tests re-run against the WebRTC rework)"
    - "CGO_ENABLED=0 build + test PASS (WS/JPEG fallback intact; WebRTC -> vp8.ErrNoCGO)"
    - "six-trigger leak matrix: every trigger -> Manager.Close -> stopWebRTC exactly once; -race; Gate().Live()==0; goroutine baseline held"
    - "SPEC §20 no regression: green behavior suite + real-browser render + click round-trip smoke"
  findings:
    - "F14-1 low/pre-existing: no live Chromium-crash watcher; sweeper reaps crashed sessions -> Close -> stopWebRTC (release always happens, not instant). Future work."
  evidence_refs:
    - internal/session/leak_matrix_test.go
    - internal/webrtc/webrtc_nocgo_test.go
```
