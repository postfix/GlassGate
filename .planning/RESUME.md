---
author: architect
responsible: architect
artifact_kind: resume_handoff
status: active
emitted_at: 2026-07-08T16:00:00.000Z
parent_artifacts:
  - .planning/STATE.md
  - .planning/ROADMAP.md
  - .planning/phases/26-invariant-reverification-leak-audit/26-VERIFICATION.md
---

# RESUME — GlassGate v4.0 (context handoff)

Read this first after a context clear. Authoritative state: `.planning/STATE.md`.

## Where we are

**Milestone v4.0 Adaptive Tile Streaming (KasmVNC-inspired) — BUILD COMPLETE, 26/26 phases done.**
v1.0/v2.0/v3.0 SHIPPED. **Phase 26 COMPLETE + independently QA-verified this session** (autonomous run;
gate `pass_with_debt`). Only the **milestone close** remains — and it is **gated on the co-driver** (the
autonomous run paused here by contract). Uncommitted (co-driver drives commits).

- **Phases 21–25: DONE + COMMITTED + independently QA-verified** (tile measurement gate → tile Sink core →
  wire format/compositor/negotiation → adaptive video-mode switch → measured comparison + tile-as-default).
- **Phase 26: COMPLETE (independently QA-verified, gate pass_with_debt).** `26-01` delivered all five:
  - **A. Invariant re-verification under the tile DEFAULT** (`internal/session/invariant_reverify_tile_test.go`):
    single-writer WS + SetReadLimit + tile↔WebRTC hand-off with a real `tile.Sink` active; transport-agnostic
    invariants (SSRF/DL/UI-01/isolation/persistence) cited + green under tile. Pure-Go = doubles as the
    cgo-free tile smoke.
  - **B. 1 MiB envelope bound at large viewports** (`internal/tile/envelope_test.go`
    `TestFullFrameEnvelopeWithinReadLimitLargeViewports`): measured 319/632/1114/2506 KiB at 768p/1080p/1440p/4K
    → **finding O26-B** (breach ≥1440p), routed up.
  - **C. Six-trigger tile leak matrix** (`internal/server/video_mode_reap_test.go` detector reap +
    `internal/session/leak_matrix_tile_test.go` real-browser Chromium reclamation + convergence-cite + dedup/
    baseline unit-proof cites).
  - **D. SPEC §20 regression under tile default** (`internal/session/spec20_regression_test.go`
    `TestSpec20RegressionTileDefault`, persistence off + on).
  - **E. O24-1 CLOSED** — `internal/server/video_mode_client_test.go` (executing requireChromium E2E) +
    `window.__ggVideoMode` telemetry in `web/client.js` (UI-01 preserved).
  - Verification: `go clean -testcache && go test -race -p 1 ./...` green (18 pkgs, no races); both build legs;
    cgo-free subset green. qa re-ran everything from a clean cache independently.

## THE TASK ON RESUME (in a fresh context)

**MILESTONE CLOSE — gated on the co-driver.** Do NOT run it unprompted; the first step is a co-driver decision.
1. **Ask the co-driver: proceed with the v4.0 security review + close?** On yes → **security review**
   (security-engineer: threat-model → audit over the full v4.0 tile diff, phases 21–26; findings route up).
2. **Confirm the O26-B disposition** with the co-driver: both engineer + independent qa recommend accepting it
   as **v4.1 tracked debt** (not a v4.0 blocker). Preferred v4.1 fix: chunked multi-envelope manifest.
3. **codebase-archaeologist** refreshes `docs/` + the `.planning/codebase/` map (doc-verifier gate) + `self-audit`.
4. Architect runs **complete-milestone**: MILESTONE-AUDIT (re-read the system vs intent) + measurability
   (`debt query`, `measure refusal-rate|kb`); update MILESTONES.md; present the close summary; PAUSE.
5. **Milestone-close hygiene** (tracked, non-blocking — see STATE tracked items): the anvil-cc schema+witness
   migration (item 4; do NOT `state reconcile`), the gofmt-version sweep (item 3), and correcting O26-B's
   overstated impact wording + the `websocket.go:71-74`/`envelope.go:53-54` doc imprecision (item 2).

