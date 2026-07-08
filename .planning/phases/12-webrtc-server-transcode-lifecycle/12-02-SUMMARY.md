---
author: engineer
responsible: architect
emitted_at: 2026-07-06T12:02:00.000Z
phase: 12
plan: "12-02"
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/12-webrtc-server-transcode-lifecycle/12-02-PLAN.md
subsystem: webrtc/server
tags: [RTC-01, RTC-02, RTC-03, transcode, lifecycle]
completed: 2026-07-06
---

# Summary 12-02: session lifecycle + concurrent cap + config

**Requirement:** RTC-03. **Status:** COMPLETE + verified.

## What shipped
- **Session lifecycle** (`internal/session/session.go`, `manager.go`):
  `Session.SetWebRTCStop(func())` + unexported `stopWebRTC()` (mutex-guarded,
  nil-safe, idempotent — mirrors `streamStop`). `Manager.Close` calls
  `s.stopWebRTC()` immediately after `cancel()` and before `launched.Stop()`, so
  the PeerConnection/encoder/RTCP goroutines and the cap slot are released before
  the browser is killed — on **every** teardown trigger incl. crash→Close.
- **Concurrent cap** (`internal/webrtc/gate.go`): `Gate` — a lock-free
  atomic admission counter (`TryAcquire`/`Release`/`Live`/`Max`, clamps max≥1,
  release floored at 0). `Manager.TryStart(opts)` admits-and-builds or returns
  `ErrAtCapacity` (caller sheds to WS-binary); a build error releases the slot.
- **Config** (`internal/config/config.go`): `WebRTCConfig{Enabled, BitrateKbps,
  KeyframeIntervalSec, MaxSessions, KeepaliveInterval}` on `Config`; defaults
  `{true, 2000, 2, 4, 1s}`; `Load` fail-loud validation (max_sessions≥1,
  bitrate≥1, keyframe_sec≥1, keepalive>0). Documented in `configs/ssbp.yaml`,
  `README.md`, `SPEC.md`.

## Verification
- `internal/webrtc/gate_test.go` — `TestGateEnforcesCap` (4 admits, 5th fails,
  Release frees one), `TestGateReleaseFloor`, `TestNewGateClampsMax`,
  `TestGateConcurrent` (-race), `TestManagerTryStartAtCapacityIsErr`
  (`errors.Is(err, ErrAtCapacity)`).
- `internal/session/manager_test.go` — `TestCloseInvokesWebRTCStopOnce`
  (stopWebRTC called exactly once, **before** the browser Stop via the
  `Launched.SetStop` seam; second Close does not re-invoke),
  `TestCloseNoWebRTCStopIsNoop`.
- `internal/webrtc/webrtc_test.go` — `TestConnCloseNoGoroutineLeak` (15
  create→negotiate→push→Close cycles stay within a small delta of a warmed
  goroutine baseline; `Gate().Live()==0` after Close).
- `internal/config/config_test.go` — `TestWebRTCDefaults`,
  `TestLoadRejectsBadWebRTC`.

`go test -p 1 -race ./internal/webrtc/... ./internal/session/... ./internal/config/...`
PASS. Both build legs (cgo + `CGO_ENABLED=0`) green; `go vet` clean.

*Phase: 12-webrtc-server-transcode-lifecycle*
