---
author: architect
responsible: architect
artifact_kind: resume_handoff
status: active
emitted_at: 2026-07-07T17:30:00.000Z
parent_artifacts:
  - .planning/STATE.md
  - .planning/research/v4.0-adaptive-tile-transport-seed.md
  - docs/BACKLOG.md
  - docs/UAT-SESSION-2026-07-07.md
---

# RESUME — GlassGate (context handoff)

Read this first after a context clear. Authoritative state: `.planning/STATE.md`.

## Where we are

**Between milestones. v4.0 is SEEDED, not decomposed.** v1.0 (POC, phases 1–7),
v2.0 (Streaming Perf & WebRTC, 8–14), v3.0 (Session Persistence, 15–20) are all
SHIPPED + closed. See `.planning/MILESTONES.md`.

## THE TASK ON RESUME: decompose v4.0

**v4.0 Adaptive Tile Streaming (KasmVNC-inspired)** — the next milestone.
In a FRESH context, run milestone intake → decomposition → red-team
(`/anvil-new-milestone`, or discuss first). **Phase numbering continues at
phase 21.**

- **Seed (read this):** `.planning/research/v4.0-adaptive-tile-transport-seed.md`
  — intent, the source-grounded KasmVNC approach, the **mandatory measure-first
  Phase-1 gate**, open design questions, rough 5-phase sketch.
- **Research backing:** `docs/BACKLOG.md` — two KasmVNC sections (deep-dive +
  source-verified algorithm parameters, from a full clone of the repo).
- **Why it exists:** `docs/UAT-SESSION-2026-07-07.md` — three UAT sessions where
  WS-binary beat WebRTC/VP8 for document browsing (clearer text, faster nav,
  WebRTC sometimes freezes on navigation). Root cause: VP8 is the wrong tool for
  text; KasmVNC uses content-classified dirty-tiles and reserves video codecs
  for detected video.

**One-line thesis:** the clarity fix is a single per-tile colour-count threshold
(<=256 colours → lossless PNG/palette; else → lossy JPEG/WebP); the bandwidth
fix is per-tile hash-diff (send only changed tiles); no keyframe → structurally
cannot freeze. It plugs into the existing `session.FrameSink` seam as a new
coexisting transport, pure-Go (ships in BOTH build legs). CDP gives only
full frames, so "dirty" is reconstructed by server-side tiling + hashing.

## Working-tree state at pause (co-driver drives commits — NOTHING committed)

`git status --short` shows the real diff. Repo builds clean (`go build ./...`).
Two distinct buckets of uncommitted work:

1. **v4.0 planning artifacts (this pause):** `.planning/STATE.md`,
   `.planning/RESUME.md`, `.planning/research/v4.0-adaptive-tile-transport-seed.md`,
   `docs/BACKLOG.md` (KasmVNC research).
2. **A v3.0-era WebRTC bug fix landed this session (NOT v4.0 scope):**
   **keyframe-on-navigation.** `frameNavigated` CDP event → `sess.ForceKeyframe()`
   → VP8 emits a full keyframe on every main-frame navigation (was: delta against
   the stale pre-nav frame until the 2s periodic keyframe / a PLI). Files:
   `internal/webrtc/webrtc.go` (`ForceKeyframe`), `internal/webrtc/sink.go`,
   `internal/session/session.go` (optional `keyframeForcer` iface — no import
   cycle), `internal/session/navigate.go`, `internal/stream/screencast.go`
   (`Page.frameNavigated` subscription), `internal/server/webrtc_signal.go`
   (session-scoped WebRTC logger + WARN on the silent `Disconnected` gate).
   Verified: keyframe-fire proven on a real click-navigation; both build legs
   green; webrtc/session/stream suites pass `-race`. Full account:
   `docs/UAT-SESSION-2026-07-07.md`. **Decide whether to commit this separately
   before starting v4.0** (it improves the current WebRTC path; v4.0 will
   supersede the approach but the fix is independently correct).

Other untracked files present from prior UAT (`docs/benches.md`,
`docs/best-practices.md`, `internal/server/websocket_watchdog_test.go`,
`web/debug.html`, `rod-cli.yaml`, `log/`) — pre-existing, not this pause's work.
The tracked `ssbp` binary is always dirty (build artifact) — benign.

## Test / build conventions (so you don't rediscover)

- `go test -race -p 1 ./...` on BOTH the cgo and `CGO_ENABLED=0` legs. Serialize
  (`-p 1`) — a busy machine OOMs with many parallel browser tests.
- Toolchain: Go 1.26, cgo (cc/gcc/pkg-config), libwebp 1.5.0, libvpx 1.15.0,
  pion/webrtc/v4 v4.2.16. Chromium at `/usr/bin/chromium`.
- Embedded shell quirk: `kill` needs `-s KILL` (not `-9`); Rust-regex greps use
  `foo|bar` (not `foo\|bar`); long-lived test servers must be started detached
  (`setsid nohup … &`) or they die at the 300s async-job timeout.

## Key architecture facts (transport layer — the v4.0 blast radius)

- **Transport seam:** `session.FrameSink` (`SendFrame(...)`), active sink stored
  atomically, loaded per frame by the `stream.Start` producer. Sinks today:
  `WSBase64Sink`, `WSBinarySink` (`internal/stream`), `webrtc.Sink`
  (`internal/webrtc`). v4.0 adds a tile Sink here.
- **Producer:** `internal/stream/screencast.go` — CDP `Page.startScreencast`
  (JPEG stills only), ack-first, FPS cap, latest-wins mailbox → `sess.Sink().SendFrame`.
- **codec seam:** `internal/codec` (jpeg passthrough / webp cgo transcode,
  build-tag isolated). **cgo isolation:** all cgo behind `//go:build cgo` + `!cgo`
  stubs so the `CGO_ENABLED=0` leg stays shippable (WebRTC/WebP unavailable there;
  the pure-Go tile transport would ship in both).
- **Client:** `web/client.js` draws decoded images to a `<canvas>` (UI-01: images
  only, never remote HTML). Tile compositing = partial canvas redraws.
- Perf methodology: `docs/benches.md` / `perf/BENCHMARKS.md`. Measure-first is a
  locked v2.0 decision.

## Machine state at pause

Both UAT servers (8091 WebRTC, 8092 WS-only) were STOPPED at pause — clean
machine. To resume UAT: `go build -o ssbp ./cmd/ssbp && ./ssbp --listen
127.0.0.1:8091 --headless=true` (see `docs/best-practices.md`; port 8080 is
occupied by an unrelated host process). No GlassGate processes should be running.

## Carried debt (SPEC §22 future work)
- v1.0: SSRF rebinding TOCTOU · WS Origin check disabled · `/debug` profile_dir.
- v2.0: WebRTC ICE local-IP disclosure + UDP egress · PLI-flood rate limiting ·
  no live Chromium-crash watcher · rigorous `tc netem` glass-to-glass.
- v3.0: off-host/KMS key mgmt · real auth/accounts · token binding · restore-token
  mgmt UI · sessionStorage/IndexedDB persistence · shared-mode crash blast radius.
