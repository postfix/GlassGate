---
author: engineer
responsible: engineer
emitted_at: 2026-07-11T00:45:00.000Z
phase: 36
artifact_kind: summary
milestone: v6.1
status: complete
requirements: [LOAD-01, LOAD-02, LOAD-03]
parent_artifacts:
  - .planning/phases/36-dom-loading-ux-first-paint/36-CONTEXT.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md
  - .planning/REQUIREMENTS.md
---

# Phase 36: DOM Loading UX & First-Paint — SUMMARY

Made the DOM-transport load feel fast + smooth for the GO/HYBRID classes: payload-only raw-DEFLATE compression
of the initial `dom_snapshot` **inside the DOM producer** (never the shared envelope/pump), a loading state,
and reveal-on-first-non-blank. Scored baseline→after on deterministic loopback-valid signals. ADDITIVE-ONLY /
branch-experimental (INV-11): only the DOM producer + the DOM caps handshake + the trusted DOM client changed;
every pixel path is byte-for-byte unchanged. UNCOMMITTED (co-driver drives commits).

## What was built (each locked decision honored)

- **D-36-1 (LOAD-01 codec: raw DEFLATE ↔ `DecompressionStream('deflate-raw')`).** `internal/dom/dom.go`:
  `deflateRaw` (stdlib `compress/flate`, pure-Go both legs) emits raw DEFLATE — no zlib/gzip wrapper — so the
  client inflates with the native `DecompressionStream('deflate-raw')`. `domSnapshotMeta` gained
  `Enc string json:"enc,omitempty"` ("" = raw JSON, "deflate-raw" = compressed).
- **D-36-1 (LOAD-01 gate: payload-only, before `SendFrameEnvelope`).** New pure helper `buildSnapshotFrame(seq,
  payload, negotiated)` compresses the **payload only** and marks `meta.enc`, then the forward closure sends the
  envelope. The REL-01 dedup hash stays on the **uncompressed** payload (content identity — compression never
  perturbs self-heal). The `FrameEnvelope` struct and the single `writePump` are **untouched**; **WS
  `permessage-deflate` is NOT used** (locked `D-v6.1-compress-payload-only`, red-team F9).
- **D-36-2 (LOAD-01 negotiation).** `internal/server/websocket.go`: `caps.DomDeflate` advertised for the dom
  transport when `cfg.Streaming.DomDeflate` is on (the A/B switch + operator escape hatch). The dom client
  feature-detects `DecompressionStream('deflate-raw')` and acks via `select_transport{mode:"dom",domDeflate:true}`
  (`web/client.js`); the readLoop records a **per-session negotiated flag** (`dom.SetDeflateNegotiated`, a
  `sync.Map` mirroring `statsRegistry`), **reset to false on every WS connect** (the `case "dom":` sink fork), so
  a connection compresses only after ITS client acks. An **old client that never acks always gets uncompressed**
  (INV-11 backward-compat); the producer reads the flag per snapshot.
- **D-36-3 (LOAD-01 threshold).** Compress only when the payload is `>= domDeflateMinBytes` (1 KiB) AND the
  compressed form is strictly smaller; else send verbatim (never grow the wire on tiny/incompressible payloads).
- **D-36-4 (LOAD-02/03 loading state + reveal).** `web/dom-client.js`: a lightweight CSS spinner overlay in the
  **trusted top-level client document** (NOT the sandboxed no-`allow-scripts` iframe, NOT target JS — UI-02) is
  shown from connect; the mirror root is held `visibility:hidden` and **revealed only on the first NON-BLANK
  snapshot** (rebuilt body has element children / non-whitespace text — via the `fullsnapshot-rebuilded` handler),
  killing the blank-then-pop. A last-resort 8 s timer reveals unconditionally so a degenerate page never wedges
  on the spinner. Progressive fill is browser-native (structure rebuilt in one shot, `/proxy` subresources stream
  after). `applySnapshot` decodes per `meta.enc` with an async ordering guard (`decodingSnapshots` gate buffers
  mutations while an inflate is in flight so snapshot-before-mutation order survives the async
  `DecompressionStream`).
