---
author: qa
responsible: qa
emitted_at: 2026-07-10T18:05:00.000Z
phase: 36
artifact_kind: verification
milestone: v6.1
phase_type: implementation
hard_bar: true
security_relevant: false
verdict: pass
requirements: [LOAD-01, LOAD-02, LOAD-03, INV-11]
parent_artifacts:
  - .planning/phases/36-dom-loading-ux-first-paint/36-CONTEXT.md
  - .planning/phases/36-dom-loading-ux-first-paint/36-SUMMARY.md
status: complete
---

# Phase 36: DOM Loading UX & First-Paint — INDEPENDENT VERIFICATION (qa gate)

**Verdict: PASS.** Re-derived from the CODE (not the build self-report) and re-run authoritative checks.
All three ROADMAP success criteria are MET; INV-11 holds by construction and by the real-Chromium pixel smoke;
the deterministic measurement reproduces. No gate-blocking gaps. Two info-severity findings + one process
observation recorded below. UNCOMMITTED on `anvil/phase-31-dom-transport-feasibility-gate` (co-driver drives
commits). Browser safety: `pgrep -fc chromium == 0` confirmed before every browser run and reaped to 0 after
each; all browser work serial (`-p 1`), ephemeral loopback ports.

---

## SC1 (LOAD-01) — payload-only compression + caps negotiation + old-client compat + INV-11 — **PASS**

**Contract:** initial `dom_snapshot` compressed ONLY at the DOM-producer payload layer (before
`SendFrameEnvelope`), signaled by `domSnapshotMeta.enc` + additive `caps.domDeflate`; client decompresses;
envelope-layer + WS `permessage-deflate` FORBIDDEN; old client still works; measured wire-byte ratio +
server-CPU delta; both build legs.

**Code evidence (re-read adversarially):**
- **Payload-only, before `SendFrameEnvelope`.** `internal/dom/dom.go:195-206` — the forward closure calls
  `buildSnapshotFrame(n, payload, deflateFlag(sid).Load())` then `sess.SendFrameEnvelope(env)`.
  `buildSnapshotFrame` (`dom.go:374-385`) compresses `payload` only (`deflateRaw`, `dom.go:348-362`, raw
  DEFLATE via `compress/flate`, no zlib/gzip wrapper) and marks `meta.enc="deflate-raw"`; it constructs
  `session.FrameEnvelope{Meta, Payload:wire}` — it NEVER alters the envelope shape or the pump.
- **`enc` field additive/omitempty.** `dom.go:85` `Enc string json:"enc,omitempty"` — uncompressed meta is
  wire-identical to the pre-Phase-36 form.
- **`caps.domDeflate` advertise, dom-only, knob-gated.** `internal/server/websocket.go:144`
  `DomDeflate: s.cfg.Streaming.Transport == "dom" && s.cfg.Streaming.DomDeflate`. Config knob
  `internal/config/config.go` `Streaming.DomDeflate` default `true` (`Defaults()`).
- **Client ack, feature-detected.** `web/client.js:313-317` `canDeflate = msg.domDeflate === true &&
  __ggDomClient.canDecompress()` → `select_transport{mode:"dom",domDeflate:canDeflate}`. Feature-detect
  `web/dom-client.js:301-308` (`new DecompressionStream("deflate-raw")` in a try).
- **Per-session gate reset-on-connect (old-client compat, traced end-to-end):**
  - handleWS `case "dom":` resets the flag to false on EVERY (re)connect, BEFORE `dom.Start`/`dom.Resync`:
    `websocket.go:178` `dom.SetDeflateNegotiated(id, false)` (`id == sess.ID`, `websocket.go:80-81`
    `sess = mgr.Get(id)`).
  - readLoop records the ack only on the client's own message: `websocket.go:611`
    `dom.SetDeflateNegotiated(sess.ID, msg.DomDeflate)`.
  - producer reads the flag PER snapshot: `dom.go:202` `deflateFlag(sid).Load()`; default false
    (`dom.go:320-333` `sync.Map`, LoadOrStore of a false `atomic.Bool`); entry deleted on producer stop
    (`dom.go:249`).
  - **⇒ An old client that never sends `select_transport{...,domDeflate:true}` keeps the flag false ⇒ always
    receives `enc=""` verbatim.** Confirmed by unit test + the baseline A/B arm (see below).
