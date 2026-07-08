---
phase: "10"
plan: "01"
author: engineer
responsible: architect
artifact_kind: summary
status: complete
parent_artifacts:
  - .planning/phases/10-codec-tuning/10-01-PLAN.md
subsystem: streaming/codec
tags: [CODEC-01, CODEC-02, CODEC-03, jpeg, webp]
completed: 2026-07-06
---

# Phase 10 Plan 01 — SUMMARY (codec abstraction + build-tag isolation)

**Verdict:** EXECUTE COMPLETE (verified on disk; not committed). **Not committed** per plan.

## Built (CODEC-01, CODEC-03)
- **`internal/codec`** (new package): `Codec` interface
  `Transform(cdpJPEG []byte, quality int) (payload []byte, format string, err error)`
  + a build-dependent registry (`Lookup`/`Available`). `jpegCodec` = **identity
  passthrough** (returns the CDP bytes unchanged, same backing array — no re-encode),
  registered always (pure Go, `codec.go`).
- **`codec_webp.go` (`//go:build cgo`):** `webpCodec` = `jpeg.Decode → EncodeWebP`
  via **self-contained cgo binding** to system libwebp (`#cgo pkg-config: libwebp`,
  `WebPEncodeRGBA`/`WebPFree`) — no third-party dependency. Registers `"webp"` in
  `init()`. `codec_nowebp.go` (`//go:build !cgo`) is the documented cgo-free half
  (registers nothing → `webp` absent).
- **`internal/stream/screencast.go`:** resolves the codec once at `Start`
  (`codec.Lookup(cfg.Streaming.Format)`, fail-loud if unavailable), applies
  `Transform` per frame with timing, passes the resulting `(payload, format,
  encodeNS)` to the sink. JPEG stays a zero-recode passthrough.
- **Metric fold:** `FrameSink.SendFrame` gained an `encodeNS` param (transform CPU);
  both sinks fold `encodeNS + marshalNS` into `RecordEncoded` so the encode-CPU
  metric is honest when webp pays real transcode cost. `jpeg`→`payload` rename.
- **`internal/config`:** `Streaming.Format` wired + validated (unknown → load error;
  `webp` in a cgo-free build → load error naming the cgo requirement). New flags
  `--codec`, `--quality`, `--max-fps` (explicit-set precedence).
- **`web/client.js`:** format-aware — base64 URI `data:image/${msg.format};base64,`;
  binary `createImageBitmap(Blob{type:"image/"+meta.format})` (webp decodes natively
  in Chromium); `format` stashed in `pendingMeta`. UI-01 preserved (no innerHTML).

## Evidence
- gofmt/`go build ./...`/`go vet ./...` clean (cgo). **`CGO_ENABLED=0 go build ./...`
  + vet clean.**
- `internal/codec` tests: jpeg passthrough is identity (same backing array); webp
  Transform → valid decodable WebP of matching dims (decoded via
  `golang.org/x/image/webp`); `Available`/`Lookup` behavior.
- `internal/config` tests (both legs): `--codec jpeg` accepted, `--codec gif` →
  error, `--quality`/`--max-fps` wired; **cgo:** `--codec webp` accepted; **`CGO_ENABLED=0`:**
  `--codec webp` → error mentioning cgo.
- **Real Chromium E2E (cgo):** `TestScreencastWebPEndToEnd` — `format=webp` yields
  `frame` envelopes with `format:"webp"` decoding as valid WebP (1366×768).
- **Real Chromium (`CGO_ENABLED=0`):** ack test streams valid JPEG (25 frames) — the
  cgo-free fallback streams JPEG.
- Full `go test ./... -race` green (serialized).

## Deviation
- WebP binding is a **self-written cgo wrapper** over system libwebp rather than
  `kolesa-team/go-webp`/`chai2010/webp` — within CONTEXT discretion ("pick the
  cleaner API"); avoids a third-party dependency + version pin for a ~40-line surface.
- Added `encodeNS` to the `FrameSink.SendFrame` signature (6 test callsites updated
  to pass `0`) to fold transform CPU into the encode metric per D-01. Added
  `golang.org/x/image` (webp decode) for test verification only.

*Phase: 10-codec-tuning*
