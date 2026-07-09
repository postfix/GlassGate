---
author: security-engineer
responsible: architect
emitted_at: 2026-07-08T16:15:00.000Z
phase: 26
artifact_kind: security-review
status: complete
security_relevant: true
scope: v4.0 tile-transport diff (phases 21-26)
verdict: tech_debt
parent_artifacts:
  - .planning/phases/26-invariant-reverification-leak-audit/26-CONTEXT.md
  - .planning/phases/26-invariant-reverification-leak-audit/26-VERIFICATION.md
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - SPEC.md
---

# Phase 26 — Independent Security Review: v4.0 Adaptive Tile Transport (phases 21-26)

> **NO HIGH OR CRITICAL FINDINGS.** The core isolation invariant (rendered PIXELS only; no remote
> HTML/script in the client DOM — UI-01) **holds under the shipped tile default**. All findings are
> **LOW** or **INFO**; the one carried finding (O26-B) is already-accepted v4.1 debt. Nothing NEW
> regresses the carried SPEC §22 debt. **Verdict: `tech_debt`** — ship v4.0, carry the tracked items.

**Method.** Independent, read-only audit of the v4.0 diff against code REALITY (every file in scope
read at HEAD; no trust of the SUMMARY/VERIFICATION prose — those were used only to locate seams). I
threat-modeled the new tile surface, then ran a source→sink→sanitizer audit of the four highest-value
items the CONTEXT calls out, and re-confirmed the isolation invariant and the carried §22 posture. I do
**not** hand fixes to an engineer; every recommendation routes UP to the architect.

Files audited (in scope): `internal/tile/{decode,encode,encode_webp,encode_nowebp,envelope,sink,cache,tile}.go`;
`internal/server/{websocket,video_mode,webrtc_signal}.go`; `web/client.js` (tile compositor + telemetry).
Supporting reads for trust-boundary grounding: `internal/session/session.go` (Sink/mailbox plumbing),
`internal/config/config.go` (threshold validation), `internal/input/resize.go` (viewport control).

---

## 1. Threat model

