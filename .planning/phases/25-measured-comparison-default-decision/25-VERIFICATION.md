---
phase: "25"
plan: "01"
author: qa
responsible: qa
artifact_kind: verification
status: complete
verdict: passed
parent_artifacts:
  - .planning/phases/25-measured-comparison-default-decision/25-01-PLAN.md
  - .planning/phases/25-measured-comparison-default-decision/25-01-SUMMARY.md
  - .planning/phases/25-measured-comparison-default-decision/25-CONTEXT.md
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
---

# Phase 25 Plan 01 — VERIFICATION (Measured Comparison Harness, PERF-06)

**Verdict: PASSED.** ROADMAP Phase-25 **Success Criterion 1** is demonstrably
TRUE and independently reproduced from the code on disk. `perf/cmd/tilecompare`
measures tile vs ws-binary vs WebRTC/VP8 across all four regimes for **all six
metric families**, drives the **REAL** transports (`internal/tile.Sink`,
`internal/stream.WSBinarySink`, `internal/vp8`), is fully **hermetic** (binds no
port, opens no browser, touches no network), and emits a **machine-diffable
committed baseline** (`perf/tile-comparison.{json,md}`) whose deterministic
fields (bytes + SSIM) I re-generated **bit-identically** to the committed record.
The honesty contract holds: tile's motion-regime byte loss is reported, not
hidden; the netem-absent and SSIM-8×8-approximation caveats are stated. Both
build legs (cgo + `CGO_ENABLED=0`) build/vet/test green; the WebRTC/VP8 column
degrades to a reported "n/a (cgo-free build)" on the nocgo leg, never a failure.
The four documented plan deviations are all **sound**. **0 gate-blocking gaps.**

This is an INDEPENDENT judgement: every command below was re-run against the
working tree (HEAD `b9c8c6c`; the 25-01 artifacts are untracked new work), and
the verdict is formed from that reproduction + code inspection — **not** from
trusting `25-01-SUMMARY.md`. Scope: **25-01 / Criterion 1 only.** The
25-02 default-transport DECISION (Criterion 2) is explicitly OUT OF SCOPE.

---

## 1. Build / vet / gofmt / test — both legs, independently reproduced

| Check | Command | Result |
|---|---|---|
| cgo build | `go build ./...` | **exit 0** |
| cgo vet | `go vet ./...` | **exit 0** |
| gofmt | `gofmt -l perf/cmd/tilecompare/` | **clean** (no output) |
| nocgo build | `CGO_ENABLED=0 go build ./...` | **exit 0** |
| nocgo vet | `CGO_ENABLED=0 go vet ./...` | **exit 0** |
| cgo test (uncached) | `go test -race -p 1 -count=1 ./...` | **18 pkgs ok** (~201 s) |
| nocgo test (uncached) | `CGO_ENABLED=0 go test -p 1 -count=1 ./...` | **17 pkgs ok** (~108 s) |

The new harness package executes and passes on both legs (forced uncached with
`-count=1`, not a build-cache hit):

```
ok  github.com/postfix/GlassGate/perf/cmd/tilecompare   1.120s   # cgo -race -p 1
ok  github.com/postfix/GlassGate/perf/cmd/tilecompare   0.013s   # CGO_ENABLED=0 -p 1
```

Every other package is `ok` on both legs (`internal/{server,session,tile,stream,
webrtc,vp8}`, `perf/*`). `internal/vp8` is absent from the nocgo package list
(cgo-gated — expected, no failure). **No failure anywhere; none attributable to
25-01, none pre-existing.** `-p 1` kept throughout (serialized — the machine OOMs
otherwise, per the milestone convention); `-race` on the cgo leg only.

## 2. Determinism — committed baseline is reproducible & stable

Re-ran the harness to two scratch dirs (cgo, iters=30) and structurally diffed
the deterministic fields against the committed `perf/tile-comparison.json`:

```
go run ./perf/cmd/tilecompare -corpus perf/corpus-tiles -out /tmp/qa-tc   -iters 30   # RUN1
go run ./perf/cmd/tilecompare -corpus perf/corpus-tiles -out /tmp/qa-tc-2 -iters 30   # RUN2
```

Byte fields (`bytesPerFrameMean|P50|keyframeBytes|deltaMeanBytes` × 4 regimes ×
3 transports) and SSIM fields (`tileSsim|wsBinarySsim|webrtcVp8Ssim|le256TileFraction`),
full float precision:

| Diff | Result |
|---|---|
| committed vs RUN1 — bytes | **IDENTICAL** |
| committed vs RUN1 — SSIM | **IDENTICAL** |
| RUN1 vs RUN2 — bytes | **IDENTICAL** |
| RUN1 vs RUN2 — SSIM | **IDENTICAL** |

So the committed baseline is reproducible bit-for-bit and stable across runs.
**CPU is timing-variant, as expected** (e.g. tile idle p95: RUN1 17.140 vs RUN2
16.769; partial-repaint p95: 12.169 vs 9.398) — this proves the CPU numbers are
LIVE `cpumsframe` measurements, not frozen constants. CPU jitter is **not** a
gap (per the contract).

