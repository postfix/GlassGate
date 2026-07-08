---
phase: "22"
plan: "01"
author: engineer
responsible: architect
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/22-tile-sink-core/22-01-PLAN.md
  - .planning/phases/22-tile-sink-core/22-CONTEXT.md
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - perf/tile-measurement-gate.md
  - perf/corpus-tiles/README.md
subsystem: tile/sink-core
tags: [CAP-01, TILE-01, TILE-02, TILE-03, TILE-04, dedup-cache, classifier]
completed: 2026-07-08
---

# Phase 22 Plan 01 — SUMMARY (Tile Sink Core)

**Verdict: EXECUTE COMPLETE.** A pure-Go dirty-tile `session.FrameSink` now lives in
a new `internal/tile` package, built to the Phase-21 validated params (256×256 tiles,
256-colour threshold, mixed stdlib PNG/JPEG-q70, near-lossless PNG capture) and
verified SERVER-SIDE against the committed `perf/corpus-tiles/` corpus. No client, no
wire envelope (Phase 23). Both build legs + `-race` green. The re-authored pipeline
reproduces the Phase-21 gate's measured per-regime change-rate **exactly**.

## Files added (`internal/tile/`)
- **`tile.go`** — package doc; constants `TileSize=256`, `ColourThreshold=256`,
  `jpegQuality=70`; the re-authored primitives `tileRects` (fixed grid, edge-clipped),
  `tileHash` (FNV-1a-64 over RGBA rows), `tileColourCount` (≤256 early-exit classifier).
  Behaviourally identical to `perf/cmd/tilebench/metrics.go` (the throwaway spike is
  untouched — D-02).
- **`decode.go`** — `decodeFrame(format,w,h,payload)`: the untrusted-decode boundary
  (see safety note); `toRGBA` normalization.
- **`encode.go`** — `encodeTilePNG` (lossless), `encodeTileJPEG` (lossy q70), and
  `encodeTile` (the classifier dispatch: ≤256 → png, else lossy). NEW decoded-image →
  bytes path, NOT `codec.Transform`.
- **`encode_webp.go`** (`//go:build cgo`) + **`encode_nowebp.go`** (`//go:build !cgo`) —
  optional lossy WebP tile encoder via system libwebp, with a cgo-free JPEG fallback
  (returns the `"jpeg"` label). Mirrors `internal/codec/codec_webp.go`/`codec_nowebp.go`.
- **`cache.go`** — `dedupCache`: a bounded content-addressed LRU (`container/list`),
  `dedupCap=512` entries; hash → `{format,data}`.
- **`sink.go`** — `Sink` (`session.FrameSink` + `ForceKeyframe`), `NewSink`, `Options`,
  the `tileUpdate` seam type, and `buildFrame` (the testable Phase-22/23 seam).
- **Tests** (both legs, `-race`): `helpers_test.go`, `tile_test.go`, `sink_test.go`,
  `cache_test.go`, `corpus_test.go`, `webp_test.go` (`//go:build cgo`).

## Files edited
- **`internal/config/config.go`** — `StreamingConfig` gains `TileCaptureFormat`
  (default `png`), `TileCaptureQuality` (default `95`), `TileLossyFormat` (default
  `jpeg`); `Transport` accepts `"tile"`; flags `--tile-capture-format`,
  `--tile-capture-quality`, `--tile-lossy-format`; fail-loud validation for all three
  (webp accepted in both legs — cgo-free silently falls back to jpeg).
- **`internal/stream/screencast.go`** — CAP-01 capture coupling: when
  `Transport=="tile"`, `Page.startScreencast` uses near-lossless `png` (or jpeg at
  `TileCaptureQuality`); the whole-frame `codec.Transform` is bypassed and the raw
  near-lossless CDP bytes are handed to the tile Sink verbatim with their true format
  label. WS-base64 / WS-binary / WebRTC capture UNCHANGED (q70 jpeg).
- **`internal/server/websocket.go`** — installs `tile.NewSink` at connect when
  `Transport=="tile"` (mirrors the ws-binary branch); plus the pre-existing
  `browser.NavTimeout` race remediation (see below, distinct from tile work).
- **`configs/ssbp.yaml`** — documents the three tile knobs.

## Corpus integration result (server-side, no browser — D-09)
`TestCorpusReplayChangeRates` replays the committed `perf/corpus-tiles/<regime>/png`
frames through a fresh Sink. First frame is always full-tile (empty baseline);
subsequent changed-tile counts (18 tiles/frame at 1366×768):

| regime | first | subsequent changed (min/max/mean) | mean % | Phase-21 gate (PNG@256) |
| --- | ---: | --- | ---: | --- |
| idle | 18 (all) | 0 / 0 / 0.0 | **0.0%** | 0.0 / 0.0 / 0.0% ✓ exact |
| navigate | 18 (all) | 15 / 18 / 16.9 | **94.1%** | mean 94.1% ✓ exact |
| scroll | 18 (all) | 11 / 18 / 15.7 | **87.4%** | mean 87.4% ✓ exact |
| partial-repaint | 18 (all) | 1 / 2 / 1.5 | **8.5%** | mean 8.5% (~2 tiles) ✓ exact |

The re-authored FNV-1a-64 tiling/diff is byte-identical to the gate's change detection —
the strongest correctness evidence for the pipeline. CPU was measured in Phase 21 (the
Sink runs the same primitives, so the in-process decode+hash+encode cost is at-parity
with the gate's combined p95 = 33.93 ms/frame @256/png, resolved by the gate's
concurrency cap ~3 — not re-benchmarked this phase; the identical change-rates confirm
the identical encode workload).

