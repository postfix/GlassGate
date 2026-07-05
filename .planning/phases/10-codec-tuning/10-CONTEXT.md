---
author: architect
responsible: architect
emitted_at: 2026-07-05T23:30:00.000Z
phase: 10
artifact_kind: context
status: ready_for_planning
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/SUMMARY.md
  - .planning/research/STACK.md
phase_type: implementation
hard_bar: true
security_relevant: false
design_fork: false
---

# Phase 10: Codec Tuning - Context

**Gathered:** 2026-07-05 (in-band, autonomous run — no genuine design fork; the
default codec is measurement-driven per CODEC-02)
**Status:** Ready for planning

<domain>
## Phase Boundary

Make codec/quality/FPS configurable and land a **measured, defensible** codec
default: JPEG (CDP-native passthrough) vs **WebP** (server-side transcode via cgo
libwebp), isolated behind a build tag so a `CGO_ENABLED=0` build still compiles and
streams the WS/JPEG fallback. Requirements CODEC-01, CODEC-02, CODEC-03.

**Hard fact (shapes everything):** CDP `startScreencast` emits **JPEG/PNG only**.
So WebP is produced by **server-side transcode** — `jpeg.Decode(CDP JPEG) →
image.Image → webp.Encode`. JPEG therefore stays a **zero-recode passthrough** (the
v1.0/Phase-9 hot path is unchanged); only the WebP path pays decode+encode CPU. That
per-frame transcode CPU vs the bandwidth/quality win is exactly what CODEC-02 measures.

**Hard bar:** the codec default is chosen from a **measured** comparison (encoded
bytes at matched quality + encode CPU + SSIM/PSNR), not asserted; if the default
codec/quality changes, a **new baseline is re-captured + committed**; the
`CGO_ENABLED=0` build must still compile and stream JPEG.

**Environment:** cc + pkg-config + **libwebp 1.5.0 present** → Phase 10 is
executable. (libvpx is absent, but Phase 10 needs only libwebp.)

Not in scope: adaptive/rate-controlled quality (fixed/configurable only); WebRTC.

</domain>

<decisions>
## Implementation Decisions

