# Pitfalls Research

**Domain:** Streaming performance + binary transport + codec tuning + WebRTC, added to a Go (1.26) server-side remote-browser gateway (GlassGate v2.0)
**Researched:** 2026-07-05
**Confidence:** HIGH for pion/webrtc + coder/websocket API claims (read from library source); MEDIUM for codec-cost / measurement guidance (community + first-principles reasoning applied to this system)

> Scope note: this file covers ONLY v2.0-new concerns — perf instrumentation, binary WS ("Option B"), codec (WebP vs JPEG), and the coexisting WebRTC path. v1.0 subsystems (sessions, SSRF, downloads, input, lifecycle) are shipped/verified and are re-examined here *only* as invariants the rework must not regress (Pitfall 10).
>
> **Proposed v2.0 phase labels** used below (the roadmap does not exist yet; these are the natural ordering this milestone implies):
> - **Phase 8 — Perf Instrumentation & Baseline Harness**
> - **Phase 9 — Binary WS Transport ("Option B")**
> - **Phase 10 — Codec Tuning (WebP/JPEG quality/adaptive)**
> - **Phase 11 — WebRTC Coexisting High-Perf Path**
> - **Phase 12 — Invariant Re-Verification / Hardening**

## Critical Pitfalls

### Pitfall 1: WriteSample before negotiation is silently dropped (pion)

**What goes wrong:**
Frames pushed to a `TrackLocalStaticSample` before the `PeerConnection` finishes negotiating (before `Bind` runs) vanish with no error. Devs wire the CDP frame loop straight into `WriteSample`, see "no error", and assume the pipe works — but the client renders nothing until (accidentally) it does.

**Why it happens:**
`WriteSample` reads `s.packetizer` under lock and, if it is `nil` (Bind not yet called), `return nil` — a silent no-op, not an error. Bind only runs *after* SDP offer/answer + track negotiation completes.

**How to avoid:**
Gate the CDP→WebRTC frame feed on a readiness signal: only start feeding samples after `PeerConnection.OnConnectionStateChange` reaches `Connected` (or after `OnTrack`/sender bind). Because WebRTC is the *negotiated primary with WS fallback*, key the path switch on that same signal — until WebRTC is `Connected`, frames MUST keep flowing over the WS path, never into a dropping `WriteSample`.

**Warning signs:**
Black canvas on the WebRTC path while CPU shows encoding happening; `WriteSample` returning `nil` in logs with zero packets on the wire (check `webrtc-internals` outbound-rtp `packetsSent == 0`).

**Phase to address:** Phase 11

---

### Pitfall 2: No RTCP drain → no keyframe on demand, stalled/frozen video, sender-side buildup

**What goes wrong:**
The receiver loses the initial keyframe (or a later one) and sends a PLI/FIR asking for a fresh keyframe. If the server never reads RTCP from the `RTPSender`, the encoder is never told to emit a keyframe, so the browser shows a permanently frozen/garbled frame after the first packet loss. It also breaks NACK/loss handling that interceptors drive off the RTCP read loop.

**Why it happens:**
pion is **transport only — it does not encode**. Keyframe generation is the *application's* job. The RTCP feedback (`rtcp.PictureLossIndication`, `rtcp.FullIntraRequest`) arrives on `rtpSender.Read(buf)`, which must be drained in a goroutine; if you never call it, feedback is invisible.

**How to avoid:**
(1) Register the codec with PLI/FIR feedback: `RTCPFeedback: [{Type:"nack",Parameter:"pli"}, {Type:"ccm",Parameter:"fir"}]`. (2) Spawn one goroutine per sender doing `rtpSender.Read` → `rtcp.Unmarshal` → on PLI/FIR call the encoder's `ForceKeyFrame()`. (3) Because CDP `Page.startScreencast` is an *image* stream (each JPEG/PNG still is effectively a keyframe), the transcoder must expose a "next frame = keyframe" hook so a PLI can be honored on the very next CDP frame. (4) Send an initial keyframe promptly on connect (an image-source transcoder gets this for free from the first still).

**Warning signs:**
Video freezes a few seconds in, especially after tab switch / GC pause; `webrtc-internals` shows `pliCount`/`firCount` climbing with no `keyFramesEncoded` response.

**Phase to address:** Phase 11

---

