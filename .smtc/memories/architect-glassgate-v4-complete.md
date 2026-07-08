---
slug: architect-glassgate-v4-complete
created_at: 2026-07-08T12:24:47Z
modified_at: 2026-07-08T12:24:47Z
---
# GlassGate v4.0 Adaptive Tile Streaming — CLOSED 2026-07-08

Milestone COMPLETE + shipped (build + close done; uncommitted, co-driver drives commits). Phases 21-26. Verdict COMPLETE (.planning/MILESTONE-AUDIT.md). 17/17 requirements met.

## What shipped
- Coexisting KasmVNC-inspired dirty-TILE transport on the session.FrameSink seam (internal/tile.Sink): decode -> 256x256 tiles -> FNV-1a-64 per-tile hash -> per-attach diff baseline -> <=256-colour classifier (PNG text / JPEG-q70 photo) -> bounded per-session LRU dedup cache (dedupCap=512). One session.FrameEnvelope{Meta,Payload} per frame (atomic latest-wins mailbox drop). Pure-Go both legs; optional cgo webp.
- TILE IS NOW THE DEFAULT for document content (config.Defaults().Streaming.Transport=tile + configs/ssbp.yaml), ratified by decision D-v4.0-transport-default on 4 pinned criteria (text SSIM 0.9997>=0.9979; partial-repaint bytes 92.3% win; no-freeze convergence; server CPU p95 17.8<=33.333ms). Escape hatch (auto/ws-binary/ws-base64) intact.
- Server-driven adaptive video-mode detector (internal/server/video_mode.go, hysteresis on Sink.RecentChangedAreaFraction) hands off to WebRTC/VP8 on detected video, reverts to tile (ForceKeyframe). Forced-tile clients CANNOT self-elect WebRTC (D-02, websocket.go:439-441).

## Key invariants / facts (grounded)
- Tile leak surface: dedup cache (bounded dedupCap=512, per-Sink), per-attach diff baseline (map[image.Point]uint64, nil on construct/refresh/ForceKeyframe), and the video-mode detector goroutine whose ctx is a CHILD of sess.Context() -> reaped on Manager.Close (s.cancel first) across all six teardown triggers. Sink holds no goroutines of its own.
- WIRE-04: client compositor bounds-checks every off/len vs Payload len before slicing (security SANITIZED). tile decode DoS bounded by maxFrameDim=16384 + pinned-dims. Single-writer WS pump intact under tile.
- Shipping browser uses native WebSocket with NO application read limit; the 1 MiB SetReadLimit binds only the Go test-client/spec contract + the server uplink (websocket.go:75).

## Open v4.1 tracked debt
- O26-B (INV-05 wire-budget, low): worst-case full-frame tile envelope Payload breaches the 1 MiB SetReadLimit CONTRACT at >=2560x1440 (1114 KiB) / 4K (2506 KiB). Fits <=1080p (632 KiB). Browser does NOT desync (no read limit). Only FULL frames breach; deltas safe. Fix ranking: (a) chunked multi-envelope manifest (preferred) > (b) raise tile read limit > (c) cap/downscale tile-mode viewport. S-1 (security low, resize/decode memory amplification) shares the render-area-cap remediation.
- Dynamic per-region quality + downscale lever deferred to v4.1 (red-team M3).

## Process / harness debt (NOT product)
- anvil-cc schema + witness drift: committed 08-25 SUMMARYs/VERIFICATIONs predate the current terminal schema; ledger witnesses shows MISSING/UNWITNESSED per-phase worker gates across 21-26. Fail-closes anvil-continue/integrity; skews state json progress. DO NOT run state reconcile (would overwrite committed STATE). Migrate historical envelopes/witnesses faithfully OR fix validator grandfathering. Phase-26 artifacts already use the current schema.
- measure refusal-rate FLOOR SIGNAL (clean_streak=5) is partly a drift artifact (O26-B is a real medium finding the ledger isn't counting). gofmt-version drift (Go 1.26) is a candidate hygiene sweep.
- OMP harness note: delegated engineer/qa/security/archaeologist spans are ephemeral task subagents (no persistent per-seat SMTC KB) -> measure kb shows coverage gap for those seats (expected here).