### Codec abstraction (CODEC-01, CODEC-03)
- **D-01:** A frame **codec transform** applied in `stream.Start`'s callback AFTER
  the CDP frame arrives: `jpeg` → identity passthrough of the CDP JPEG bytes (no
  re-encode; hot path unchanged); `webp` → `jpeg.Decode → webp.Encode(quality)`.
  Returns `(payload []byte, format string)`. The Sink stays codec-agnostic (it wraps
  whatever bytes+format it's given); `frame_meta.format` / `frame.format` carries the label.
- **D-02:** **Build-tag isolation** (CODEC-03): the cgo libwebp encoder lives in a
  `//go:build cgo`-tagged file (registers the `webp` codec); a `//go:build !cgo`
  companion makes `webp` unavailable. A `CGO_ENABLED=0` build compiles and streams
  JPEG; requesting `webp` under `CGO_ENABLED=0` is a **config-load error** (fail-loud,
  matching the transport-mode precedent) — never a silent whole-build cgo flip.
- **D-03:** Config/CLI knobs (CODEC-01): `Streaming.Format` (`jpeg`/`webp`, already
  exists, default `jpeg`) wired through to the transform + validated; `Streaming.Quality`
  (drives CDP JPEG quality AND libwebp quality); `Streaming.MaxFPS` (already the
  time-based cap). Add `--codec`/`--quality`/`--max-fps` CLI flags if not present.
- **D-04:** Client decode is **format-aware**: base64 path uses
  `data:image/${format};base64,`; the binary path's `createImageBitmap(Blob)` decodes
  WebP natively (Chromium). Preserve UI-01 + stale-seq drop.

### Measured comparison + default (CODEC-02)
- **D-05:** Reuse the Phase-8 harness + corpus + CPU-ms/frame helper. Compare on the
  corpus: **encoded bytes/frame** at matched quality (the bandwidth dimension — size is
  localhost-valid; netem not required for size), **encode CPU** (the WebP transcode
  cost via the CPU-ms/frame helper), and a **SSIM/PSNR** quality proxy at matched
  bitrate. The reference for SSIM/PSNR is the decoded CDP JPEG (the real pipeline
  source) → note the double-lossy caveat honestly.
- **D-06:** The default is documented with evidence (`perf/codec-comparison.md` + JSON).
  **If** the measured evidence flips the default (e.g. WebP clearly wins bytes+quality
  at acceptable CPU), the executor **re-captures + commits a new baseline** (CODEC-02)
  and notes that Phases 11-14 measure against the new default. If JPEG stays default,
  the frozen Phase-8 baseline stands.

### the agent's Discretion
- WebP cgo binding choice (`kolesa-team/go-webp` or `chai2010/webp` — both cgo
  libwebp; pick the cleaner API; pin the version).
- SSIM/PSNR implementation (small pure-Go routine or a vetted lib).
- The codec registry shape + exact build-tag file split.
- Whether the WebP path decodes the CDP JPEG or requests PNG from CDP (default:
  transcode the CDP JPEG — matches the live pipeline; PNG-from-CDP doubles CDP
  bandwidth and changes the pipeline for marginal source-quality gain).

</decisions>

<disciplines>
## Lenses surfaced for this phase

~~~yaml
disciplines:
  - section: "inline"
    name: "cgo-isolation"
    scope:
      - "the webp encoder (cgo libwebp)"
      - "the build-tag file split"
      - "the CGO_ENABLED=0 fallback build"
    guidance: "Keep ALL cgo (libwebp) behind a build tag so the default build enables it AND a CGO_ENABLED=0 build still compiles and streams the WS/JPEG fallback. No cgo import may leak into a file that the CGO_ENABLED=0 build compiles; the JPEG path must never transitively pull in the C toolchain."
    rationale: "CODEC-03 requires a shippable cgo-free fallback; a stray cgo import in a shared file silently makes the WHOLE build require the C toolchain (the exact failure the build tag exists to prevent), and would also block the CGO_ENABLED=0 leg of Phase 14's invariant re-verification."
    override_signals:
      - "If the project ever drops the cgo-free-fallback requirement entirely (it has not — CODEC-03/INV-01 keep it), the isolation could be relaxed to a single build."
  - section: "inline"
    name: "measure-then-default"
    scope:
      - "the JPEG-vs-WebP default decision (CODEC-02)"
    guidance: "Choose the codec default from the measured comparison (bytes at matched quality + encode CPU + SSIM/PSNR), not from priors or reputation. Document the evidence; re-capture the baseline if the default changes."
    rationale: "The milestone is measure-first; WebP is 'better' only if the measured bandwidth/quality win justifies its added per-frame transcode CPU on this pipeline — priors don't settle it."
    override_signals:
      - "If the measured comparison is inconclusive/within noise, keeping the incumbent JPEG default (no baseline churn) is the defensible call — 'no clear win' resolves to the status quo."
~~~

</disciplines>

<canonical_refs>
## Canonical References

### Requirements & Roadmap
- `.planning/REQUIREMENTS.md` — CODEC-01..03 + milestone invariants (measure-first;
  cgo isolated behind build tags; fallback stays cgo-free).
- `.planning/ROADMAP.md` (§ "Phase 10") — success criteria + the 2-plan split.

### Research
- `.planning/research/SUMMARY.md` — CDP jpeg/png-only (WebP = server transcode); WebP
  cgo bindings (`kolesa-team/go-webp` / `chai2010/webp`); `x/image/webp` is decode-only.
- `.planning/research/STACK.md` — codec options + cgo notes.
- `.planning/research/PITFALLS.md` — measurement validity (Pitfall 4).

### SPEC
- `SPEC.md` §11 (frame protocol — format field), §17 (config).

### Phase-8/9 artifacts to reuse
- `perf/baseline-08-base64.json` — the incumbent frozen baseline.
- `perf/corpus/` + `perf/cpumsframe/` — the corpus + standalone CPU-ms/frame helper
  for the encode-CPU comparison.
- `perf/runner.go` — the capture harness.

### In-repo code (targets)
- `internal/stream/screencast.go` — `Start` callback: today hardcodes
  `PageStartScreencastFormatJpeg` + `format:"jpeg"`; the codec transform slots in after
  `e.Data`. `cfg.Streaming.Quality`/`MaxFPS` already read here.
- `internal/stream/sink.go` — sinks are codec-agnostic (carry the format label through).
- `internal/config/config.go` — `StreamingConfig.Format`/`Quality`/`MaxFPS` (wire
  Format through + validate; webp-requires-cgo).
- `web/client.js` — `drawFrame`: base64 URI is `data:image/jpeg;base64,` (make
  format-aware); binary `createImageBitmap` decodes webp natively.
- `internal/metrics/metrics.go` — encode-CPU metric should include the WebP transcode
  time; `RecordEncoded` wire size = the encoded payload.

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- `Streaming.Format` config field already exists (default "jpeg") — wire it to CDP +
  the transform (currently unused; screencast hardcodes jpeg).
- The Phase-8 corpus + CPU-ms/frame helper + harness — reused wholesale for the
  encode-CPU + bytes comparison (the helper's `MeasureFunc` seam swaps in webp encode).
- The Phase-9 Sink seam is codec-agnostic (payload + format) — no sink change needed.
- `createImageBitmap` decodes WebP natively in Chromium — the binary client path needs
  no per-codec branch (base64 path needs the format in the data URI).

### Established Patterns
- Config: fail-loud validation (transport-mode precedent) → `webp` under
  `CGO_ENABLED=0` is a load error.
- Build tags for optional cgo (new pattern for this repo — the FIRST cgo introduction;
  isolate it cleanly per the cgo-isolation lens).

### Integration Points
- Codec transform in `stream.Start` (config-selected), before the Sink.
- Build-tag files in `internal/stream` (or a new `internal/codec`).
- `web/client.js` format-aware decode.
- The CPU-ms/frame helper's measure fn (webp encode) for the comparison.

### Scope-risk grounding
- This is the FIRST cgo in the repo — the build-tag split + `CGO_ENABLED=0` build check
  is the load-bearing risk (cgo-isolation lens). Verify BOTH builds in acceptance.

</code_context>

<specifics>
## Specific Ideas

- Encoded **size** at matched quality is the localhost-valid bandwidth proxy (netem not
  needed for the codec comparison — size is size); netem stays relevant only for
  latency-under-link, which the codec choice doesn't change.
- The comparison is on the committed corpus so it is re-runnable + auditable.

</specifics>

<deferred>
## Deferred Ideas

- Adaptive/rate-controlled quality (out of scope — fixed/configurable only).
- AV1/H264 stills (VP8-first milestone; codecs beyond jpeg/webp deferred).

</deferred>

---

*Phase: 10-codec-tuning*
*Context gathered: 2026-07-05*