- **`enc=""` never-inflate + threshold guards.** `buildSnapshotFrame` compresses only when
  `negotiated && len(payload) >= domDeflateMinBytes(1024)` AND `len(cz) < len(payload)` (`dom.go:377-382`);
  on `deflateRaw` error it falls through to verbatim. REL-01 dedup hash is computed on the UNCOMPRESSED payload
  (`dom.go:186-193`, before the build) — compression never perturbs self-heal.
- **Roundtrip fidelity.** server `deflateRaw` (raw DEFLATE) ↔ client `inflateRaw` via
  `DecompressionStream("deflate-raw")` (`dom-client.js:314-318`); `applySnapshot` (`dom-client.js:325-351`)
  decodes per `meta.enc`, TextDecoder→JSON.parse. Byte-exact roundtrip proven by unit test
  (`TestDeflateRawRoundTrip`, stdlib `flate.NewReader`) AND E2E `decodeErrors=0` on real Chromium (below).

**INV-11 — pixel-byte-identity — PASS (verdict: HOLDS):**
- `internal/session` (home of the shared `FrameEnvelope` struct + `SendFrameEnvelope`) is **unchanged** —
  `git status --porcelain internal/session` empty.
- `writePump` body is **unchanged** — `git diff internal/server/websocket.go` has no hunk touching the
  `writePump` function; the only `FrameEnvelope`/`writePump` mentions in the diff are comments + the
  payload-only `buildSnapshotFrame` path in `dom.go`.
- **No pixel-path package touched** — `git status --porcelain internal/stream internal/session internal/webrtc
  internal/tile internal/metrics internal/codec internal/vp8` is EMPTY.
- **WS `permessage-deflate` NOT enabled** — `git diff internal/` grep for
  `permessage|EnableCompression|CompressionLevel` returns zero hits. The `websocket.Accept` options
  (`websocket.go:89-93`) set only `InsecureSkipVerify`.
- **Real-Chromium pixel smoke green** — `TestTileBrowserPixelCorrectVsWSBinary --- PASS (1.80s)` on a fresh
  (`-count=1`) cgo `-race -p 1` run (below). Compression is payload-only inside the DOM producer, so pixel-frame
  wire bytes cannot change by construction; the smoke confirms it empirically.
- UI-02 preserved: the LOAD-01 decode + the loading overlay live in the TRUSTED top-level client document
  (`dom-client.js` `#gg-dom-loading`, `inflateRaw`) — never in the sandboxed no-`allow-scripts` reconstruction
  iframe and never as target-site JS. INPUT-02 canvas-overlay suppression unchanged.

**Verdict SC1: PASS** — payload-only compression, correct caps negotiation with reset-on-connect old-client
compat, deterministic measured win, both build legs green, INV-11 intact.

## SC2 (LOAD-02) — loading state + reveal-on-first-non-blank + no F-32 regression — **PASS**

**Code evidence:**
- Loading overlay in the TRUSTED top document: `dom-client.js:68-82` (`#gg-dom-root{...visibility:hidden}`,
  `#gg-dom-loading{...z-index:2...}`), shown from connect (`start()`, `dom-client.js:137-149`).
- Reveal ONLY on the first non-blank rebuild: `dom-client.js:229-236` — the `fullsnapshot-rebuilded` handler
  calls `if (mirrorHasContent()) reveal();`. `mirrorHasContent` (`dom-client.js:387-393`) requires a rebuilt
  `doc.body` with element children OR non-whitespace text — a blank about:blank rebuild returns false and
  stays hidden (kills blank-then-pop). `reveal()` (`dom-client.js:397-407`) is idempotent, sets
  `firstNonBlankAtMs`, clears the fallback timer, flips `visibility:visible`, hides the overlay.
- **Cannot falsely reveal on blank** (empty body → `mirrorHasContent` false); **cannot fail to reveal** — the
  8 s last-resort timer (`dom-client.js:149`) is cleared ONLY inside `reveal()`, so it always fires an
  unconditional reveal within 8 s for a degenerate page. 8 s fallback is sane (normal path reveals in <200 ms).
- **Async ordering guard intact:** `decodingSnapshots` counter gates mutations while an inflate is in flight —
  `feed` (`dom-client.js:279-284`) buffers mutations when `decodingSnapshots > 0`; `applySnapshot` increments
  before the async `inflateRaw` and decrements in `.finally` then `drainPending()` (`dom-client.js:335-346`);
  decoded snapshot events go to the FRONT of `pending` when the Replayer isn't built yet
  (`dom-client.js:378`), preserving snapshot-before-mutation order across the async boundary.
