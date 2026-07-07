---
phase: "23"
plan: "01"
author: qa
responsible: qa
artifact_kind: verification
status: complete
verdict: pass
parent_artifacts:
  - .planning/phases/23-wire-format-client-compositor-negotiation/23-01-PLAN.md
  - .planning/phases/23-wire-format-client-compositor-negotiation/23-01-SUMMARY.md
  - .planning/phases/23-wire-format-client-compositor-negotiation/23-CONTEXT.md
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
---

# Phase 23 — Independent Verification (Wire Format, Client Compositor & Negotiation)

**Verdict: PASS.** The first end-to-end tile transport is real, correct, complete, and
airtight at the trust boundary. Both build legs are green uncached (incl. `-race`), the 4
`requireChromium` E2E tests genuinely RAN in real Chromium and passed, the client
manifest bounds-check is sound, and all 4 ROADMAP success criteria are demonstrably TRUE.
The recovery (engineer cancelled at 47m18s, lead-finalized) left **no** half-edited,
dangling, or dead code. This is an INDEPENDENT judgement formed from the code + tests +
reproduction, not from the SUMMARY.

## 1. Reproduction (uncached, both legs) — all green

| Check | Command | Result |
|---|---|---|
| gofmt (phase-23 files only) | `gofmt -l internal/tile/{envelope,envelope_test,sink}.go internal/server/{websocket,routes,tile_integration_test}.go internal/config/config.go internal/session/input.go` | **clean** (empty) |
| build cgo | `go build ./...` | **OK** |
| build nocgo | `CGO_ENABLED=0 go build ./...` | **OK** |
| vet | `go vet ./internal/...` | **clean** |
| test cgo `-race` | `go test -race -p 1 -count=1 ./internal/tile/ ./internal/server/` | **2 packages ok (80s)** |
| test nocgo | `CGO_ENABLED=0 go test -p 1 -count=1 ./internal/tile/ ./internal/server/` | **2 packages ok** |
| E2E run-proof | `go test -race -p 1 -count=1 -v -run TestTileBrowser ./internal/server/` | 4 tests **RAN + PASS** (1.86s / 2.03s / 1.91s / 1.46s — real browser, not skips) |
| ledger | `anvil-cc ledger validate --raw` | **exit 0, 0 fail-level** (111 pre-existing benign `no_records_section` warns) |

Go 1.26.0. Pre-existing repo-wide gofmt-version drift in untouched files (navigation.go /
persistence / session `*_test.go`) is out of scope and NOT a phase-23 concern.

## 2. Completeness sweep (recovery circumstance) — clean

- **`SendFrame` genuinely packs+enqueues** (not the Phase-22 metric-only stub):
  `sink.go:120-158` calls `beginFrame()` → `buildFrame()` → `packEnvelope()` →
  `sess.SendFrameEnvelope(env)`, then records the honest metric. Confirmed live.
- **No dead/half code:** grep for `TODO|FIXME|XXX|panic(|not implemented` across the
  phase-23 files → none. `go vet` + both builds clean (unused imports/locals would fail).
  Every test helper is referenced; `packEnvelope`/`tileFrameMeta`/`tileEntry` all consumed.
- **All claimed deliverables present + wired:** `envelope.go` (new), `sink.go` (pack +
  periodic refresh), `websocket.go` (`caps.Tile` + `newTileSink` install at connect +
  `select_transport:tile`), `routes.go` + `web/browser.html:14-15` (transport →
  `window.__ggConfig.transport`), `client.js` (compositor), `config.go` + `configs/ssbp.yaml:23-29`
  (refresh knobs + flags), `session/input.go:18-24` (resize→ForceKeyframe).

## 3. Envelope pack audit (WIRE-01/04) — correct

- `packEnvelope` (`envelope.go:55-90`): `Meta` = JSON `{type:"tile_frame",seq,ts,w,h,full,
  tiles:[{x,y,w,h,format,off,len}]}`; `Payload` = single-alloc concat of tile blobs with
  contiguous `off`/`len`. **ALL of a frame's tiles go in ONE envelope** (single loop, one
  `FrameEnvelope`); never split. Reuses `session.FrameEnvelope{Meta,Payload}` +
  `SendFrameEnvelope` — no pump change. `SetReadLimit(1<<20)` unchanged at `websocket.go:75`.