## Finding O26-B (INV-05 wire-budget) — the one v4.0 residual
The worst-case full-frame tile envelope Payload breaches the 1 MiB `SetReadLimit` contract at ≥2560×1440
(1114 KiB) / 3840×2160 (2506 KiB); fits through 1920×1080 (632 KiB). **Non-blocking:** the shipping browser
client opens a native WebSocket with NO application read limit (`web/client.js:133`) and composites a 2.5 MiB
frame fine — it does NOT desync; the 1 MiB rejection binds only the Go test-client/spec contract. It IS a real
breach of the documented INV-05 wire budget + a memory/latency cost, so it is tracked, not dismissed. Only FULL
frames breach (first/refresh/reconnect/post-keyframe); deltas are unaffected. v4.1 remediation ranking (qa):
(a) chunked manifest > (b) raise the tile read limit (~3 MiB) > (c) cap/downscale the tile-mode viewport.
Typed records: `finding O26-B` (26-01-SUMMARY), `gate_result G-26-verify: pass_with_debt` (26-VERIFICATION).

## Tracked debts / observations (non-blocking, carry to close)
- **O26-B** (above) — v4.1 tracked debt.
- **O24-1** — ✅ CLOSED by Phase-26 deliverable E.
- **gofmt-version drift** — ✅ SWEPT 2026-07-08 (`gofmt -w` on the 10 drifted untouched files; 0 residual;
  both build legs green).
- **anvil-cc schema drift** (STATE item 4) — ✅ MIGRATED 2026-07-08: 08–25 SUMMARYs gained
  `subsystem`/`tags`/`completed`, 12–22/26 VERIFICATIONs gained `verdict:`, the 26 `gate_result` was fixed to
  the §5 schema, footers added. integrity 57→4; `ledger validate` 0 fails; **`anvil-continue` no longer
  fail-closes** (exit 0, warnings). RESIDUAL (non-blocking, left per the co-driver's don't-reconcile directive):
  4 `state-divergence` warnings — anvil-cc's derivation is scoped/skewed for this project (derived
  total_phases=19 excludes v1.0; completed_phases=8 from stale ROADMAP markers + absent typed close-gate
  records). STATE keeps the honest whole-project 26/26; NOT reconciled, no witnesses fabricated. Resolvable
  only by an anvil-cc derivation fix (harness, out of scope).

## Test / build conventions (so you don't rediscover)
- `go test -race -p 1 ./...` on BOTH the cgo and `CGO_ENABLED=0` legs (serialize `-p 1` — a busy machine OOMs
  with many parallel browser tests). `-race` needs cgo; the nocgo leg runs without the detector.
- Toolchain: Go 1.26, cgo (cc/gcc/pkg-config), libwebp 1.5.0, libvpx 1.15.0, pion/webrtc/v4. Chromium at
  `/usr/bin/chromium` (v149). `requireChromium(t, cfg)` skip-guards browser tests.
- **netem/`tc` is UNAVAILABLE** on this host (unprivileged) — loss/bandwidth numbers use programmatic drops +
  an honest caveat (the `perf/BASELINE.md` pattern).
- Servers bind EPHEMERAL loopback ports, NEVER `:8080` (occupied by an unrelated host process).
- The tracked `ssbp` binary is always dirty (build artifact) — benign; never commit it. `log/` + `rod-cli.yaml`
  are unrelated untracked files — never commit them.

## Commit trail (co-driver drives commits)
`1ea98a5` v4.0 planning · `623f1d4` ledger-record normalize · `f3bcbe6` WebRTC keyframe+obs fix · `e0494c6`
UAT bug-fixes · `180fcb4` Phase 21 · `a1e2a19` Phase 22 · `8c03cd9` Phase 23 · `f4dcbc9` Phase 24.
**Uncommitted in the working tree:** Phase 25 (harness+baseline, tile-as-default config flip + transport-pin
test adjustments) AND Phase 26 (all A–E test files + `web/client.js` telemetry). Commit as the co-driver directs.

## Carried debt (SPEC §22 future work — pre-v4.0)
- v1.0: SSRF rebinding TOCTOU · WS Origin check disabled · `/debug` profile_dir.
- v2.0: WebRTC ICE local-IP disclosure + UDP egress · PLI-flood rate limiting · no live Chromium-crash watcher.
- v3.0: off-host/KMS key mgmt · real auth/accounts · token binding · restore-token mgmt UI ·
  sessionStorage/IndexedDB persistence · shared-mode crash blast radius.
- v4.1: dynamic per-region quality + downscale lever · O26-B chunked-manifest full-frame bound.
