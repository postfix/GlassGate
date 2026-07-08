---
author: architect
responsible: architect
emitted_at: 2026-07-08T16:30:00.000Z
phase: close
artifact_kind: milestone-audit
milestone: v4.0
status: locked
verdict: complete
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/PROJECT.md
  - docs/ARCHITECTURE.md
  - .planning/codebase/MAP.md
  - .planning/phases/21-tile-transport-measurement-gate/21-01-SUMMARY.md
  - .planning/phases/25-measured-comparison-default-decision/25-VERIFICATION.md
  - .planning/phases/26-invariant-reverification-leak-audit/26-VERIFICATION.md
  - .planning/phases/26-invariant-reverification-leak-audit/26-SECURITY-REVIEW.md
---

# Milestone Audit — GlassGate v4.0 Adaptive Tile Streaming (KasmVNC-inspired)

**Verdict: COMPLETE (ship, carrying 1 accepted v4.1 tracked debt).** The built system matches the
milestone's stated intent. This audit is grounded in a re-read of the tile subsystem code (this session),
Phase 26's independent QA re-run from a clean cache (`go test -race -p 1 ./...` green, both build legs),
the independent v4.0 security review (`26-SECURITY-REVIEW.md`), and the committed per-phase VERIFICATIONs
for 21–25 — not the phase SUMMARYs alone.

## Milestone intent (ROADMAP/REQUIREMENTS) vs. built reality

> "A new coexisting **adaptive dirty-tile transport** (KasmVNC-inspired), plugged into the
> `session.FrameSink` seam, whose durable win is **clarity + no-freeze** (bandwidth is conditional —
> CDP already repaint-gates), measured head-to-head against the existing transports and, if it wins on the
> pinned criteria, made the **default for document content** — with WebRTC reserved for detected video and
> the WS transports retained as the escape hatch; every v1/v2/v3 safety invariant preserved."

- **Dirty-tile transport on the FrameSink seam** — ✓. `internal/tile.Sink` (decode → fixed 256×256 tiles →
  FNV-1a-64 per-tile hash → per-attach diff baseline → ≤256-colour classifier: lossless PNG for text /
  JPEG-q70 for photos → bounded per-session dedup cache), packed into ONE `session.FrameEnvelope` per frame
  (Meta manifest + concatenated Payload). It implements the same `session.FrameSink` interface as the
  WS/WebRTC sinks and imports `internal/session` (never the reverse) — the seam is honored, no cycle.
- **Measured, not asserted** — ✓. Phase 21's measurement gate (`perf/tile-measurement-gate.{json,md}`,
  gate_result `G-v4.0-p21-tile-measurement`) validated the build parameters (256×256 tiles, threshold 256,
  mixed PNG/JPEG classifier, near-lossless PNG capture, concurrency cap ~3) BEFORE the build; Phase 25's
  head-to-head comparison (`perf/tile-comparison.{json,md}`) measured tile vs ws-binary vs WebRTC on the
  pinned criteria.
- **Made the default for document content, on the measured decision** — ✓. Phase 25's ratified decision
  `D-v4.0-transport-default` (all four pinned criteria met: text SSIM tile 0.9997 ≥ ws-binary 0.9979;
  partial-repaint bytes 92.3% win; no-freeze convergence PASS; server CPU p95 17.8 ≤ 33.333 ms) flipped
  `config.Defaults().Streaming.Transport` + `configs/ssbp.yaml` from `auto` → `tile`. Confirmed at HEAD
  (`config.Defaults` == "tile"; `TestSpec20RegressionTileDefault` anchors it).
- **WebRTC reserved for detected video; WS retained as escape hatch** — ✓. A server-driven video-mode
  detector (`internal/server/video_mode.go`, hysteresis on `Sink.RecentChangedAreaFraction`) hands a
  forced-tile session off to WebRTC/VP8 on detected motion and reverts to tile on stop (`ForceKeyframe` on
  revert); `select_transport{auto|ws-binary|ws-base64}` remains the client escape hatch. A forced-tile
  client CANNOT self-elect WebRTC (`websocket.go:439-441`, server-driven only, D-02 — confirmed by the
  security review).
- **v1/v2/v3 invariants preserved** — ✓. Phase 26 re-verified them under the tile default (single-writer WS
  `-race`, UI-01 no-remote-HTML, download quarantine, SSRF, `SetReadLimit`, WebRTC coexistence + WS
  fallback, session isolation + encrypted persistence); the six-trigger tile leak matrix returns to baseline
  (video-mode detector reaped, dedup cache bounded, diff baseline cleared, Chromium + DB handles reclaimed);
  no SPEC §20 regression. Independent QA verdict `pass_with_debt`.

