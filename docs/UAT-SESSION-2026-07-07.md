# UAT session — 2026-07-07 — continuity notes

**Read this first if resuming after a context clear.** This session was
ad-hoc UAT + bug-fixing outside the formal GSD phase workflow (project is
"between milestones" per `.planning/STATE.md`/`RESUME.md` — those describe
the v1.0/v2.0/v3.0 milestone history, not this session). Everything below is
real, verified work — not a plan.

## Session state right now

- Continuation session (2026-07-07, later same day) completed the
  investigation this file originally left "in-progress": built the
  deterministic local repro, drove it end-to-end, did NOT reproduce the
  reported bug, found and fixed a real separate observability bug instead
  (item #10, below the original numbered list). See "Investigated further"
  further down for the full account — nothing left mid-investigation now.
- All servers/test infra stopped, all temporary diagnostic instrumentation
  reverted (nothing throwaway shipped), `/tmp/navtest` fixture removed. Repo
  builds clean, full test suite green (`go build`/`go vet`/`go test
  ./... -race -p 1`, both build legs), confirmed immediately before writing
  this update.
- `git status --short` shows the real diff — nothing here is staged/committed,
  it's all working-tree changes from this session (the user drives commits).
- To resume UAT: `go build -o ssbp ./cmd/ssbp && ./ssbp --listen 127.0.0.1:8091
  --headless=true` — pure defaults except listen (port 8080 is occupied by an
  unrelated harness process on this host) and headless (this is a shared
  desktop; headed pops real windows — see `docs/best-practices.md` for why).

## Fixed and verified this session (all real, all tested)

1. **QA ledger schema drift** (3 `VERIFICATION.md` files) — pre-existing
   `finding`/`gate_result` records in a legacy shape, unrelated to this UAT
   work. Fixed, `anvil-cc ledger validate` clean.
2. **Navigate-hang watchdog** (`internal/server/websocket.go`,
   `internal/browser/navigation.go`'s `NavTimeout` export,
   `internal/server/http.go`'s `navigateOverrunGrace` field) — an outer,
   observational-only watchdog for a hang that couldn't be deterministically
   reproduced (3 controlled attempts all recovered at the internal 30s
   bound) but was real once (7+ min freeze, zero log signal). Tests:
   `internal/server/websocket_watchdog_test.go`, race-clean, verified.
3. **Session-debug panel** (`web/debug.html`, `internal/server/routes.go`
   `handleDebugPersistence`/`handleDebugPanel`, `internal/session/manager.go`
   `PersistedState`) — `--debug` flag, off by default, random-token-gated URL
   (`internal/server/http.go`'s `debugToken`, logged once at startup).
   End-to-end verified with a real cookie/localStorage round trip.
4. **Transport benchmarks re-run live** — ws-binary confirmed better than
   base64 on wire bytes + server CPU. Found + fixed a stale perf-harness bug
   (`perf/runner.go`'s `baselineConfig` silently inherited WebRTC-on-by-
   default, breaking its own negotiation assertion) — `cfg.WebRTC.Enabled =
   false` added with explanation.
5. **Client decode: base64+Image instead of createImageBitmap**
   (`web/client.js`, `handleBinaryFrame` + new `bytesToBase64` helper +
   simplified `handleCaps`) — root-caused via 4 rounds of live isolation
   testing (not asserted): `createImageBitmap`/`Image`+`blob:`-URL both pay
   Chromium's Blob-registry/URL-loader overhead (~2-3ms fixed, decode-
   independent — proven by feeding it an already-decoded image and still
   paying the cost); `data:` URIs skip it entirely. Validated under
   sustained load with concurrent input (226 events, 15s): 0.685ms/frame vs.
   the old 2.15ms baseline. Full writeup + the investigation trail:
   `docs/benches.md`.
6. **Mouse input silently swallowed whenever WebRTC is active** — SEVERE,
   found via real UAT ("navigation doesn't work"). `web/client.js`'s
   `showVideo()` set `canvas.style.display = "none"`, but EVERY mouse
   listener is bound to the canvas; a `display:none` element is removed from
   hit-testing entirely, so the video's `pointer-events:none` (meant to let
   clicks "pass through to the canvas underneath" per `style.css`'s own
   comment) had nothing to pass through to. Fixed: canvas now always stays
   `display:block`. This is why it never surfaced earlier in this session —
   almost all prior testing used `--webrtc=false`.
7. **README's "Using the client" section documented a URL bar/toolbar/
   Ctrl+L that never existed** in the shipped kiosk-mode UI. Corrected to
   describe reality (in-page navigation via clicking links; no client-side
   address bar).
8. **WebRTC bitrate default raised 2000→6000kbps**
   (`internal/config/config.go`) — live QP measurement (`qpSum`/
   `framesDecoded` via an injected `getStats` interceptor, NOT shipped code)
   proved 2000kbps quantizes ~39% harder during sustained scroll than idle
   (QP ~70→~98) — real, visible blockiness. 6000kbps keeps scroll-period QP
   (~21) below the OLD idle QP (~70). Real trade-off: ~3× bandwidth during
   motion. `internal/config/config_test.go`'s `TestWebRTCDefaults` updated to
   match.
9. **`docs/BACKLOG.md`** — KasmVNC research: a more principled fix than "just
   raise the bitrate" likely exists (VP8 `rc_end_usage` mode
   `VPX_CBR`→`VPX_CQ`/`VPX_VBR` — verified the constants are real in the
   actual libvpx header this build links against, NOT implemented/tested
   yet), plus 4 other prioritized ideas (adaptive encoding-mode switching,
   dirty-rect tile updates, multi-threaded encode, modern codecs).

