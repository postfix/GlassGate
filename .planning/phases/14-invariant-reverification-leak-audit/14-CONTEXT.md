---
author: architect
responsible: architect
emitted_at: 2026-07-06T11:45:00.000Z
phase: 14
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/MILESTONE-AUDIT.md
  - SPEC.md
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
---

# Phase 14: Invariant Re-verification & Leak Audit — Context

**Gathered:** 2026-07-06 (in-band). The final v2.0 phase: prove the transport
rework (Phases 9/10/12/13) did not break any v1.0 safety invariant and leaks
nothing across transports + triggers. Requirements **INV-01**, **INV-02**.

<domain>
## Phase Boundary

This phase VERIFIES; it builds test/audit machinery, not features. It is the
milestone's regression gate before close.

**In scope (three deliverables):**

1. **Invariant re-verification suite** (INV-01) — re-assert every v1.0 safety
   invariant against the reworked code, across transports:
   - **Single-writer WS** (`-race`): exactly one goroutine writes the conn; the
     `{meta,payload}` pair is atomic. Re-run the Phase-9 race tests + a WebRTC-on
     variant (signaling messages also go through the single writer).
   - **UI-01 — no remote HTML in the client DOM**: base64/ws-binary render via
     image decode; WebRTC via a `<video>` media track. No path injects target
     HTML. Assert in the client integration tests (all transports).
   - **Download quarantine** (DL): the Phase-6 quarantine holds unchanged (the
     rework did not touch the download path). Re-run the DL tests.
   - **SSRF guard** (SEC-01): the browser-path SSRF guard is unchanged; re-run
     the adversarial SSRF tests. (WebRTC adds no navigation path.)
   - **`SetReadLimit(1<<20)`** preserved on the accept path (and any Go
     measurement client) — a >32 KiB frame + a large SDP survive.
   - **`CGO_ENABLED=0` fallback build** compiles AND streams the WS/JPEG path
     (WebRTC + WebP simply unavailable) — the always-available floor.

2. **Six-trigger leak matrix** (INV-02) — after many sessions per transport
   (base64, ws-binary, WebRTC), goroutine + process + PeerConnection counts
   return to baseline across ALL SIX teardown triggers:
   idle · absolute · disconnect-grace · client-disconnect · explicit close ·
   **crash → Manager.Close → stopWebRTC**. Measured via `runtime.NumGoroutine`
   (in-process) + pprof/pgrep (process/Chromium) where a real browser is used.

3. **SPEC §20 MVP regression** — the 11 v1.0 acceptance criteria still pass
   under each transport mode (auto/ws-binary/ws-base64, and webrtc when enabled).

## The bar (hard)
- Every invariant above has a passing assertion (not a claim) tied to the
  reworked code; `-race` clean on the transport + session + server packages.
- The leak matrix shows return-to-baseline for goroutines (and PeerConnections
  via `webrtc.Gate().Live()==0`) after N cycles on EACH trigger incl. crash.
- `CGO_ENABLED=0 go build ./... && go test` (WS/JPEG subset) green.
- No SPEC §20 regression under any transport.
</domain>

<decisions>
## Implementation Decisions
- **D-01 — reuse, don't reinvent.** Most invariants already have Phase-3/6/9
  tests; this phase RE-RUNS them against HEAD and ADDS the cross-transport +
  WebRTC-on variants and the crash-path leak case (the genuinely new surface).
- **D-02 — leak audit is in-process first.** `runtime.NumGoroutine` +
  `webrtc.Gate().Live()` give a deterministic, CI-friendly goroutine/PeerConnection
  baseline check (fake launcher, no Chromium) for all six triggers. A pprof/pgrep
  pass with a REAL browser (cgo, skip w/o Chromium) confirms process + Chromium
  reclamation for a smaller N.
- **D-03 — the crash trigger** is exercised by simulating the Chromium exit that
  drives `Manager.Close` (the existing crash-handling path) with a WebRTC session
  active, asserting `stopWebRTC` ran and nothing leaked.
- **D-04 — SPEC §20 regression** is a checklist re-run (the Phase-1..7 suites +
  a transport-parametrized smoke), recorded in `14-01-SUMMARY.md` / the
  VERIFICATION artifact.
</decisions>

<canonical_refs>
- `SPEC.md §20` — the 11 MVP acceptance criteria.
- `internal/session` leak/lifecycle tests + `Manager.Close`; `internal/webrtc`
  Phase-12 leak test (`Gate().Live()`, goroutine baseline) — extend to the matrix.
- `internal/security` (SSRF), `internal/download` (quarantine), Phase-9 WS race
  tests — the invariant suites to re-run.
- `.planning/MILESTONE-AUDIT.md` (v1.0) — the invariants list this refines.
</canonical_refs>

---

*Phase: 14-invariant-reverification-leak-audit*