- **D-36-5 (measurement).** `internal/dom` `Stats` gained `SnapshotBytesRaw` (pre-compression bytes) alongside
  `SnapshotBytes` (wire); `perf/domgate` gained a `-only load` A/B (`Streaming.DomDeflate` off=baseline vs
  on=after on article + heavy-app) reporting the deterministic wire-byte ratio + Go-server-CPU delta and the
  localhost-valid first-paint/reveal timing, plus a reconnect no-regression check under compression. `36-results/`
  written.
- **Config knob.** `internal/config/config.go` `Streaming.DomDeflate bool` (default true) gates the advertisement
  (the controlled A/B + escape hatch); the DOM tier stays opt-in `--transport dom`.

## Baseline → after (deterministic, loopback-valid — `36-results/`)

`perf/domgate -only load`, dom transport, DomDeflate off (baseline) vs on (after):

| class | baseline snapshot wire B | after wire B | **wire-byte ratio (compressed/raw)** | decode errors |
|---|---|---|---|---|
| **article** | 33 259 | **8 028** | **0.241 (−76%)** | 0 |
| **heavy-app** | 306 828 | **19 552** | **0.064 (−94%)** | 0 |

- **Both far exceed the 34-BASELINE §6 suggested bar (≥50% snapshot-byte reduction on article + heavy-app).**
- `negotiated`: false in the baseline arm (no ack → uncompressed), true in the after arm (client acked) — the
  gate works. `decodeErrors=0` in every arm — the real Chromium client inflated every compressed payload
  correctly (Go `compress/flate` ↔ `DecompressionStream('deflate-raw')` round-trips end-to-end).
- **Server-CPU delta ≈ 0** (Go-process CPU 30 ms article / 40 ms heavy-app in BOTH arms — the flate cost for one
  snapshot is below the 10 ms clock-tick resolution; compression is effectively free server-side).
- **First-paint/reveal (localhost-valid latency, per `D-v6.1-measure-first-loopback-valid`):** article
  reveal 94 ms→102 ms, heavy-app 140 ms→163 ms — the after arm is a touch HIGHER because **loopback is
  bandwidth-free**: compression adds a decode step with no transfer win to offset it. This is the expected
  loopback result; the deterministic **wire-byte reduction (−76% / −94%) is the loopback-valid proxy for the
  real-network first-paint win** (34-BASELINE lines 48-49: "the honest LOAD yardstick is the snapshot bytes,
  which compression reduces directly"; §6 records this exact lever). On a bandwidth-constrained link the byte
  reduction dominates snapshot transfer time.
- **LOAD-02 reveal-on-first-non-blank:** `firstNonBlankAtMs > 0` (reveal fired) in every arm — the blank-then-pop
  is gone; the mirror is shown only once the rebuilt body is non-blank.

## LOAD-02 regression — F-32 fixes intact under compression

`-only load` reconnect probe (article, dom, DomDeflate on, grace 30 s): **outcome=pass, blank=false,
reSnapshots=1, addEventErrors=0**. The F-32-reconnect fix (reconnect forces a fresh FullSnapshot; the client
drains `pending`) HOLDS with compression enabled; F-32-iframe-flood (top-frame-only recording) is untouched
(producer injection unchanged).

## INV-11 — pixel-byte-identity evidence

- Changed Phase-36 files are ONLY: `internal/dom/dom.go`, `internal/server/websocket.go`,
  `internal/config/config.go`, `web/{client.js,dom-client.js}`, `perf/domgate/*`, `docs/ARCHITECTURE.md`, and
  new test/result files. **No pixel-path code** (`internal/stream`, `internal/session`, `internal/webrtc`,
  `internal/tile`, `internal/metrics`) touched — `git diff --stat` on those paths is EMPTY. Compression is
  payload-only inside the DOM producer, before `SendFrameEnvelope`; the `FrameEnvelope` struct + the single
  `writePump` are unchanged, so pixel-frame wire bytes cannot change by construction.
- The full `internal/server` suite — including the real-Chromium pixel smoke
  `TestTileBrowserPixelCorrectVsWSBinary` and the ws-binary/tile/webrtc transport tests — passed on BOTH build
  legs. INPUT-02 / ASSET-02 / UI-02 posture untouched (the LOAD-01 decode + loading state live in the trusted
  top-level client, never in the sandboxed reconstruction iframe and never as target JS — UI-02).
- **Old-client path exercised:** the baseline A/B arm (DomDeflate off → no advertise → no ack → `negotiated=false`)
  proves a client that never negotiates receives uncompressed snapshots and renders identically; the
  `buildSnapshotFrame(..., negotiated=false)` unit test locks the same contract.

## Tests (each defends a real contract; a plausible bug fails it)

- `internal/dom/dom_load_test.go`: `deflateRaw` emits valid raw DEFLATE that round-trips byte-for-byte
  (`flate.NewReader` — the format `DecompressionStream('deflate-raw')` consumes) and shrinks a compressible
  payload; `buildSnapshotFrame` compresses + sets `enc="deflate-raw"` + inflates back to the original group when
  negotiated; sends VERBATIM with no `enc` for an un-negotiated (old) client; skips a below-threshold payload;
  never inflates the wire on incompressible (random) bytes; the per-session negotiated flag defaults false, is
  settable both ways, and is per-session isolated.
- `internal/server/dom_deflate_test.go`: `caps.domDeflate` is advertised true ONLY for the dom transport with the
  knob on (false for the disabled knob / a non-dom transport; binary+base64 always advertised); the readLoop
  records the client's `select_transport{mode:"dom",domDeflate}` ack (reset-false-on-connect, honors true and a
  later downgrade to false), with no sink swap.
