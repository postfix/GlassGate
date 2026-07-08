---
phase: "09"
plan: "03"
author: engineer
responsible: architect
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/09-binary-frame-transport/09-03-PLAN.md
subsystem: streaming/transport
tags: [XPORT-01, XPORT-02, XPORT-03, XPORT-04, XPORT-05, binary-frame, ws-binary]
completed: 2026-07-05
---

# Phase 9 Plan 03 — SUMMARY (client binary decode + measured win)

**Commit:** `17baf18`. **Verdict:** EXECUTE COMPLETE (architect-verified on disk).

## Built (XPORT-02, XPORT-03)
- `web/client.js`: `caps` handling → sends `{type:select_transport,mode:ws-binary}`
  when `caps.binary && typeof createImageBitmap==='function'` (else base64). Binary
  path pairs `frame_meta` (stashed seq/ts/w/h + arrival) with the next ArrayBuffer,
  decodes off-main-thread via `createImageBitmap(Blob)` → `drawImage` in rAF, feeds the
  SAME `__ggMetrics` hook; shares stale-seq drop + grow-only canvas resize. Added
  `window.__ggDecodeAgg{totalMs,count}` (F8 floor-robust accumulator) + `__ggTransport`.
  Base64 `frame` branch untouched (fallback). **UI-01 preserved** (image decode, no innerHTML).
- `perf/runner.go` made transport-aware; `perf/cmd/compare` captures ws-binary +
  ws-base64 + an auto-negotiation run and writes `perf/compare-09-binary-vs-base64.{json,md}`
  citing the frozen `perf/baseline-08-base64.json`.

## Evidence (REAL Chromium captures)
- gofmt/build/vet clean; `go test ./... -race` all packages ok; client.js JS syntax OK.
- **Negotiation:** auto mode → client selected `ws-binary`, decoded 107 binary frames
  via createImageBitmap; `__ggMetrics` populated (seq/ts/arrival/rendered).
- **Pixel-identical:** same JPEG (corpus frame-005, 16248 B) via base64 `new Image()`
  AND binary `createImageBitmap(Blob)` → byte-identical 4,196,352 RGBA bytes (firstDiff=-1),
  both 1366×768.
- **Measured win vs frozen baseline:** wire bytes/frame binary **16562** vs base64
  **22146** → **25.2% fewer wire bytes = the 33.7% base64 (4:3) overhead removed**
  (binary ≈ base64 × 0.748); server JSON-marshal/base64 CPU **0.0036 ms vs 0.0244 ms**
  (~6.8× drop). Gate assertions (byte reduction, marshal drop, negotiation) all PASS.
- **F8 honored:** client-decode CPU reported as a floor-robust aggregate
  (`__ggDecodeAgg`): 2.12 ms mean over 322 frames (total 682.7 ms), NOT per-frame p50.
- Fallback: `--transport ws-base64` still renders.

## Note on "~33%"
XPORT-03's "~33% base64 overhead" = base64's 4:3 inflation, which is 33.7% of the
base64 wire and is fully removed; expressed as a reduction that is 25.2% fewer wire
bytes. Both framings are in the artifact; the gate checks base64-overhead 28-40% AND
wire-reduction ≥20%.

*Phase: 09-binary-frame-transport*