Spot values (committed == both re-runs), bytes/frame mean:

| regime | tile | ws-binary | WebRTC-VP8 | text SSIM (tile / ws / vp8) |
|---|---:|---:|---:|---|
| idle | 7,303 | 95,856 | 9,522 | — |
| scroll | 110,154 | 93,004 | 44,560 | — |
| navigate | 119,357 | 94,003 | 47,154 | — |
| partial-repaint | 9,234 | 120,190 | 8,427 | 0.9997 / 0.9979 / 1.0000 |

## 3. nocgo WebRTC/VP8 degradation — reported, never a failure

```
CGO_ENABLED=0 go run ./perf/cmd/tilecompare -corpus perf/corpus-tiles -out /tmp/qa-tc-nocgo -iters 3   # exit 0
```

- `vp8Params.available=false`, note = `"n/a (cgo-free build): the WebRTC/VP8
  column requires a cgo build (CGO_ENABLED=1 with libvpx)"`.
- Every regime's `webrtcVp8.available=false`; `textSsim.webrtcVp8Available=false`;
  `worstCaseClientDecode.webrtcVp8Available=false`. The `.md` renders a top banner
  + `WebRTC-VP8 | n/a` cells for bytes/CPU/SSIM.
- **tile + ws-binary bytes on the nocgo leg are byte-identical to the cgo leg**
  (still real, pure-Go, deterministic). No build/test/run failure. This exactly
  satisfies the plan invariant "the WebRTC/VP8 column is cgo-only … never fail
  the nocgo leg."

## 4. Real transports + hermeticity (measured, not asserted)

Code inspection (`perf/cmd/tilecompare/{main.go,vp8_cgo.go,vp8_nocgo.go}`):

- **tile** → `tile.NewSink(sess, discardLog, tile.Options{})` driven by
  `sink.SendFrame(...)`; per-frame wire size read by draining the Sink's real
  latest-wins mailbox (`sess.Frames()`). The REAL `internal/tile.Sink`, not a
  re-implementation.
- **ws-binary** → `stream.NewWSBinarySink(sess)` + `sink.SendFrame(...)`, same
  real-mailbox byte accounting. The REAL `WSBinarySink`.
- **WebRTC/VP8** → `vp8_cgo.go` imports `internal/vp8`, uses the real
  `vp8.Encoder.Encode` / `vp8.Decode` for stream bytes, encode CPU, keyframe
  client-decode CPU, and SSIM. `//go:build cgo` / `//go:build !cgo` split mirrors
  `internal/vp8`'s own; the `!cgo` stub returns `{Available:false}`.
- **Hermetic:** `newFakeManager` installs a fake launcher returning a bare
  `browser.Launched` (no Chromium), forces `Isolation="process"` and a temp
  sessions root. Grep of the package for `8080|net\.Listen|ListenAndServe|
  http\.Serve|exec\.Command|rod\.|launcher\.|\.Launch\(|net\.Dial` → **no
  matches.** Confirmed hermetic (binds no port, opens no browser, touches no
  network) — matching `vp8bench`/`tilebench`.
- **Harness unit tests are genuine** (`main_test.go`): `TestByteStats`
  (hand-computed mean/p50/keyframe/delta + single-frame + empty edge cases),
  `TestQuantile` (R-7 interpolation, hand-computed), `TestCompositeEnvelope`
  (two-tile reconstruction, pixel asserts + SSIM 1.0 invariant),
  `TestSSIMWiring` (SSIM(img,img)=1.0 AND lossy q30 round-trip strictly `<1.0` —
  detects degradation, not a constant), `TestLe256Fraction` (solid=1.0,
  per-pixel-distinct=0.0). Non-tautological.

## 5. ROADMAP Phase-25 Success Criterion 1 — per-family check

All six families PRESENT across the four regimes (idle/scroll/navigate/partial-repaint),
verified from the committed JSON, and REAL (measured from real encode paths):

| # | Metric family (Criterion 1) | Present | Real / measured | Honest | Basis |
|---|---|---|---|---|---|
| (a) | **bytes/frame** tile vs ws-binary vs WebRTC | ✅ 4×3 | ✅ real Sink/WSBinarySink/VP8 envelopes | ✅ | reproduced bit-identical §2; tile-loss reported §6 |
| (b) | **server encode+hash CPU** (p50/p95) | ✅ 4×3 | ✅ `cpumsframe` timing the real pipelines | n/a | CPU varies run-to-run (live) §2 |
| (c) | **worst-case client decode+composite CPU** (navigate/all-tiles) | ✅ | ✅ tile N-tile composite / ws 1-decode / VP8 keyframe | ✅ | documented server-side proxy (plan T1(c)) |
| (d) | **text SSIM** at matched content | ✅ | ✅ `imgquality.SSIM` on decoded transport output vs near-lossless source | ✅ | frame/fraction/reference documented §6 |
| (e) | **glass-to-glass nav latency** | ✅ | re-reported (plan T1) | ✅ | WS g2g 1.300/1.833 ms + Phase-13 WebRTC, cited |
| (f) | **no-freeze drop-convergence** | ✅ | re-reported (plan T1) | ✅ | PASS via `TestTileBrowserDropConvergence` (Phase-23) |
| — | **committed machine-diffable baseline** | ✅ | `glassgate.tile-comparison/1` JSON + human MD | ✅ | host/timestamp/methodology/caveats present |