- **F-32 fixes intact:** the reconnect Resync path forces a fresh FullSnapshot to the new client through the
  warm binding (`websocket.go:223` `dom.Resync`), and because the flag is reset false on that reconnect the
  Resync snapshot goes uncompressed (safe for any client) until the new client re-acks. F-32-iframe-flood
  (top-frame-only recording) — producer injection unchanged.

**Re-run measurement (reconnect no-regression under compression):**
`go run ./perf/domgate -only load` reconnect probe (article, dom, deflate on, grace 30 s):
`outcome=pass blank=false reSnapshots=1 addEventErrors=0` — F-32-reconnect HOLDS with compression enabled.
`reveal=97/155/198/180 ms > 0` in every arm — reveal fired on non-blank in all four A/B arms.

**Verdict SC2: PASS** — explicit loading state, reveal gated on first non-blank, blank-then-pop eliminated,
async order preserved, F-32 regression checks green.

## SC3 (LOAD-03) — first-paint/reveal improvement vs Phase-34 baseline — **PASS (adjudicated MET)**

**The adjudication (this was the explicit judgment call).** ROADMAP SC3 / REQUIREMENTS LOAD-03 read
"first-paint/reveal latency improves vs the MEAS-03 baseline". The GOVERNING locked decision
`D-v6.1-measure-first-loopback-valid` (REQUIREMENTS.md:222, accepted via the folded red-team gate
`G-v6.1-roadmap-redteam` F5/F6) reframes what "improvement" is measured by ON LOOPBACK: latency on a
bandwidth-free loopback link is copy-dominated and NOT variance-bound, so the honest, gated, reproducible
LOAD signal is the **deterministic wire-byte ratio + server-CPU delta**, and first-paint/reveal wall-clock is
a labeled localhost-valid (non-gated) number that UNDERSTATES the real-network win. 34-BASELINE §6 recorded
exactly this lever ("the honest LOAD yardstick is the snapshot bytes, which compression reduces directly").

**What the re-run measurement shows** (`go run ./perf/domgate -only load -out /tmp/p36-qa`, real Chromium,
serial, reaped to 0):

| class | baseline wire B | after wire B | **wire-byte ratio** | reduction | decErr |
|---|---|---|---|---|---|
| article   | 33 259  | **8 026**  | **0.241** | **−76%** | 0 |
| heavy-app | 306 876 | **19 452** | **0.063** | **−94%** | 0 |

- Both ratios **reproduce** the 36-results values (article 0.241, heavy-app 0.064≈0.063) and both **far beat
  the 34-BASELINE §6 ≥50% bar**. `negotiated=false` baseline / `true` after (gate works). `decodeErrors=0`
  every arm (Go `compress/flate` ↔ `DecompressionStream('deflate-raw')` round-trips end-to-end on real
  Chromium). `goServerCpuMs` 30/40 in BOTH arms → server-CPU delta ≈ 0 (below the 10 ms tick).
- **Loopback latency confirms it is noise, not signal:** in the engineer's run the after arm reveal was a
  touch HIGHER (article 94→102 ms, heavy 140→163 ms); in THIS independent re-run the after arm reveal was
  LOWER (article 198→97 ms, heavy 180→155 ms). **The sign of the latency delta flipped between runs** — direct
  empirical confirmation that loopback wall-clock is host-load/GC noise, exactly as `D-v6.1-measure-first-
  loopback-valid` states, and precisely why the deterministic byte ratio (identical across runs) is the gated
  signal.

