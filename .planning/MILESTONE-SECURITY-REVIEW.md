---
phase: close
name: v2.0 Streaming Performance & WebRTC — Security Review
author: security-engineer
responsible: security-engineer
artifact_kind: security-report
status: locked
verdict: pass_with_debt
milestone: v2.0
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/phases/12-webrtc-server-transcode-lifecycle/12-VERIFICATION.md
  - .planning/phases/13-webrtc-signaling-negotiation-client/13-VERIFICATION.md
  - .planning/phases/14-invariant-reverification-leak-audit/14-VERIFICATION.md
  - .planning/MILESTONE-SECURITY-REVIEW.md
  - SPEC.md
---

# Milestone Security Review — GlassGate v2.0 Streaming Performance & WebRTC

**Verdict: PASS_WITH_DEBT.** An independent review of the new v2.0 attack surface
(WebRTC signaling + media pipeline + binary WS transport) found **no blocker** for
the stated POC posture (SPEC §4/§7: localhost/trusted-network, anonymous sessions,
not a production boundary). Two findings were **fixed in-milestone**; the rest are
accepted debt mapping to SPEC §22 production hardening.

## Controls that hold (sound)
- **Concurrent-WebRTC cap enforced before allocation:** `webrtc.Manager.TryStart`
  calls `Gate.TryAcquire()` before `New()` (no pion/encoder built at capacity →
  `ErrAtCapacity` → shed to WS); `Conn.Close` is `closeOnce` → exactly-once slot
  release (`wg.Wait` + encoder close). Phase-14 leak matrix proves exactly-once
  release across all six teardown triggers.
- **Malformed signaling is error-handled, not panicking:** `SetRemoteDescription`
  /`AddICECandidate` errors are logged + degraded on (`webrtc_signal.go`), nil-safe
  when no Conn; every inbound message bounded by `SetReadLimit(1<<20)`.
- **RTCP path bounded:** PLI/FIR only set an atomic `forceKey` consumed ≤ once per
  encode; keyframe cadence bounded by MaxFPS + keepalive (no goroutine/mem DoS).
- **cgo boundary clean:** the live server path feeds the VP8 **encoder** only
  server-side CDP JPEG (decoded first by pure-Go `image/jpeg`); the VP8 **decoder**
  + libwebp decode never receive attacker-controlled bytes (decoder is perf/test
  only). No untrusted data reaches any C decoder.
- **v1.0 invariants preserved:** single-writer WS (all signaling egress via
  `sess.Send`/`OnICECandidate`→`sess.Send`; no socket writes in the handlers);
  UI-01 (WebRTC delivers a VP8 media track → `<video>.srcObject`; no remote HTML in
  the DOM; SDP consumed by the browser stack, not injected); `SetReadLimit`
  preserved; navigation-SSRF unchanged.

## Findings

### F-1: unbounded pre-answer ICE buffer — FIXED (was medium)
`webrtcSignaler.onRemoteICE` buffered client trickle-ICE candidates without bound
while awaiting the answer — a local client could flood `webrtc_ice` (never
answering) to grow per-session memory. **Fixed:** `pendingICE` is now capped at
`maxPendingICE=64`; excess candidates are dropped with a debug log
(`internal/server/webrtc_signal.go`).

### F-2: reconnect orphaned the prior WebRTC Conn + accumulated cap slots — FIXED (was medium)
A WS disconnect did not close the WebRTC Conn (only armed grace); a reconnect built
a fresh signaler that minted a NEW Conn and overwrote the session's lone
`webrtcStop` hook without closing the prior one — a repeatedly-reconnecting client
could hold multiple live Conns for one session (bounded by the cap of 4), consuming
the shared cap and detaching the prior Conn from deterministic teardown. This
undermined the milestone's own INV-02 (leak-free) / RTC-03 (enforced cap)
guarantees, so it was fixed rather than accepted. **Fixed:** `handleWS` teardown now
calls `sess.StopWebRTC()` on disconnect (prompt slot + goroutine release), and
`signaler.start()` defensively closes any lingering Conn before minting a new one
(`internal/server/websocket.go`, `internal/server/webrtc_signal.go`). Regression
test: `TestWebRTCReconnectDoesNotLeakCapSlots` / `TestWebRTCRenegotiationClosesPriorConn`.