## Both build legs
- `gofmt` clean; `go vet ./...` and `CGO_ENABLED=0 go vet ./...` clean.
- `go build ./...` and `CGO_ENABLED=0 go build ./...` compile.
- `go test -race -p 1 ./...` — **all packages pass** (incl. `internal/tile` + every new
  test; `internal/server` clean after the race fix below).
- `CGO_ENABLED=0 go test -p 1 ./...` — all pass.
- No import cycle: `go list -deps ./internal/tile` imports `internal/session`;
  `internal/session` does NOT import `internal/tile` (verified).

## Five ROADMAP Phase-22 success criteria — each TRUE + proof
1. **Near-lossless capture, transport-coupled.** TRUE. `stream.Start` sets
   `startScreencast{format:png}` (or jpeg@q95) only when `Transport=="tile"`; all other
   transports keep q70 jpeg. Proof: the CAP-01 branch in `screencast.go` + config
   validation; the corpus (captured near-lossless) is what the Sink decodes. Extra decode
   cost is the same the Phase-21 gate measured (at-parity, cap ~3).
2. **Exact changed-tile emit + per-attach baseline + keyframeForcer + ≥64-bit hash +
   collision test.** TRUE. `TestBuildFrameOnlyChangedTiles` (exactly the changed tile),
   `TestBuildFrameEmptyBaselineAllTiles` + `TestForceKeyframeResetsBaseline` (empty
   baseline ⇒ full-tile; `ForceKeyframe` resets), corpus first-frame=all; hash is
   FNV-1a-**64**; `TestFNVDiffSameRegionDifferentContent` is the non-tautological
   adversarial collision guard.
3. **≤256 lossless / >256 lossy, early-exit on near-lossless pixels.** TRUE.
   `TestClassifierBoundary` (exactly 256 vs 257), `TestPNGLosslessRoundTrip` (≤256 PNG
   decode byte-identical), `TestEncodeTileClassifies` (2-colour→png, gradient→jpeg).
4. **Per-session bounded dedup cache, proven not to grow unbounded.** TRUE.
   `TestDedupReuseSkipsReEncode` (a recurring tile reuses cached bytes — same backing
   array, no re-encode), `TestDedupCacheLRUBounded` (10× cap distinct keys → len stays
   ==cap, LRU evicts), `TestDedupCacheBoundedViaSink` (540 distinct tiles through the
   Sink → `dedup.len()==512` exactly).
5. **New decoded-image→bytes path, both legs, `-race` clean.** TRUE. `encode.go` uses
   stdlib `image/png`/`image/jpeg` (NOT `codec.Transform`); optional cgo WebP behind
   `//go:build cgo` with a `!cgo` JPEG fallback; `TestLossyOptionEncodes` passes both
   legs, `TestEncodeTileWebPCgo` asserts a valid RIFF/WEBP blob under cgo. Both build
   legs + `-race` green (above).

## Phase-22/23 seam left for the wire envelope
`Sink.buildFrame(format,w,h,payload) ([]tileUpdate, error)` returns the complete
changed-tile set, each `tileUpdate{Rect image.Rectangle, Format string, Data []byte,
Hash uint64}`. Phase 23 packs this into one `session.FrameEnvelope{Meta,Payload}` — the
`Meta` manifest is the per-tile rects + formats + byte offsets/lengths, `Payload` is the
concatenation of `Data` — with **no reshaping of the Sink**. `SendFrame` already drives
`buildFrame` and records the honest encode metric server-side; it deliberately does NOT
enqueue an envelope yet (the Phase-22 boundary). `Data` is owned by the dedup cache and
is read-only for consumers.

## Decoder-safety note (security_relevant)
The Sink decodes the remote page's rendered frame bytes (attacker-influenced).
`decodeFrame` reads only the header first (`image.DecodeConfig`, no pixel alloc) and (a)
rejects non-positive or over-cap dimensions (`maxFrameDim=16384` per axis — the
crafted-oversize-header DoS cannot allocate before the reject), and (b) when the caller
pins the CDP-reported dims (`w,h > 0`), requires the header dims to match them exactly —
the frame size comes from CDP metadata, never an attacker-declared field. Proven by
`TestDecodeSafetyDimsMismatch` (mismatch/garbage → error, frame dropped, no panic).
UI-01 holds: no decoded raw state is exposed to any client (there is no tile client this
phase; `SendFrame` records a metric and drops the built tiles).

## Distinct: pre-existing `browser.NavTimeout` data-race remediation
Surfaced by the Phase-22 `-race` acceptance run (NOT introduced by tile work; confirmed
by git-stashing only the tile `websocket.go` edit → the race still fired 3/4 runs on the
original tree). `TestNavigateWatchdogSilentOnTimelyNavigate`'s `t.Cleanup` restores the
mutable `browser.NavTimeout` global while the watchdog goroutine in `navigateWithWatchdog`
could still read it. **Root source fix** (per lead): snapshot
`budget := browser.NavTimeout + s.navigateOverrunGrace` synchronously at spawn; the
watchdog goroutine now uses the local and never re-reads the mutable global — killing the
race regardless of the test (a real config mutation could race too). Behavior identical
(same budget). Verified: 5/5 clean `go test -race ./internal/server/` (was 3/4 failing).

## Deviations
None on the tile design. One out-of-scope fix (the NavTimeout race remediation above),
approved by the lead and attributed separately. The optional cgo-WebP tile path was
implemented (not required to pass) and wired via `TileLossyFormat`/`Options.LossyWebP`;
the classify default stays stdlib PNG/JPEG so both legs are behaviourally identical and
the corpus/round-trip tests are leg-independent.

*Phase: 22-tile-sink-core*
