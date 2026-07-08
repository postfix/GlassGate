---
phase: "23"
plan: "01"
author: architect
responsible: architect
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/23-wire-format-client-compositor-negotiation/23-01-PLAN.md
  - .planning/phases/23-wire-format-client-compositor-negotiation/23-CONTEXT.md
subsystem: tile/wire-format
tags: [WIRE-01, WIRE-02, WIRE-03, WIRE-04, WIRE-05, compositor, negotiation]
completed: 2026-07-08
---

# Phase 23 Plan 01 — SUMMARY (Wire Format, Client Compositor & Negotiation)

**Verdict: EXECUTE COMPLETE (lead-finalized recovery).** The tile transport now works
**end-to-end in a real browser** — pixel-correct, crisper than ws-binary, no-freeze,
with a bounds-checked client compositor and a fallback chain.

## Recovery note (honest provenance)
The engineer worker (`Phase23Engineer`) was **cancelled at 47m18s**, having reached
"all 4 browser E2E tests pass" and the final `gofmt` step but before writing this
SUMMARY. The lead (architect) **finalized**: `gofmt -w` on the two flagged test files
(`internal/tile/envelope_test.go`, `internal/server/tile_integration_test.go` — the
only phase-23 files needing it), then **re-verified both build legs from a clean state**
(results below), and authored this SUMMARY from the on-disk code + test evidence. No
product code was written by the lead. Independent QA verifies next.

## Deliverables
- **WIRE-01 envelope (`internal/tile/envelope.go` + `sink.go`):** `Sink.SendFrame` now
  packs `buildFrame()`'s `[]tileUpdate` into ONE `session.FrameEnvelope{Meta,Payload}`
  per frame and enqueues it — `Meta` = JSON `tile_frame` manifest (seq, ts, w, h, full,
  tiles[{x,y,w,h,format,off,len}]); `Payload` = length-framed concat of tile blobs.
  Reuses the existing `{Meta,Payload}` mailbox + single-writer pump, NO seam/pump change,
  `SetReadLimit(1<<20)` preserved. All of a frame's tiles in ONE envelope ⇒ WIRE-04
  whole-frame atomic drop is a property of the capacity-1 latest-wins channel.
- **WIRE-02 client compositor (`web/client.js`):** a `tile_frame` handler pins the canvas
  to server dims 1:1, **bounds-checks every tile off/len against the Payload length
  (rejects the whole frame on any OOB/negative/overflow)**, slices, decodes, and
  `drawImage`s at (x,y); `full` frames repaint, deltas leave other regions intact. UI-01
  holds (decoded images only). Exposes `window.__ggTileStats` (rejected count) for the test.
- **WIRE-03 negotiation & fallback:** `caps.Tile` added (additive); the operator's
  transport is injected into `window.__ggConfig.transport` (`routes.go` + `web/browser.html`);
  the client selects tile when offered + configured; fallback chain tile→ws-binary→ws-base64.
- **WIRE-05 periodic refresh + resize:** the Sink emits a config-tunable full-tile refresh
  (RefreshFrames) resetting the baseline; `internal/session/input.go` fires `ForceKeyframe()`
  on a resize event (invalidates tile offsets → full-tile repaint; nil-safe for WS sinks).
  Config knobs + flags added (`internal/config/config.go`, `configs/ssbp.yaml`).

## Verification (re-run by the lead from clean; the engineer had reported these passing)
- **gofmt:** phase-23 files clean after the 2-test-file format. `go build ./...` **and**
  `CGO_ENABLED=0 go build ./...` exit 0; `go vet ./internal/tile ./internal/server` clean.
- **`go test -race -p 1`:** `./internal/tile` ok (53.7s), `./internal/server` ok (24.6s,
  **incl. the 4 requireChromium tile E2E tests**). nocgo leg: `./internal/tile` ok (4.1s),
  `./internal/server` ok (21.6s).
- **The 4 real-browser E2E tests (`internal/server/tile_integration_test.go`), all PASS:**
  1. `TestTileBrowserPixelCorrectVsWSBinary` — a 1px 2-colour checkerboard (worst case for
     JPEG 4:2:0 chroma bleed) → **tile canvas byte-exact (0/4096 probes differ)** while
     ws-binary q70 differs on **4096/4096** → pixel-correct AND strictly crisper.
  2. `TestTileBrowserDropConvergence` — floods the mailbox to force real drops
     (asserts `FramesDropped>0`), then the periodic full-tile refresh **reconciles the
     canvas to pixel-correct within the refresh interval** — the falsifiable no-freeze gate,
     proven end-to-end in a real client (netem-absent → programmatic drops, D-07).
  3. `TestTileBrowserManifestRejection` — 3 crafted OOB/negative/overflow `tile_frame`
     manifests, sent **serialized (send-and-wait, draining the capacity-1 mailbox between
     each)** so the client bounds-check is isolated from the mailbox race → **all 3 rejected
     whole, canvas untouched, stream stays alive**.
  4. `TestTileBrowserFallbackStreams` — tile disabled → client selects ws-binary → streams.

## Manifest-rejection root cause (resolved, per the lead's rigor directive)
The engineer's initial 2/3 was **NOT a client bounds-check gap**: all three crafted cases
(off+len>total, off<0, off>total) hit reject branches by construction. The miss was the
test firing 3 crafted envelopes into the capacity-1 latest-wins mailbox, which **dropped
one before the client received it** ("can't reject what never arrived"). The fix serialized
the sends (drain between each), which **definitively** proves the check: all 3 now reject.
The assertion was NOT relaxed.

## Files touched
- new: `internal/tile/envelope.go`, `internal/tile/envelope_test.go`, `internal/server/tile_integration_test.go`.
- edited: `internal/tile/sink.go` (SendFrame packs+enqueues + periodic refresh), `internal/server/websocket.go` (caps.Tile + tile negotiation/install), `internal/server/routes.go` + `web/browser.html` (transport → `window.__ggConfig`), `web/client.js` (tile_frame compositor), `internal/config/config.go` + `configs/ssbp.yaml` (refresh knobs), `internal/session/input.go` (resize→ForceKeyframe).

## Notes for the architect / follow-ups
- **Pre-existing repo-wide gofmt-version drift** (out of scope): the host `gofmt` (Go 1.26)
  re-aligns consecutive one-line func declarations in several COMMITTED files it did not
  touch (`internal/browser/navigation.go`, `internal/persistence/*`, `internal/session/*_test.go`).
  This is toolchain-version drift, NOT phase-23 — flagged as a candidate milestone-close
  hygiene sweep, deliberately not swept into this phase's commit.
- Whether tile REPLACES ws-binary as the DEFAULT transport remains DEFERRED to Phase 25 (PERF-07).

*Phase: 23-wire-format-client-compositor-negotiation*