- `node --check web/dom-client.js` and `web/client.js` — both OK.
- `perf/domgate -only load` (`requireChromium`, serial): the full E2E on real Chromium — negotiate → compress →
  inflate → reveal-on-first-non-blank + reconnect no-regression; `decErr=0`; `pgrep -fc chromium == 0` after.

## Verification (scoped commands only)

- `go build ./...` AND `CGO_ENABLED=0 go build ./...` — both succeed.
- `gofmt -l` on changed files — clean; `go vet ./internal/... ./perf/...` — clean.
- cgo: `go test -race -p 1 ./internal/dom/... ./internal/server/...` — PASS (server 107.5 s incl. all browser
  tests + the pixel-identity smoke, `-p 1` serial).
- nocgo: `CGO_ENABLED=0 go test -p 1 ./internal/dom/... ./internal/server/...` — PASS (server 104.1 s).
- `go test -p 1 ./internal/config/...` — PASS.
- domgate `-only load` written to `36-results/` (`domgate-results.json` + `domgate-summary.txt`); browser run
  serial; `pgrep -fc chromium == 0` after every browser run.

## Records

```yaml
evidence:
  record_author: engineer
  accountable_owner: engineer
  evidence_producer: perf/domgate (-only load)
  commissioned_by: engineer
  id: E-36-load
  subject_ref: .planning/phases/36-dom-loading-ux-first-paint/36-results/domgate-results.json
  kind: benchmark
  issuance:
    kind: substrate_issued
  warrant:
    kind: benchmark_measured
    scope:
      - perf/domgate/measure_load.go
      - .planning/phases/36-dom-loading-ux-first-paint/36-results/domgate-results.json
    rationale: >
      -only load A/B on the article + heavy-app fixtures, dom transport, Streaming.DomDeflate off (baseline) vs
      on (after), on real Chromium. Deterministic loopback-valid wire-byte ratio (compressed/raw): article 0.241
      (-76%, 33259B -> 8028B), heavy-app 0.064 (-94%, 306828B -> 19552B); both above the 34-BASELINE §6 >=50% bar.
      negotiated=false baseline / true after (gate works). decodeErrors=0 every arm (Go compress/flate <->
      DecompressionStream('deflate-raw') round-trips E2E). Go-server-CPU delta ~0 (below tick resolution).
      first-paint/reveal reported as localhost-valid latency (loopback bandwidth-free understates the win, per
      D-v6.1-measure-first-loopback-valid). Reconnect no-regression under compression: pass/blank=false/
      reSnapshots=1/0 errors (F-32 intact). Serial browser run; chromium reaped to 0 after.
  freshness:
    status: fresh
    checked_against: HEAD
```

