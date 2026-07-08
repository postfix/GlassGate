---
author: qa
responsible: architect
emitted_at: 2026-07-07T23:40:00.000Z
phase: 22
artifact_kind: verification
status: passed
parent_artifacts:
  - .planning/phases/22-tile-sink-core/22-01-PLAN.md
  - .planning/phases/22-tile-sink-core/22-01-SUMMARY.md
  - .planning/phases/22-tile-sink-core/22-CONTEXT.md
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - perf/tile-measurement-gate.md
  - perf/corpus-tiles/README.md
verdict: pass
---

# Phase 22 Verification: Tile Sink Core

**Verdict: PASSED.** I did not build this; I formed this verdict from the code, the tests, and an
independent reproduction — not from the SUMMARY. Every claim the engineer reported is CONFIRMED:
both build legs + `-race` green (uncached), no import cycle, all five ROADMAP success criteria
demonstrably TRUE, the dirty-tile pipeline is correct, the untrusted-decode path is bounded, the
dedup cache is provably bounded, the corpus integration test genuinely replays real frames (its
computed per-regime change-rates reproduce the Phase-21 gate **exactly**), the key unit tests are
non-tautological, and the out-of-scope `browser.NavTimeout` data-race remediation is a real root
fix that is race-clean at `-count=5`. The typed `gate_result` below validates against the
`anvil-cc` ledger schema with **0 new fail-level findings** vs the warns-only baseline (the
Phase-21 record-conformance gap is NOT repeated).

## PLAN acceptance criteria (1–4)

1. **gofmt / `go build ./...` / `go vet` clean + `CGO_ENABLED=0 go build ./...` compiles + vets;
   no import cycle** — **MET.** `gofmt -l internal/tile internal/stream internal/server
   internal/config` → clean (exit 0). `go build ./...` exit 0; `CGO_ENABLED=0 go build ./...`
   exit 0; `go vet ./...` exit 0. **No cycle:** `go list -deps .../internal/tile` includes
   `internal/session`; `go list -deps .../internal/session` does **not** include `internal/tile`
   (mirrors `internal/webrtc`).
2. **`go test -race -p 1 ./...` (cgo) and `CGO_ENABLED=0 go test -p 1 ./...` pass, incl. every
   T1–T3 unit test + the corpus integration test** — **MET.** Forced uncached (`-count=1`): full
   cgo `-race -p 1` = all 17 test packages `ok` (179s); full `CGO_ENABLED=0 -p 1` = all `ok`
   (100s). `internal/tile` alone: 18/18 tests PASS (cgo `-race`, verbose) incl. the corpus test.
3. **All five ROADMAP Phase-22 success criteria demonstrably TRUE** — **MET** (each audited below).
4. **SUMMARY complete + accurate** — **MET.** Files, the corpus result table, both build legs, the
   Phase-22/23 seam, and the decoder-safety note are all present and match the code I read.

## Tile-Sink correctness audit (the crux — is the CODE right?)

Read `internal/tile/{tile,decode,encode,cache,sink}.go` + the cgo/`!cgo` webp split. **Correct:**

- **(a) diff pipeline — CORRECT.** `tileRects` (`tile.go:49-57`) is a fixed 256×256 row-major grid
  with right/bottom edge tiles clipped to bounds (1366×768 → 18 tiles, last = `(1280,512)-(1366,768)`).
  `tileHash` (`tile.go:67-74`) is `fnv.New64a()` over the tile's RGBA rows — **FNV-1a-64**. The
  per-sink baseline (`sink.go:67`) is `map[image.Point]uint64` keyed by tile **origin**, `nil` at
  construction (`NewSink` leaves it unset → empty baseline ⇒ every tile dirty), reset to `nil` by
  `ForceKeyframe` (`sink.go:120-124`), and **rebuilt from the current frame's full tile set every
  call** (`buildFrame` `next` map, `sink.go:150,170`) so it can never accumulate stale entries. A
  changed tile = missing key OR hash mismatch (`sink.go:156`). Keying by origin means a
  resize/dim-change naturally invalidates every stale tile.