All of the above: `go build`/`go vet`/`go test ./...` (whole repo) + both
build legs (cgo + `CGO_ENABLED=0`) green, checked repeatedly throughout, not
just once at the end.

## Investigated further (this continuation session) — NOT reproduced, one real bug found instead

**"Navigation stuck after the first click" / "scroll also wasn't worked"** — the
bug above was reported by the user AFTER fix #6 (canvas stays visible, status
stays `ready`, transport stays `webrtc`). This continuation session built the
deterministic local repro the prior session left in-progress and drove it to a
conclusion: **the hypothesized failure mode was NOT reproduced**, but the
investigation found and fixed a real, separate observability bug in the
WebRTC pipeline (see item #10 below).

**Repro setup:** a two-page local fixture (`index.html` with a fixed-position
300×80 link, `page2.html` with a scroll marker at `y=1000`) served over
plain HTTP, `ssbp --start-url` pointed at it with `--allow-private-targets`,
driven by a headless automation browser sending real, coordinate-precise
`page.mouse` down/up/wheel events at the SAME fixed coordinates every run (no
BBC-style dynamic-layout coordinate drift). Ground truth was read directly
from the session's live CDP page (`page.Eval` returning `url`/`scrollY`/
`readyState`/`bodyScrollHeight`) instead of inferring from client screenshots
— this is strictly stronger evidence than pixel comparison, since it proves
or disproves "did the input actually change page state" independent of
whether any frame ever got rendered back to a client.

**What this proved, end to end, over WebRTC, across repeated click→navigate→
scroll cycles:**
1. **Input dispatch is not the problem.** Click navigated (`url` changed
   `index.html`→`page2.html`, confirmed via `page.Eval`, not inference) and
   the FOLLOWING wheel-scroll moved the page (`scrollY` 0→640, matching the
   dispatched delta) every single time. `sess.Input`/`input.Dispatch` genuinely
   works after a real top-level navigation.
2. **The CDP screencast keeps producing after navigation.** Instrumented
   `internal/stream/screencast.go`'s `EachEvent` callback (temporarily, not
   committed): every `Page.screencastFrame` from Chromium was received and
   acked (`framesProduced` in `/debug/metrics` climbed 1→2→4 across a
   click+scroll cycle, matching real repaints) — Chromium does not stall
   after frame 1 post-navigation.
3. **The WebRTC encode/RTP path keeps working post-navigation too.**
   Instrumented `internal/webrtc/webrtc.go`'s `emit()` (temporarily): fresh
   post-navigation and post-scroll frames were dispatched to the real
   `*webrtc.Sink` (not silently stuck on the WS sink), decoded, VP8-encoded,
   and `WriteSample`'d to the pion track with zero errors, producing
   correctly varying byte sizes that tracked the new content.

None of the three layers a "video freezes/input breaks after navigation"
theory would implicate (input dispatch, CDP screencast production, WebRTC
encode+transport) actually failed in this repro. The client-side video
element in the automation browser never reached a playable state
(`readyState` stuck at 0) despite the server reporting `webrtc_connected` and
writing real samples — almost certainly a limitation of driving WebRTC
between two *nested* headless Chromium instances in a sandboxed test
environment (ICE/media between two headless browsers in one sandbox is
known-fragile), not a GlassGate defect; a real end-user browser was not
available to rule this in/out definitively.