Notes for the architect:
- **(e)/(f) are RE-REPORTED, by design** — the plan (T1) and CONTEXT (D-02 e/f)
  explicitly say to re-report the Phase-13 glass-to-glass methodology and the
  Phase-23 convergence result rather than re-measure them here. Both cite exact
  numbers and the exact source test (`internal/server/tile_integration_test.go:
  TestTileBrowserDropConvergence`). This is plan-sanctioned, not a shortfall.
- **(c) is a documented server-side PROXY** of the client cost; the real browser
  decode is the Phase-23 E2E, re-referenced — again plan-sanctioned and
  disclosed in the artifact note.

## 6. Honesty contract (D-03) — verified, nothing hidden

- **tile LOSES bytes on motion, and it is reported:** scroll (tile 110,154 >
  ws-binary 93,004 > VP8 44,560) and navigate (tile 119,357 > ws-binary 94,003 >
  VP8 47,154). tile loses to BOTH ws-binary and VP8 on both motion regimes. The
  `.json`/`.md` caveat states this verbatim ("tile can LOSE bytes to VP8 on
  high-motion regimes (navigate/scroll) while WINNING pixel clarity"), and the
  SUMMARY frames it as the input the 25-02 decision must weigh. **Not hidden.**
- **netem-absent caveat stated:** bytes are corpus/loopback counts, loss-dependent
  behavior uses programmatic drops, real netem is an optional manual step
  (`docs/benches.md` GAP #2). Present in both artifacts.
- **SSIM labelled the 8×8-window luma approximation** it is (not full 11×11
  Gaussian MS-SSIM). Present.
- **text-SSIM row is interpretable + non-tuned:** records regime `partial-repaint`,
  `frame-000`, `le256TileFraction=0.9444` (auto-selected by MEASURED ≤256-colour
  fraction, not hand-picked), and `reference` = the near-lossless PNG source frame
  itself. tile 0.9997 ≥ ws-binary 0.9979 (matches-or-beats). Interpretable.

## 7. The four documented plan deviations — all SOUND

1. **Common near-lossless PNG source for all three transports (incl. VP8).**
   SOUND. Comparing transports on identical decoded pixels is the only fair
   apples-to-apples table and gives one shared SSIM reference (CONTEXT D-02: "the
   SAME corpus"). The consequence (VP8 CPU carries the RGBA→I420 fallback cost) is
   honestly caveated and cross-referenced to `perf/vp8-transcode-gate.json`; VP8
   **bytes** are correctly noted as unaffected by the I420 fill path.
2. **Text-SSIM frame auto-selected by measured ≤256-colour fraction** (→
   partial-repaint, 94.4%). SOUND. The plan asks for "text SSIM at matched
   content"; a fixed photo-heavy frame (idle ~28% ≤256) would misrepresent the
   text-clarity metric. Selection is programmatic (`le256Fraction` loop in
   `main()`), and the row records the fraction/regime/frame/reference so the
   number stays non-tuned and self-documenting.
3. **`tile.Options{}` (no periodic refresh) for the byte measurement** (delta-only
   byte accounting). SOUND. The periodic WIRE-05 refresh is a reliability
   mechanism (drop recovery), not part of the steady-state compression cost being
   compared with full-frame ws-binary; including it would conflate reliability
   overhead with the byte comparison. The methodology documents the exclusion, the
   Δ-mean steady-state delta is reported alongside the mean, and the refresh
   mechanism is separately validated by family (f).
4. **VP8 build-tag split via `vp8_cgo.go`/`vp8_nocgo.go`** rather than the
   single-file runtime-detection vp8bench pattern. SOUND. Honors the contract's
   explicit `_nocgo.go` request, isolates all libvpx-touching code in the cgo
   file, mirrors `internal/vp8`'s own split, and is verified working on both legs
   (§3).

## 8. Residual manual rigour (informational — NOT a gate-blocking gap)

The artifact itself flags (and the CONTEXT D-03 pre-accepts) that a rigorous
cross-transport shared-clock **netem** run is unavailable on this host and left
as an optional manual step (`docs/benches.md` GAP #2). This is a documented host
condition, explicitly out of scope for PERF-06's committed baseline (which is
corpus/loopback bytes + programmatic-drop convergence, honestly labelled), so it
does **not** downgrade the verdict. Routed to the architect as informational.

---

## Verdict

**PASSED.** ROADMAP Phase-25 Success Criterion 1 (PERF-06) is met: the six
metric families × four regimes are present, measured against the REAL transports,
honestly reported, and committed as a machine-diffable baseline that I reproduced
bit-identically. Both build legs are green; the nocgo WebRTC column degrades
cleanly. The four plan deviations are sound. No gate-blocking gaps.

## Plan 25-02 — default-transport flip verification

**Verdict: PASSED.** ROADMAP Phase-25 **Success Criterion 2** (PERF-07) is
demonstrably TRUE and independently reproduced from the code on disk. The
ratified decision `D-v4.0-transport-default` is realised: a fresh
`config.Defaults().Streaming.Transport`, the shipped `configs/ssbp.yaml`, and
`config.Load(nil)` all resolve to `"tile"`, while the WS-family escape hatch
(`--transport auto|ws-binary|ws-base64` and a YAML `streaming.transport`
override) still wins. All six test reconciliations are **honest** (default-value
update or intent-preserving pin) and **none masks a behavioural regression**. The
decision record is schema-valid and states the four pinned criteria + measured
values + ratified outcome; the docs state tile-as-default + the escape hatch; the
committed `perf/tile-comparison.{json,md}` is the measure-first baseline anchor.
**0 gate-blocking gaps; 1 informational note.**

This is an INDEPENDENT judgement: every command below was re-run against the
working tree (committed HEAD `b9c8c6c`; the 25-02 implementation — config.go,
ssbp.yaml, the 6 test files, the 4 docs, the ROADMAP decision record — is
**uncommitted** working-tree change, confirmed present on disk). The verdict is
formed from that reproduction + code inspection, **not** from trusting
`25-02-SUMMARY`/the engineer's report. Scope: **25-02 / Criterion 2 only.**

### 25-02.1 Build / vet / gofmt / test — both legs, independently reproduced

| Check | Command | Result |
|---|---|---|
| cgo build | `go build ./...` | **exit 0** (1.6 s) |
| cgo vet | `go vet ./...` | **exit 0** |
| nocgo build | `CGO_ENABLED=0 go build ./...` | **exit 0** |
| nocgo vet | `CGO_ENABLED=0 go vet ./...` | **exit 0** |
| gofmt | `gofmt -l` config.go + the 6 reconciled tests | **clean** (no output) |
| cgo test (uncached) | `go test -race -p 1 -count=1 ./...` | **18 pkgs ok** (~205 s) |
| nocgo test (uncached) | `CGO_ENABLED=0 go test -p 1 -count=1 ./...` | **17 pkgs ok** (~107 s) |

Every package is `ok` on both legs, including the four packages carrying
reconciled tests (`internal/config`, `internal/server`, `internal/session`,
`internal/stream`). `internal/vp8` shows `[no test files]` on the nocgo leg
(cgo-gated — expected, no failure). `-p 1` kept throughout (OOM convention);
`-race` on the cgo leg. **No failure anywhere, none pre-existing.** The two
`requireChromium`-gated reconciled tests were additionally re-run verbose against
a live Chromium (present at `/usr/bin/chromium`) and PASSED, not skipped:
`TestMetricsIntegrationChromium` (ws-base64 pin) PASS 7.18 s;
`TestScreencastAckKeepsStreamAlive` (auto pin) PASS 4.72 s (24 frames).

### 25-02.2 The flip — proven (runtime + existing tests)

Proven at runtime by a throwaway checker (created inside the module, run,
deleted — leaves no trace) **and** by the committed config tests (all green in
the `internal/config` runs above):

| Postcondition | Evidence (runtime) | Evidence (test) | Result |
|---|---|---|---|
| `Defaults().Streaming.Transport == "tile"` | throwaway printed `tile` (fresh `Defaults()`); config.go:274 | `TestTransportDefaultTile` | ✅ |
| `configs/ssbp.yaml` transport is `tile` | `Load(--config configs/ssbp.yaml)` → `tile`; ssbp.yaml:23 `transport: "tile"` | — | ✅ |
| `Load(nil) == "tile"` | throwaway from repo root → `tile` (reads shipped yaml) | `TestTransportDefaultTile` (`Load(nil)`) | ✅ |
| `--transport auto\|ws-binary\|ws-base64` wins | throwaway: each flag → that value (Load.go:406) | `TestValidTransportModesAccepted`, `TestTransportFlagOverridesYAML` | ✅ |
| YAML `streaming.transport` override wins | throwaway: YAML `ws-binary` → `ws-binary` | `TestTransportYAMLOverridesDefault` | ✅ |
| flag beats YAML | throwaway: `--transport tile` over YAML `ws-base64` → `tile` | `TestTransportFlagOverridesYAML` | ✅ |
| invalid transport still fails loud | — | `TestInvalidTransportIsError` (config.go:454-458) | ✅ |

### 25-02.3 The six test reconciliations — per-reconciliation judgement

Each pin/rename was read against the code path it targets. Classes: **(a)**
default-value-assertion update; **(b)** explicit transport pin that keeps the
test on the non-tile path it was written to exercise. No **(c)** —
regression-masked-by-pinning-away-from-tile — was found. The tile default's own
behaviours retain **independent** coverage (`internal/server/tile_integration_test.go`,
`video_mode_integration_test.go` with `Transport="tile"`, `transport_negotiation_test.go`),
so the pins move OTHER-intent tests to their proper transport; they do not strip
tile coverage.

| Test file | Change | Class | Sound? | Regression masked? |
|---|---|---|---|---|
| `internal/config/config_test.go` | `TestTransportDefaultAuto`→`…Tile`, assert `"tile"` | (a) | ✅ | No — this IS the flip's own assertion |
| `internal/server/binary_transport_test.go` | pin `ws-binary` in `newBinaryTransportServer` | (b) | ✅ | No — suite drives its own `WSBinarySink`; pin keeps connect-sink resolution on the WS-binary path it exercises (defensive, not load-bearing for the assertions) |
| `internal/server/metrics_test.go` | pin `ws-base64` in `TestMetricsIntegrationChromium` | (b) | ✅ | No — the `wireP50 > rawP50` (~33% base64 inflation) assertion only holds on the base64 wire; tile envelopes carry no such inflation. Live-browser PASS |
| `internal/server/webrtc_signal_test.go` | pin `auto` in `newWebRTCServer` | (b) | ✅ | No — `caps.webrtc = WebRTC.Enabled && Transport!="tile"` (websocket.go:103); under tile the bit is suppressed by design (D-02), so the toggle test needs a non-tile transport |
| `internal/stream/screencast_integration_test.go` | pin `auto` in `streamTestConfig` | (b) | ✅ | No — the whole-frame `{type:"frame",format:"jpeg",data:<b64>}` envelope + `codec.Transform` path is bypassed in tile mode (screencast.go:85,184). Live-browser PASS |
| `internal/session/metrics_wiring_test.go` | pin `auto` in `metricsManager` | (b) | ✅ | No — see 25-02.4 below |

### 25-02.4 metrics_wiring_test.go — the force-enable is real Phase-24 code, not a hidden bug

`internal/session/manager.go:310-311`:
```go
adaptive := m.cfg.Streaming.Transport == "tile" && m.cfg.WebRTC.Enabled
s.metrics = metrics.New(m.cfg.Metrics.Enabled || adaptive)
```
This is **real, intended Phase-24 (ADAPT-01) code**, documented in a 12-line
comment (manager.go:299-309): the adaptive video-mode detector's "near-cap
production" signal is `metrics.RecentProducedFPS`, which a no-op recorder reports
as 0, so the detector could never fire — hence the live recorder is forced when
(and only when) the tile transport is active AND WebRTC is enabled. It does NOT
register `/debug/metrics` (that stays gated on `Metrics.Enabled`).

The pin to `auto` **correctly isolates** the `Metrics.Enabled` → recorder toggle
these tests exist to prove. Without it, `TestCreateUsesNoopRecorderWhenDisabled`
(the `metricsManager(t, false)` case) would ride the tile default with
`WebRTC.Enabled=true` (both defaults), so `adaptive=true` and
`metrics.New(false || true)` returns a **live** recorder — the disabled→no-op
path would silently disappear. The pin prevents that force-enable from
contaminating the toggle test; it does not hide a bug — the force-enable is
expected behaviour with its own provenance (Phase 24, independently verified).

### 25-02.5 Ledger + decision record `D-v4.0-transport-default`

`anvil-cc ledger validate` → **exit 0, 0 `fail`/`error`**, 115 `warn` entries all
`[no_records_section]` on prose files that legitimately carry no Records section.
`.planning/ROADMAP.md` is **absent** from the warn list (it has a `## Records`
section) and produces **no fail** — so the ROADMAP records, including the
`decision` `D-v4.0-transport-default`, are schema-valid.

The decision record (ROADMAP Records) states the four **pinned** D-05 criteria +
their measured values + the ratified outcome; I re-confirmed each value against
the committed `perf/tile-comparison.json`:

| # | Pinned criterion (D-05) | Record's cited value | Independently read from `tile-comparison.json` | Pass |
|---|---|---|---|---|
| 1 | text SSIM tile ≥ ws-binary (ε=0) | tile 0.9997 ≥ ws 0.9979 | tile **0.99973** ≥ ws **0.99788** (partial-repaint frame-000, le256=0.9444) | ✅ |
| 2 | partial-repaint bytes win ≥ Z=50% | 9.2 KB vs 120 KB ≈ 92% | tile **9,233.7** vs ws **120,189.9** = **92.3%** | ✅ |
| 3 | no-freeze convergence under ≥ W loss | PASS (`TestTileBrowserDropConvergence`) | `noFreezeConvergence.result` = **PASS**, W = 300-envelope flood | ✅ |
| 4 | server encode+hash CPU ≤ 33.333 ms @ cap 3 | tile p95 max 17.8 ms | tile `serverEncodeCpuMsPerFrame` p95 max = **17.82 ms** (idle) ≤ 33.333 | ✅ |

The record's `chosen` = tile-as-default; `rejected_alternatives` documents the
D-07 selectable-non-default fallback as offered-but-not-chosen (all four passed);
`status: locked`, `dependency_scope: cross_role`; ratified by the co-driver
2026-07-08. Its four `required_postcondition` entries all hold (see 25-02.2 +
25-02.6). CPU criterion 4 is timing-variant (the 25-01 record notes this) but the
committed 17.82 ms sits so far under the 33.333 ms ceiling that run-to-run jitter
cannot flip it — the criterion holds robustly.

### 25-02.6 Docs — tile-as-default + escape hatch

All four state tile-as-default AND the WS/WebRTC escape hatch:
- **README.md** — `--transport` default `tile` (+ "WebSocket family stays available as the operator escape hatch: `auto`, `ws-binary`, `ws-base64`").
- **docs/DEVELOPMENT.md** — "tile is the default (v4.0); override to a WS mode"; compact-config example `transport: "tile"`.
- **docs/best-practices.md** — `streaming.transport` = `tile` (default, v4.0) row + reframed `webrtc.enabled` as the adaptive video-mode target + "What NOT to do" note updated.
- **docs/benches.md** — "As of v4.0 the shipped top-level default is `tile` … this base64-vs-binary reasoning governs the WS fallback family, not the default path."

### 25-02.7 Baseline anchor + the criterion-2 "new baseline" reading — SOUND

`perf/tile-comparison.{json,md}` are present (16.7 KB / 8.8 KB, schema
`glassgate.tile-comparison/1`). ROADMAP Criterion 2 requires "if the default
changes, a new baseline is captured and committed." My judgement: **relying on
`tile-comparison` (rather than a fresh live-browser base64 baseline) is a SOUND
reading of Criterion 2**, for three reasons:
1. `tile-comparison` IS a fresh, full measurement of the tile path (the new
   default) across all four regimes and all metric families, measured
   head-to-head against the prior default (ws-binary) on the same corpus.
2. It was the **pinned** baseline artifact (25-CONTEXT D-04/D-06) named *before*
   the numbers were read — not a post-hoc substitution.
3. The tile-path measurement is **corpus-deterministic** and independent of which
   config value is the shipped default (25-01 QA reproduced it bit-identically),
   so a "post-flip re-capture" would be byte-identical — it adds no information.

**Informational (NOT a gate-blocking gap):** the baseline is a hermetic
corpus/loopback measurement, not a live-browser base64 end-to-end capture — the
documented netem-absent host condition already pre-accepted for PERF-06
(Criterion 1, §8 above; CONTEXT D-03). Criterion 2's "new baseline" is a
measure-first-discipline requirement (a committed record future changes are
measured against), which `tile-comparison` fully satisfies. Routed to the
architect as informational.

### 25-02 Verdict

**PASSED.** ROADMAP Phase-25 Success Criterion 2 (PERF-07) and every
`required_postcondition` of `D-v4.0-transport-default` are met: the default is
`tile` in `Defaults()` + `configs/ssbp.yaml` + `Load(nil)`; the escape hatch
wins; both build legs + both test legs are green uncached; the six reconciliations
are honest with no regression masked; the decision record is schema-valid and
cites the four criteria + measured values (each re-confirmed) + the ratified
outcome; the docs state tile-as-default + escape hatch; the committed baseline
anchor satisfies the measure-first reading of Criterion 2. **0 gate-blocking
gaps.** 1 informational note (baseline is hermetic corpus/loopback, pre-accepted).

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G25-1
  kind: phase_verification
  gates_subject: phase-25-01-measured-comparison-harness
  evaluator: qa
  verdict: pass
  status: proposed
  remediation_owner: architect
  method:
    - gofmt/go build/go vet clean, both legs (cgo + CGO_ENABLED=0)
    - go test -race -p 1 -count=1 (cgo, 18 pkgs ok incl. perf/cmd/tilecompare) + CGO_ENABLED=0 go test -p 1 -count=1 (nocgo, 17 pkgs ok), uncached
    - re-ran the harness twice (cgo iters=30) to scratch dirs; structural JSON diff of bytes+SSIM vs committed perf/tile-comparison.json -> bit-identical (deterministic); CPU varies run-to-run (live)
    - ran the nocgo harness leg (iters=3) -> WebRTC/VP8 column + SSIM degrade to n/a (cgo-free build), no failure; tile+ws-binary bytes identical to the cgo leg
    - code inspection of real internal/tile.Sink + stream.WSBinarySink + internal/vp8 driven; hermetic (grep found no port/net/browser/exec); genuine unit tests; six-family completeness sweep of the committed JSON
    - scoped to 25-01 / ROADMAP Phase-25 Success Criterion 1 only — the 25-02 default-transport decision (Criterion 2) is out of scope
    - informational (not a gate-blocking gap) — docs/benches.md GAP #2, a rigorous cross-transport shared-clock netem run is host-unavailable and left as an optional manual step (CONTEXT D-03 pre-accepted), out of scope for PERF-06 committed baseline
  evidence_refs:
    - E25-1
    - E25-2
    - E25-3
```

```yaml
evidence:
  record_author: qa
  evidence_producer: go test
  commissioned_by: qa
  accountable_owner: qa
  id: E25-1
  subject_ref: phase-25-01-measured-comparison-harness
  kind: test
  issuance:
    kind: substrate_issued
  warrant:
    kind: test_pass
    scope:
      - go build ./... + go vet ./... (cgo) — exit 0
      - CGO_ENABLED=0 go build ./... + go vet ./... (nocgo) — exit 0
      - gofmt -l perf/cmd/tilecompare/ — clean
      - go test -race -p 1 -count=1 ./... — 18 packages ok (perf/cmd/tilecompare 1.120s)
      - CGO_ENABLED=0 go test -p 1 -count=1 ./... — 17 packages ok (perf/cmd/tilecompare 0.013s)
    rationale: >
      Both build legs + vet + gofmt clean; both test legs green uncached
      (-count=1), including the new perf/cmd/tilecompare package. No failures,
      none attributable to 25-01, none pre-existing.
  freshness:
    status: fresh
    checked_against: working tree at HEAD b9c8c6c (25-01 artifacts untracked)
```

```yaml
evidence:
  record_author: qa
  evidence_producer: go run ./perf/cmd/tilecompare
  commissioned_by: qa
  accountable_owner: qa
  id: E25-2
  subject_ref: perf/tile-comparison.json
  kind: test
  issuance:
    kind: substrate_issued
  warrant:
    kind: test_pass
    scope:
      - "RUN1 + RUN2 (cgo, iters=30) vs committed: byte fields + SSIM fields bit-identical (deterministic)"
      - "RUN1 vs RUN2: byte + SSIM identical (stable across runs)"
      - "CPU p95 varies run-to-run (live cpumsframe measurement, e.g. tile idle 17.140 vs 16.769)"
      - "nocgo leg (iters=3): webrtcVp8.available=false + note 'n/a (cgo-free build)' across regimes/SSIM/clientDecode; tile+ws-binary bytes identical to cgo; exit 0"
    rationale: >
      The committed machine-diffable baseline is reproducible bit-for-bit and
      stable; CPU is honestly timing-variant; the cgo-only WebRTC column degrades
      to a reported n/a on the nocgo leg without any failure.
  freshness:
    status: fresh
    checked_against: /tmp/qa-tc, /tmp/qa-tc-2, /tmp/qa-tc-nocgo vs perf/tile-comparison.json
```

```yaml
evidence:
  record_author: qa
  evidence_producer: qa
  commissioned_by: qa
  accountable_owner: qa
  id: E25-3
  subject_ref: perf/cmd/tilecompare/main.go
  kind: manual_review
  issuance:
    kind: peer_authored
  warrant:
    kind: manual_review_attested
    scope:
      - "real transports driven: tile.NewSink + SendFrame, stream.NewWSBinarySink + SendFrame, internal/vp8 Encoder.Encode/Decode (not re-implementations)"
      - "hermetic: newFakeManager fake launcher (no Chromium), temp sessions root; grep found no 8080/net.Listen/ListenAndServe/exec.Command/rod/Launch/net.Dial"
      - "six metric families present x 4 regimes in the committed JSON; schema glassgate.tile-comparison/1"
      - "honesty: tile byte-loss on scroll/navigate reported; netem + SSIM-8x8 caveats stated; text-SSIM frame auto-selected by measured le256 fraction with reference documented"
      - "genuine unit tests (byte-math, quantile, composite-envelope, SSIM degradation-detection, le256 selector)"
      - "four plan deviations assessed sound (common PNG source, measured-fraction SSIM frame, delta-only byte accounting, vp8 build-tag split)"
    rationale: >
      The harness measures the real coexisting transports on a common
      apples-to-apples corpus, is hermetic, complete across the six families, and
      honestly caveated; the deviations are methodologically justified.
  freshness:
    status: fresh
    checked_against: working tree at HEAD b9c8c6c
```

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G25-2
  kind: phase_verification
  gates_subject: phase-25-02-default-transport-flip
  evaluator: qa
  verdict: pass
  status: proposed
  remediation_owner: architect
  method:
    - go build + go vet clean, both legs (cgo + CGO_ENABLED=0); gofmt clean on config.go + the 6 reconciled tests
    - go test -race -p 1 -count=1 ./... (cgo, 18 pkgs ok) + CGO_ENABLED=0 go test -p 1 -count=1 ./... (nocgo, 17 pkgs ok), uncached; the two requireChromium-gated reconciled tests re-run verbose live (ws-base64 + auto pins) PASS
    - flip proven at runtime (throwaway checker, created-in-module/run/deleted) + committed config tests - Defaults()==tile, Load(nil)==tile, configs/ssbp.yaml==tile, --transport auto|ws-binary|ws-base64 override, YAML override, flag-beats-YAML, invalid-transport fail-loud
    - all six test reconciliations judged - config_test (a) default-value update; binary_transport/metrics/webrtc_signal/screencast/metrics_wiring (b) intent-preserving pins to the non-tile path each exercises; no (c) regression masked; tile behaviours retain independent coverage
    - metrics_wiring - manager.go:310-311 adaptive force-enable (transport==tile && WebRTC.Enabled) is real documented Phase-24 code; the auto pin isolates the Metrics.Enabled toggle rather than hiding a bug
    - anvil-cc ledger validate exit 0, 0 fail, ROADMAP not in the no_records_section warns; decision D-v4.0-transport-default schema-valid and states 4 pinned criteria + measured values (re-confirmed against perf/tile-comparison.json - SSIM 0.99973>=0.99788, bytes 92.3%, convergence PASS, CPU p95 17.82<=33.333) + ratified outcome
    - docs (README, DEVELOPMENT, best-practices, benches) state tile-as-default + escape hatch; perf/tile-comparison.{json,md} present as the measure-first baseline anchor (sound reading of Criterion 2)
    - scoped to 25-02 / ROADMAP Phase-25 Success Criterion 2 (PERF-07) only
    - informational (not gate-blocking) - the baseline is a hermetic corpus/loopback measurement, not a live-browser base64 end-to-end capture (documented netem-absent host condition, CONTEXT D-03, pre-accepted for PERF-06)
  evidence_refs:
    - E25-4
    - E25-5
```

```yaml
evidence:
  record_author: qa
  evidence_producer: go test
  commissioned_by: qa
  accountable_owner: qa
  id: E25-4
  subject_ref: phase-25-02-default-transport-flip
  kind: test
  issuance:
    kind: substrate_issued
  warrant:
    kind: test_pass
    scope:
      - go build ./... + go vet ./... (cgo) exit 0; CGO_ENABLED=0 go build + vet (nocgo) exit 0; gofmt -l config.go + 6 tests clean
      - go test -race -p 1 -count=1 ./... - 18 packages ok (~205 s) incl config/server/session/stream
      - CGO_ENABLED=0 go test -p 1 -count=1 ./... - 17 packages ok (~107 s); internal/vp8 [no test files] cgo-gated
      - TestMetricsIntegrationChromium (ws-base64 pin) PASS 7.18 s + TestScreencastAckKeepsStreamAlive (auto pin) PASS 4.72 s, live Chromium
      - throwaway runtime checker - Defaults()/Load(nil)/Load(configs/ssbp.yaml) all tile; --transport auto|ws-binary|ws-base64 + YAML override + flag-beats-YAML all resolve as expected
    rationale: >
      Both build legs + vet + gofmt clean; both test legs green uncached
      (-count=1); the flip and its escape hatch are proven at runtime and by the
      committed config tests. No failures, none pre-existing.
  freshness:
    status: fresh
    checked_against: working tree at HEAD b9c8c6c with the uncommitted 25-02 edits on disk
```

```yaml
evidence:
  record_author: qa
  evidence_producer: qa
  commissioned_by: qa
  accountable_owner: qa
  id: E25-5
  subject_ref: .planning/ROADMAP.md D-v4.0-transport-default
  kind: manual_review
  issuance:
    kind: peer_authored
  warrant:
    kind: manual_review_attested
    scope:
      - anvil-cc ledger validate exit 0, 0 fail; ROADMAP has a Records section (absent from no_records_section warns) so its records validate clean
      - decision D-v4.0-transport-default states 4 pinned criteria + measured values + ratified tile-as-default outcome; status locked, dependency_scope cross_role, D-07 fallback recorded as rejected
      - four criteria re-confirmed against perf/tile-comparison.json - SSIM tile 0.99973 >= ws 0.99788; partial-repaint bytes tile 9233.7 vs ws 120189.9 = 92.3%; noFreezeConvergence PASS; tile serverEncodeCpuMsPerFrame p95 max 17.82 ms <= 33.333
      - six test reconciliations judged honest (1 default-value update + 5 intent-preserving pins), no regression masked; manager.go:310-311 force-enable confirmed real Phase-24 code; websocket.go:103 caps webrtc-suppressed-under-tile confirmed; screencast.go:85,184 tile bypasses whole-frame codec confirmed
      - docs README/DEVELOPMENT/best-practices/benches state tile-as-default + escape hatch; perf/tile-comparison.{json,md} present as baseline anchor (sound Criterion-2 reading)
    rationale: >
      The ratified decision is schema-valid and faithfully backed by the committed
      baseline; the implementation realises every required_postcondition; the test
      reconciliations preserve real intent without masking any tile-path regression.
  freshness:
    status: fresh
    checked_against: perf/tile-comparison.json + .planning/ROADMAP.md Records on disk
```