### F-3: ICE offer discloses server local-interface IPs — ACCEPTED DEBT (low POC / medium prod)
`api.NewPeerConnection(Configuration{})` uses no `SettingEngine` → pion gathers HOST
candidates carrying the server's local IPs, trickled to the client. Standard WebRTC
local-IP disclosure; strongly mitigated by the `127.0.0.1` default bind (only a
local client negotiates). **Future hardening (SPEC §22 network policy):** mDNS
candidate obfuscation (`SetICEMulticastDNSMode`) and/or a `SettingEngine` IP filter.

### F-4: ICE connectivity checks emit outbound UDP to client-specified addresses — ACCEPTED DEBT (low POC / medium prod)
Client-supplied remote ICE candidates feed pion's ICE agent, which sends STUN
binding-requests (outbound UDP) to each candidate address — a **new** egress vector
the v1.0 navigation-SSRF guard does not cover (blind, UDP-only, no readable
response without matching ICE creds). Mitigated by the `127.0.0.1` bind (attacker
must be local) and no configured ICEServers. **Future hardening (SPEC §22):**
`SettingEngine.SetIPFilter` / candidate policy + per-session netns egress control.
Compounds the v1.0 accepted low (WS Origin check disabled).

### F-5: PLI/FIR flood → per-session keyframe amplification — ACCEPTED DEBT (low)
A sustained RTCP PLI flood makes every emitted frame a (larger) keyframe — a
bandwidth/CPU amplification **bounded by the frame rate** (no memory/goroutine DoS;
the decoupling is sound). Acceptable for the single trusted local client; prod
rate-limiting is SPEC §22 future work.

### F-6: `--webrtc` flag help vs default-on mismatch — FIXED (informational)
WebRTC is on by default (`config.Defaults().Enabled=true`) but the `--webrtc` flag
defaulted false and its help said only "enable". **Fixed:** help now reads
"enable/disable … ON by default, pass `--webrtc=false` to disable"
(`internal/config/config.go`).

## Carried v1.0 debt (unchanged)
SSRF DNS-rebinding TOCTOU (medium) · WS Origin check disabled (low) · `/debug`
`profile_dir` exposure (low) — all still accepted for the POC posture (SPEC §22).
Also: no live Chromium-crash watcher (F14-1) — the sweeper reaps crashed sessions.

## Disposition
`PASS_WITH_DEBT`: 2 findings fixed in-milestone (F-1, F-2), 1 clarified (F-6), 3
accepted as SPEC §22 production hardening (F-3, F-4, F-5). No blocker for the v2.0
POC. The residual debt is bounded by the concurrent cap (4), the `127.0.0.1`
default bind, and the documented not-a-production-boundary posture.

## Records

```yaml
gate_result:
  record_author: security-engineer
  accountable_owner: security-engineer
  id: G-v2.0-security-review
  kind: security_review
  gates_subject: milestone-v2.0-transport-rework
  evaluator: reviewer
  verdict: pass_with_debt
  status: accepted
  remediation_owner: architect
  method:
    - "independent review of the v2.0 WebRTC attack surface (signaling, media pipeline, cgo boundary, v1.0 invariants)"
    - "no blocker for the POC posture; 2 findings fixed in-milestone (F-1 ICE buffer cap, F-2 reconnect Conn release), 1 clarified (F-6), 3 accepted as SPEC §22 debt"
  pass_with_debt_details:
    accepted_debt:
      - "F-3 ICE host-candidate local-IP disclosure (mDNS / SettingEngine IP filter — SPEC §22)"
      - "F-4 ICE connectivity-check UDP egress (candidate policy / per-session netns — SPEC §22)"
      - "F-5 PLI-flood keyframe amplification (prod rate limiting — SPEC §22)"
    acceptance_basis: "localhost/trusted-network POC posture (SPEC §4/§7); all residuals bounded by the concurrent cap of 4 + the 127.0.0.1 default bind; each maps to SPEC §22 production hardening"
  evidence_refs:
    - agent://V20SecReview
    - internal/server/webrtc_reconnect_test.go
```