- **(b) classifier — CORRECT.** `tileColourCount` (`tile.go:85-100`) is a `map[uint32]struct{}`
  set-insert over decoded RGB pixels (alpha ignored) with early-exit `if len(seen) > threshold
  { return threshold+1, true }`. `encodeTile` (`encode.go:41-51`): `!exceeded` → lossless PNG,
  else lossy. Operates on the decoded near-lossless pixels (`buildFrame` decodes once).
- **(c) encoders — CORRECT, NOT `codec.Transform`.** `encode.go` is a NEW decoded-image → bytes
  path: `encodeTilePNG` via stdlib `image/png` (zero-copy `SubImage`), `encodeTileJPEG` via stdlib
  `image/jpeg` q70. The optional WebP path is `//go:build cgo` (`encode_webp.go`, libwebp
  `WebPEncodeRGBA`) with a `//go:build !cgo` fallback delegating to JPEG and returning the `"jpeg"`
  label (`encode_nowebp.go`) — mirrors `internal/codec/codec_webp.go`/`codec_nowebp.go`. `grep`
  confirms `internal/tile` never calls `codec.Transform`.
- **(d) dedup — CORRECT + BOUNDED.** `dedupCache` (`cache.go`) is a `container/list` LRU keyed by
  the tile content hash, `dedupCap=512`; `put` evicts the LRU tail when `len > cap` (`cache.go:68-74`).
  Per-Sink (created in `NewSink`), not internally locked (the Sink holds `mu` across every access —
  correct, no double-lock). `buildFrame` reuses cached bytes on a hash hit and skips re-encode
  (`sink.go:159-162`).
- **(e) decoder safety — CORRECT (security_relevant).** `decodeFrame` (`decode.go:35-58`) reads the
  header first (`image.DecodeConfig`, no pixel alloc), rejects non-positive/over-`maxFrameDim`
  (16384) dims **before** any pixel buffer, and — when the caller pins the CDP dims (`w>0 && h>0`)
  — requires the header dims to equal them exactly (a spoofed frame is dropped, not decoded). The
  frame size is the CDP metadata / pinned size, never an attacker-declared header field. No
  unbounded allocation from a crafted frame.
- **(f) seam boundary respected.** `Sink` implements `session.FrameSink` (compile-time
  `var _ session.FrameSink` assertion, `sink.go:177`) and `keyframeForcer.ForceKeyframe()` (the
  type-asserted optional seam, like `webrtc.Sink`). `SendFrame` runs the pipeline + records the
  honest metric (`RecordEncoded`) but does **NOT** pack a wire envelope or enqueue onto the mailbox
  (`sink.go:93-112`). `buildFrame` exposes `[]tileUpdate{Rect,Format,Data,Hash}` — the Phase-22/23
  seam. No client, no `caps`, no envelope built here — the Phase-22/23 boundary is respected.

## CAP-01 capture coupling audit

Read `internal/stream/screencast.go` + `internal/config/config.go` + `internal/server/websocket.go`:

- **Near-lossless only when `Transport=="tile"`.** `tileMode := cfg.Streaming.Transport == "tile"`
  (`screencast.go:85`); the capture switch (`:96-108`) sets `Page.startScreencast{Format:png}`
  (png ignores quality → truly lossless) or `Format:jpeg, Quality:TileCaptureQuality` (~q95) ONLY
  in tile mode; the `default` branch keeps `Format:jpeg, Quality:cfg.Streaming.Quality` (q70).
- **`codec.Transform` bypassed in tile mode.** The frame loop (`screencast.go:184-198`): tile mode
  sets `payload, format = e.Data, tileCaptureLabel` (raw near-lossless CDP bytes verbatim); the
  non-tile branch runs `frameCodec.Transform(e.Data, quality)` (q70). WS-base64 / WS-binary / WebRTC
  capture is UNCHANGED.
- **Sink installed at connect.** `websocket.go:106-107` — `case "tile": sess.SetSink(tile.NewSink(
  sess, s.log, tile.Options{LossyWebP: cfg.Streaming.TileLossyFormat == "webp"}))` — before the
  pump starts, mirroring the ws-binary branch.
