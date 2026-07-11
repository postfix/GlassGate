---
author: qa
responsible: qa
emitted_at: 2026-07-11T10:58:00.000Z
phase: 42
artifact_kind: summary
milestone: v7.0
phase_type: verification
hard_bar: true
security_relevant: true
gates_milestone_close: false
status: complete
verdict: pass
parent_artifacts:
  - .planning/phases/42-full-invariant-reverification/42-CONTEXT.md
  - .planning/phases/42-full-invariant-reverification/42-VERIFICATION.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
---

# Phase 42 — SUMMARY (Full Invariant Re-verification & Leak Audit, INV-09)

The v7.0 **verify GATE** (red-team F4). Independent, read-only-on-source re-verification of the FULL v1–v6
safety-invariant suite with the DOM transport tier PRESENT + reachable, the six-trigger × DOM-goroutine leak
matrix, SPEC §20 no-regression, and both build legs. Full detail + the typed `gate_result` are in
`42-VERIFICATION.md` (primary); the invariant checklist + Hoare frame are in `42-CONTEXT.md`.

## Result: **INV-09 GREEN — `G-42-verify: passed`** → discharges `O-v7.0-inv09-before-merge`, unblocks Phase 43.

## What was verified (against CODE + tests + empirical runs, not phase prose)

- **Both legs GREEN.** `go test -race -p 1 -count=1 ./...` (cgo) → 19 pkgs `ok` / 13 no-test, EXIT 0 (server
  189.0s incl. the full DOM/Hybrid browser E2E). `CGO_ENABLED=0 go test -p 1 -count=1 ./...` (nocgo) → all
  `ok`, EXIT 0 (server 178.3s). Both logs **0 FAIL / 0 SKIP**; `pgrep -fc chromium == 0` after every browser
  run; `gofmt -l` clean, `go vet` exit 0.
- **Per-invariant table (9 invariants), all PASS** with the DOM tier present: single-writer WS (`-race`),
  SSRF incl. `/proxy` + per-hop redirect (both isolation modes, survives save/restore), download quarantine
  (per-context, no cross-session route), session isolation + cross-session leak, UI-01, UI-02 (no target JS in
  either realm), persistence (encrypted store, restore-token scoping, DB-handle release), clipboard
  (process-isolation gating), and INV-11 pixel byte-identity. Targeted `-v` proved every mapped test RAN
  (not skipped).
- **Six-trigger leak matrix CLEAN** (idle / absolute / grace / disconnect / explicit / crash). All triggers
  converge on `Manager.Close`; `AllTriggersRelease{WebRTC,CopyHook}` are 6/6 exactly-once. Every DOM-tier
  goroutine is reaped: rrweb injection (`removeScript`) + `bindingCalled` pump (`unbind`, the same primitive
  as the proven copy-hook pump) + in-page resnapshot ticker (`__ggDomRecStop`) via `stopStream`; the Phase-39
  `runHybridDetector` via `s.cancel()` (its ctx is a child of `sess.Context()` — structurally identical to the
  unit-proven `TestVideoModeDetectorGoroutineReaped`); the Phase-40 limiter is a lock-free local, not a
  goroutine. Empirically corroborated: swap E2E `HasLiveProducer==false` + `__ggDomRecording` stopped, F2
  composed-teardown (`outgoingStops==2`), reconnect no session/browser accumulation, Chromium reclamation,
  DB-handle release.
- **SPEC §20 no regression** under any transport (pixel default + DOM opt-in + hybrid fallback):
  `Spec20Regression{MVP, TileTransport, ProcessMode}` persistence off + on all PASS; default stays `ws-binary`.
- **INV-11 held byte-for-byte:** no pixel-transport production file touched tree-wide (stream/tile/metrics/
  webrtc/vp8/`video_mode.go`/`session.go` all absent); the only sanctioned pixel-adjacent edits are the F-39
  `hijack.go` nil-guard (behavior-identical on the non-nil path) and the FIX-01 `main.go` CloseAll. Pixel smoke
  `TestTileBrowserPixelCorrectVsWSBinary` PASS both legs.

## Routed UP (non-blocking — does NOT gate)

- **F-QA-42-1 (low, coverage observation, not a gap):** no DOM-NAMED six-trigger reap test for
  `runHybridDetector` / the DOM producer stop. The reaping property holds structurally + empirically (per the
  Phase-42 contract this is an observation, not a gap). Optional cheap fix: a `TestHybridDetectorGoroutineReaped`
  mirroring the video-mode reap test; plus the carried Phase-41 CSP-off baseline-toggle recommendation. QA
  adds neither (read-only on source).

## Posture

Branch `anvil/phase-31-dom-transport-feasibility-gate`, HEAD `354f089`, everything UNCOMMITTED (co-driver
drives commits/merges). Benign strays (`ssbp`, `domgate`, `log/`, `rod-cli.yaml`, `rod/`, `.smtc-cache/`) left
untouched. QA fixed nothing.