**Reasoning ⇒ MET (not a gap).** The gated LOAD-03 metric under the locked governing decision is the
deterministic wire-byte ratio; it improved massively (−76% / −94%), it is the honest proxy for the real-network
first-paint reduction (fewer snapshot bytes ⇒ faster first-snapshot arrival on any bandwidth-bounded link), and
the localhost latency is correctly disclosed as a labeled non-gated number (F-36-loopback-firstpaint-flat). The
reveal-on-first-non-blank is a genuine loopback-VISIBLE first-paint QUALITY win (blank flash eliminated). The
build honored the locked framing exactly and disclosed the latency honestly. **SC3 is legitimately satisfied.**
Advisory only (not a gap, not gate-blocking): the real-network latency win remains a loopback-valid PROXY, not
a directly observed number; a qualitative live bbc.com/wikipedia smoke at v6.1 milestone close would convert
the proxy into an observed real-network latency reduction — consistent with 34-BASELINE ("most visible on the
live arms"). This is a co-driver milestone-acceptance nicety, not a Phase-36 obligation.

**Verdict SC3: PASS (MET).**

---

## Adversarial test-quality assessment

**Strong — each test defends a real contract; a plausible bug fails a specific assertion:**
- `internal/dom/dom_load_test.go`:
  - `TestDeflateRawRoundTrip` — a zlib/gzip-wrapper bug fails `flate.NewReader` byte-equality.
  - `TestBuildSnapshotFrameCompressesWhenNegotiated` — asserts `enc="deflate-raw"`, `meta.enc` set, wire
    smaller, `rawLen==len(payload)`, and inflate-back byte-exact.
  - `TestBuildSnapshotFrameOldClientUncompressed` — the INV-11 backward-compat contract: `negotiated=false` ⇒
    `enc=""`, `meta.enc=""`, payload byte-identical (a compress-regardless bug fails).
  - `TestBuildSnapshotFrameThreshold` — <1 KiB verbatim even when negotiated.
  - `TestBuildSnapshotFrameNeverInflatesWire` — 4 KiB random bytes ⇒ `enc=""` verbatim (never grow the wire).
  - `TestDeflateNegotiatedFlag` — default-false, settable both ways, per-session isolation, reset.
- `internal/server/dom_deflate_test.go`:
  - `TestCapsAdvertisesDomDeflate` — table {dom+on→true, dom+off→false, auto+on→false, ws-binary+on→false} +
    binary/base64 always advertised (an advertise-on-non-dom or advertise-when-off bug fails).
  - `TestDomDeflateNegotiationFlag` — over a real WS dial: reset-false-on-connect, ack→true, downgrade→false.
- All executed **fresh** (`-count=1`, not cached) and PASS on the cgo `-race -p 1` run.

**Weak / missing (info-severity, non-blocking — recorded as findings):**
1. The client async-ordering guard (`decodingSnapshots`) and reveal-on-blank (`mirrorHasContent`) are JS and
   are covered ONLY by the E2E domgate run (`decodeErrors=0`, `reveal fired`), not by isolated unit tests —
   the repo has no JS unit harness (`node --check` is syntax-only). Acceptable given the infra, but the JS
   ordering/blank logic has no fast regression guard. (F-QA-36-1)
2. The guard preserves snapshot-BEFORE-mutation order but does not enforce snapshot-vs-snapshot monotonicity
   across two concurrently in-flight async inflates (no `seq` check in `applyDecodedSnapshot`). Not practically
   reachable (snapshot cadence ≥ REL-01 re-snapshot interval ≫ sub-ms inflate) and REL-01 self-heal recovers;
   theoretical only. (F-QA-36-1)

---

## Re-run commands (authoritative, real output)

- `pgrep -fc chromium` → `0` before each browser run; `pkill -9 -f chromium` + confirm `0` after each. Serial.
- `go build ./...` → OK; `CGO_ENABLED=0 go build ./...` → OK; `go vet ./internal/... ./perf/...` → clean.
- `gofmt -l` (Phase-36 files) → clean. `node --check web/dom-client.js web/client.js` → both OK.
- **cgo full module:** `go test -race -p 1 ./...` → **EXIT 0**, all packages `ok` (real 3m5s), chromium after 0.
- **nocgo full module:** `CGO_ENABLED=0 go test -p 1 ./...` → **EXIT 0**, all packages `ok` (real 1m48s),
  chromium after 0.
- **fresh touched packages** (`-count=1`, cache-defeating): `go test -race -p 1 -count=1 -v
  ./internal/dom/... ./internal/server/...` → `internal/dom ok 1.025s`, `internal/server ok 107.656s`,
  EXIT 0; all 6 dom_load tests PASS, `TestCapsAdvertisesDomDeflate` (4 subcases) PASS,
  `TestDomDeflateNegotiationFlag` PASS, **`TestTileBrowserPixelCorrectVsWSBinary --- PASS (1.80s)`** (INV-11).
- **measurement:** `go run ./perf/domgate -only load -out /tmp/p36-qa` → EXIT 0; article ratio 0.241 (−76%),
  heavy-app 0.063 (−94%), decErr=0 all arms, negotiated false→true, reveal fired, reconnect pass/blank=false/
  reSnapshots=1/0 errors; chromium after 0.
- `anvil-cc debt query` → `raw_debt=0 normalized=0` (clean).

## Process observation

`36-PLAN.md` is absent — `36-CONTEXT.md` (with locked decisions D-36-1..5) + `36-SUMMARY.md` served as the
plan-of-record for this small 2-plan phase. **Not a gap:** the CONTEXT's locked decisions are a complete,
authoritative plan-of-record and the build honored each; recorded as F-QA-36-2 (process, info).

---

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G-36-verify
  kind: verification_gate
  gates_subject: LOAD-01 / LOAD-02 / LOAD-03 (Phase 36) + INV-11
  evaluator: qa
  verdict: pass
  status: accepted
  method:
    - "independent code re-read (not the build self-report): payload-only raw-DEFLATE in buildSnapshotFrame before SendFrameEnvelope (dom.go:195-206,374-385); enc omitempty (dom.go:85); caps.domDeflate dom-only+knob-gated (websocket.go:144); per-session flag reset-on-connect (websocket.go:178) + ack in readLoop (websocket.go:611) + producer per-snapshot gate (dom.go:202); 1 KiB threshold + never-inflate guard (dom.go:377-382); REL-01 hash on uncompressed payload (dom.go:186-193)"
    - "INV-11 verified: internal/session unchanged (FrameEnvelope home), writePump body unchanged, no pixel-path package touched (git status empty on stream/session/webrtc/tile/metrics/codec/vp8), no permessage-deflate; real-Chromium TestTileBrowserPixelCorrectVsWSBinary PASS on fresh cgo -race run"
    - "both build legs full-module: cgo `go test -race -p 1 ./...` EXIT 0 (3m5s) + nocgo `CGO_ENABLED=0 go test -p 1 ./...` EXIT 0 (1m48s); fresh -count=1 dom+server incl. all new tests + pixel smoke PASS; gofmt/vet clean; node --check OK; debt=0"
    - "measurement reproduced (go run ./perf/domgate -only load): wire-byte ratio article 0.241 (-76%) / heavy-app 0.063 (-94%) both beat 34-BASELINE §6 >=50% bar; decodeErrors=0 all arms; negotiated false->true gate works; reveal fired non-blank; reconnect pass/blank=false/reSnapshots=1/0 errors"
    - "LOAD-03 adjudicated MET under locked D-v6.1-measure-first-loopback-valid: the gated signal is the deterministic wire-byte ratio (improved massively, reproduces); loopback latency confirmed noise (delta sign flipped between engineer run and this run); reveal-on-first-non-blank is the loopback-visible first-paint quality win"
  evidence_refs:
    - E-36-load
    - E-36-tests
    - .planning/phases/36-dom-loading-ux-first-paint/36-results/domgate-results.json
    - /tmp/p36-qa/domgate-results.json
  note: >
    Accepts the engineer's proposed G-36-load-build. Independent re-derivation from code + fresh re-run of both
    build legs (full module, incl. the real-Chromium pixel-identity smoke), the measurement, and the new tests.
    No gate-blocking gaps. Two info findings (F-QA-36-1 JS-side test coverage / theoretical concurrent-snapshot
    ordering; F-QA-36-2 missing 36-PLAN.md process note) — none blocks acceptance.
```

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F-QA-36-1
  subject_ref: web/dom-client.js
  kind: test_coverage_gap
  statement: >
    The client-side async ordering guard (decodingSnapshots gate, dom-client.js:279-346) and the
    reveal-on-first-non-blank blank-detector (mirrorHasContent, dom-client.js:387-393) are covered ONLY by the
    E2E perf/domgate run (decodeErrors=0, reveal fired) — the repo has no JS unit-test harness (node --check is
    syntax-only), so there is no fast regression guard on that JS logic. Separately, the guard preserves
    snapshot-BEFORE-mutation order but does NOT enforce snapshot-vs-snapshot monotonicity across two
    concurrently in-flight async inflates (no seq check in applyDecodedSnapshot, dom-client.js:358-382);
    theoretical only — snapshot cadence (>= REL-01 re-snapshot interval) far exceeds sub-ms inflate latency, so
    two in-flight snapshot decodes are not practically reachable, and REL-01 periodic re-snapshot self-heal
    recovers any transient regression. INFO — not gate-blocking; routed to the architect for the milestone
    test-strategy view (whether a JS unit harness is warranted for the DOM tier).
  severity: info
  status: open
```

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F-QA-36-2
  subject_ref: .planning/phases/36-dom-loading-ux-first-paint/
  kind: process_observation
  statement: >
    No 36-PLAN.md artifact exists; 36-CONTEXT.md (with locked decisions D-36-1..5) + 36-SUMMARY.md served as
    the plan-of-record for this 2-plan phase. Not judged a gap: the CONTEXT's locked decisions are a complete,
    authoritative plan-of-record and the build honored each. Recorded as a process observation for the
    architect's milestone-hygiene view. INFO.
  severity: info
  status: open
```

*Verified 2026-07-10 (independent qa gate). Leave uncommitted — the co-driver drives commits.*