- **Config knobs/flags/validation sane + fail-loud.** `Transport` accepts `"tile"`;
  `TileCaptureFormat` (default `png`, validated `png|jpeg`), `TileCaptureQuality` (default `95`,
  validated `1..100`), `TileLossyFormat` (default `jpeg`, validated `jpeg|webp` — webp accepted in
  both legs, cgo-free silently falls back to jpeg). Flags `--tile-capture-format/-quality/-lossy-format`.
- **Note (not a gap):** the runtime `select_transport` handler (`websocket.go:447-454`) does not
  swap TO tile (only ws-binary/ws-base64) — consistent with CONTEXT D-03 (a live swap to tile
  forcing a screencast restart is an explicit Phase-24 concern; the common connect-time path is
  wired and needs no restart).

## The five ROADMAP Phase-22 success criteria (independent)

1. **Near-lossless capture, transport-coupled, extra decode within the P21 budget — TRUE.** Coupling
   proven above (`screencast.go:85,96-108,184-185`). The extra in-process decode cost is the SAME
   workload the Phase-21 gate MEASURED (combined p95* 33.93 ms/frame @256/png, resolved by the
   accepted `pass_with_debt` concurrency-cap ~3) — the Sink runs the re-authored, behaviourally
   identical primitives, and the corpus change-rates reproduce the gate exactly (below), which
   confirms the identical encode workload. CPU is inherited from Phase-21's accepted measurement,
   not re-benchmarked this phase (correctly in-scope: Phase 22 is server-side core + correctness).