### Assets (what an attacker wants)
- **A1 — client DOM integrity (the product's whole point).** The thin client must render *pixels only*;
  no remote HTML/script may enter the client DOM (UI-01). Breaking this collapses remote-browser isolation.
- **A2 — server memory/CPU availability.** A per-session tile pipeline that a client or the remote page
  can drive into unbounded allocation/compute is a DoS.
- **A3 — client memory-safety / correctness.** The browser compositor parses an attacker-influenceable
  manifest; an OOB read or a decode of attacker-chosen non-image bytes would be a client-side break.
- **A4 — transport-selection integrity.** On the shipped forced-tile default the video path is
  server-driven (D-02); a client must not be able to force WebRTC or swap to an unintended sink.

### Trust boundaries & data flows introduced by v4.0
```mermaid
graph LR
  RP[Remote page pixels<br/>attacker-CONTROLLED content] -->|CDP screencast<br/>server-produced bytes| SF[tile.Sink.SendFrame]
  SF --> DEC[decode.go decodeFrame<br/>TB-1: untrusted bytes -> RGBA]
  DEC --> BF[buildFrame diff/classify/encode]
  BF --> ENV[envelope.go packEnvelope<br/>Meta manifest + Payload]
  ENV -->|single-writer pump| WS{{WebSocket}}
  WS -->|TB-2: server-authored,<br/>client treats as UNTRUSTED| COMP[client.js compositeTileFrame]
  COMP --> CANVAS[ctx.drawImage -> canvas pixels]
  CLIENT[Client control msgs<br/>select_transport / resize / webrtc_*] -->|TB-3: client -> server| RL[readLoop dispatch]
  DET[video_mode.go detector<br/>server-driven] -->|content-triggered| RTC[webrtc hand-off]
```

- **TB-1 (remote page → server decode).** The remote page controls *pixel values*, but **not** the
  screencast container or its dimensions — CDP encodes the frame server-side at the pinned viewport size.
  So "attacker-influenced content" at the decoder is limited to pixel entropy, not a crafted image header
  or arbitrary bytes. `decodeFrame` still defends against a malformed/oversized/spoofed frame anyway.
- **TB-2 (server → client compositor).** Meta+Payload are server-authored, but `web/client.js` treats
  the manifest as **untrusted input** (defense-in-depth against a protocol bug / MITM / future
  non-first-party server). This is the WIRE-04 bounds-check surface (A3).
- **TB-3 (client → server control).** The v4.0 diff adds **no new client→server message type**. It only
  changes the *interpretation* of `select_transport` (adds `"tile"`, and rejects `webrtc`/all modes on a
  forced-tile session). `resize` is pre-existing. The video-mode switch is server→client only.

### Entry points enumerated
| # | Entry point | Direction | Handler | Trust |
|---|---|---|---|---|
| E1 | `FrameEnvelope.Payload` (tile blobs) | server→client | `compositeTileFrame` (client.js:381) | untrusted @ TB-2 |
| E2 | `FrameEnvelope.Meta` (`tile_frame` manifest: off/len/x/y/w/h/format) | server→client | `stashTileFrame`/`compositeTileFrame` | untrusted @ TB-2 |
| E3 | CDP screencast frame bytes | remote page→server | `Sink.SendFrame`→`decodeFrame` (decode.go:35) | untrusted @ TB-1 |
| E4 | `select_transport{mode}` | client→server | `readLoop` (websocket.go:427) / `selectTransport` (:475) | untrusted @ TB-3 |
| E5 | `video_mode` control msg | server→client | `handleVideoMode` (client.js:600) | server-authored |
| E6 | `resize{w,h,dpr}` control msg | client→server | `input.Resize` (resize.go:12) | untrusted @ TB-3 |
| E7 | video-mode detector trigger (fps, changed-area) | remote-page content→server | `videoModeController.observe` (video_mode.go:114) | content-driven |
| E8 | `webrtc_answer` / `webrtc_ice` | client→server | `onAnswer`/`onRemoteICE` (webrtc_signal.go:150/181) | untrusted @ TB-3 |

---

## 2. Findings

**Grading key:** critical / high / medium / low / info. No finding exceeds **low**.

| ID | Sev | Requirement | Evidence (file:line) | Summary | Recommendation → architect |
|----|-----|-------------|----------------------|---------|-----------------------------|
| O26-B | **low** (carried) | INV-05 | `internal/tile/envelope.go:55-89`; `sink.go:162-176`; `session.go:199,253-271` | Worst-case full-frame envelope Payload breaches the 1 MiB wire budget at ≥1440p (1114 KiB @ 1440p, 2506 KiB @ 4K). From the **security/DoS angle**: a bounded transient memory/latency cost (≤ one ~2.5 MiB envelope held in the capacity-1 mailbox), NOT a live functional break — the shipping browser sets no read limit. Already reproduced + accepted. | **No change to the accepted disposition.** Confirmed from security: it is a bounded memory cost, not an availability break. Track the v4.1 chunked-manifest remediation (also caps S-1's footprint). |
| S-1 | **low** (new) | INV-05 / DoS (A2) | `internal/input/resize.go:12-21` (no clamp); `internal/tile/decode.go:64-71` (`toRGBA` full-raster alloc), reached from `sink.go:262`; ceiling `decode.go:20` (`maxFrameDim=16384`) | The tile default now **decodes every frame to a full `w×h×4` RGBA raster** — which the pre-tile pass-through WS sinks never did. `input.Resize` applies client-supplied `w/h/DPR` to the CDP viewport with **no clamp**, so an extreme client resize amplifies transient server memory up to the decoder cap (~1 GiB/frame at 16384², plus ~4096 tile encodes/frame), sustained at the FPS cap. Bounded (not unbounded) by `maxFrameDim`; per-session; GC'd per frame; largely outside the POC's trusted-client model (SPEC §4, no auth). But it is a **real amplification newly introduced by tile-as-default**. | Add an explicit **tile-mode render-area cap** (e.g. clamp effective `w×DPR × h×DPR` to ~4K/8K) and/or clamp `input.Resize` dims to a sane max. Consider tightening `maxFrameDim` (16384 → 8192 covers 8K displays and halves the worst-case footprint). Same lever bounds O26-B. |
| S-2 | **info** | TILE-01/03 (correctness) | `internal/tile/tile.go:69-84`; `cache.go:17`; diff at `sink.go:279` | The change-detect + dedup key is **FNV-1a-64**, not collision-resistant. A remote page controlling pixels could second-preimage a tile so a *changed* tile hashes to the baseline value → treated as unchanged → a **stale tile** is shown. Impact is a self-inflicted visual glitch on the attacker's **own** rendered page (per-session cache; no cross-session, memory, or DOM effect; no boundary crossed). Already covered by the D-05 adversarial same-region/different-content test. | Accept. Note the collision→stale-tile risk is documented and bounded to the attacker's own view. No action required for v4.0; a keyed/64→128-bit hash is an optional v4.1 robustness nicety, not security. |
| S-3 | **info** | UI-01 (defense-in-depth) | `web/client.js:456` | The manifest `format` label is interpolated verbatim into `img.src = "data:image/" + (t.format||"png") + ";base64," + b64`. It is server-authored and always one of `png/jpeg/webp` (`encode.go:41-51`), and is **not** client-side whitelisted. Even a manipulated value cannot execute script: an `<img>` never parses HTML, and SVG loaded via `<img>` has scripting disabled; a malformed URI just fails to decode (`onerror` → tile skipped). UI-01 **not** violated. | Optional hardening: whitelist `t.format ∈ {png,jpeg,webp}` before building the data URI, else drop the tile. Cheap belt-and-suspenders; not a live vulnerability. |
| S-4 | **info** | ADAPT-01 / DoS (A2) | `internal/server/video_mode.go:114-182,235-243`; `webrtc_signal.go:107-115,177`; `config.go:494-510` | The detector trigger (fps AND changed-area) is content-driven, so a remote page *can* induce enter/exit cycles — but the heavy path is bounded three ways: WebRTC is globally capped (`rtc.TryStart`→`ErrAtCapacity`, `start` returns false), the `unavailable` latch (video_mode.go:120-130,168) blocks retry storms, and the hysteresis band (enter>exit + dwells>0, **enforced at `config.Load`**) floors the enter/exit rate at the dwell cadence (default 1 s enter / 2 s exit). Pre-answer ICE buffer capped at `maxPendingICE=64`. No unbounded resource path. | Accept. The anti-flap band being a hard config invariant (not just tuning) is the load-bearing mitigation and it is real. No action. |
| S-5 | **info** (carried, no new regression) | SPEC §22 | `websocket.go:61-65` (Origin), `:75` (SetReadLimit); `webrtc_signal.go` (ICE) | Carried §22 debt is **unchanged**: the WS Origin check stays disabled (`InsecureSkipVerify:true`, pre-existing POC posture); `SetReadLimit(1<<20)` is unchanged and bounds **client→server uplink only**; the WebRTC ICE local-IP-disclosure/UDP-egress path is the identical Phase-13 engine — the v4.0 detector only adds a *server-side trigger*, introducing no new disclosure mechanism. The SSRF guard **cannot** be reached from the tile path (the `internal/tile` package is pure compute — zero `net`/`http`/`url`/`os`/`exec`/file imports in production code; navigation is untouched). | Confirmed: **no NEW regression** of carried §22 debt. These remain documented future work, out of scope for v4.0 close. |

### Source→sink→sanitizer detail (the four CONTEXT-mandated high-value items)

**(a) Client untrusted-manifest parsing — WIRE-04 (E1/E2). SANITIZED — the strongest part of the diff.**
`compositeTileFrame` (client.js:381) validates the **entire** manifest *before* compositing anything
(client.js:388-404): each entry requires `Number.isInteger(off) && Number.isInteger(len) && off≥0 &&
len≥0 && off≤total && off+len≤total`, where `total = payload.byteLength`. A single violation
`return`s and rejects the **whole** frame (increment `__ggTileStats.rejected`, canvas untouched, stale
cursor not advanced — client.js:401-408). Only after full validation does the slice loop run
`bytes.subarray(t.off, t.off+t.len)` (client.js:437). This means **no OOB read and no decode of
attacker-chosen out-of-window bytes** (WIRE-04 met). Two backstops: (i) JS `Uint8Array.subarray`
clamps out-of-range indices regardless, so even a validator bug cannot read OOB memory; (ii) the
integer-overflow path is closed — `off>total` bounds `off` small, so `off+len>total` cannot be bypassed
by a huge `len`. The rect fields (`x/y`) are coerced with `|0` and drawn via `ctx.drawImage(img,x,y)`,
whose out-of-canvas draws are a well-defined browser **clip/no-op** (no OOB, no alloc keyed on x/y); the
manifest `w/h` are **not used** by the compositor (draw uses the decoded image's natural size), so a
malicious rect is inert. **Ruling: WIRE-04 correctly enforced; no OOB read; A3 protected.**

**(b) Tile decode DoS (E3). SANITIZED, with the S-1 amplification caveat.** `decodeFrame` (decode.go:35)
reads the header first via `image.DecodeConfig` (**no pixel alloc**), rejects non-positive / `>maxFrameDim
(16384)` dims (decode.go:40-42), and — when the caller passes the CDP-pinned dims — requires an **exact
match** (decode.go:43-45), so a spoofed-oversize header is dropped before `png.Decode`/`jpeg.Decode`
allocates. A per-frame decode failure drops that frame and keeps the stream alive (`sink.go:139-143`).
Decode-bomb resistance is good because dims are capped and the payload is Chromium-produced. The residual
is **S-1**: the *legitimate* full-raster decode of a client-driven oversized viewport (capped, transient,
partly pre-existing). No decode path is unbounded.

**(c) Dedup cache (E-internal). BOUNDED — cannot be grown by attacker content.** `dedupCache` is a
content-keyed LRU with a hard `dedupCap=512` (cache.go:13); `put` evicts the LRU tail whenever
`ll.Len()>cap` (cache.go:61-75). It is per-session, holds encoded bytes only, and is mutex-guarded by the
Sink (no lock of its own). Hash-flooding cannot grow it past 512; eviction thrash under high-entropy
content is bounded by the frame-rate cap and is inherent to any screencast (the WS sinks re-encode the
whole frame every frame regardless). The only content-hash subtlety is the FNV collision correctness note
(**S-2**, info). **Ruling: memory-bounded; INV-06 dedup guarantee holds.**

**(d) Transport selection + atomic sink swap (E4/E8) — D-02. ENFORCED.** On the shipped **forced-tile**
default, **every** client `select_transport` is inert: `webrtc` is explicitly rejected
(`websocket.go:439-441`), and every non-webrtc mode is ignored because `selectTransport` returns early
when `Transport != "auto"` (`websocket.go:476-482`). A client also cannot *bootstrap* WebRTC by other
means — `onAnswer`/`onRemoteICE` no-op while `conn==nil` (`webrtc_signal.go:154-156,192-195`), and `conn`
is only set by the **server-driven** `start()`. `SetSink` is an `atomic.Pointer[FrameSink]` store
(`session.go:293-294`) race-safe against the per-frame producer load (`session.go:282-285`), and the tile
Sink's diff/cache mutations are mutex-guarded (`sink.go:269-294`). The single-writer WS discipline is
intact: `writePump` is the sole writer, emitting the `{Meta,Payload}` pair back-to-back in one select case
(`websocket.go:281-293`); the detector and signaler only *enqueue* via `sess.Send`/`SendFrameEnvelope`,
never touch the socket. **Ruling: A4 protected; client cannot force WebRTC or swap sinks on the default;
the atomic swap is safe.**

**(e) Video-mode detector (E5/E7). SERVER-DRIVEN and bounded** — see **S-4**. Started only when
`tileSink != nil && cfg.WebRTC.Enabled` (`websocket.go:174-176`); the `onEnter` callback triggers
`sig.start()` directly, never a client select (`video_mode.go:257-275`); the goroutine is `ctx`-bound (a
child of the session context) and reaped on all six teardown triggers (independently confirmed in
26-VERIFICATION). No client-controllable trigger enables an unbounded resource path.

---

## 3. Isolation invariant & UI-01 ruling (CONTEXT step 3)

**RULING: the core isolation invariant HOLDS under the tile default. UI-01 is preserved.**

- **Tiles are images only.** The tile Payload is composited via `ctx.drawImage(img, x, y)` onto a
  `<canvas>` (client.js:446). `drawImage` rasterizes pixels — it creates **no DOM nodes, parses no HTML,
  and runs no script**. The tile bytes are decoded by an `<img>` element whose only output is pixels
  (client.js:439-456); an `<img>` never executes HTML, and even an SVG data URI in `img.src` runs with
  scripting disabled. **No path composites remote HTML/script into the client DOM.**
- **No unsafe DOM sink exists.** A full sweep of `web/client.js` finds **no** `innerHTML`, `outerHTML`,
  `insertAdjacentHTML`, `document.write`, `eval`, `new Function`, or `srcdoc`. Every remote/derived string
  reaches the DOM exclusively through `textContent` (status client.js:34; downloads :755,:764). url/title
  are unchanged by this diff.
- **New telemetry is DOM-safe.** `window.__ggVideoMode` (client.js:530-531) is three bounded scalars
  (`active` boolean, `pcReady` boolean, `calls` counter), written only from `handleVideoMode`
  (client.js:609-611) as `active = !!(msg.active === true)` — no remote string, no DOM injection. It is an
  out-of-band observable exactly like `__ggMetrics`/`__ggTileStats`. UI-01 intact.

The tile default does not widen the DOM trust surface: it moves pixels through canvas, not markup through
the DOM.

---

## 4. O26-B — the security (DoS/memory) angle (CONTEXT step 5)

O26-B is a wire-size-budget breach; from **this** review's lens it matters only as availability (A2), and
there it is **benign-bounded**:
- `packEnvelope` puts a full frame's every tile in **one** `FrameEnvelope` (envelope.go:55-89), which lands
  in the **capacity-1, latest-wins** mailbox (`session.go:199`; drop-stale on overflow `:253-271`). So the
  server holds at most **one** in-flight envelope per session — ~2.5 MiB for a 4K full frame, then GC'd.
  There is **no accumulation**: a slow client causes frame *drops*, not queue growth.
- It is **not** a functional break of the shipping consumer: `web/client.js` opens a native
  `new WebSocket` with `binaryType="arraybuffer"` (client.js:133-134) and enforces **no** application read
  limit; the `SetReadLimit(1<<20)` at `websocket.go:75` bounds only client→server uplink. A 2.5 MiB frame
  composites fine.
- The memory cost is dominated by **S-1** (the full-raster decode), not by the envelope buffer. The v4.1
  chunked-manifest remediation for O26-B and the S-1 render-area cap are complementary; a viewport/area cap
  bounds both.

**Concurrence:** I independently reach the same disposition as 26-VERIFICATION — **acceptable tracked debt
for v4.1, not a v4.0 blocker** — and confirm the severity is **low** from the security angle (bounded
memory, no availability break, no isolation impact).

---

## 5. Verdict

**`tech_debt`.** The v4.0 tile transport **passes** the core isolation invariant and UI-01 with the
WIRE-04 manifest bounds-check correctly enforced, the decode path bounded, the dedup cache memory-bounded,
D-02 fully enforced (a forced-tile client cannot force WebRTC or swap sinks), the atomic sink swap safe,
and the single-writer WS discipline intact. **No HIGH/CRITICAL.** Two tracked LOW items are carried to
v4.1 — the accepted **O26-B** (confirmed benign-bounded from the DoS angle) and the new **S-1** (bounded
full-raster decode amplification via unclamped client resize) — plus INFO hardening notes (S-2/S-3) and a
confirmation that **no NEW regression** touches the carried SPEC §22 debt (S-5). Recommend proceeding to
v4.0 close carrying S-1 + O26-B, with the v4.1 render-area/viewport cap addressing both.

---

## Records

```yaml
gate_result:
  record_author: security-engineer
  accountable_owner: architect
  id: G-26-security
  kind: security_review
  gates_subject: phase-26-v4.0-tile-transport-security-review
  evaluator: security-engineer
  verdict: pass_with_debt
  status: accepted
  remediation_owner: architect
  method:
    - "Independent read-only audit at HEAD (no product-code edits): threat-modeled the v4.0 tile surface, then ran a source->sink->sanitizer pass over the four CONTEXT-mandated high-value items and re-confirmed the isolation invariant + carried SPEC §22 posture"
    - "Threat model: enumerated 8 entry points (E1-E8) across 3 trust boundaries (remote-page->decode, server->client compositor, client->server control); assets A1 DOM integrity / A2 server availability / A3 client memory-safety / A4 transport-selection integrity"
    - "WIRE-04 manifest parse (client.js:388-404): every off/len integer/non-negative/within-payload checked BEFORE any subarray slice (:437); whole-frame reject on any violation (:401-408); JS subarray clamps as backstop; rect x/y coerced |0 and drawn via canvas drawImage (clips out-of-canvas), manifest w/h unused -> no OOB read, no decode of attacker-window bytes"
    - "Decode DoS (decode.go:35-45): header-first DecodeConfig (no pixel alloc) + maxFrameDim=16384 cap + pinned-dims exact-match before png/jpeg.Decode; per-frame drop keeps stream alive; payload is Chromium-produced (remote page controls pixels, not container/dims)"
    - "Dedup cache (cache.go:13,61-75): content-keyed LRU hard-bounded at dedupCap=512, per-session, cannot be grown by attacker content; eviction thrash bounded by FPS cap"
    - "D-02 (websocket.go:439-441,476-482): forced-tile client select_transport fully inert (webrtc rejected; non-webrtc ignored via Transport!=auto); no client webrtc bootstrap (onAnswer/onRemoteICE no-op while conn==nil); SetSink atomic.Pointer store (session.go:293-294) race-safe; single-writer pump intact (websocket.go:281-293)"
    - "video-mode detector (video_mode.go:114-182,235-243): server-driven only; content-triggered but bounded by global WebRTC cap (webrtc_signal.go:107-115), unavailable-latch (no retry storm), and hysteresis band enforced at config.Load (config.go:494-510); ctx-bound goroutine reaped on all six triggers"
    - "isolation invariant HOLDS (pixels-only): tile Payload composited via ctx.drawImage onto <canvas>, no DOM node/HTML/script path; UI-01 preserved -- no innerHTML/outerHTML/insertAdjacentHTML/document.write/eval/new Function/srcdoc in client.js; all remote/derived strings reach the DOM via textContent; __ggVideoMode is three bounded scalars"
    - "carried SPEC §22: no NEW regression -- Origin check unchanged (websocket.go:61-65), SetReadLimit unchanged/uplink-only (:75), ICE path is identical Phase-13 engine, SSRF unreachable from tile (pure-compute package, zero net/os/exec imports in production tile code)"
  pass_with_debt_details:
    accepted_debt:
      - "S-1 (low, new): unclamped client resize + tile full-raster decode -> bounded transient memory amplification (capped by maxFrameDim=16384, per-session, GC'd per frame); tracked for v4.1"
      - "O26-B (low, carried): worst-case full-frame envelope exceeds the 1 MiB wire budget at >=1440p (1114 KiB @ 1440p, 2506 KiB @ 4K); benign-bounded from the DoS angle (capacity-1 latest-wins mailbox; frame drops not queue growth); tracked for v4.1 chunked manifest"
    acceptance_basis: >
      No HIGH/CRITICAL findings; the core isolation invariant HOLDS and UI-01 is preserved under the
      shipped tile default. Highest severity is low. The two carried LOW items (S-1, O26-B) are bounded
      (memory, not availability or isolation) and accepted as tracked v4.1 debt; the v4.1
      render-area/viewport cap addresses both. INFO items S-2/S-3/S-4 need no v4.0 action, and S-5
      confirms no NEW regression of the carried SPEC §22 debt.
  evidence_refs:
    - web/client.js
    - internal/tile/decode.go
    - internal/tile/envelope.go
    - internal/tile/cache.go
    - internal/tile/sink.go
    - internal/tile/tile.go
    - internal/tile/encode.go
    - internal/tile/encode_webp.go
    - internal/server/websocket.go
    - internal/server/video_mode.go
    - internal/server/webrtc_signal.go
    - internal/session/session.go
    - internal/config/config.go
    - internal/input/resize.go
```

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: S-1
  subject_ref: internal/input/resize.go
  finder: security-engineer
  kind: security_finding
  severity: low
  statement: >
    Unclamped client resize + tile full-raster decode amplifies transient server memory (INV-05). The
    shipped tile default decodes every screencast frame to a full w x h x 4 RGBA raster (decode.go:64-71
    toRGBA, reached from sink.go:262) -- work the pre-tile pass-through WS sinks never did. input.Resize
    (resize.go:12-21) applies client-supplied width/height/DPR to the CDP viewport with NO clamp, so an
    extreme resize (e.g. 8192x8192 @ DPR 2 -> 16384x16384 surface) drives the per-frame decode allocation
    toward the decoder ceiling (~1 GiB at 16384^2) plus ~4096 tile encodes/frame, sustained at the FPS
    cap. Bounded, not unbounded: maxFrameDim=16384 (decode.go:20) rejects oversize on the header BEFORE
    the pixel alloc; the raster is transient (GC'd per frame), per-session. Largely outside the POC
    threat model (SPEC §4: no auth, trusted client/network), but a real memory amplification NEWLY
    introduced by tile-as-default that compounds O26-B on the wire; on a shared/multi-tenant or hardened
    deployment an extreme resize is a plausible memory-pressure DoS.
  disposition: accepted
  acceptance_basis: >
    Bounded (capped by maxFrameDim, transient, per-session) and largely outside the POC's trusted-client
    threat model; accepted as tracked debt for v4.1. Security-engineer preferred remediation: add an
    explicit tile-mode render-area cap (clamp effective w*DPR x h*DPR to ~4K/8K) -- also caps O26-B;
    alternatives: clamp input.Resize dimensions (and the effective DPR-scaled surface) server-side, or
    tighten maxFrameDim 16384->8192 (covers 8K displays, halves the worst-case footprint).
  evidence_refs:
    - internal/input/resize.go:12-21
    - internal/tile/decode.go:20
    - internal/tile/decode.go:64-71
    - internal/tile/sink.go:262
  requires_actions:
    - kind: implementation_fix
      target: "v4.1: add a tile-mode render-area cap (clamp effective w*DPR x h*DPR to ~4K/8K); also caps O26-B"
```

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: O26-B
  subject_ref: internal/tile/envelope.go
  finder: security-engineer
  kind: security_finding
  severity: low
  statement: >
    Worst-case full-frame tile envelope exceeds the 1 MiB wire budget at large viewports (INV-05,
    DoS/memory angle). packEnvelope (envelope.go:55-89) packs a full frame's every tile into ONE
    FrameEnvelope; worst-case high-entropy full frames measured 1114 KiB @ 2560x1440 and 2506 KiB @
    3840x2160. From the security/availability lens this is benign-bounded: the envelope lands in the
    capacity-1 latest-wins mailbox (session.go:199,253-271), so the server holds at most one in-flight
    envelope per session and a slow client causes frame DROPS, not queue growth. The shipping browser
    (native WebSocket, no read limit -- client.js:133-134) composites it fine; SetReadLimit(1<<20)
    (websocket.go:75) bounds only client->server uplink. Not a functional break, not an isolation issue.
  disposition: accepted
  acceptance_basis: >
    Bounded transient memory cost (<= one ~2.5 MiB envelope in the capacity-1 mailbox), not a live
    functional break or availability/isolation issue; independently concurring with qa (26-VERIFICATION
    §O26-B). Accepted as tracked debt for v4.1. Remediation: split a full frame across multiple <1 MiB
    FrameEnvelopes (chunked manifest, preserves the contract, no UX loss); the S-1 render-area/viewport
    cap also bounds this.
  evidence_refs:
    - internal/tile/envelope.go:55-89
    - internal/tile/sink.go:162-176
    - internal/session/session.go:199
    - internal/session/session.go:253-271
    - internal/server/websocket.go:75
    - web/client.js:133-134
  requires_actions:
    - kind: implementation_fix
      target: "v4.1: split a full frame across multiple <1 MiB FrameEnvelopes (chunked manifest); the S-1 render-area/viewport cap also bounds this"
```