### Pitfall 3: The transcode-cost trap — a CPU regression sold as a "bandwidth win"

**What goes wrong:**
CDP already hands GlassGate compressed JPEG stills. WebRTC needs VP8/VP9/H264. That means **decode JPEG → raw YUV → re-encode VP8/H264 per frame, per session**. At 1366×768 × (target) 30fps × N sessions this can dwarf the bandwidth saved: a real-time VP8 encode of a full-HD-ish frame is single-digit-to-tens of ms of CPU *per frame*, so a handful of sessions can saturate cores that the JPEG-passthrough path never touched. You "win" 40% bandwidth and "lose" 5× CPU and session density.

**Why it happens:**
The v1.0 path does *zero* server-side pixel work — CDP emits JPEG, the server base64s bytes and forwards them. Any codec that isn't "forward the bytes Chromium already produced" introduces a full transcode the old path never paid for. Bandwidth is visible in demos; CPU/density regressions only show under concurrency.

**How to avoid:**
**Measure first, commit second (this is the milestone's core discipline).** Before choosing VP8/H264, run Phase 8's fixed baseline workload and record CPU-ms/frame and max concurrent sessions for: (a) JPEG passthrough (baseline), (b) WebP transcode, (c) VP8 transcode. Only adopt a codec whose *end-to-end* cost (CPU + bandwidth + latency) beats baseline on the target hardware. Prefer letting the encoder run at the CDP-throttled FPS, not native 60. Consider whether CDP can emit a format WebRTC can forward with less work. Treat "WebRTC primary, WS fallback" as also a *cost* fallback: shed to WS/JPEG under CPU pressure.

**Warning signs:**
`GOMAXPROCS` cores pinned with only a few sessions; per-frame encode time > frame interval (encoder falling behind → growing latency); a benchmark that reports bytes-on-wire but not CPU-ms/frame.

**Phase to address:** Phase 8 (measurement gate) → Phase 10 / Phase 11 (only adopt if it passes)

---

### Pitfall 4: cgo codec deps break the single static binary / cross-compile / clean deploy

**What goes wrong:**
Real VP8/H264/WebP encoders are C: `libvpx`, `openh264`, `libwebp`. Binding them requires cgo, which (a) kills `CGO_ENABLED=0` static builds, (b) makes cross-compile need a C toolchain per target, (c) adds runtime `.so` deps or fragile static linking, and (d) drags openh264's patent/licensing questions into the deploy story. GlassGate today is a clean pure-Go binary (`go.mod` shows only coder/websocket, go-rod, ulid, yaml — all pure Go).

**Why it happens:**
Go's stdlib `image/jpeg` and `golang.org/x/image/webp` cover JPEG and WebP *decode*, and JPEG *encode*; but there is no production-grade pure-Go VP8/H264 *encoder*. So "add WebRTC video" almost always pulls in cgo. `golang.org/x/image/webp` is decode-only — pure-Go WebP *encode* also generally means cgo (`libwebp`) or a slow pure-Go encoder.

**How to avoid:**
Decide the cgo tradeoff explicitly and early, not by accident mid-implementation. Options in increasing cost: (1) **WebP-over-binary-WS** stays effectively pure-Go for *decode* but WebP *encode* still needs a lib — verify the chosen encoder's cgo status before committing. (2) If WebRTC/VP8 is adopted, isolate cgo behind a build tag so a `CGO_ENABLED=0` JPEG/WebP-WS build remains shippable, and document the C-toolchain requirement + licensing for the WebRTC build. (3) Keep the WS/JPEG path fully pure-Go so the fallback binary needs no cgo at all. Never let a codec dep silently flip the whole project to cgo.

**Warning signs:**
`go build` suddenly needs `gcc`/`pkg-config`; CI cross-compile jobs break; binary grows/gains dynamic `.so` deps (`ldd ssbp` shows libvpx); "works on my box, not in the scratch container".

**Phase to address:** Phase 10 / Phase 11 (record the decision in the roadmap; gate on Phase 8 numbers from Pitfall 3)

---

### Pitfall 5: Interleaving binary frames with JSON control on ONE single-writer WS — ordering & type confusion

**What goes wrong:**
Option B sends frames as `MessageBinary` while control/status stays JSON `MessageText` — on the *same* connection that today is text-only. Naive implementations either (a) add a second writer for binary (destroys the single-writer invariant → data races / interleaved partial writes in coder/websocket), or (b) get client-side demux wrong so a binary frame is parsed as JSON (or vice-versa), or (c) reorder frames vs. the control messages that describe them (e.g. a `resize`/format-change control must be applied before the first frame at the new geometry).

**Why it happens:**
The v1.0 write pump (`internal/server/websocket.go` `writePump`) is *the* single writer and currently sends everything as `websocket.MessageText`. Adding a binary frame type tempts a parallel write path. Also, WebSocket guarantees per-connection message ordering *only for a single writer* — split writers void that.

**How to avoid:**
Keep the **single-writer discipline** absolute: `writePump` stays the only caller of `c.Write`; add binary by having it select the frame's opcode (`MessageBinary` for Option-B frames, `MessageText` for control) — not by adding a writer. On the client (`web/client.js`, already `binaryType="arraybuffer"`), branch on `event.data instanceof ArrayBuffer` vs string. Carry frame metadata (seq/format/w/h) either in a fixed binary header prefix on the binary frame itself, or ensure the ordering contract (control-before-frame) is preserved by the single writer's FIFO. Keep the latest-wins frame mailbox + separate control mailbox exactly as today so control never starves and frames drop-stale without blocking.

**Warning signs:**
Client JSON.parse throwing on binary data; frames rendered at the wrong dimensions after a resize; races reported by `go test -race` around the conn; occasional corrupted frame (two writers interleaving fragments).

**Phase to address:** Phase 9

---

### Pitfall 6: Regressing the coder/websocket read-limit fix (commit 17dbe0c) on larger binary frames

**What goes wrong:**
Binary frames (WebP/less-base64-overhead) may still be large; the *client* reading server frames, and the *server* reading client control, both have read limits. GlassGate already hit this: coder/websocket defaults to a **32 KiB** read limit and `Read` fails once a message exceeds it, desyncing the connection. Commit `17dbe0c` fixed it server-side with `c.SetReadLimit(1 << 20)` (1 MiB). A transport rework that recreates the conn, changes the wire format, or raises frame size without carrying that setting silently reintroduces the bug — or under-sizes it for bigger frames.

**Why it happens:**
`SetReadLimit` is per-`*websocket.Conn` and easy to forget when refactoring accept/handshake code; the JS `WebSocket` client has no equivalent explicit limit but the *server's* read of client messages and any Go client's read of frames do. Binary framing changes the size profile, so the old 1 MiB headroom must be re-validated.

**How to avoid:**
Preserve `c.SetReadLimit(1 << 20)` (or larger, sized to the max binary frame) in the reworked accept path and add an assertion/test that sends a > 32 KiB frame end-to-end and confirms it arrives intact. Document the limit next to the wire-format spec. Reference: `internal/server/websocket.go` sets `c.SetReadLimit(1 << 20)` with the comment explaining the 32 KiB default; do not delete it.

**Warning signs:**
First large frame drops the connection; `Read` returns a "read limited at N bytes" error; regression only on high-quality/large pages.

**Phase to address:** Phase 9 (with a Phase 12 regression test guarding it)

---

### Pitfall 7: Measuring the wrong thing / no fixed repeatable baseline

**What goes wrong:**
The milestone is literally "Streaming Performance", yet teams measure vanity metrics (bytes/frame in isolation, or FPS on a static page) with no fixed workload, then declare wins that don't reproduce. Without a pinned baseline you cannot prove Option B / WebRTC beat JPEG-over-JSON.

**Why it happens:**
Perf work is seductive; a repeatable harness is boring. Localhost + a hand-driven browser gives noisy, non-comparable numbers. The v1.0 path never needed instrumentation, so none exists.

**How to avoid:**
Build the measurement harness **first** (Phase 8) and make it the gate for every later claim: (1) a *fixed, scripted* workload (a canned navigation + scroll/animation sequence on a pinned page, same viewport, same duration) so runs are comparable; (2) instrument the real end-to-end metrics — encode CPU-ms/frame, frames delivered vs. produced (drop rate), glass-to-glass latency, bytes/sec, concurrent-session ceiling; (3) capture per-path (JPEG-JSON baseline vs Option B vs WebRTC) on the *same* hardware; (4) log with the existing `internal/log` structured events so numbers are grep-able. No codec/transport is adopted without a before/after on this harness.

**Warning signs:**
Perf PRs citing "feels faster"; metrics that change run-to-run by >10% with no code change; a "win" measured on a static page that never repaints.

**Phase to address:** Phase 8 (prerequisite for 9, 10, 11)

---

### Pitfall 8: Conflating localhost with real-network behavior; GC/warm-up noise

**What goes wrong:**
On localhost, ICE/NAT is trivial, RTT ~0, loss ~0, bandwidth effectively infinite — so WebRTC's congestion control, NACK/PLI recovery, and jitter buffer never engage, and Option B's binary savings look negligible (localhost isn't bandwidth-bound). Teams then either over-claim WebRTC wins (that only matter on real networks) or dismiss binary transport (whose win only shows over real links). Separately, Go GC pauses and JIT/warm-up (first-frame allocation, encoder init) skew early samples.

**Why it happens:**
Dev + POC run on one box (the workstation is a single Ryzen/RTX host). "localhost" makes transport differences and loss-recovery invisible.

**How to avoid:**
State explicitly in results which metrics are localhost-valid (CPU-ms/frame, encode cost, drop rate under CPU pressure, glass-to-glass latency on the box) vs. network-dependent (bandwidth savings, PLI/NACK recovery, congestion behavior) — the latter need an emulated link (`tc netem` added delay/loss/rate) to be meaningful. Discard warm-up samples (skip first N seconds), run long enough to include several GC cycles, and report percentiles not just means. **ICE/NAT is mostly moot here**: both peers are same-host, so a host-candidate-only / no-STUN/TURN config is correct and expected — do not spend effort on TURN, but DO test the emulated-network case before claiming a bandwidth win.

**Warning signs:**
WebRTC and WS look identical on latency (because localhost); bandwidth "win" measured only on loopback; bimodal latency caused by GC pauses counted as signal.

**Phase to address:** Phase 8 (harness must support `tc netem` link emulation and warm-up trimming)

---

### Pitfall 9: PeerConnection / encoder-goroutine / RTCP-reader leaks (v1.0 is leak-free — stay so)

**What goes wrong:**
Each WebRTC session spins up a `PeerConnection`, an encoder, an RTCP-read goroutine, and interceptor goroutines. If teardown doesn't `pc.Close()` and cancel the RTCP reader + encoder on session end/disconnect, every session leaks goroutines, FDs (UDP sockets), and encoder memory — fatal for a multi-session gateway. v1.0 is deliberately leak-free (screencast `stop` is idempotent `sync.Once` + `cancel()`, bound to `sess.Context()`, invoked by `Manager.Close` before the browser dies).

**Why it happens:**
pion's `PeerConnection` owns background goroutines (ICE, DTLS, SRTP, interceptors) that only stop on `Close()`. The app-owned RTCP-reader and encoder goroutines are *not* auto-stopped — they block on `rtpSender.Read`/frame channels forever unless cancelled. WebRTC's async teardown is easy to fire-and-forget.

**How to avoid:**
Mirror the existing pattern exactly: store a `sync.Once`-wrapped stop that (1) cancels the frame-feed + RTCP-reader contexts, (2) calls `pc.Close()`, (3) releases the encoder — and register it on the session so `Manager.Close`/the disconnect-grace sweeper invokes it, bound to `sess.Context()` (not `context.Background()`), just like `stream.Start`'s stop. `rtpSender.Read` returns `io.EOF` on `pc.Close()` — use that to exit the reader. Add a goroutine-count assertion to the Phase 8/12 harness: N connect/disconnect cycles must return to baseline goroutine + FD count.

**Warning signs:**
Goroutine count climbs monotonically across sessions (`runtime.NumGoroutine`, pprof); UDP sockets accumulate (`lsof`); memory grows per session and never returns; `leakless`/leak detectors firing in tests.

**Phase to address:** Phase 11 (implement teardown) + Phase 12 (leak regression test)

---

### Pitfall 10: Assuming v1.0 invariants survive the transport rework instead of re-verifying

**What goes wrong:**
Phase 9/11 touch the single-writer WS pump and the frame loop — the exact seams the v1.0 security/lifecycle invariants ride on. It is tempting to assume they still hold. They must be **re-verified**, not assumed:
- **Single-writer WS** — a second writer for binary/WebRTC signaling would void ordering + race safety.
- **No target HTML in client DOM (UI-01)** — a new frame/format path must still render only images to canvas via `drawImage`, never inject markup (`web/client.js` uses `textContent`; frames are decoded as images). A WebRTC path renders into a `<video>`/canvas — verify still no remote HTML reaches the DOM.
- **Download quarantine** — unchanged by transport, but the rework must not open a new data channel that bypasses the server-side download interception.
- **SSRF guard** — navigation still routes through the v1.0 guard; a WebRTC data channel MUST NOT become a new unguarded navigation/fetch vector.

**Why it happens:**
Invariants are enforced by code structure (single writer, image-only render) that the rework edits. "It still compiles and streams" hides a broken invariant.

**How to avoid:**
Treat the four invariants as explicit acceptance criteria of the rework phases, each with a test: (1) `go test -race` + a single-writer assertion (only `writePump` calls `c.Write`); (2) a DOM assertion that no remote HTML is ever inserted (grep for `innerHTML`; the WebRTC render sink is a `<video>`/canvas only); (3) a download-still-quarantined E2E; (4) an SSRF-still-blocked E2E, plus a check that no WebRTC data channel exposes navigation/fetch. Run these AFTER the rework, in Phase 12.

**Warning signs:**
Any new `c.Write` caller; any `innerHTML`/HTML sink in the render path; a data channel added "for convenience"; security tests only run against v1.0 code, not the reworked path.

**Phase to address:** Phase 12 (re-verification gate; criteria defined alongside Phases 9 & 11)

---

## Technical Debt Patterns

| Shortcut | Immediate Benefit | Long-term Cost | When Acceptable |
| -------- | ----------------- | -------------- | --------------- |
| Feed CDP frames into `WriteSample` before `Connected` | "It compiles, no error" | Silent black screen; wasted debugging (Pitfall 1) | Never — gate on connection state |
| Skip the RTCP read loop | Less code | Frozen video on any loss; no keyframe-on-demand (Pitfall 2) | Never |
| Adopt VP8/H264 before measuring | Sounds impressive | CPU regression + density collapse (Pitfall 3) | Never — Phase 8 gates it |
| Let cgo codec flip the whole build | Easy encoder | Loses static binary + cross-compile + clean deploy (Pitfall 4) | Only behind a build tag with a pure-Go fallback build |
| Second writer for binary/WebRTC signaling | Simpler mental model | Voids single-writer race/ordering safety (Pitfall 5, 10) | Never |
| Hardcode/omit read limit in reworked accept | Less config | Regresses 17dbe0c large-frame bug (Pitfall 6) | Never |
| "Feels faster" instead of harness numbers | Fast to claim | Unreproducible, wrong-metric wins (Pitfall 7) | Never for adoption decisions |
| Measure only on localhost | No netem setup | Over/under-claims transport wins (Pitfall 8) | OK for CPU/latency metrics IF labeled; never for bandwidth claims |

## Integration Gotchas

| Integration | Common Mistake | Correct Approach |
| ----------- | -------------- | ---------------- |
| pion `TrackLocalStaticSample.WriteSample` | Assuming it errors when not negotiated | Returns `nil` if `packetizer==nil` (pre-Bind) — gate on `Connected` (Pitfall 1) |
| pion `RTPSender` | Never draining `rtpSender.Read` | Drain in a goroutine; unmarshal RTCP; honor PLI/FIR with a forced keyframe (Pitfall 2) |
| pion `MediaEngine` | Not advertising PLI/FIR feedback | Register `RTCPFeedback{nack/pli, ccm/fir}` on the video codec (Pitfall 2) |
| pion `PeerConnection` | Fire-and-forget teardown | `pc.Close()` + cancel RTCP/encoder goroutines via session-bound `sync.Once` stop (Pitfall 9) |
| pion ICE on same host | Configuring STUN/TURN | Host-candidate-only; no STUN/TURN needed on localhost (Pitfall 8) |
| coder/websocket `Conn` | Forgetting `SetReadLimit` after rework | Carry `SetReadLimit(1<<20)`+ from 17dbe0c; size to max binary frame (Pitfall 6) |
| coder/websocket single-writer | Adding a parallel writer for binary | One writer (`writePump`); select opcode per message (Pitfall 5) |
| CDP screencast → codec | Re-encoding native 60fps | Encode at CDP-throttled FPS; treat each CDP still as a keyframe source (Pitfall 2, 3) |

## Performance Traps

| Trap | Symptoms | Prevention | When It Breaks |
| ---- | -------- | ---------- | -------------- |
| Per-frame JPEG-decode + VP8/H264-encode | Cores pinned; encode > frame interval | Measure CPU-ms/frame first (Phase 8); shed to WS under load | A handful of concurrent sessions |
| Encoder at native FPS not CDP-capped | Wasted CPU on frames never shown | Cap encode at `Streaming.MaxFPS` (same throttle as screencast) | Any animated page |
| Blocking the CDP event loop on encode/write | Frame stalls; ack loop starves | Keep latest-wins mailbox; encode off the CDP callback goroutine | Under socket/CPU backpressure |
| Base64-in-JSON on the WS (v1.0 baseline) | ~33% overhead + JSON marshal per frame | Option B binary frames (Phase 9) | Always vs binary, but only bandwidth-bound on real links |
| Goroutine/FD leak per WebRTC session | NumGoroutine + UDP sockets climb | Session-bound `sync.Once` teardown (Pitfall 9) | Long-running multi-session servers |

## Security Mistakes

| Mistake | Risk | Prevention |
| ------- | ---- | ---------- |
| WebRTC data channel as a side navigation/fetch path | Bypasses v1.0 SSRF guard | Route all navigation through existing guard; no unguarded channel (Pitfall 10) |
| New render path injecting remote HTML | Breaks UI-01 (no target HTML in DOM) | Render frames to `<video>`/canvas only; keep `textContent`, no `innerHTML` (Pitfall 10) |
| Data channel bypassing download quarantine | Exfil/download of blocked content | Downloads stay server-side quarantined; channel carries no file bytes (Pitfall 10) |
| Second WS writer racing frames/control | Interleaved/corrupt frames, undefined ordering | Absolute single-writer discipline (Pitfall 5) |
| Trusting client-declared frame type | Type confusion / parse on wrong opcode | Branch on WS opcode (binary vs text), not on payload guessing (Pitfall 5) |

## UX Pitfalls

| Pitfall | User Impact | Better Approach |
| ------- | ----------- | --------------- |
| Frozen video after loss (no PLI handling) | Screen stuck; looks crashed | RTCP-driven keyframe on PLI/FIR (Pitfall 2) |
| Hard-switch WS→WebRTC mid-session with a gap | Visible black flash on negotiation | Keep WS feeding until WebRTC `Connected`, then switch (Pitfall 1) |
| Wrong geometry after resize (frame/control reorder) | Stretched/clipped view | Single-writer FIFO: control-before-frame ordering (Pitfall 5) |
| No fallback when WebRTC fails to negotiate | Blank screen on restrictive clients | WS/JPEG always-available fallback is mandatory, not optional |

## "Looks Done But Isn't" Checklist

- [ ] **WebRTC path:** Often missing PLI/FIR keyframe handling — verify `pliCount` in webrtc-internals is answered by `keyFramesEncoded`
- [ ] **WebRTC teardown:** Often missing goroutine/FD cleanup — verify NumGoroutine + UDP socket count return to baseline after N connect/disconnect cycles
- [ ] **WebRTC negotiation:** Often missing pre-`Connected` gating — verify no `WriteSample` before Connected (no black screen)
- [ ] **Binary WS:** Often missing large-frame test — verify a >32 KiB binary frame survives end-to-end (17dbe0c not regressed)
- [ ] **Binary WS:** Often missing single-writer proof — verify only `writePump` calls `c.Write` and `go test -race` is clean
- [ ] **Codec adoption:** Often missing the CPU column — verify before/after CPU-ms/frame + concurrent-session ceiling, not just bytes/sec
- [ ] **Perf harness:** Often missing repeatability — verify a fixed scripted workload yields <10% run-to-run variance after warm-up trim
- [ ] **Bandwidth claim:** Often missing real-link test — verify under `tc netem` delay/loss, not just localhost
- [ ] **Invariants:** Often assumed — verify SSRF, download quarantine, no-remote-HTML, single-writer AFTER the rework (Phase 12)
- [ ] **cgo:** Often silent — verify a `CGO_ENABLED=0` fallback build still links and streams over WS/JPEG

## Recovery Strategies

| Pitfall | Recovery Cost | Recovery Steps |
| ------- | ------------- | -------------- |
| Transcode CPU regression shipped | HIGH | Fall back to WS/JPEG path (coexisting by design); re-run Phase 8 harness; only re-enable codec if it passes |
| cgo flipped the whole build | MEDIUM | Move codec behind build tag; restore pure-Go `CGO_ENABLED=0` fallback binary; fix CI cross-compile |
| WebRTC goroutine/FD leak in prod | MEDIUM | Add session-bound `sync.Once` teardown + `pc.Close()`; add leak regression test; roll restart to reclaim |
| Read-limit regression (17dbe0c) | LOW | Restore `SetReadLimit`; add >32 KiB frame test |
| Frozen video (no PLI) | LOW | Add RTCP reader + forced-keyframe hook |
| Broke a v1.0 invariant | HIGH | Revert rework of the affected seam; re-add single-writer/DOM/SSRF/download tests before re-attempting |

## Pitfall-to-Phase Mapping

| Pitfall | Prevention Phase | Verification |
| ------- | ---------------- | ------------ |
| 1 WriteSample-before-negotiation silent drop | Phase 11 | Gate on `OnConnectionStateChange==Connected`; no black screen; `packetsSent>0` |
| 2 No RTCP drain / no keyframe-on-demand | Phase 11 | RTCP reader goroutine; PLI answered by keyframe (webrtc-internals) |
| 3 Transcode-cost trap | Phase 8 (gate) → 10/11 | Before/after CPU-ms/frame + session ceiling; adopt only if net win |
| 4 cgo build complexity | Phase 10/11 | `CGO_ENABLED=0` fallback build still links + streams; build tag isolates cgo |
| 5 Binary/JSON interleave & ordering | Phase 9 | Single `c.Write` caller; `-race` clean; correct geometry after resize |
| 6 Read-limit regression (17dbe0c) | Phase 9 (test in 12) | >32 KiB frame E2E survives |
| 7 Wrong-metric / no baseline | Phase 8 | Fixed workload; per-path metrics; <10% variance |
| 8 localhost vs real network; GC/warm-up | Phase 8 | Metrics labeled localhost-valid vs netem; warm-up trimmed; percentiles |
| 9 PeerConnection/encoder/RTCP leaks | Phase 11 (test in 12) | Goroutine+FD return to baseline over N cycles |
| 10 Invariant preservation | Phase 12 | SSRF, download quarantine, no-remote-HTML, single-writer re-verified post-rework |

## Sources

- pion/webrtc `track_local_static.go` (master, ≈ v4) — `WriteSample` returns `nil` when `packetizer==nil` (pre-Bind); packetizer built in `Bind`; `WriteRTP`→`writeStream.WriteRTP`. https://raw.githubusercontent.com/pion/webrtc/master/track_local_static.go
- pion/webrtc RTCP feedback / PLI-FIR handling — `RTPSender.Read` drains RTCP; `MediaEngine` must register `RTCPFeedback{nack/pli, ccm/fir}`; app calls encoder `ForceKeyFrame()` (pion is transport-only, no encoder). Verified via pion examples + community docs (github.com/pion/webrtc examples, go.dev pion docs).
- coder/websocket v1.8.15 — default 32 KiB read limit; `SetReadLimit`. Confirmed in-repo: `internal/server/websocket.go` `c.SetReadLimit(1 << 20)` with explanatory comment; fix commit `17dbe0c`.
- GlassGate source (in-repo, respected integration points): `internal/server/websocket.go` (single-writer `writePump`, wire format, read limit), `internal/stream/screencast.go` (CDP ack-first frame loop, latest-wins mailbox, `sync.Once` idempotent stop bound to `sess.Context()`), `web/client.js` (canvas draw, `binaryType="arraybuffer"`, `textContent`-only / UI-01), `go.mod` (pure-Go dep set, go 1.26).
- Go stdlib `image/jpeg` (encode/decode) and `golang.org/x/image/webp` (decode-only) — basis for the pure-Go vs cgo codec analysis (Pitfall 4).

---
*Pitfalls research for: streaming performance + binary WS + codec + WebRTC on a Go remote-browser gateway*
*Researched: 2026-07-05*
