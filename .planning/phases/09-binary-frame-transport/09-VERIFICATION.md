---
phase: "09"
author: qa
responsible: architect
artifact_kind: verification
status: complete
verdict: pass
parent_artifacts:
  - .planning/phases/09-binary-frame-transport/09-CONTEXT.md
  - .planning/phases/09-binary-frame-transport/09-01-PLAN.md
  - .planning/phases/09-binary-frame-transport/09-02-PLAN.md
  - .planning/phases/09-binary-frame-transport/09-03-PLAN.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
verified_by: qa (independent, goal-backward from each requirement against code + committed artifacts on disk)
verified_at: 2026-07-05
---

# Phase 9 — Independent Verification (Binary Frame Transport, Option B)

**Method:** goal-backward. For each of XPORT-01..05 and each named v1.0 invariant I
started from the requirement, located the real code/artifact that must satisfy it,
read it, and independently re-ran gofmt/build/vet/`test -race`. I did **not** trust
the SUMMARY prose — every PASS below cites a `file:line` I read or a command I ran.

**Verdict: VERIFY PASSED — all XPORT-01..05 satisfied, UI-01 + PERF-04 invariants
intact, gofmt/build/vet/`-race` all clean, comparison numbers REAL (git-tracked,
host/timestamp present, `base64Frozen` faithful to the committed frozen baseline).**
The "~33%" framing is ruled **SOUND** (§3). One **INFO** finding (non-blocking) is
recorded in §5 on the client-decode-CPU framing (it honors the carried-forward F8).

## 1. Per-requirement result