**Locked decisions honored:** KasmVNC-inspired server-side dirty-tile reconstruction (CDP gives full frames;
"dirty" is diffed server-side) ✓; 256×256 tiles + mixed PNG(≤256-colour)/JPEG-q70 classifier + near-lossless
PNG capture ✓; whole-frame-per-envelope (atomic latest-wins mailbox drop) ✓; pure-Go tile encode so BOTH
build legs stay shippable (optional cgo webp) ✓; tile added, nothing removed (coexisting tiers) ✓;
dynamic per-region quality deferred to v4.1 (red-team M3) ✓.

## Requirement traceability (17 of 17 met)

| Reqs | Phase | Reality (grounded) |
|---|---|---|
| MEAS-01, MEAS-02 | 21 | hermetic pure-Go replay of the committed tile corpus measured change-rate + colour-split + encode/decode/hash CPU vs the Phase-11 ceiling; gate `G-v4.0-p21-tile-measurement` = ADJUST/pass_with_debt (build it, validated params). Independent QA PASS. |
| CAP-01, TILE-01..04 | 22 | `internal/tile.Sink` — near-lossless PNG capture coupling; ≥64-bit FNV-1a tile hash + collision test (TILE-01); ≤256-colour classifier (TILE-02); bounded per-session content-addressed dedup cache `dedupCap=512`, LRU (TILE-03); decoded-image PNG/JPEG encode path, both legs + optional cgo webp (TILE-04). Independent QA PASS. |
| WIRE-01..05 | 23 | one `FrameEnvelope{Meta,Payload}` per frame (WIRE-01); canvas pinned to server dims + resize→full refresh (WIRE-02); `caps.Tile` negotiation + fallback (WIRE-03); client compositor bounds-checks every off/len before slicing (WIRE-04 — security-review SANITIZED); periodic full-tile refresh resets baseline so a dropped delta self-heals (WIRE-05). 4 requireChromium E2E PASS; independent QA PASS. |
| ADAPT-01 | 24 | hysteresis tile↔WebRTC hand-off (real pion `-race` proof); stays-on-tile on WebRTC `ErrAtCapacity` (respects the concurrent cap). Independent QA pass_with_debt (O24-1). |
| PERF-06, PERF-07 | 25 | measured comparison harness (`perf/cmd/tilecompare`) + committed `perf/tile-comparison.{json,md}`; falsifiable no-freeze drop-convergence (PERF-06) + numeric default-transport decision `D-v4.0-transport-default` (PERF-07). Independent QA PASS (both plans). |
| INV-05, INV-06 | 26 | v1/v2/v3 invariants re-verified under the tile default (both legs, `-race`); six-trigger tile leak matrix (detector-goroutine reap + dedup-bounded + baseline-cleared + Chromium/DB reclamation); SPEC §20 no regression; O24-1 closed (client `video_mode` E2E). Independent QA `pass_with_debt`. |

## Verification evidence
- `go clean -testcache && go test -race -p 1 ./...` → ALL 18 test packages `ok`, no data race (qa re-ran
  from a clean cache this session; session 60.1s, tile 73.9s, server 25.7s, …).
- `go build ./... && CGO_ENABLED=0 go build ./...` → both exit 0; the `CGO_ENABLED=0` subset runs green and
  the tile transport streams cgo-free (stdlib PNG/JPEG path).
- Phase 26 new tests, all executing (not skipped): `invariant_reverify_tile_test.go` (single-writer /
  SetReadLimit / hand-off under a live `tile.Sink`), `TestFullFrameEnvelopeWithinReadLimitLargeViewports`
  (the O26-B viewport table), `video_mode_reap_test.go` (detector reap), `leak_matrix_tile_test.go`
  (real-browser Chromium reclamation), `TestSpec20RegressionTileDefault` (persistence off/on),
  `TestVideoModeClientDisplaySwitch` (O24-1 client E2E).
- Independent security review (`26-SECURITY-REVIEW.md`, full v4.0 diff phases 21–26): verdict `tech_debt`,
  no HIGH/CRITICAL, isolation invariant + UI-01 HOLD; high-value audit confirmed WIRE-04 manifest
  bounds-check sanitized, tile decode DoS bounded (`maxFrameDim=16384` + pinned-dims), dedup cache bounded,
  transport-selection D-02 enforced, single-writer pump intact, SSRF unreachable from the tile path.