2. **Exact changed-tile emit + per-sink baseline (reset on construction) + `keyframeForcer` +
   ≥64-bit hash + collision test — TRUE.** `TestBuildFrameOnlyChangedTiles` (two frames differing
   in one tile → exactly that tile; identical third → 0), `TestBuildFrameEmptyBaselineAllTiles`
   (fresh Sink → all tiles), `TestForceKeyframeResetsBaseline` (converged 0 → ForceKeyframe →
   all again). Hash is FNV-1a-**64**. `TestFNVDiffSameRegionDifferentContent` is the
   non-tautological adversarial collision guard (same region, one of two identical white tiles
   mutated → its hash flips, the other's does not).
3. **≤256 lossless / >256 lossy, early-exit on near-lossless pixels — TRUE.**
   `TestClassifierBoundary` (exactly 256 → count 256/not exceeded; 257 → count 257/exceeded),
   `TestPNGLosslessRoundTrip` (a ≤256-colour tile PNG-encoded then decoded is **byte-identical** —
   `bytes.Equal(got.Pix, src.Pix)`), `TestEncodeTileClassifies` (2-colour → `"png"`, gradient →
   `"jpeg"`).
4. **Per-session bounded dedup cache, proven not to grow unbounded — TRUE.**
   `TestDedupCacheLRUBounded` (10× cap distinct keys → len stays ==cap; LRU evicted, MRU survives),
   `TestDedupCacheBoundedViaSink` (540 distinct tiles through a real Sink → `dedup.len()==512`
   exactly), `TestDedupReuseSkipsReEncode` (a recurring tile's returned `Data` shares the **same
   backing array** as the earlier tile's — `&u2[0].Data[0] == &redData[0]` — proving no re-encode).
5. **New decoded-image→bytes path, both legs, `-race` clean — TRUE.** `encode.go` is stdlib
   png/jpeg (NOT `codec.Transform`); cgo WebP behind `//go:build cgo` with a `!cgo` JPEG fallback;
   `TestLossyOptionEncodes` passes both legs, `TestEncodeTileWebPCgo` asserts a valid `RIFF….WEBP`
   blob under cgo. Both build legs + `-race` green (uncached, above).

## Corpus integration test — genuine, not faked (the strongest evidence)

`TestCorpusReplayChangeRates` (`corpus_test.go`) reads the committed real PNG frames from
`perf/corpus-tiles/<regime>/png` (16 frames per regime, confirmed on disk), pins dims from the first
frame's header, and replays every frame through a fresh real `Sink.buildFrame`, computing the
changed count from `len(updates)` — **no hardcoded numbers**. The asserted bounds are range
tolerances (idle ==0; navigate mean ≥0.80; scroll mean ≥0.50; partial 1..25% each frame, mean ≤0.25),
and the exact per-regime means are **computed and logged**. The logged values reproduce the Phase-21
gate's PNG@256 change-rates **exactly**:

| regime | tiles | first | subsequent (min/max/mean) | mean % | Phase-21 gate (`tile-measurement-gate.md`) |
| --- | ---: | ---: | --- | ---: | --- |
| idle | 18 | 18 (all) | 0 / 0 / 0.0 | **0.0%** | 0.0 / 0.0 / 0.0% ✓ |
| navigate | 18 | 18 (all) | 15 / 18 / 16.9 | **94.1%** | 100.0 / **94.1** / 100.0% ✓ |
| scroll | 18 | 18 (all) | 11 / 18 / 15.7 | **87.4%** | 88.9 / **87.4** / 100.0% ✓ |
| partial-repaint | 18 | 18 (all) | 1 / 2 / 1.5 | **8.5%** | 11.1 / **8.5** / 11.1% ✓ |

First frame is always full-tile (empty baseline). The re-authored FNV-1a-64 tiling/diff is
byte-identical to the gate's change detection — the strongest correctness evidence for the pipeline.

## Unit-test quality — non-tautological

Confirmed the key tests defend behaviour, not plumbing: the adversarial same-region/different-content
hash-diff (mutates one of two identical tiles, asserts the changed hash flips AND the untouched one
does not), the PNG lossless byte-identical round-trip (`bytes.Equal` on `Pix`), the classifier
256-vs-257 boundary (exact count + `exceeded` flag both ways), and the dedup bounded-growth (feed
10×cap / 540 distinct → assert `len == cap`, plus the backing-array-pointer proof of byte reuse).
None restate the code; each would fail on a real regression.

## `browser.NavTimeout` data-race remediation (out-of-scope root fix)

Read `internal/server/websocket.go:189-215`. The fix is REAL and at the root: `budget :=
browser.NavTimeout + s.navigateOverrunGrace` is snapshotted **synchronously on the connect
goroutine at spawn** (`:199`); the watchdog goroutine (`:205-214`) selects on `time.After(budget)`
using only the local — it never re-reads the mutable `browser.NavTimeout` global. That kills the
race (the goroutine outliving its spawn while a live config change or a test's `t.Cleanup` restore
writes the global) at the source, for any writer, not just the test. Behaviour is unchanged (the
budget value is identical). **Verified race-clean:** `go test -race -count=5 ./internal/server/` →
5/5 `ok` (82s). I did not attempt to reproduce the pre-existing failure on the original tree (that
is the engineer's git-history claim); the fix as written is correct and race-clean, and the value
equivalence keeps behaviour identical.

## Reproduction (independent, uncached)

- `gofmt -l internal/tile internal/stream internal/server internal/config` → clean (exit 0).
- `go build ./...` exit 0; `CGO_ENABLED=0 go build ./...` exit 0; `go vet ./...` exit 0.
- `go test -race -p 1 -count=1 ./...` → all 17 test packages `ok` (179s).
- `CGO_ENABLED=0 go test -p 1 -count=1 ./...` → all `ok` (100s).
- `go test -race -count=1 -v ./internal/tile/` → 18/18 PASS (incl. corpus, 52s).
- `go test -race -count=5 ./internal/server/` → 5/5 `ok` (82s) — NavTimeout race.
- `go list -deps` → tile→session yes, session→tile NO (no cycle).
- `anvil-cc ledger validate --raw` → 109 `warn` (all pre-existing `no_records_section`), **0 fail /
  0 error, exit 0**, both before and after adding this file's record.

## Ledger

Baseline (pre-existing) = 109 `no_records_section` warns, 0 fail-level, exit 0. The typed
`gate_result` below is authored to the `anvil-cc` schema (§5.9): required `kind`/`id`/
`gates_subject`/`evaluator`/`verdict`(pass)/`status`, `record_author`+`accountable_owner`, and NO
unrecognized keys (no `gaps_found`/`disposition`/`dependency_scope`/`validated_params`). Re-running
`anvil-cc ledger validate --raw` after adding this file reports **0 new fail-level findings** vs the
warns-only baseline — the Phase-21 record-conformance defect is NOT repeated.

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: architect
  id: G-22-verify
  kind: phase_verification
  gates_subject: phase-22-tile-sink-core
  evaluator: qa
  verdict: pass
  status: proposed
  method:
    - "reproduced both build legs UNCACHED, trusting nothing from the SUMMARY: gofmt -l (internal/tile,stream,server,config) clean; go build ./... and CGO_ENABLED=0 go build ./... exit 0; go vet ./... exit 0; go test -race -p 1 -count=1 ./... all 17 packages ok (179s); CGO_ENABLED=0 go test -p 1 -count=1 ./... all ok (100s); internal/tile 18/18 tests PASS under cgo -race"
    - "no import cycle: go list -deps internal/tile includes internal/session; go list -deps internal/session does NOT include internal/tile (mirrors internal/webrtc)"
    - "tile-Sink correctness by code inspection: fixed 256x256 edge-clipped tiling (tile.go:49-57); FNV-1a-64 tile hash (tile.go:67-74); per-sink baseline keyed by origin, nil on construction + ForceKeyframe reset, rebuilt from the full current tile set each call so it cannot accumulate stale entries (sink.go:120-170); map[uint32]struct{} early-exit-at-256 classifier on decoded pixels (tile.go:85-100); NEW decoded-image->bytes stdlib png/jpeg-q70 encode, NOT codec.Transform, cgo WebP behind //go:build cgo with a !cgo JPEG fallback (encode*.go); per-Sink content-addressed container/list LRU dedup capped at 512 (cache.go); header-first bounded decode with maxFrameDim=16384 + exact CDP-dim pinning (decode.go:35-58); SendFrame records the honest metric and does NOT pack a wire envelope (Phase-22/23 boundary respected)"
    - "CAP-01 coupling: near-lossless capture (png or jpeg@TileCaptureQuality) ONLY when Transport==tile and codec.Transform bypassed in tile mode with raw CDP bytes handed to the Sink verbatim (screencast.go:85,96-108,184-185); WS-base64/WS-binary/WebRTC unchanged (q70 jpeg); tile.NewSink installed at connect (websocket.go:106-107); config knobs+flags+fail-loud validation sane (config.go)"
    - "all five ROADMAP success criteria TRUE with real evidence: coupling+inherited-P21-CPU-budget; exact changed-tile emit + per-sink baseline + keyframeForcer + FNV-1a-64 + adversarial collision test; <=256 lossless/>256 lossy early-exit + byte-identical PNG round-trip; bounded dedup (540 distinct -> len==512, backing-array reuse proof); new encode path both legs -race clean"
    - "corpus integration test is GENUINE (not faked): TestCorpusReplayChangeRates replays real perf/corpus-tiles/<regime>/png frames (16 each) through a real Sink.buildFrame and COMPUTES changed counts; logged per-regime means reproduce the Phase-21 gate PNG@256 change-rates EXACTLY (idle 0.0%, navigate 94.1%, scroll 87.4%, partial-repaint 8.5%); first frame always full-tile"
    - "key unit tests non-tautological (adversarial same-region/different-content hash flip; PNG byte-identical Pix round-trip; classifier 256-vs-257 boundary; dedup bounded-growth 10x-cap + backing-array-pointer reuse proof)"
    - "out-of-scope browser.NavTimeout data-race remediation is a real ROOT fix: budget = browser.NavTimeout + navigateOverrunGrace is snapshotted synchronously at spawn on the connect goroutine (websocket.go:199) and the watchdog goroutine uses only the local, never re-reading the mutable global; value identical so behaviour unchanged; verified race-clean at go test -race -count=5 ./internal/server/ (5/5 ok)"
    - "anvil-cc ledger validate --raw = 109 pre-existing no_records_section warns, 0 fail / 0 error (exit 0) both before and after adding this record; the Phase-21 record-conformance defect (verdict adjust, unrecognized keys) is NOT repeated"
  evidence_refs:
    - internal/tile/sink.go
    - internal/tile/tile.go
    - internal/tile/decode.go
    - internal/tile/cache.go
    - internal/tile/corpus_test.go
    - internal/stream/screencast.go
    - internal/server/websocket.go
    - perf/tile-measurement-gate.md
    - .planning/phases/22-tile-sink-core/22-01-SUMMARY.md
```