| Req | Result | Evidence (verified on disk / by re-run) |
|-----|--------|-----------------------------------------|
| **XPORT-01** | **PASS** | Option B wire shape is real. `internal/stream/sink.go:106-124` `WSBinarySink.SendFrame` marshals `frameMetaMessage{type:"frame_meta",seq,ts,format,width,height}` (`:48-55`, **NO data field**) → `Meta`, and carries the **raw** `jpeg` bytes as `Payload` → `sess.SendFrameEnvelope`. `internal/server/websocket.go:183-204` writes `MessageText` meta then `MessageBinary` payload. `frame_meta` carries `seq`+server `ts` so PERF-04 survives. Base64-in-JSON (`frameMessage`, `sink.go:32-40`) is replaced *only* on the negotiated binary path; it stays the default/fallback. `TestBinaryFrameRoundTripViaGoClient` (`binary_transport_test.go:95-190`) asserts the meta has no `data` key and the binary payload is byte-identical to the source JPEG. |
| **XPORT-02** | **PASS** | `web/client.js:264-301` `handleBinaryFrame` decodes off the main thread via `createImageBitmap(new Blob([buf],{type:"image/jpeg"}))` → `requestAnimationFrame` → `drawImage` (`:283-289`). Pixel-identity confirmed **independently by construction**: base64 path sets `img.src="data:image/jpeg;base64,"+msg.data` where `msg.data`=base64 of the raw JPEG (`frameMessage.Data []byte` → JSON base64), binary path decodes the **same** raw JPEG bytes sent as `MessageBinary` — identical JPEG ⇒ identical pixels. `TestBinaryFrameRoundTripViaGoClient` proves `payload == source` JPEG; 09-03 Chromium capture: byte-identical 4,196,352 RGBA bytes, both 1366×768. |
| **XPORT-03** | **PASS** (~33% ruling SOUND — §3) | `perf/compare-09-binary-vs-base64.json` (git-tracked): wire bytes/frame **16562** (binary) vs **22146** (frozen) → **25.2% fewer wire bytes = 33.7% base64 (4:3) overhead removed** vs the FROZEN `perf/baseline-08-base64.json`. Server JSON-marshal/base64 CPU **0.00357 ms vs 0.02437 ms (~6.8× drop)** — real per-run captures (`serverMarshalMs.binaryRuns [0.00346,0.00371,0.00356]`). Client-decode CPU reported **floor-robustly per F8** (`binaryFloorRobustAggMs` 2.12 ms over 322 frames / 682.7 ms total), NOT the floored per-frame p50. Numbers REAL: `host` (AMD Ryzen 9 7950X3D, 32 CPU), `comparedAt`, `baselineRef`+`baselineCapturedAt`; the cited `base64Frozen` values (wire 22146, marshal 0.024372, rawJpeg 16535.67, decode p50 0.4667) are **identical** to the committed frozen baseline (`baseline-08-base64.json:57,89,105` + `clientDecodeMs:25`). |
| **XPORT-04** | **PASS** (hard bar) | **Single writer:** every production `c.Write`/`c.Ping` is inside `writePump` (`websocket.go:178,192,199,212`); grep confirms all other `c.Write` are test *client* writes. The `{meta,payload}` pair goes out **back-to-back in ONE `frames` select case** (`:183-204`), no other write interleaved; base64 leaves `Payload==nil` → one text write. **Atomic-pair drop:** `session.SendFrameEnvelope` (`session.go:210-229`) drains-and-replaces the WHOLE envelope, one `RecordDropped` per dropped pair. **`SetReadLimit(1<<20)`** on the accept path (`websocket.go:68`) AND the Go measurement client (`perf/runner.go:252`) AND test clients. **>32 KiB E2E:** `TestBinaryFrameRoundTripViaGoClient` drives a 512×512/q90 JPEG (`>32 KiB`, `<1 MiB`), byte-identical round-trip. **Atomic-pair test has teeth:** `TestBinaryPairAtomicUnderSlowConsumer` (`binary_transport_test.go:199-308`) floods 2000 frames with the seq encoded in the payload's first 8 bytes, slow consumer, asserts every delivered pair is `text-meta`→`its-own binary payload` (`meta.Seq==payloadSeq`, torn pair fails), strictly monotonic seq, never a lone meta. **`-race` clean** (re-run §4). |
| **XPORT-05** | **PASS** | **caps on connect BEFORE status** (`websocket.go:87` → `caps{binary:true,base64:true,webrtc:false}`; `TestCapsOnConnect:102-141` asserts it is message #1). **Client selects** (`client.js:229-238` `handleCaps`: send `select_transport ws-binary` iff `caps.binary && typeof createImageBitmap==='function'`, else stay base64). **Mode config+CLI** (`config.go:88` `Transport`, default `"auto"` `:138`, `--transport` flag `:171`, validated `:214-218` → invalid = load error; tests `config_test.go:164-214`). **ws-base64 fallback works** (forced modes ignore `select_transport` — `selectTransport:362-368`; base64 branch intact `client.js:158,182-220`). **Forward-compat** (unknown mode/fields tolerated, stay base64 — `selectTransport:376-380`; `TestUnknownModeAndFieldTolerated:241-263`). **Seam extends to WebRTC w/o protocol change**: `stream.Sink = session.FrameSink` alias (`sink.go:23`) + additive `caps.webrtc` field; a WebRTCSink slots into `SetSink` with no wire change. **Race-safe swap** (atomic `SetSink`/`Sink` `session.go:239-252`; `TestSinkSwapRaceSafe:350-416` — 200-swap storm vs per-frame producer, `-race` clean). |

### Invariants

| Invariant | Result | Evidence |
|-----------|--------|----------|
| **UI-01** (no remote HTML in client DOM) | **PASS** | `grep innerHTML\s*=\|\.innerHTML web/client.js` → **no matches**; the three `innerHTML` occurrences (`:22,258,306`) are all "never innerHTML" comments. Frames render via `new Image()` / `createImageBitmap` (`:199,283`); status via `textContent` (`:23`). |
| **PERF-04** (latency hook fed on binary path) | **PASS** | `frame_meta` carries `seq`+`ts` (`sink.go:48-55`); `handleBinaryFrame` feeds the **same** `window.__ggMetrics` hook via `recordFrameTiming(meta.seq,meta.ts,meta.arrival,rendered)` (`client.js:294`), plus the F8 `window.__ggDecodeAgg` accumulator (`:87-91,287`) and `window.__ggTransport` telemetry (`:97`). Server stamps `ts` unchanged across the wire switch. |
| **Single-writer WS** (`-race`) | **PASS** | See XPORT-04; `-race` re-run §4 clean across server/session/stream. |

## 2. Deviations reviewed (both benign, within granted discretion)

- **09-01:** `stream.Sink` is `type Sink = session.FrameSink` (alias), not an
  independent interface, to avoid the `stream→session` import cycle (session must
  store the sink in a field). Verified sound: `sink.go:23` + compile-time proofs
  `sink.go:127-130`. The public seam name lives in `stream`; storage in `session`.
- **09-02:** invalid `--transport`/YAML is a **load error** (fail-loud) rather than
  a silent clamp-to-auto. Correct: the operator config surface is not the wire
  handshake; the liberal forward-compat tolerance is correctly scoped to the
  caps/`select_transport` wire path only (`config.go:209-218`).

## 3. Independent ruling on the "~33%" framing (XPORT-01/03)

**Ruling: SOUND — the requirement is satisfied.** XPORT-03's "~33% base64 overhead"
is base64's canonical 4:3 inflation: encoding 3 payload bytes as 4 wire characters
adds `1/3 ≈ 33%` **on top of the payload**. The artifact measures and removes exactly
this:

- `base64OverheadPctVsFrozen = 33.7%` — the base64 wire is 33.7% larger than the
  binary wire `(22146−16562)/16562`. This is the ~33% the requirement names, fully
  removed.
- `wireReductionPctVsFrozen = 25.2%` — the *same phenomenon* expressed as a fraction
  of the (larger) base64 wire: removing a `+1/3` overhead necessarily yields
  `(1/3)/(4/3) = 1/4 ≈ 25%` fewer total bytes.

The two numbers are not a shortfall against each other — they are two arithmetically
equivalent expressions of one measured quantity, both present in the artifact with an
explicit explanation (`byteReduction.explanation`). The gate checks BOTH
(`base64-overhead 28–40%` **and** `wire-reduction ≥20%`) and both pass over real
captures. "Measurably reduces per-frame bytes vs the frozen baseline" is met (25.2%
fewer, real). Ruling: **PASS**, no equivocation.

**Server marshal/base64 CPU cut is real and clean:** 0.00357 vs 0.02437 ms/frame
(~6.8×), because the binary path marshals only a tiny `frame_meta` and never
base64-encodes the JPEG into JSON — a genuine, unambiguous measured reduction.

**Client-decode CPU is reported floor-robustly (F8 honored):** `binaryFloorRobustAggMs`
(total `createImageBitmap` wall-time / frame count) is the primary number, not the
per-frame `performance.now()` p50 that sits at the ~0.1 ms timer floor. See §5 for the
one honest caveat.

## 4. Re-run tails (executed by qa, this host)

```
$ gofmt -l internal/ web/ perf/ cmd/      → (no output)            gofmt-exit:0
$ go build ./...                          → (no output)            build-exit:0
$ go vet ./...                            → (no output)            vet-exit:0
$ go test ./... -race -count=1
?   cmd/ssbp                 [no test files]
ok  internal/browser         10.990s
ok  internal/config          1.015s
ok  internal/input           4.914s
ok  internal/metrics         1.046s
ok  internal/security        1.018s
ok  internal/server          9.210s   (caps/negotiation/binary-pair/race-swap)
ok  internal/session         10.429s
ok  internal/stream          5.871s
ok  perf                     9.918s
ok  perf/cpumsframe          1.076s
test-race-exit:0   (10 packages ok, 7 no tests; real Chromium integration ran)
```

Artifacts are git-tracked (`git ls-files` confirms `perf/compare-09-binary-vs-base64.{json,md}`
+ `perf/baseline-08-base64.json`); commits `9fd1815`/`5e99bb8`/`17baf18` match the
summaries. The only working-tree change is the checked-in `ssbp` **binary** (BuildID-only
rebuild, +0/−0 bytes) — a build artifact, not Phase-9 source.

## 5. Findings

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F9-client-decode-cpu-not-a-numeric-cut
  severity: info
  subject_ref: XPORT-03
  statement: "The artifact does not (and per finding F8 cannot) show client-decode as a numeric main-thread-CPU reduction: the binary floor-robust aggregate (2.12 ms/frame createImageBitmap wall-time) is larger than the base64 floored per-frame p50 (0.47 ms), because they measure different things — off-main-thread decode latency vs a ~0.1 ms-floored blocking proxy."
  evidence: "perf/compare-09-binary-vs-base64.json clientDecode{binaryFloorRobustAggMs:2.12, base64FrozenPerFrameP50Ms:0.47, note:'off the main thread, decode latency not blocking CPU'}"
  recommendation: "None required. XPORT-03 requires NAMING the CPU it cuts with numbers recorded (satisfied), and the qualitative client benefit is sound: the binary path eliminates client-side base64 string decode and relocates JPEG decode off the main thread. The unambiguous measured cut is the server JSON-marshal/base64 CPU (~6.8x). The per-frame timer floor was pre-accepted by the architect as F8."
  status: accepted
  blocking: false
```

## 6. Verdict

**VERIFY PASSED — phase 09.** XPORT-01..05 all satisfied against the code and the
committed comparison artifact; UI-01 and PERF-04 invariants intact; single-writer +
atomic-pair + `SetReadLimit(1<<20)` hard bar verified with teeth-bearing tests;
gofmt/build/vet/`-race` all clean; comparison numbers real and faithful to the frozen
baseline. The "~33%" framing is honest and internally consistent (ruled SOUND, §3).
One INFO finding (F9) on client-decode-CPU framing is non-blocking and already
consistent with the carried-forward F8.