## Security posture (`tech_debt` — ship, carry tracked items; no blocker)
No HIGH/CRITICAL. Findings all low/info: **S-1** (low, new) — unclamped client resize + tile full-raster
decode amplifies transient server memory (shares the render-area-cap remediation with O26-B; largely
outside the trusted-client POC model); **O26-B** (low from the DoS angle — benign-bounded by the capacity-1
mailbox and the browser's absence of a read limit); **S-2..S-5** (info) — FNV-1a collision (own-view only,
adversarial-tested), format-label data-URI (no XSS possible — `img` never parses HTML), content-driven
video trigger (cap + latch + hysteresis bounded), and confirmation that carried SPEC §22 debt is unchanged
with no new regression. Detail in `.planning/phases/26-invariant-reverification-leak-audit/26-SECURITY-REVIEW.md`.

## Carried debt / accepted residual risks (documented, non-blocking)
- **O26-B (v4.1 tracked debt, co-driver accepted)** — the worst-case full-frame tile envelope Payload
  breaches the documented 1 MiB `SetReadLimit` wire budget at ≥2560×1440 (1114 KiB) / 3840×2160 (2506 KiB).
  The **shipping browser** sets no application read limit and does not desync; the breach binds only the Go
  test-client/spec contract → a wire-budget/INV-05-contract gap + memory cost, not a live functional break.
  Only FULL frames breach (first/refresh/reconnect/post-keyframe); deltas are safe. v4.1 remediation:
  chunked multi-envelope manifest (preferred) > raise the tile read limit > cap/downscale the tile-mode
  viewport (S-1 shares this cap). Correct the finding's overstated "impact" wording + the doc imprecision at
  `websocket.go:71-74` / `envelope.go:53-54` when addressed.
- **v1.0 + v2.0 + v3.0 accepted debt unchanged** (SPEC §22): SSRF rebinding TOCTOU · WS Origin check ·
  `/debug` exposure · WebRTC ICE local-IP disclosure + UDP egress · PLI-flood rate limiting · no live
  Chromium-crash watcher · off-host/KMS key management · real auth/accounts · token binding ·
  sessionStorage/IndexedDB persistence · shared-mode crash blast radius. No new regression (security-review S-5).
- **Deferred to v4.1** (Out of Scope): dynamic per-region quality (KasmVNC `updateQualities`) +
  downscale-then-high-quality lever + delivery-aware diff baseline + xxhash tile hashing if FNV-1a headroom
  proves insufficient.

## Process-hygiene notes (harness, not the product — for milestone-close cleanup)
- **anvil-cc schema + witness drift** (STATE tracked item 4): committed 08–25 SUMMARYs/VERIFICATIONs predate
  the current terminal schema, and `ledger witnesses` shows MISSING/UNWITNESSED per-phase worker gates across
  21–26 (the milestone was run without emitting every typed worker-role witness; in the Phase-26 OMP run the
  code-review + adversarial angles were folded into qa's independent non-vacuousness ruling + the worst-case
  tests). This fail-closes `anvil-continue`/`integrity` and skews `state json` derived progress — do NOT run
  `state reconcile`. Migrate the historical envelopes/witnesses faithfully OR fix validator grandfathering.
  Phase-26 artifacts already use the current schema. This does NOT affect the milestone verdict.
- **measure refusal-rate FLOOR SIGNAL** (clean_streak=5): partly a drift artifact — Phase 26 DID surface a
  real medium finding (O26-B), but the ledger isn't counting it due to the record-shape drift above. Real
  friction (O26-B, qa's impact correction, security S-1) exists; the spine is exercising the work.
- **kb COVERAGE GAP** (only architect has notes): expected in this OMP harness where delegated spans are
  ephemeral subagents without persistent per-seat KBs.
- **gofmt-version drift** (Go 1.26 re-aligns untouched committed files) — a candidate hygiene sweep;
  per-phase touched files stayed gofmt-clean throughout.

## Conclusion
v4.0 delivers a coexisting KasmVNC-inspired adaptive dirty-tile transport — measured against the existing
transports, ratified as the default for document content on four pinned criteria, with a server-driven
adaptive hand-off to WebRTC/VP8 on detected video and the WS transports retained as the explicit escape
hatch. Every v1/v2/v3 safety invariant is preserved and re-verified under the new default; the tile leak
surface (dedup cache, per-attach diff baseline, video-mode detector goroutine) returns to baseline across
all six teardown triggers; both build legs compile and the cgo-free leg streams. All 17 requirements are
met; the independent security review found no HIGH/CRITICAL and confirmed the core isolation invariant +
UI-01 hold under tile. The single residual — O26-B, a large-viewport full-frame wire-budget breach the
shipping browser tolerates — is co-driver-accepted v4.1 tracked debt. The milestone's core value —
crisp, no-freeze document streaming as the default, without regressing safety, isolation, or the WebRTC
video path — is realized and proven end-to-end. **v4.0 is ready to ship.**
