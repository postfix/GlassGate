---
author: architect
responsible: architect
artifact_kind: resume_handoff
status: active
emitted_at: 2026-07-08T03:00:00.000Z
parent_artifacts:
  - .planning/STATE.md
  - .planning/ROADMAP.md
  - .planning/phases/25-measured-comparison-default-decision/25-CONTEXT.md
---

# RESUME — GlassGate v4.0 (context handoff)

Read this first after a context clear. Authoritative state: `.planning/STATE.md`.

## Where we are

**Milestone v4.0 Adaptive Tile Streaming (KasmVNC-inspired) — IN PROGRESS, 24/26 phases
built + committed.** Driven autonomously (the `anvil-autonomous` workflow). v1.0/v2.0/v3.0
SHIPPED. This is a deliberate **context-clear pause** requested by the co-driver.

- **Phases 21–24: DONE + COMMITTED + independently QA-verified.**
  - 21 Tile-Transport Measurement Gate → verdict ADJUST/pass_with_debt (build it; validated
    params: 256×256 tiles, threshold 256, mixed stdlib PNG(≤256)/JPEG-q70(>256), near-lossless
    PNG capture, concurrency cap ~3). `perf/cmd/tilecapture`+`tilebench`+`perf/corpus-tiles/`.
  - 22 Tile Sink Core → `internal/tile.Sink` (decode→256-tile→FNV-1a-64 diff→classify→bounded
    LNU dedup). QA PASS.
  - 23 Wire Format, Compositor & Negotiation → end-to-end tile transport in a real browser
    (FrameEnvelope pack, `web/client.js` bounds-checked compositor, caps.Tile negotiation +
    fallback, periodic refresh). 4 requireChromium E2E PASS. QA PASS.
  - 24 Adaptive Video-Mode Switch → hysteresis tile↔WebRTC hand-off (real pion -race proof;
    ErrAtCapacity stays on tile). QA pass_with_debt (O24-1 below).
- **Phase 25: FULLY PLANNED, not executed.** `25-CONTEXT.md` + `25-01-PLAN.md` (measurement
  harness) + `25-02-PLAN.md` (default decision) authored; the ε/Z/W + CPU criteria are PINNED.

## THE TASK ON RESUME (in a fresh context)

1. **Execute Phase 25 — 25-01** (measurement harness): `/anvil-execute-phase 25` for plan
   01 → build `perf/cmd/tilecompare` → committed `perf/tile-comparison.{json,md}` (tile vs
   ws-binary vs WebRTC × 4 regimes: bytes / server encode+hash CPU / worst-case client
   decode+composite CPU / text SSIM via `perf/imgquality` / nav-latency + no-freeze
   convergence). Then QA-verify.
2. **Execute Phase 25 — 25-02** (the decision): apply the pinned criteria (SSIM ≥ ws-binary;
   partial-repaint bytes win ≥50%; convergence under ≥W loss; CPU within 33.333ms at cap 3).
   **→ PENDING CO-DRIVER DECISION:** the shipped-default-transport posture (tile-as-default
   vs selectable-non-default coexisting tier) is a product change — PRESENT the numbers +
   recommendation to the co-driver for RATIFICATION; do NOT flip the default unilaterally.
   If it changes, re-capture the committed baseline.