**Working theory for whoever hits this again against a real site:** the
original report's own admission that "reproduction is unreliable against the
live BBC.com site — coordinate-based clicks depend on real-time layout/ad
content that shifts between runs" is now the leading explanation. A page with
sticky headers, nested/JS-driven scroll containers, or lazy-shifting ad
layout can make a click land somewhere other than intended, or make wheel
events target a captured child scroll container instead of the document —
neither is a GlassGate bug, both look identical to "scroll does nothing" from
outside. If this recurs: use the same `page.Eval` ground-truth technique
directly against the real site (confirms whether the REMOTE page's own
`document.scrollingElement.scrollTop`/`activeElement` moved, independent of
what the client renders) before suspecting the transport/input pipeline again.

## Fixed and verified this session, continued (real bug found while chasing #9 above)

10. **Silent WebRTC disconnect gate** (`internal/webrtc/webrtc.go`,
    `internal/server/webrtc_signal.go`) — found while instrumenting the
    pipeline above. `Conn.emit()` gates every encode+`WriteSample` on
    `c.connected`, and `PeerConnectionStateDisconnected` clears that flag —
    correct, but with **zero log line and zero metric**. If a session's
    PeerConnection ever sits in `Disconnected` (a real, already-observed
    occurrence — see "WebRTC reconnect flapping" below), the server silently
    stops sending video: Chromium keeps repainting, the CDP screencast keeps
    producing/acking frames, `PushFrame` keeps accepting them, but nothing
    gets encoded or written to the track, with no trace anywhere in the logs.
    A real "video looks frozen" report against this state would have been
    undiagnosable from server logs alone. Fixed: `Disconnected` now logs at
    WARN (`"webrtc: peer connection disconnected; video paused until
    reconnect or teardown"`); the Conn's logger is now session-scoped
    (`webrtc_signal.go` attaches `session_id` via `.With(...)`), so this and
    every pre-existing warn in the package (`write sample failed`, `vp8
    encode failed`, `jpeg decode failed`, `encoder (re)create failed`) is now
    attributable to a session. Verified: `go build`/`go vet`/`go test
    ./internal/webrtc/... ./internal/server/... -race` and the full suite
    (both build legs) all green.

## Known, accepted, not-a-bug findings from this session

- **Screencast tearing artifact** (sticky-nav compositor seam during fast
  scroll) — root-caused as a Chromium CDP screencast limitation, not
  fixable in GlassGate's code. Matches the project's own accepted
  "non-production screencast" limitation (SPEC §21).
- **WebRTC reconnect flapping** (~12s episode, self-resolved) — observed
  once, plausibly CPU-scheduling contention on this shared, busy dev
  machine (confirmed genuinely busy: `load average: 3.42`, multiple
  unrelated heavy processes). Not reproduced as a persistent issue; flagged
  as environmental, not conclusively ruled a GlassGate bug. **Now that item
  #10 above is fixed, a recurrence will log a clear `webrtc: peer connection
  disconnected` line** instead of leaving zero trace, so a future episode is
  finally diagnosable (was the video actually frozen server-side during the
  "flapping" window? previously unanswerable from logs).

## Remaining known metrics gap (documented, not fixed — separate scope)

`/debug/metrics`'s `framesDelivered`/`deliveredFPS` (`internal/metrics`) is
wired ONLY to the WS write pump's `RecordSent` call
(`internal/server/websocket.go`); the WebRTC path
(`internal/webrtc.Sink.SendFrame` → `Conn.PushFrame` → `encodeLoop` →
`WriteSample`) never calls it. This means `/debug/metrics` under-reports
true delivered FPS while WebRTC is the active transport (looked like "almost
no delivery" during this session's testing even while WriteSample was
succeeding every ~1s). Not a functional bug — actual delivery is unaffected —
but misleading for exactly this kind of investigation. Wiring it properly
needs a `metrics.Recorder` reference threaded into `webrtc.Conn`/`Sink`,
which is a small but real scope decision (do webrtc "delivered" counts mean
per-RTP-sample, matching the WS definition of "one wire write"?) left for a
deliberate follow-up rather than a diagnostic-session drive-by fix.