```yaml
evidence:
  record_author: engineer
  accountable_owner: engineer
  evidence_producer: go test
  commissioned_by: engineer
  id: E-36-tests
  subject_ref: internal/dom + internal/server
  kind: test_run
  issuance:
    kind: substrate_issued
  warrant:
    kind: tests_passed
    scope:
      - internal/dom
      - internal/server
      - internal/config
    rationale: >
      cgo `go test -race -p 1 ./internal/dom/... ./internal/server/...` PASS and nocgo
      `CGO_ENABLED=0 go test -p 1 ...` PASS, including the real-Chromium pixel smoke
      TestTileBrowserPixelCorrectVsWSBinary (INV-11 pixel-byte-identity) and the new dom compression tests
      (deflateRaw round-trip, buildSnapshotFrame compress/enc/old-client-uncompressed/threshold/never-inflate,
      per-session negotiated flag) + server caps-advertise/negotiation-flag tests. gofmt/vet clean; both build
      legs compile; node --check on both client JS files OK.
  freshness:
    status: fresh
    checked_against: HEAD
```

```yaml
finding:
  record_author: engineer
  accountable_owner: engineer
  id: F-36-loopback-firstpaint-flat
  subject_ref: perf/domgate/measure_load.go
  kind: measurement_note
  statement: >
    On the loopback corpus the after-arm first-paint/reveal latency is a touch HIGHER than baseline (article
    reveal 94->102 ms, heavy-app 140->163 ms), NOT lower, because loopback is bandwidth-free: compression adds a
    client decode step with no transfer time to offset it. This is the expected loopback result and does NOT
    contradict LOAD-03 — per D-v6.1-measure-first-loopback-valid the deterministic loopback-valid signal is the
    wire-byte ratio (-76% / -94%), which is the proxy for the real-network first-paint win (34-BASELINE lines
    48-49 / §6). The visible loopback UX win is LOAD-02's reveal-on-first-non-blank (blank-then-pop eliminated),
    not a first-paint latency reduction. A live bbc.com smoke would show the transfer win but is qualitative /
    network-dependent, never a variance-bound metric.
  severity: info
  status: resolved
```

```yaml
gate_result:
  record_author: engineer
  accountable_owner: engineer
  id: G-36-load-build
  kind: implementation_gate
  gates_subject: LOAD-01 / LOAD-02 / LOAD-03 (Phase 36 build)
  evaluator: engineer
  verdict: pass
  status: proposed
  method:
    - "payload-only raw-DEFLATE dom_snapshot compression in the producer (enc + caps.domDeflate, per-session negotiated gate reset-on-connect, 1 KiB threshold, never-inflate guard); loading state + reveal-on-first-non-blank in the trusted client; NO envelope/WS compression"
    - "both build legs compile; gofmt/vet clean; node --check on both client JS; cgo -race -p 1 and nocgo -p 1 dom+server suites PASS incl. the pixel-identity smoke (INV-11)"
    - "measured baseline->after (36-results/): wire-byte ratio article 0.241 (-76%) / heavy-app 0.064 (-94%), decErr=0, server-CPU delta ~0; reconnect no-regression under compression (F-32 intact)"
    - "old-client path exercised (baseline arm uncompressed, negotiated=false); no pixel-path code touched (git diff --stat empty on stream/session/webrtc/tile/metrics)"
  evidence_refs:
    - E-36-load
    - E-36-tests
  note: >
    Proposed, not accepted — the independent qa gate owns 36-VERIFICATION.md and the accept verdict.
```

*Built 2026-07-10 (engineer build span). Leave uncommitted — the co-driver drives commits.*
