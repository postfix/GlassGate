---
author: architect
responsible: architect
artifact_kind: resume_handoff
status: active
emitted_at: 2026-07-06T02:45:00.000Z
parent_artifacts:
  - .planning/STATE.md
  - .planning/ROADMAP.md
  - perf/BENCHMARKS.md
---

# RESUME — GlassGate v2.0 (context handoff)

Read this first after a context clear. Authoritative state: `.planning/STATE.md`.
Bench numbers: `perf/BENCHMARKS.md`. Roadmap: `.planning/ROADMAP.md`.

## Where we are

Milestone **v2.0 Streaming Performance & WebRTC**, phases 8–14. **Phases 8–11
complete + verified.** Next scheduled phase is **Phase 12 (WebRTC Server Transcode
& Lifecycle)** — but the IMMEDIATE agreed task is to **close the benchmark gaps**
(below) before continuing the WebRTC build.

- Full suite green: `go build`/`vet`/`test ./... -race` on BOTH cgo and
  `CGO_ENABLED=0` legs. Run tests serialized (`-p 1`) — a busy machine OOM'd the
  terminal earlier when many browser integration tests + other processes ran at once.
- Toolchain present: Go 1.26, cgo (cc/gcc/pkg-config), **libwebp 1.5.0**, **libvpx 1.15.0**.
- Chromium at `/usr/bin/chromium` (integration tests use it).

## THE TASK ON RESUME: close the two bench gaps

### GAP #1 — VP8 perceptual quality — ✅ CLOSED (2026-07-06)
Done. A cgo VP8 decoder (`Decode(frame []byte) (image.Image, error)` via
`vpx_codec_vp8_dx` / `vpx_codec_decode` / `vpx_codec_get_frame`, I420→*image.YCbCr)
was added to `internal/vp8/vp8_decode.go` (matching `!cgo` stub in `vp8_nocgo.go`,
round-trip test in `vp8_test.go`). `perf/cmd/codec` now sweeps VP8 keyframe bitrate
and emits a 3-way (JPEG/WebP/VP8) matched-bitrate quality+size+CPU table into
`perf/codec-comparison.{json,md}`; `perf/BENCHMARKS.md` GAP #1 row → ✅.
**Result:** at the ~16.5 KB incumbent bitrate, VP8 (2000 kbps) = 17.2 KB, SSIM
0.9994, PSNR 56.8 dB (best luma fidelity of the three), transcode p95 29.7 ms/frame
(~2.3× cheaper than WebP). Sweep plateaus ≥3000 kbps (min quantizer). Luma-only +
double-lossy caveats documented in the md.

### GAP #2 — cross-transport glass-to-glass latency
WS-base64 / WS-binary / WebRTC end-to-end latency. **Blocked until Phase 13** (needs a
live WebRTC client; RTC-05). The PERF-04 latency hook (`web/client.js __ggMetrics`) +
`tc netem` harness (Phase 8, `perf/netem.go`) already exist to drive it. Do NOT attempt
before the WebRTC path connects. Track it; don't force it.

## Key facts / conventions (so you don't rediscover)

- **cgo isolation pattern** (used twice): all cgo in a `//go:build cgo` file + a
  `//go:build !cgo` stub so `CGO_ENABLED=0 go build ./...` stays green. `internal/codec`
  (libwebp) and `internal/vp8` (libvpx) both follow it. Any new cgo (VP8 decoder) MUST too.
- cgo can't call C macros or read C unions → write small `static` C wrappers in the
  preamble (see `internal/vp8/vp8.go`).
- Go project rule: `for i := range n`, not `for i := 0; i < n; i++`.
- `_test.go` files CANNOT use `import "C"` — decode via a Go decoder (x/image) or via a
  non-test cgo helper in the package.
- Decisions already locked: codec default = **jpeg** (webp opt-in); WebRTC gate = **GO**
  (per-session ceiling 33.33 ms/frame, concurrent cap 4). Don't relitigate.
- Deliverables so far are committed (see git log `feat(10-…)`, `feat(11-…)`); the tracked
  `ssbp` binary is intentionally left dirty (build artifact, not committed by this work).

## After the gaps are closed

Return to **Phase 12**: per-session pion PeerConnection + VP8 track fed by
`internal/vp8`, wall-clock `media.Sample.Duration`, idle keepalive, RTCP keyframe
handling, enforced concurrent-session cap = 4 (shed to WS-binary), leak-free teardown,
no-client loopback verification. Adds the `pion/webrtc` dependency. Build to the Phase-11
gate values. See ROADMAP Phase 12 + `research/PITFALLS.md` (pion `WriteSample` no-ops
before negotiation; RTCP PLI keyframe handling).

## Also seeded for later (not now)
- **v3.0** milestone target (session persistence via incognito contexts):
  `.planning/research/v3.0-session-persistence-seed.md`.
- **Adaptive frame refresh** future-optimization idea: ROADMAP `## Future Optimizations`.
