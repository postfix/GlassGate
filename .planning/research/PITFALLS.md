# Pitfalls Research

**Domain:** Server-side browser gateway (Go + Rod/CDP + Chromium + WebSocket pixel streaming)
**Researched:** 2026-07-05
**Confidence:** HIGH

Scope note: these are failure modes specific to *driving a real Chromium over CDP and
streaming its pixels to a thin client* — not generic web-app advice. Every pitfall below
maps to a concrete SPEC section and to a build-sequence step (SPEC §19), so the roadmap can
attach a prevention/verification gate to it. API surface (Rod `proto.*` names, CDP domains,
Go stdlib) was verified against current docs; see Sources.

The single most important, easily-missed insight: **for a browser gateway the network
requests originate inside Chromium, not inside the Go process.** That inverts two "obvious"
designs — SSRF cannot be enforced by a Go `net.Dialer`, and the CDP event stream, not your
Go HTTP handler, is where flow control lives. Several pitfalls below flow from that.

## Critical Pitfalls

### Pitfall 1: Orphaned Chromium processes and un-deleted profile directories

**What goes wrong:**
Sessions come and go, but `chromium` processes and `/tmp/ssbp/sessions/{id}/profile`
directories accumulate. After a few hours the host has dozens of zombie renderers pinning
RAM and hundreds of MB of profile/cache dirs. A server crash/`SIGKILL` leaves *every* live
session's browser orphaned with no owner to reap it. Deleting the profile dir while Chrome
still has it open corrupts the "graceful shutdown" and can leave lock files
(`SingletonLock`, `SingletonSocket`) that break the next launch that happens to reuse a path.

**Why it happens:**
Cleanup is treated as a `defer browser.Close()` afterthought and never exercised on the
crash/timeout/panic paths. Termination in SPEC §6.3 has *seven* ordered steps (stop
screencast → close page → kill process → delete profile → delete temp files → mark closed →
close WS); developers wire the happy path (`close_session`) and forget the idle/absolute/
grace/crash paths. `exec.CommandContext` cancellation sends `SIGKILL` to the parent only —
Chromium spawns a **process tree** (zygote, GPU, renderers, utility), and killing the parent
orphans the children, which re-parent to init and keep running. Order also matters: deleting
`--user-data-dir` *before* the process is fully dead races Chrome's own file writes.

**How to avoid:**
- Keep Rod's `Launcher.Leakless(true)` (the default): it spawns a `leakless` watchdog that
  force-kills the browser tree when the parent Go process dies, covering the crash path.
  (Caveat: the `leakless` binary is sometimes flagged by AV; document the trade-off, do not
  silently disable it.) [go-rod docs; HIGH]