3. **Phase 26** — Invariant Re-verification & Leak Audit (INV-05/06): re-verify all v1/v2/v3
   invariants under the tile path (both legs, -race, UI-01, SSRF, SetReadLimit, WebRTC
   coexistence, session isolation + encrypted persistence) + a six-trigger leak matrix
   (goroutine/Chromium/DB-handle/dedup-cache-bounded/diff-baseline-cleared). Also verify the
   **1 MB envelope large-viewport bound** here (tracked observation #2).
4. **Milestone close:** security review (co-driver gate) → codebase-archaeologist docs +
   `.planning/codebase/` map refresh → MILESTONE-AUDIT + `anvil-cc` measurability. Also
   **close debt O24-1** (below) before ship.

## Pending co-driver decision (the milestone pivot, at 25-02)
The **default-transport posture**. Evidence so far strongly favours tile-as-default for
document content (SSIM 1.0 on lossless-PNG text vs q70; ~96% partial-repaint byte win;
no-freeze convergence proven; CPU at-parity-with-cap-3). The honest borderline is CPU (at
parity, not a comfortable win). Conservative fallback: tile ships selectable-non-default,
ws-binary stays default, WebRTC reserved for detected video. **The co-driver ratifies.**

## Tracked debts / observations (non-blocking, carry to close)
- **O24-1** (Phase-24 QA, low): the ~6 lines of new client `video_mode` display-switch glue
  have no executing regression test (server side fully proven; client reuses tested Phase-13
  display). Close with a lightweight client-reaction test (inject video_mode:true/false;
  assert PC-prep + canvas↔video toggle + tile-restore via a telemetry flag; no real media)
  before ship. (A Milestone-Close todo item.)
- **1 MB envelope bound** (Phase-23 QA): the per-frame tile envelope's <1 MB fit is proven
  only at the default 1366×768 viewport (319 KiB); a very large resized viewport could exceed
  the client `SetReadLimit(1<<20)` on a full-tile frame — verify/bound in Phase 26.
- **gofmt-version drift** (Phase-23): the host `gofmt` (Go 1.26) re-aligns consecutive
  one-line func decls in several UNTOUCHED committed files (`internal/browser/navigation.go`,
  `internal/persistence/*`, `internal/session/*_test.go`). Toolchain-version drift, NOT any
  v4.0 phase — a candidate milestone-close hygiene sweep. Per-phase acceptance = the files
  THAT phase touched are gofmt-clean (how all phases were verified).

## Worker-discipline note (IMPORTANT for the fresh context)
Two engineer WORKERS (phases 23, 24) were **cancelled at ~40–47 min near completion** (a
task wall-clock limit); the lead finalized (gofmt + re-verify both legs + author the SUMMARY)
and independent QA confirmed. **Mitigation now in place:** Phase 25 is SPLIT into two shorter
dispatches (25-01 harness, 25-02 decision). Keep large phases split into <~40-min engineer
dispatches. The engineer edits land in the shared working tree, so a cancellation near the
end usually leaves the work recoverable — verify + finalize rather than re-run from scratch.

## Test / build conventions (so you don't rediscover)
- `go test -race -p 1 ./...` on BOTH the cgo and `CGO_ENABLED=0` legs (serialize `-p 1` —
  a busy machine OOMs with many parallel browser tests). `-race` needs cgo; the nocgo leg
  runs without the detector.
- Toolchain: Go 1.26, cgo (cc/gcc/pkg-config), libwebp 1.5.0, libvpx 1.15.0, pion/webrtc/v4.
  Chromium at `/usr/bin/chromium` (v149). `requireChromium(t, cfg)` skip-guards browser tests.
- **netem/`tc` is UNAVAILABLE** on this host (unprivileged) — loss/bandwidth-under-loss numbers
  use programmatic drops + an honest caveat (the `perf/BASELINE.md` pattern). Real netem = an
  optional documented manual step.
- Servers bind EPHEMERAL loopback ports, NEVER `:8080` (occupied by an unrelated host process).
  Long-lived test servers run in-test or detached (`setsid nohup … &`) or die at the 300s cap.
- The tracked `ssbp` binary is always dirty (build artifact) — benign; never commit it. `log/`
  + `rod-cli.yaml` are unrelated untracked files — never commit them.

## Commit trail (co-driver drives commits; committed per phase this run)
`1ea98a5` v4.0 planning · `623f1d4` ledger-record normalize · `f3bcbe6` WebRTC keyframe+obs
fix · `e0494c6` UAT bug-fixes · `180fcb4` Phase 21 · `a1e2a19` Phase 22 · `8c03cd9` Phase 23 ·
`f4dcbc9` Phase 24. (The Phase-25 PLANNING commit follows this RESUME.)

## Carried debt (SPEC §22 future work — pre-v4.0)
- v1.0: SSRF rebinding TOCTOU · WS Origin check disabled · `/debug` profile_dir.
- v2.0: WebRTC ICE local-IP disclosure + UDP egress · PLI-flood rate limiting · no live
  Chromium-crash watcher · rigorous `tc netem` glass-to-glass.
- v3.0: off-host/KMS key mgmt · real auth/accounts · token binding · restore-token mgmt UI ·
  sessionStorage/IndexedDB persistence · shared-mode crash blast radius.