- **Bound enforced/documented:** `TestFullFrameEnvelopeWithinReadLimit` — a worst-case
  high-entropy 1366×768 full frame packs **18 tiles, payload=319 KiB, meta=1398 B** (both
  ≪ 1 MB). Documented in `envelope.go:52-54`. (Note: bound proven at the default viewport;
  the SetReadLimit is the server's read cap on client→server control msgs and does not gate
  the outbound frame path — consistent with the plan's accepted "document the measured bound.")
- `TestPackEnvelopeManifestOffsets` is **not** tautological: it slices `env.Payload[off:off+len]`
  and `bytes.Equal`-checks against each source blob, asserts contiguous offsets (no gap/overlap),
  exact payload length, and per-tile rect/format. Atomicity is a property of the capacity-1
  latest-wins mailbox (`session.go:253` `SendFrameEnvelope`), verified by the session suite.

## 4. Client compositor audit (WIRE-02, security trust boundary) — airtight

`compositeTileFrame` (`client.js:378-455`):
- **Whole-manifest bounds-check BEFORE any slice** (386-401): rejects the entire frame on
  `!Number.isInteger(off|len)`, `off<0`, `len<0`, `off>total`, or `off+len>total`. First bad
  entry → `ggTileStats.rejected++` and `return` — no partial composite, no OOB slice, no giant
  alloc. A rejected frame does **not** advance `lastSeq` (402-406), so it cannot poison later
  frames. Overflow-safe (values pass `Number.isInteger` and `off≤total` is checked first).
- **Canvas pinned 1:1 to server dims** (412-415); dims reassigned only when they change, so a
  delta preserves untouched regions (partial redraw) and a resize (full frame at new dims)
  clears+repaints completely.
- **UI-01:** tiles are decoded images only — `new Image()` + `data:image/<fmt>;base64,<blob>`
  (453); `<fmt>` is an `img.src` attribute value (server-authored, config-validated) that
  cannot execute script; no `innerHTML` anywhere on this path.

## 5. Negotiation / fallback (WIRE-03) — correct

`caps.Tile:true` advertised (`websocket.go:98-104`, additive). Client `handleCaps`
(`client.js:271-303`) selects **tile** when offered AND `__ggConfig.transport==="tile"`, else
**ws-binary** when offered, else **ws-base64** — the exact tile→ws-binary→ws-base64 chain.
Config `transport` validated to `{auto,ws-binary,ws-base64,tile}` + `--transport` flag
(`config.go:311,393-397`). Fresh/reconnect first frame is full: `NewSink` empty baseline ⇒
full; connect/reconnect re-`SetSink` + `keyframeForcer`.

## 6. Refresh / resize (WIRE-05) — correct

`beginFrame` (`sink.go:167-177`) fires a full refresh on `RefreshFrames%` or `RefreshInterval`
elapsed, resets baseline (→ `full:true`). Config-tunable (`Options.RefreshFrames/RefreshInterval`;
defaults 60 frames / 2s). Resize → `session.Input` fires `ForceKeyframe()` on a `resize` event
(`input.go:18-24`), nil-safe. `TestSinkPeriodicRefreshCadence` asserts full frames at 1/N/2N/3N.

## 7. The 4 E2E tests are GENUINE (the crux) — confirmed

All four read the **real client canvas** via `getImageData` and assert real conditions:

- **(a) `TestTileBrowserPixelCorrectVsWSBinary`** — sends a real 1px 2-colour checkerboard via a
  real `tile.Sink`, waits for the painted seq, reads probe pixels, asserts canvas dims pinned
  (`cw==w,ch==h`) + `tileMiss==0` (byte-exact PNG), then the SAME source over ws-binary q70 and
  asserts `wsMiss > tileMiss` AND `wsMiss ≥ len/4`. Tile 0-miss vs ws-binary many-miss on a real
  checkerboard — genuine crispness discriminator.
- **(b) `TestTileBrowserDropConvergence`** — floods 300 valid envelopes into the capacity-1
  mailbox, **asserts `FramesDropped>0`** (`:399-401`, fatal otherwise), THEN polls the real canvas
  with `mismatches(...)==0` until reconciled within a 15s deadline (`converged` gate). Not
  sleep-and-pass. The unit `TestSinkDropConvergence` additionally isolates the mechanism (drops a
  delta → asserts a STALE canvas ≠ truth → periodic refresh → pixel-exact reconcile).
- **(c) `TestTileBrowserManifestRejection`** — paints+snapshots a good frame, then sends 3 crafted
  manifests (`off+len>payload`, negative `off`, `off` past end) **serialized** (send-and-wait on
  `__ggTileStats.rejected>=want`, draining the capacity-1 mailbox between each), proving each is
  rejected by the **client** bounds-check (not a mailbox drop), asserts the canvas is untouched
  (`mismatches==0`), and re-renders a fresh full frame to prove the stream stays alive.
- **(d) `TestTileBrowserFallbackStreams`** — auto config ⇒ client selects `ws-binary` (proving the
  fallback), streams a bright frame, asserts `nonBlankFraction ≥ 0.9` (real non-blank canvas), not
  an always-true assertion.

## 8. The 4 ROADMAP Phase-23 success criteria — each TRUE

1. **One `FrameEnvelope`/frame, N tile manifest + concatenated payload, no seam/pump change,
   atomic drop, `SetReadLimit(1<<20)` preserved** → `envelope.go:55-90` + `sink.go:143-149`;
   `TestPackEnvelopeManifestOffsets` + `TestFullFrameEnvelopeWithinReadLimit`; `websocket.go:75`. ✅
2. **Client composites decoded tiles at offset (partial redraw), pixel-correct vs ws-binary,
   canvas pinned 1:1, resize→full, UI-01** → `client.js:378-455` + `input.go:18-24`;
   `TestTileBrowserPixelCorrectVsWSBinary` (tile 0-miss, dims pinned). ✅
3. **`caps` advertises tile, client selects, config/CLI-selectable, tile→ws-binary→ws-base64,
   forced fallback streams, fresh/reconnect first frame full** → `websocket.go:98-104,117-121,467-491`
   + `client.js:271-303`; `TestTileBrowserFallbackStreams`. ✅
4. **Config-tunable full-tile refresh + baseline reset; forced drops → canvas reconciles to
   pixel-correct within the refresh interval; stale frame never permanently corrupts** →
   `sink.go:167-177` + `config.go`; `TestSinkDropConvergence` + `TestSinkPeriodicRefreshCadence` +
   E2E `TestTileBrowserDropConvergence` (netem-absent → programmatic drops, D-07). ✅

## Observations (NOT gaps; routed to the architect for awareness)

- The 1 MB envelope bound is proven at the **default 1366×768** viewport (319 KiB). A very large
  resized viewport would produce a proportionally larger full frame; there is no hard server-side
  cap. This is not a defect on the delivery path (`SetReadLimit` gates client→server control
  messages, not the outbound frame stream) and matches the plan's accepted "document the measured
  bound" approach — noted only for the milestone-audit's end-to-end lens.
- Pre-existing repo-wide gofmt-version drift (Go 1.26 realigning untouched committed files) remains,
  as the SUMMARY flags, a candidate milestone-close hygiene sweep — explicitly out of phase-23 scope.

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: architect
  id: G23-01
  kind: phase_verification
  gates_subject: phase-23-wire-format-client-compositor-negotiation
  evaluator: qa
  verdict: pass
  status: accepted
  method:
    - "gofmt -l on the 8 phase-23 files (internal/tile/*.go, server/{websocket,routes,tile_integration_test}.go, config/config.go, session/input.go): clean"
    - "go build ./... and CGO_ENABLED=0 go build ./...: exit 0; go vet ./internal/...: clean"
    - "go test -race -p 1 -count=1 ./internal/tile/ ./internal/server/: 2 packages ok in 80s (incl. 4 requireChromium E2E)"
    - "CGO_ENABLED=0 go test -p 1 -count=1 ./internal/tile/ ./internal/server/: 2 packages ok"
    - "verbose -run TestTileBrowser: all 4 E2E RAN in real Chromium (1.46-2.03s each) and PASS (not skipped)"
    - "source audit: envelope pack offsets, client whole-frame bounds-check, caps negotiation/fallback chain, periodic refresh + resize->ForceKeyframe"
    - "recovery completeness sweep: no TODO/dead/half-edited code; SendFrame packs+enqueues (not the P22 stub); all deliverables wired"
    - "anvil-cc ledger validate --raw: exit 0, 0 fail-level findings"
  evidence_refs:
    - "internal/tile/envelope.go:55-90 (packEnvelope: one envelope, contiguous offsets)"
    - "internal/tile/sink.go:120-177 (SendFrame packs+enqueues; beginFrame periodic refresh)"
    - "web/client.js:378-455 (compositeTileFrame whole-frame bounds-check before slice, UI-01)"
    - "internal/server/websocket.go:98-104,117-121,467-491 (caps.Tile + newTileSink install + select_transport)"
    - "internal/server/tile_integration_test.go:305-535 (4 genuine E2E tests, real getImageData)"
    - "internal/tile/envelope_test.go:63-361 (pack offsets, drop-convergence, refresh cadence, read-limit bound)"
    - "TestFullFrameEnvelopeWithinReadLimit log: worst-case 1366x768 full frame = 18 tiles, payload=319 KiB, meta=1398 B (< 1 MB)"
```