- On graceful termination, kill the **process group**, not just the pid: launch with
  `Setpgid` and `syscall.Kill(-pgid, SIGTERM)` then escalate to `SIGKILL` after a short
  grace, so zygote/renderers die too. Rod issue #1544 documents the `CommandContext`
  orphaning trap. [go-rod #1544; HIGH]
- Enforce the SPEC §6.3 sequence as one idempotent `cleanup()` function guarded by
  `sync.Once`/`atomic.Bool`, called from *every* exit path (idle, absolute, grace, explicit
  close, crash detect, panic recover). Delete the profile dir **after** confirming the
  process exited (wait on `cmd.Wait()`/`Process.Wait`), never before.
- Implement orphan cleanup on startup (SPEC §19 step 9): on boot, walk
  `/tmp/ssbp/sessions/*`, and for each dir with no live in-memory session, `RemoveAll` it;
  optionally scan for stray chromium processes whose `--user-data-dir` points under the
  session root and kill them. Use a per-session marker (pidfile) to tell "mine" from
  "someone else's."
- Prefer `launcher.New()...Cleanup()` semantics but do not rely on it alone for the
  timeout/crash paths — it fires on launcher teardown, not on your business-logic timeouts.
  [go-rod #181/#286 history; MEDIUM]

**Warning signs:**
`pgrep -c chromium` climbs monotonically across sessions; `du -sh /tmp/ssbp/sessions` grows
and never shrinks; RSS creeps; "profile appears to be in use / SingletonLock" on launch;
new sessions get slower as the box swaps.

**Phase to address:** SPEC §19 Step 2 (launch/kill wiring) establishes the cleanup contract;
SPEC §19 Step 9 (Cleanup Reliability) hardens it with startup orphan sweep. Verify both.

---

### Pitfall 2: Screencast stalls or OOMs from mis-handled frame flow control

**What goes wrong:**
Two opposite failures share this root. (a) You start the screencast, forward the first
frame, and the stream **freezes after one frame** — the page never appears to update. (b) You
ack diligently but the client is slow, so JPEG frames pile up in a Go channel/slice until the
process OOMs or lags seconds behind reality.

**Why it happens:**
CDP screencast has an explicit backpressure protocol: after every `Page.screencastFrame`
event you **must** call `Page.screencastFrameAck{SessionID}`, or Chrome stops emitting frames
entirely — it will not send frame N+1 until frame N is acked. Forgetting the ack (or acking
with the wrong `sessionId`) produces symptom (a). [CDP docs + multiple SO/GH threads; HIGH]
Symptom (b) is the mirror: naïvely acking immediately and buffering every frame for the WS
turns Chrome's flow control off and moves the unbounded queue into your process. SPEC §9/§14.5
explicitly want "keep only latest, drop when slow," which most first cuts skip.

**How to avoid:**
- Ack every frame promptly (`proto.PageScreencastFrameAck{SessionID: e.SessionID}`), but
  decouple ack from delivery: keep a **1-slot "latest frame" mailbox** per session (a
  `chan []byte` of capacity 1 with non-blocking send that overwrites, or a mutex-guarded
  `latest []byte` + signal). New frame arrives → replace latest, drop the previous
  undelivered one. The WS writer pulls the latest when it's free. This gives "prefer
  responsiveness over perfect delivery" (SPEC §14.5) for free. [HIGH]
- Cap FPS at the source with `proto.PageStartScreencast{EveryNthFrame: n}` and/or a
  min-interval gate in the streamer, matching SPEC §9 (10–20 FPS) and config `max_fps`.
  Do not rely on the client to throttle. [go-rod screencast API; HIGH]
- **One goroutine per session owns the CDP event loop.** Rod's `page.EachEvent(...)` (run in
  its own goroutine) serially delivers `PageScreencastFrame`; do the ack + mailbox-swap
  inside that callback and never touch the CDP page's event registration from other
  goroutines. Rod is thread-safe for calls but the event-consume loop is a single logical
  owner — keep it that way to avoid interleaving. [go-rod EachEvent; HIGH]
- Stop the screencast (`proto.PageStopScreencast`) and unregister the handler as the *first*
  step of session teardown, so no frame arrives after the page is closed (that path panics or
  writes to a closed WS).

**Warning signs:**
Canvas shows exactly one frame then freezes (missing ack); memory grows under a throttled
client; frames arrive seconds stale; CPU pegged re-encoding frames nobody sees; goroutine
count per session > 1 touching the same page events.

**Phase to address:** SPEC §19 Step 4 (Screencast). Acceptance already says "server does not
crash if client is slow" — make drop-when-slow + ack a hard success criterion.

---

### Pitfall 3: WebSocket stream corruption / panic from concurrent writers

**What goes wrong:**
The connection intermittently dies, the client sees a truncated/garbled binary frame, or the
server panics with `concurrent write to websocket connection`. It's timing-dependent, so it
passes local testing and fails under real interaction (frames + status + URL + ping all
firing at once).

**Why it happens:**
gorilla/websocket (and coder/websocket) permit **exactly one concurrent writer**. This
gateway inherently has several write producers: the screencast streamer (binary JPEG frames,
high rate), control-message senders (status/url/title/download/error JSON), and the ping
keepalive. If any two call `WriteMessage`/`WriteJSON`/`NextWriter` on the same `*Conn` without
serialization, the frames interleave on the wire and corrupt the protocol; gorilla panics.
A classic subtle trigger is writing a pong directly from `SetPingHandler` (runs on the read
goroutine) while the streamer is mid-write. [gorilla docs + websocket.org + SO; HIGH]

**How to avoid:**
- Funnel **all** outbound messages through a single writer goroutine (the "write pump"): one
  buffered channel per session carries a tagged union of {binary frame, JSON control}, one
  goroutine drains it and is the only code that ever calls a write method. Frame drops
  (Pitfall 2) happen at enqueue time, not on the socket. [gorilla chat example pattern; HIGH]
- Alternatively a `sync.Mutex` around every write — acceptable for a POC but the write pump
  composes better with drop-latest and with per-message write deadlines.
- Set `SetWriteDeadline` before each write and `SetReadDeadline` on the read loop; run a
  ping ticker (through the write pump, never direct) with a matching `SetPongHandler` that
  extends the read deadline. Without deadlines a half-open TCP connection wedges the writer
  and leaks the session (feeds Pitfall 7). [gorilla docs; HIGH]
- Do the control-message writes for pong/close via the pump too; only `Close`/`WriteControl`
  are documented as concurrency-safe, and relying on that is a footgun. [gorilla godoc; HIGH]

**Warning signs:**
`panic: concurrent write to websocket connection` in logs; client canvas shows corrupt/half
images; connection drops under load but not when idle; `-race` flags writes to the conn.

**Phase to address:** SPEC §19 Step 1 (WebSocket upgrade / plumbing) should establish the
single-writer pump *before* Step 4 adds the high-rate frame producer. Retrofitting after
frames flow is where the panic gets introduced.

---

### Pitfall 4: Click coordinates land in the wrong place (canvas scaling, DPR, page scale, resize race)

**What goes wrong:**
Clicks miss their targets — off by a constant factor, off by a scroll/offset, or drifting
after the window is resized or the device-pixel-ratio differs. Buttons "don't work," links
open the wrong thing, text selection is offset. SPEC §7 acceptance ("click coordinates remain
correct after resize") fails.

**Why it happens:**
The client canvas is almost never 1:1 with the remote viewport. Four independent transforms
stack up: (1) the `<canvas>` is CSS-scaled (its displayed size ≠ its backing-store/frame
size); (2) the client display has a `devicePixelRatio` ≠ 1 (HiDPI) so CSS px ≠ physical px;
(3) the screencast frame carries `Page.ScreencastFrameMetadata` — `pageScaleFactor`,
`offsetTop`, `deviceWidth/Height`, `scrollOffsetX/Y` — and the frame image may be downscaled
to `maxWidth/maxHeight`; (4) a resize creates a **race**: in-flight frames were rendered at
the old viewport while the client already reports new dimensions, so coordinates computed
against the wrong basis are dispatched. SPEC §14.4 hand-waves "map 1:1" but the honest 1:1 only
holds if the client pre-scales *and* device scale factor is pinned to 1. [CDP screencast
metadata docs; HIGH]

**How to avoid:**
- Pin `device scale factor = 1` and `mobile emulation = disabled` for the POC (SPEC §9), via
  `proto.EmulationSetDeviceMetricsOverride`, to kill transform (2) and (3-DPR) at the server.
- Do the coordinate translation on the **client** before sending (SPEC §14.4): map canvas
  event coords → frame/viewport coords using `frameWidth / canvas.clientWidth` (and height),
  accounting for `canvas` CSS size vs backing size. Send viewport-space integers.
- Make resize a **barrier**, not a fire-and-forget: on `resize`, call
  `EmulationSetDeviceMetricsOverride` (or reconfigure screencast), tag subsequent frames with
  the new dimensions, and have the client discard input mapped against stale dimensions until
  the first post-resize frame arrives. Send a viewport-version/seq the client echoes so the
  server can drop input computed against an old viewport.
- If any residual scaling remains, apply `pageScaleFactor`/`offsetTop`/`scrollOffset` from the
  frame metadata rather than assuming zero — read it from `PageScreencastFrame.Metadata`.
- Verify with a fixed-position element at a known coordinate and a checkerboard test at
  several sizes; don't trust "looks about right."

**Warning signs:**
Clicks consistently off by ~1.25/1.5/2× (DPR 125/150/200%); vertical offset equal to a
toolbar height (`offsetTop`); correct before resize, wrong after; wrong only on HiDPI laptops.

**Phase to address:** SPEC §19 Step 5 (Mouse Input) for the base mapping; SPEC §19 Step 7
(Resize) for the resize race. Both acceptance criteria explicitly mention coordinate
correctness — treat the resize barrier as the verification.

---

### Pitfall 5: Keyboard input silently wrong for real typing (fields, Enter/Backspace, IME/non-US, shortcut leakage)

**What goes wrong:**
Typing "works" in a naïve demo but breaks on real use: characters don't appear in inputs,
Enter/Backspace do nothing, accented/Cyrillic/Ukrainian/Russian text is dropped or garbled,
and pressing Ctrl+L / Ctrl+W / Ctrl+T either does nothing useful or leaks to the *remote* page
(or worse, acts on the user's own local browser). SPEC §19 Step 6 acceptance covers exactly
these four cases.

**Why it happens:**
`Input.dispatchKeyEvent` needs a coherent set of fields — `type` (rawKeyDown/keyDown/keyUp/
char), `key`, `code`, `windowsVirtualKeyCode`, and `text` — and Chromium ignores or
mis-handles events with a mismatched/missing subset. Producing a printable character generally
needs the `text` field (and often a `char`-type event), which a `keyDown`/`keyUp`-only mapping
omits, so letters never insert even though "key events fire." Non-US layouts and IME
composition cannot be reconstructed from `keydown` codes at all — the browser expects composed
`text`, which is why CDP provides `Input.insertText` for "text not originating from a key
press" (emoji/IME/paste). The DOM `KeyboardEvent` the client captures does not carry a
`windowsVirtualKeyCode`, so a lookup table (or falling back to `insertText`) is required.
Finally, local browser shortcuts (Ctrl+L focus address bar, Ctrl+W close tab, F5 reload,
Cmd+Q) fire on the *client* browser unless the client `preventDefault()`s them and decides
locally vs remotely. [CDP Input domain docs; SPEC §12.6–12.8; HIGH]

**How to avoid:**
- Client sends a proper `key_down`/`key_up` with `key`, `code`, and modifier booleans (SPEC
  §12.6/12.7); server maps to `proto.InputDispatchKeyEvent` filling `Key`, `Code`,
  `WindowsVirtualKeyCode` (from a code→VK table), and `Text`/`UnmodifiedText` for printable
  keys, and dispatches the correct keyDown/(char)/keyUp sequence. [HIGH]
- For real text entry, non-US layouts, and IME, use the dedicated `insert_text` message (SPEC
  §12.8) → `proto.InputInsertText` / `Page.InsertText`; this is the reliable path and the spec
  calls it out for Cyrillic/UA/RU. Route IME-composed input and pasted text through it rather
  than synthesizing per-key events. [CDP insertText; go-rod InsertText; HIGH]
- Intercept local browser shortcuts on the client with `keydown` + `preventDefault()`:
  Ctrl+L/Cmd+L focuses the *local* URL bar (SPEC §19 Step 6 acceptance), Ctrl+W/Ctrl+T/Cmd+Q
  are swallowed or remapped, and only page-relevant keys are forwarded. Decide the local/remote
  split explicitly; do not forward everything blindly (leaks the user's shortcuts into the
  remote page) and do not swallow everything (breaks typing).
- Keep Enter/Tab/Backspace/arrows on the dispatchKeyEvent path with correct
  `windowsVirtualKeyCode` (13/9/8/37-40) — these are the ones most likely to "do nothing."

**Warning signs:**
Letters visible on screen echo but never enter fields; Enter submits nothing; accented/Cyrillic
input drops; Ctrl+L changes the *remote* page URL bar or nothing happens locally; works only
for ASCII on a US layout.

**Phase to address:** SPEC §19 Step 6 (Keyboard Input). Its acceptance already enumerates the
edge cases (Enter, Backspace, Ctrl+L split, non-English) — make `insertText` and shortcut
interception explicit sub-tasks, not "if time permits."

---

### Pitfall 6: SSRF that the Go dialer cannot stop — the *browser* makes the request

**What goes wrong:**
The gateway becomes an SSRF proxy: a user navigates to `http://169.254.169.254/…` (cloud
metadata), `http://127.0.0.1:<internal>`, `http://10.x`/`192.168.x`, or a public hostname that
DNS-rebinds to a private IP, and Chromium happily fetches it from inside the trusted network.
Sub-resources, redirects, `<img>`/`fetch()` in the page, and WebSocket/`file://` schemes all
carry the same risk. A developer who implemented "the textbook Go SSRF guard" (custom
`net.Dialer.Control`) is *still vulnerable* and doesn't realize it.

**Why it happens:**
The canonical Go SSRF defense — a `net.Dialer` with a `Control` callback that rejects private
IPs at dial time, defeating DNS-rebinding/TOCTOU — only protects requests the **Go process**
makes. In a browser gateway the fetch is performed by **Chromium's own network stack**, which
never touches your `http.Transport`. So SPEC §15's "block private IP ranges" cannot be
enforced by validating the URL string in the Go `navigate` handler alone: even if you resolve
and check the hostname before calling `page.Navigate`, Chromium re-resolves at connect time
(classic TOCTOU / DNS rebinding — a low-TTL record flips public→private between your check and
Chrome's connect), and your check never sees redirects or in-page sub-resource requests.
[Go SSRF/DialContext research; headless-Chromium SSRF research; HIGH]

**How to avoid (defense must live where the browser's requests can be seen):**
- **String/scheme pre-checks are necessary but not sufficient.** Do them (SPEC §12.1/§15:
  trim, reject control chars, allow only http/https, reject `file/ftp/data/javascript/chrome/
  chrome-extension/devtools/about≠blank`) — they stop the obvious cases and `file:///etc/passwd`.
- Enforce IP policy **inside the browser's request path**, not the Go client:
  - *Preferred for the POC:* CDP request interception via Rod `router.HijackRequests()` /
    `Fetch.enable` with a catch-all pattern; on each paused request resolve the host, reject
    RFC1918/loopback/link-local/metadata/ULA ranges (the exact CIDRs in SPEC §15), and
    `FailRequest`; this covers the top-level nav, redirects, *and* sub-resources. [go-rod
    HijackRequests; Fetch domain; HIGH]
  - *Or* route Chromium through a Go-controlled forward proxy (`--proxy-server=`) where the
    proxy's `net.Dialer.Control` does the dial-time IP check — now the "browser makes the
    request" problem is reduced to a Go request you *do* control. [MEDIUM]
  - *Or* at the OS level, run Chromium in a network namespace / with egress iptables rules
    denying private ranges (strongest, but beyond POC scope per SPEC §3/§4). [MEDIUM]
- Whichever mechanism, validate the **resolved IP at connect/redirect time**, not the
  hostname at submit time, to defeat DNS rebinding; block the metadata IP `169.254.169.254`
  and IPv6 equivalents (`::1`, `fe80::/10`, `fc00::/7`) explicitly (SPEC §15 list).
- Gate the whole thing behind `--allow-private-targets` (default off) exactly as SPEC §15/§17
  specify, and log `download_blocked`-style events for blocked navigations.

**Warning signs:**
"SSRF guard" is a `net/http` client the browser never uses; blocking is a `strings.Contains`
on the submitted URL only; a hostname on an attacker's low-TTL DNS reaches `127.0.0.1`;
`169.254.169.254` returns metadata; a public page's `<img src=http://10.0.0.5>` loads.

**Phase to address:** SPEC §19 Step 3 (Navigation) owns URL normalization/scheme rejection;
the IP-range enforcement should be designed *with* Step 2 (launch: proxy/hijack setup) since
it lives in the browser request path. Verify with a rebinding hostname and a metadata-IP probe,
not just a literal `10.0.0.1` string.

---

### Pitfall 7: Session lifecycle races — timers vs. activity, double-close, goroutine leaks

**What goes wrong:**
A browser gets killed *mid-use* because the idle timer fired while the user was actively
typing; or a session never dies because the disconnect-grace timer and a reconnect race;
`cleanup()` runs twice and panics on a closed channel / nil page; per-session goroutines
(screencast loop, write pump, timer watchers) leak on every session and slowly exhaust the
scheduler; `Closed atomic.Bool` is checked-then-acted without atomicity so two goroutines both
proceed to tear down.

**Why it happens:**
SPEC §7 defines four independent timers (idle 10m, absolute 60m, disconnect-grace 30s,
navigation 30s) plus explicit close and crash — six ways in, all touching the same shared
`Session`. `LastActivityAt` is updated from the WS read goroutine while the idle checker reads
it from a ticker goroutine; without synchronization the idle timer sees stale activity. The
disconnect-grace path (keep browser alive 30s for refresh, SPEC §7) must be *cancelled* if the
client reconnects, else it kills a live reconnected session. Teardown from multiple triggers is
the double-close classic.

**How to avoid:**
- Make close **idempotent and atomic**: `if !s.Closed.CompareAndSwap(false, true) { return }`
  at the top of `cleanup()`, then run the SPEC §6.3 sequence once. The struct already has
  `Closed atomic.Bool` (SPEC §14.2) — use CAS, not load-then-store.
- Guard `LastActivityAt`/`ExpiresAt` with a mutex or store as atomics; update on *every*
  input/nav event; the idle checker compares against `now`. Reset the idle timer on activity;
  the absolute timer never resets.
- Model per-session lifetime with a `context.Context` cancelled by `cleanup()`; every
  per-session goroutine (screencast `EachEvent`, write pump, timer loop) selects on
  `ctx.Done()` and exits — this is the anti-goroutine-leak contract. Verify goroutine count
  returns to baseline after N sessions.
- Disconnect-grace: on WS close, start a timer that calls `cleanup()`; on reconnect within the
  window, cancel it (guard the cancel/fire with the same mutex to avoid the reconnect race).
- Navigation timeout (SPEC §7) is a *warning*, not a kill — don't tear down the session on a
  slow page; emit `navigation_error`/status and keep the browser.

**Warning signs:**
Browser dies while user is active; "panic: close of closed channel" on teardown; goroutine
count grows per session and never drops (`pprof` goroutine profile); reconnect after refresh
lands on a dead session; race detector flags `LastActivityAt`.

**Phase to address:** SPEC §19 Step 2 introduces the session + timeout skeleton; SPEC §19 Step
9 (Cleanup Reliability) is where idempotent close, grace-cancel, and goroutine-leak checks are
verified. Acceptance "closing browser tab eventually kills Chromium / stale sessions removed"
is the test.

---

### Pitfall 8: Headful Chromium on a headless server — no display, sandbox, and /dev/shm crashes

**What goes wrong:**
Chromium won't start, or starts and immediately dies with `DevToolsActivePort file doesn't
exist` / "Abnormal renderer termination"; or it launches but renders a blank/black frame; or
it runs for a while then a renderer crashes under a heavy page. SPEC §17 config defaults to
`headless: false` (headful) — which on a server with no X display simply fails.

**Why it happens:**
Three distinct server-environment traps: (1) **No display** — a *headful* browser needs an X
server; on a headless host you must either run under `Xvfb` (virtual framebuffer, provide
`DISPLAY`) or switch to `--headless=new`. Modern headless does *not* need Xvfb; headful does.
SPEC §17's `headless: false` default assumes a display that this Debian server (per PROJECT
context) may not have. (2) **/dev/shm too small** — Chromium uses `/dev/shm` for shared
memory; when it's small (64 MB in many containers) renderers run out and crash. SPEC §8
already lists `--disable-dev-shm-usage`, which redirects that to `/tmp`. (3) **Sandbox vs.
root** — running as root without the sandbox crashes ("cannot run inside another sandbox"),
tempting `--no-sandbox`, which SPEC §8 explicitly warns against disabling. [Chromium server
crash research; HIGH]

**How to avoid:**
- Decide display strategy explicitly and make it a launch precondition: either `--headless=new`
  (simplest, no Xvfb, matches headed behavior since Chrome 112) *or* keep headful and require
  `Xvfb` with a `DISPLAY` (e.g. `xvfb-run -a --server-args="-screen 0 1366x768x24"`). Detect a
  missing `DISPLAY` at startup and fail loudly with remediation, not a cryptic CDP timeout.
- Always pass `--disable-dev-shm-usage` (already in SPEC §8) on Linux servers/containers, or
  ensure `/dev/shm ≥ ~512MB–2GB`. Prefer the flag for the POC.
- Keep the sandbox on where the environment allows (SPEC §8: "avoid disabling unless required").
  If the host truly requires `--no-sandbox`, document it as a known POC risk (SPEC §4 already
  says the server isn't protected from browser compromise) rather than shipping it silently.
- Set `--window-size=1366,768` (SPEC §8) so the viewport matches the intended frame size and
  responsive CSS doesn't collapse to a mobile layout.
- Treat renderer crash as a first-class event → emit `browser_crashed` (SPEC §13.7) and run
  `cleanup()`; do not attempt recovery (SPEC §21 lists "no browser crash recovery" as accepted).

**Warning signs:**
`DevToolsActivePort file doesn't exist`; Rod `launch` times out connecting; blank/black canvas;
renderer dies on media-heavy pages; works on a dev laptop (has display) but not on the server.

**Phase to address:** SPEC §19 Step 2 (Launch Chromium Per Session). This is the very first
thing that must work; bake the display/shm/sandbox decision into the launcher and its
acceptance ("each session starts independent Chromium").

---

## Technical Debt Patterns

Shortcuts that seem reasonable but create long-term problems.

| Shortcut | Immediate Benefit | Long-term Cost | When Acceptable |
| --- | --- | --- | --- |
| Option A frames (JSON + base64 JPEG) instead of binary (Option B) | Trivial to wire; one message type | ~33% bandwidth bloat + base64 encode/decode CPU per frame at 15 FPS; higher latency | POC bring-up only (SPEC §11 blesses A first); move to Option B once the loop works |
| `sync.Mutex` around every WS write instead of a write pump | Fewer moving parts than a pump goroutine | No natural place for drop-latest/coalescing; head-of-line blocking on a slow write stalls frames | Acceptable for POC if paired with write deadlines; pump is the real answer |
| Poll `LastActivityAt` with a per-session ticker | Simple to reason about | One extra goroutine per session; feeds goroutine-leak risk if not ctx-bound | OK if the goroutine selects on `ctx.Done()`; never OK unbounded |
| URL-string SSRF check only (no browser-path enforcement) | One `if` in the navigate handler | **False sense of security** — real SSRF still open via rebinding/redirects/sub-resources (Pitfall 6) | Never as the *only* control; fine as a first-line scheme filter |
| `--no-sandbox` to "just make it launch" | Chromium starts as root instantly | Removes the one isolation layer the POC has; server compromise on a browser exploit | Only when the host cannot provide user namespaces, and documented as a known risk |
| Encode JPEG per frame at full viewport with no FPS cap | "Smoothest" looking demo | CPU/bandwidth blowup, backpressure fights (Pitfall 2), melts under multiple sessions | Never without the FPS cap + drop-latest from SPEC §9/§14.5 |
| Reuse one Chromium with multiple tabs across sessions | Faster session start, less RAM | Breaks per-session profile isolation (SPEC §8: no shared cookies/storage); one crash kills all | Never for this POC — isolation is a stated requirement |

## Integration Gotchas

Common mistakes when connecting the moving parts.

| Integration | Common Mistake | Correct Approach |
| --- | --- | --- |
| Rod launcher → Chromium | Relying only on `defer Close()`/`Cleanup()`; ignoring the process *tree* | Keep `Leakless(true)`; kill the process group on timeout; startup orphan sweep (Pitfall 1) |
| CDP screencast → WS | Forwarding every frame; forgetting `screencastFrameAck` | Ack every frame; 1-slot latest-frame mailbox; FPS cap via `EveryNthFrame` (Pitfall 2) |
| Multiple producers → one `*websocket.Conn` | Writing frames + control + pong from different goroutines | Single write-pump goroutine; all writes tagged through one channel; write deadlines (Pitfall 3) |
| DOM `KeyboardEvent` → `Input.dispatchKeyEvent` | Sending only `key`/`code`; expecting characters to appear | Fill `windowsVirtualKeyCode` + `text`; use `Input.insertText` for IME/non-US (Pitfall 5) |
| Client canvas coords → CDP `Input.dispatchMouseEvent` | Assuming true 1:1; ignoring DPR / `pageScaleFactor` / `offsetTop` / resize | Pin deviceScale=1, client pre-scales, resize barrier, read frame metadata (Pitfall 4) |
| `navigate` URL → `page.Navigate` | Treating a Go-side IP check as SSRF protection | Enforce in the browser request path (hijack/proxy/netns) at connect time (Pitfall 6) |
| Chromium download behavior → quarantine dir | Default download UI/auto-open; file lands via client browser | `Browser.SetDownloadBehavior`/`Page.SetDownloadBehavior` to server dir; block/quarantine per SPEC §5; never forward |
| Rod page events → app goroutines | Registering/consuming `EachEvent` from several goroutines | One goroutine owns the page's event loop; others communicate via channels |

## Performance Traps

Patterns that work at small scale but fail as usage grows.

| Trap | Symptoms | Prevention | When It Breaks |
| --- | --- | --- | --- |
| Unbounded frame queue when client is slow | RSS climbs, frames seconds stale, then OOM | 1-slot latest-frame mailbox + drop older (SPEC §14.5) | First slow/remote client, or 1 laptop on Wi-Fi |
| No FPS cap on screencast | 100% CPU on JPEG encode; laggy input | `EveryNthFrame` + min-interval gate at 10–20 FPS (SPEC §9) | Any video/animation-heavy page (e.g. bbc.com carousels) |
| One Chromium per session with no cap on session count | Memory exhausts (~several hundred MB/browser), box swaps | Cap concurrent sessions; enforce timeouts aggressively | ~5–15 concurrent sessions on a modest box |
| base64 JSON frames (Option A) at speed | High bandwidth + CPU, GC pressure from big strings | Binary payload (Option B) once loop works (SPEC §11) | Sustained interaction / multiple clients |
| Goroutine-per-timer without ctx cancellation | Goroutine count grows monotonically; scheduler overhead | Bind every per-session goroutine to a session `context` (Pitfall 7) | After many short sessions accumulate |
| Full-viewport re-encode on every frame regardless of change | CPU burns re-encoding identical frames | Rely on Chromium's frame emission (it emits on paint); cap FPS; skip if latest unchanged | Idle-but-open pages spamming frames |

## Security Mistakes

Domain-specific security issues beyond general web hardening. (Note SPEC §4: the POC is not a
production boundary; these are the *in-scope* controls it does claim.)

| Mistake | Risk | Prevention |
| --- | --- | --- |
| SSRF enforced only in Go, not in the browser's request path | Metadata credential theft, internal port scan, private-service access | Hijack/proxy/netns enforcement at connect+redirect time; block SPEC §15 CIDRs + `169.254.169.254` (Pitfall 6) |
| DNS-rebinding / TOCTOU on the navigate check | Public hostname → private IP after the check | Validate the *resolved IP at connect time*, not the hostname at submit time |
| Not rejecting dangerous schemes | `file:///etc/passwd`, `javascript:`, `data:`, `chrome://` exfil/exec | Allow only http/https; reject the SPEC §12.1 list (incl. `about:` except `about:blank`) |
| Auto-forwarding or auto-opening downloads | Drive-by download reaches the local endpoint (the whole point of the gateway defeated) | Quarantine server-side only; metadata to client; no release endpoint (SPEC §5) |
| `--no-sandbox` + running as root silently | A browser exploit → full server compromise | Keep sandbox on where possible; document if forced (SPEC §4/§8) |
| Logging typed text / form contents / URLs with secrets | Passwords/PII in logs | Log only the SPEC §16 event set; never log typed passwords or full form contents |
| Session ID guessable / used as auth | Session hijack (no auth in POC) | Random high-entropy ID for *routing only*; scope to localhost/trusted net (SPEC §4) |
| Profile dir not deleted / cross-session reuse | Cookie/storage/cache leakage between anonymous users | Ephemeral per-session profile, deleted on close (SPEC §8, Pitfall 1) |

## UX Pitfalls

Common user-experience mistakes in this domain.

| Pitfall | User Impact | Better Approach |
| --- | --- | --- |
| Stale frame stays on canvas during navigation | User thinks the app hung; clicks the old page | Show `navigating`/`starting` status (SPEC §13.1); dim/spinner until first new frame |
| No connection-status indicator | Silent freeze on WS drop looks like a crash | Surface `connected/closing/closed/error` states (SPEC §10, §13.1) |
| Clicks feel "dead" from coordinate offset | User loses trust immediately | Fix coordinate mapping + resize barrier (Pitfall 4) before shipping input |
| High latency with no feedback | User double-clicks / rage-clicks, causing double actions | Accept higher latency (SPEC §21) but give immediate cursor/echo feedback; debounce |
| Local shortcuts leak to remote page | Ctrl+L/Ctrl+W do surprising things | Intercept local shortcuts client-side; explicit local/remote split (Pitfall 5) |
| Download "captured" with no notice | User waits for a file that never arrives locally | Clear `download_captured` panel entry with filename/status (SPEC §5, §13.5) |
| Resize doesn't reflow remote page | Content clipped / scrollbars wrong | Propagate resize to viewport; wait for matching frame (SPEC §7, Pitfall 4) |

## "Looks Done But Isn't" Checklist

Things that appear complete in a demo but are missing critical pieces.

- [ ] **Session cleanup:** Happy-path close works — verify idle/absolute/grace/crash/panic
      paths *all* kill the process AND delete the profile dir, and `pgrep chromium` returns to
      baseline after 10 sessions.
- [ ] **Screencast:** Frames render — verify they keep rendering (ack wired) AND memory stays
      flat with a deliberately slow client (drop-latest wired).
- [ ] **WebSocket:** Works single-threaded — verify with `-race` and simultaneous frame +
      status + ping traffic that there's exactly one writer.
- [ ] **Coordinate mapping:** Clicks work at default size — verify after resize and on a HiDPI
      (DPR≠1) display, using a known-position target.
- [ ] **Keyboard:** ASCII typing works — verify Enter/Backspace, a non-US/Cyrillic string via
      `insert_text`, and that Ctrl+L focuses the *local* URL bar.
- [ ] **SSRF:** `10.0.0.1` string is blocked — verify a rebinding hostname AND `169.254.169.254`
      AND a redirect-to-private AND an in-page sub-resource are all blocked (browser path).
- [ ] **Downloads:** A download is "captured" — verify the file is ONLY in the server quarantine
      dir and nothing reached the local browser's Downloads.
- [ ] **Startup orphan sweep:** Restart the server with stale session dirs present — verify they
      are removed and no stray chromium survives.
- [ ] **Launch on the real server:** Works on the dev laptop — verify on the headless Debian
      host (display strategy + `--disable-dev-shm-usage` + sandbox decision).
- [ ] **Goroutines:** No obvious leak — verify `pprof` goroutine count returns to baseline after
      many short sessions.

## Recovery Strategies

When pitfalls occur despite prevention, how to recover.

| Pitfall | Recovery Cost | Recovery Steps |
| --- | --- | --- |
| Orphaned processes / profile dirs | LOW | Startup orphan sweep + `pkill` by `--user-data-dir` prefix; add the sweep if missing |
| Screencast stall (missing ack) | LOW | Add `PageScreencastFrameAck` in the frame handler; restart session |
| Screencast OOM (unbounded queue) | MEDIUM | Replace queue with 1-slot mailbox + drop-latest; add FPS cap; restart process to reclaim |
| WS concurrent-write panic | MEDIUM | Introduce a write pump / mutex; move pong + control through it; add `-race` to CI |
| Coordinate mapping wrong | MEDIUM | Pin deviceScale=1, add client pre-scale + resize barrier; re-verify with test target |
| Keyboard broken for non-US | LOW–MEDIUM | Route text through `insert_text`/`InsertText`; add code→VK table for control keys |
| SSRF reachable (Go-only guard) | HIGH | Rearchitect enforcement into browser path (hijack/proxy); requires touching launch + nav; re-test with rebinding |
| Session double-close panic | LOW | Wrap teardown in `CompareAndSwap` + `sync.Once`; make cleanup idempotent |
| Chromium won't launch on server | LOW–MEDIUM | Switch to `--headless=new` or add Xvfb; add `--disable-dev-shm-usage`; sandbox decision |
| Goroutine leak | MEDIUM | Bind all per-session goroutines to a session `context`; audit `EachEvent`/timers |

## Pitfall-to-Phase Mapping

Anchored to the SPEC §19 build sequence so the roadmap can attach a gate per step.

| Pitfall | Prevention Phase (SPEC §19) | Verification |
| --- | --- | --- |
| 3 — WS concurrent writer | Step 1 (Basic Server / WS upgrade) | `-race` clean with frame+control+ping concurrent; single writer proven before frames added |
| 1 — Orphaned processes / profile dirs | Step 2 (Launch per session) + Step 9 (Cleanup) | `pgrep chromium` + `du` return to baseline after N sessions; restart removes stale dirs |
| 8 — Headful on headless server | Step 2 (Launch per session) | Chromium launches on the headless Debian host; no `DevToolsActivePort` error; frame renders |
| 6 — SSRF via the browser | Step 3 (Navigation) [designed with Step 2] | Rebinding host + `169.254.169.254` + redirect-to-private + sub-resource all blocked |
| 2 — Screencast backpressure | Step 4 (Screencast) | Stream keeps updating (ack); memory flat under slow client (drop-latest); FPS capped |
| 4 — Coordinate mapping (base) | Step 5 (Mouse Input) | Known-position target hit at default size and on DPR≠1 display |
| 5 — Keyboard input / shortcuts / IME | Step 6 (Keyboard Input) | Enter/Backspace work; Cyrillic via `insert_text`; Ctrl+L focuses local bar |
| 4 — Coordinate mapping (resize race) | Step 7 (Resize) | Clicks correct after resize; input against stale viewport discarded |
| Security — download quarantine | Step 8 (Downloads) | File only in server quarantine dir; nothing reaches local browser; client notified |
| 7 — Lifecycle races / leaks / double-close | Step 9 (Cleanup Reliability) | Idempotent close under all 6 triggers; goroutines return to baseline; grace-cancel on reconnect |

## Sources

- CDP `Page` domain — `startScreencast` / `screencastFrame` / `screencastFrameAck` /
  `ScreencastFrameMetadata` (offsetTop, pageScaleFactor, deviceWidth/Height, scrollOffsetX/Y):
  https://chromedevtools.github.io/devtools-protocol/tot/Page/ (HIGH; verified 2026)
- CDP `Input` domain — `dispatchKeyEvent` (type/key/code/windowsVirtualKeyCode/text/
  unmodifiedText), `insertText`, `imeSetComposition`, `dispatchMouseEvent`:
  https://chromedevtools.github.io/devtools-protocol/tot/Input/ (HIGH)
- go-rod docs & repo — Leakless default, `Launcher.Cleanup()`/`KeepUserDataDir()`, `EachEvent`
  event model, `proto.PageStartScreencast/PageScreencastFrame/PageScreencastFrameAck`,
  `Page.InsertText`, `router.HijackRequests()`: https://go-rod.github.io/ ,
  https://pkg.go.dev/github.com/go-rod/rod (HIGH)
- go-rod issue #1544 (CommandContext SIGKILL orphaning child Chromium; SIGTERM to process
  group), #181/#286 (user-data-dir deletion history), #1226 (per-session CDP state memory
  leak in long-lived browsers): https://github.com/go-rod/rod/issues (MEDIUM–HIGH)
- gorilla/websocket concurrency model — one concurrent reader / one concurrent writer, write
  pump pattern, ping/pong handler write hazard, `Close`/`WriteControl` exceptions:
  https://pkg.go.dev/github.com/gorilla/websocket , gorilla chat example, websocket.org
  guidance (HIGH; note gorilla is archived — coder/websocket has the same single-writer rule)
- Go SSRF / DNS-rebinding / TOCTOU prevention — `net.Dialer.Control` fires after resolution
  before TCP handshake, `http.Client.CheckRedirect`, private CIDR blocklist; `ssrfguard` /
  `safeurl` libraries: agwa.name "preventing SSRF in Go", Doyensec `safeurl`,
  https://pkg.go.dev/net (HIGH) — with the domain caveat that this protects Go's requests, not
  Chromium's.
- Headless-Chromium SSRF — browser network requests originate from the server; `Fetch.enable`
  request interception as in-browser defense; `--proxy-server`; block private ranges/metadata;
  Local/Private Network Access (Chrome 142+): Snyk, Mozilla web-security guidance,
  jorianwoltjer.com, chrome.com PNA/LNA docs (HIGH)
- Chromium server-environment crashes — `--disable-dev-shm-usage` (/dev/shm 64MB default),
  `--headless=new` vs Xvfb for headful, sandbox/`--no-sandbox` as root, `DevToolsActivePort
  file doesn't exist`, `--window-size`: Chromium docs, oneuptime.com, developer.chrome.com
  "headless" (HIGH)
- Project authority — `SPEC.md` §5 (downloads), §6 (lifecycle), §7 (timeouts), §8 (profile/
  flags), §9 (rendering), §11–13 (protocol), §14.4/§14.5 (input/backpressure), §15 (SSRF/URL
  safety), §16 (logging), §17 (config), §19 (build sequence), §20 (MVP acceptance), §21
  (accepted limitations) (HIGH)

---
*Pitfalls research for: server-side browser gateway (Rod/CDP + Chromium + WebSocket)*
*Researched: 2026-07-05*
