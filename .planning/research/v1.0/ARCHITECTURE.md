---
title: GlassGate Architecture — Components, Data Flow, Build Order
author: ArchitectureResearch
status: research
confidence: HIGH
parent_artifacts:
  - SPEC.md
  - .planning/PROJECT.md
sibling_research:
  - .planning/research/STACK.md   # concrete Rod/CDP/WebSocket libs, versions, proto API names
---

# GlassGate — Architecture Research

**Confidence: HIGH.** The component set, boundaries, and build order below are
derived directly from `SPEC.md` (§6 lifecycle, §11–13 protocol, §14 components,
§15 security, §16–17 log/config, §18 layout, §19 build sequence, §20 acceptance)
and cross-checked against the official Go project-layout guidance and the Go 1.22+
`net/http` routing surface. The one MEDIUM area — exact Rod/CDP proto call names
and library versions — is owned by `STACK.md`; this document references it rather
than restating versions, and StackResearch has already confirmed the three
structural facts that shape component boundaries (screencast, downloads, and input
all drop to raw CDP `proto` over the Rod session — see Component notes).

This is a **single-binary, single-host POC** on localhost / a trusted network with
anonymous ephemeral sessions. It is explicitly **not** a production security
boundary (SPEC §1, §4, §21). The architecture optimizes for a demonstrable
end-to-end streaming loop, clean per-session resource ownership, and reliable
teardown — not for horizontal scale, auth, or sandboxing (all deferred, SPEC §3,
§22).

---

## 1. Architectural Shape (one paragraph)

GlassGate is a **stateful WebSocket gateway in front of a pool of per-session,
server-side Chromium processes**. Each browser tab in a user's *local* browser
maps to exactly one server-side session: one Chromium process, one ephemeral
profile directory, one Rod/CDP connection, and one WebSocket. The Go server owns
the full lifecycle of that Chromium (launch → drive → stream → tear down). The
local client is a dumb terminal: it draws JPEG frames into a `<canvas>` and
forwards input as JSON. All executable target-site code, storage, tracking, and
downloads stay inside the server-controlled browser (SPEC §23).

```mermaid
flowchart LR
  subgraph Client["Local Browser (thin client, web/)"]
    CAN["canvas + toolbar + downloads panel"]
  end
  subgraph Server["Go server (single binary)"]
    HTTP["server: HTTP + WS upgrade"]
    SM["session: Manager (map+mutex)"]
    BR["browser: launcher / nav / viewport (Rod high-level)"]
    IN["input: dispatcher (raw CDP proto)"]
    ST["stream: screencast (raw CDP proto)"]
    DL["download: manager (raw CDP proto, Browser domain)"]
    SEC["security: urlcheck + privateip"]
  end
  subgraph Chrome["Server-side Chromium (per session)"]
    PG["Rod Page / CDP target"]
  end
  CAN <-->|WebSocket JSON + JPEG| HTTP
  HTTP --> SM
  SM --> BR
  HTTP --> IN
  HTTP --> ST
  IN -->|check before navigate| SEC
  BR --> PG
  IN -->|CDP input| PG
  PG -->|CDP screencast frames| ST
  PG -->|CDP download events| DL
  ST -->|frame msgs| HTTP
  DL -->|download_captured/blocked| HTTP
```

---

## 2. Major Components

Components map 1:1 to SPEC §14 (backend responsibilities) and SPEC §18 (package
layout). Each entry states **responsibility**, **boundary** (what it owns and what
it must *not* touch), **depends on**, and the **spec anchor**.

### 2.1 `cmd/ssbp/main.go` — Entrypoint / Composition Root
- **Responsibility:** Parse CLI flags, load `internal/config`, construct the
  logger, construct the `SessionManager`, register HTTP routes, run **orphan
  cleanup on startup** (SPEC §19 step 9), install signal handling for graceful
  shutdown, and block on `http.Server.ListenAndServe`.
- **Boundary:** Wiring only — no business logic. Per the Go layout guide, "don't
  put a lot of code in the application directory." It is the only place that knows
  the full dependency graph; everything downstream receives its collaborators by
  constructor injection.
- **Depends on:** every `internal/*` package (it assembles them).
- **Spec:** §18 (`cmd/ssbp/main.go`), §19.
- **Note:** Binary/dir codename is `ssbp` ("server-side browser proxy") while the
  product/module is `GlassGate` (`github.com/postfix/GlassGate`). See §6 Open
  Questions — the roadmap should pick one and be consistent.

### 2.2 `internal/config` (`config.go`) — Configuration
- **Responsibility:** Load the YAML config (SPEC §17) and apply CLI-flag
  overrides into a single typed `Config` struct. Precedence: **CLI flag > file >
  built-in default**. Fields cover `server.listen_addr`; `browser.{chromium_path,
  default_width, default_height, default_device_scale, headless}`;
  `sessions.{root_dir, idle_timeout, absolute_timeout, disconnect_grace}`;
  `streaming.{format, quality, max_fps, drop_frames_when_slow}`;
  `downloads.{mode, max_file_size_mb}`; `security.{allow_private_targets,
  allowed_schemes}`. Durations parse via `time.ParseDuration` ("10m", "30s").
- **Boundary:** Pure data + parsing. No side effects beyond reading the file and
  flags; no logging, no I/O to session dirs. Handed down by value/pointer from
  `main`; never mutated after startup.
- **Depends on:** nothing internal (leaf).
- **Spec:** §17, §18 (`config/config.go`).

### 2.3 `internal/log` (`log.go`) — Structured Logging
- **Responsibility:** Thin structured-logging adapter emitting the enumerated
  lifecycle events as JSON with `event`, `session_id`, and `ts` (SPEC §16):
  `session_created`, `browser_started`, `client_connected`, `navigate_requested`,
  `navigation_finished`, `navigation_failed`, `download_blocked`,
  `download_captured`, `client_disconnected`, `session_timeout`,
  `browser_killed`, `profile_deleted`, `session_closed`.
- **Boundary:** No domain knowledge; a formatting/sink wrapper only. **Must never
  log typed passwords or full form contents** (SPEC §16). Imported broadly, so it
  stays dependency-free. Recommended implementation: stdlib `log/slog`
  (`slog.New(slog.NewJSONHandler(...))`) — zero third-party deps, JSON output for
  free; confirm against STACK.md if a richer logger is chosen.
- **Depends on:** nothing internal (leaf).
- **Spec:** §16, §18 (`log/log.go`).

### 2.4 `internal/server` (`http.go`, `routes.go`, `websocket.go`) — HTTP + WS Transport
- **Responsibility (SPEC §14.1):** Serve static client files from `web/`; create
  sessions (`GET /session/new` → mint ID, ask `SessionManager` to build a session,
  redirect to `/browser/{id}` or return JSON); serve the browser page
  (`GET /browser/{id}`, template injecting `session_id`); upgrade the WebSocket
  (`GET /ws/{id}`) and spin up the per-connection goroutine set; expose dev debug
  endpoints (`GET /debug/sessions`, `POST /debug/kill/{id}`). No auth (POC).
- **Routes (SPEC §14.1):** `GET /`, `GET /session/new`, `GET /browser/{session_id}`,
  `GET /ws/{session_id}`, `GET /debug/sessions`, `POST /debug/kill/{session_id}`.
- **Boundary:** Transport only. It parses/serializes WS messages and delegates:
  session ops → `session`; input → `input.Dispatcher`; outbound frames →
  `stream`. It holds no browser handle directly (reaches Chromium only through the
  `*Session` it looks up by ID). The **WS reader** and **WS writer** goroutines
  live here (see §4 Concurrency).
- **Depends on:** `session`, `input`, `stream`, `download` (for notifications),
  `security` (indirectly via input's navigate path), `config`, `log`.
- **Go-idiom:** Routing uses the stdlib `http.ServeMux` — Go 1.22+ supports
  method + path-wildcard patterns (`GET /browser/{session_id}`,
  `POST /debug/kill/{session_id}`) with `r.PathValue("session_id")`, so **no
  third-party router (chi/gorilla mux) is needed** for the POC. Confirm the
  WebSocket library choice in STACK.md.
- **Spec:** §11–13 (protocol), §14.1, §18 (`server/*`).

### 2.5 `internal/session` (`manager.go`, `session.go`, `cleanup.go`) — Session Manager
- **Responsibility (SPEC §14.2, §6):**
  - `session.go`: the `Session` struct (SPEC §14.2) — the unit of resource
    ownership: `ID`, `CreatedAt`, `LastActivityAt`, `ExpiresAt`, `ProfileDir`,
    `DownloadDir`, `BrowserProcess *exec.Cmd`, `RodBrowser *rod.Browser`,
    `Page *rod.Page`, `WS *websocket.Conn`, `Closed atomic.Bool`, `Width`,
    `Height`, `DeviceScale`.
  - `manager.go`: the **registry**. `Create` (generate random ID, allocate
    profile + download dirs, call `browser.Launcher`, register in the map, start
    timeout timers); `Lookup(id)`; activity tracking (`LastActivityAt` bumped on
    every client input/nav); enforce **idle** + **absolute** timeouts via a
    background sweeper goroutine; `Kill(id)`; `List` (for `/debug/sessions`).
    Guards a `map[string]*Session` with a `sync.RWMutex`.
  - `cleanup.go`: the termination sequence (SPEC §6.3) — stop screencast, close
    Rod page, kill Chromium, delete profile + download dirs, mark closed, close
    WS. Plus **orphan cleanup on startup** (scan `sessions.root_dir`, remove stale
    dirs left by a previous crash).
- **Boundary:** The **only** component allowed to create or destroy a `Session`
  and mutate the session map. It owns lifecycle + resource cleanup; it does not
  format WS messages or translate input. Idempotent teardown gated by
  `Closed.CompareAndSwap` so a timeout and a disconnect racing both call cleanup
  safely.
- **Depends on:** `browser` (to launch/kill), `config` (timeouts, root dir),
  `log`, `stream` (to stop the cast on close).
- **Spec:** §6, §7 (timeouts), §14.2, §18 (`session/*`).

### 2.6 `internal/browser` (`launcher.go`, `rod.go`, `viewport.go`, `navigation.go`) — Browser Launcher / Control
- **Responsibility (SPEC §14.3, §8, §9):**
  - `launcher.go`: create profile + download dirs; build Chromium flags (SPEC §8:
    `--user-data-dir=…`, `--no-first-run`, `--no-default-browser-check`,
    `--disable-dev-shm-usage`, `--window-size=1366,768`, headed/headless per
    config); launch Chromium via Rod's `launcher` with the configured binary path;
    connect Rod; open initial `about:blank` page; set the initial viewport
    (1366×768, scale 1); configure download behavior; start the screencast.
  - `rod.go`: Rod connection / control-URL plumbing and lifecycle wrappers.
  - `viewport.go`: apply device-metrics (viewport) on create and on resize.
  - `navigation.go`: navigate the page **after** the `security` check passes, wait
    for the load lifecycle within the navigation timeout (SPEC §7), and produce
    `url` / `title` / `status` / `navigation_error` updates.
- **Boundary:** The **only** component that uses Rod's *high-level* API (launch,
  connect, navigate, viewport). It owns the browser handle. **Structural note
  (confirmed by StackResearch):** screencast, input, and downloads deliberately
  do **not** go through Rod high-level helpers — they use raw CDP `proto` over the
  same Rod session (see 2.7–2.9). So `browser` sets up download behavior
  (`proto.BrowserSetDownloadBehavior`) and starts/stops the cast, but the frame
  and event *loops* live in `stream` / `download`.
- **Depends on:** `config` (chromium path, dims), `security` (navigate gate),
  `log`. Owned by `session`.
- **Spec:** §8, §9, §14.3, §18 (`browser/*`).

### 2.7 `internal/input` (`dispatcher.go`, `mouse.go`, `keyboard.go`) — Input Dispatcher
- **Responsibility (SPEC §14.4, §12):** Translate decoded client control messages
  into CDP input events on the session's page. `dispatcher.go` routes by `type`;
  `mouse.go` handles `mouse_move` / `mouse_down` / `mouse_up` / `wheel`;
  `keyboard.go` handles `key_down` / `key_up` / `insert_text`. It also executes
  **browser commands** (`back`, `forward`, `reload`, `stop`, `close_session`) by
  calling `browser.navigation` / `session`, and the `navigate` message (after the
  `security` gate). Every handled message bumps `Session.LastActivityAt`.
- **Coordinate rule (SPEC §14.4):** client canvas coordinates map **1:1** to the
  remote viewport; the client pre-scales if the canvas is CSS-scaled. To keep that
  mapping exact, input uses **raw `proto.InputDispatchMouseEvent` /
  `InputDispatchKeyEvent` / `InputInsertText`** rather than Rod's
  `page.Mouse/Keyboard` helpers (StackResearch; see STACK.md for names).
- **Boundary:** A stateless translator. Reads only from the WS reader goroutine
  (input arrives serially), writes only to CDP. It does not own the browser handle
  or the session lifecycle; it calls into `browser`/`session` for commands.
- **Depends on:** `security` (navigate check), `browser` (commands + page handle),
  `session` (activity + close), `log`.
- **Spec:** §12, §14.4, §18 (`input/*`).

### 2.8 `internal/stream` (`screencast.go`, `frames.go`) — Screencast Streamer
- **Responsibility (SPEC §14.5, §9, §11):** Start the CDP screencast
  (JPEG, `streaming.quality`, viewport-sized); subscribe to screencast-frame
  events; **acknowledge every frame** (mandatory — Chromium stalls the cast
  otherwise); enforce the FPS cap (`streaming.max_fps`); apply drop-when-slow
  backpressure ("keep only latest" when the previous frame is still being sent,
  SPEC §14.5); serialize the frame message (Option A JSON+base64 first, Option B
  meta+binary as the perf upgrade, SPEC §11); hand it to the WS writer with a
  monotonic `seq`. `frames.go` owns framing/serialization + sequence numbers.
- **Boundary:** Owns the **outbound frame pipeline**. It is a single producer
  feeding the single WS writer through a capacity-1 "latest-wins" channel (this
  channel *is* the drop-when-slow mechanism). It stops cleanly on session close.
  **Structural note (StackResearch):** there is no high-level Rod screencast
  wrapper — this component talks raw CDP `proto`: `PageStartScreencast` to begin,
  `page.EachEvent(PageScreencastFrame)` as the frame source, and
  `PageScreencastFrameAck{SessionID:…}` after each frame (exact names in
  STACK.md).
- **Depends on:** the session's Rod page (via `browser`), `config` (fps/quality),
  `log`. Feeds `server` (WS writer).
- **Spec:** §9, §11, §14.5, §18 (`stream/*`).

### 2.9 `internal/download` (`manager.go`, `metadata.go`) — Download Manager
- **Responsibility (SPEC §14.6, §5):** Configure the Chromium download path;
  detect new downloads; assign download IDs; build `Download` metadata; enforce
  `downloads.max_file_size_mb`; notify the client (`download_captured` /
  `download_blocked`); optionally block all downloads. Default mode =
  **QUARANTINE** into `/{root}/sessions/{id}/downloads/`; **never** auto-open,
  **never** auto-forward to the client (SPEC §5). `metadata.go` owns the
  `Download` struct (`ID`, `SessionID`, `URL`, `Filename`, `Path`, `Size`,
  `CreatedAt`, `Status ∈ {blocked, downloading, quarantined, failed}`).
- **Boundary:** Owns download policy + quarantine bookkeeping. It never streams
  file bytes to the client — only metadata events. **Structural note
  (StackResearch):** the download event source is the CDP **Browser** domain, not
  the Page — subscribe via `browser.EachEvent` to `BrowserDownloadWillBegin`
  (guid + suggestedFilename) and `BrowserDownloadProgress` (guid, state:
  inProgress/completed/canceled), with `proto.BrowserSetDownloadBehavior{Behavior:
  "allowAndName", DownloadPath:dir}` for quarantine or `"deny"` for block. Files
  land named by **GUID**, so this component maps `guid → final path/filename`
  (names in STACK.md).
- **Depends on:** the session's Rod browser (via `browser`), `config` (mode,
  size cap), `log`. Feeds `server` (WS writer).
- **Spec:** §5, §14.6, §18 (`download/*`).

### 2.10 `internal/security` (`urlcheck.go`, `privateip.go`) — URL Safety / SSRF Guard
- **Responsibility (SPEC §15, §12.1):** `urlcheck.go` — normalize (trim
  whitespace, reject empty, reject control characters, prepend `https://` when the
  scheme is missing) and enforce the scheme allow-list (`http`/`https` only;
  reject `file`/`ftp`/`data`/`javascript`/`chrome`/`chrome-extension`/`devtools`/
  `about` except `about:blank`). `privateip.go` — resolve the host and block
  private/loopback/link-local/metadata ranges: `127.0.0.0/8`, `10.0.0.0/8`,
  `172.16.0.0/12`, `192.168.0.0/16`, `169.254.0.0/16`, `::1/128`, `fc00::/7`,
  `fe80::/10`. Private-IP blocking is **ON by default**, overridable only with the
  dev flag `--allow-private-targets` (SPEC §15).
- **Boundary:** Pure validation. The only I/O it may do is DNS resolution. It
  **gates every navigation** before `browser.navigation` runs — this ordering is a
  hard invariant, not a convenience. To be robust it must check the *resolved* IPs
  (not just the literal host) so a hostname resolving to a private IP is still
  blocked; re-checking on redirects is desirable but an accepted POC gap.
- **Depends on:** `config` (`allow_private_targets`, `allowed_schemes`), `log`.
  Called by `input` (navigate) and `browser` (navigation).
- **Spec:** §12.1, §15, §18 (`security/*`).

### 2.11 `web/` (`index.html`, `browser.html`, `client.js`, `style.css`) — Thin Client
- **Responsibility (SPEC §10, §11–13):** `index.html` — landing / "new session".
  `browser.html` — toolbar (`back`/`forward`/`reload`/`url`/`go`), `canvas#viewport`,
  `#status`, `#downloads`. `client.js` — open the WS; decode incoming JPEG frames
  (base64 or binary blob) and `drawImage` them to the canvas; send a frame ack;
  capture mouse/keyboard/wheel/resize and emit the JSON events (SPEC §12) with
  **client-side coordinate scaling** to keep the 1:1 mapping; handle server events
  (`status`/`url`/`title`/`navigation_error`/`download_captured`/`download_blocked`/
  `browser_crashed`, SPEC §13). `style.css` — layout.
- **Boundary:** Presentation + input capture only. It **must not** inject remote
  page HTML/JS into the DOM (SPEC §10, §23) — it renders pixels and forwards input,
  nothing more. `Ctrl+L` is intercepted locally (focus the URL bar) and not sent
  to the remote page (SPEC §19 step 6).
- **Depends on:** the WS protocol contract only.
- **Spec:** §2, §10, §11–13, §18 (`web/*`).

### 2.12 `configs/ssbp.yaml` — Default Config File
- The shipped default configuration (SPEC §17). Non-Go asset at repo root per the
  Go server-project layout. Loaded by `internal/config`; overridable via flags.

---

## 3. Data Flow

Two independent directions share one WebSocket. All **outbound** traffic (frames
*and* control) funnels through a single writer goroutine (the single-writer rule,
§4).

### 3.1 Inbound — client → Chromium (control + input)

```text
User action in canvas/toolbar
  → client.js builds JSON control msg (navigate | mouse_* | wheel | key_* |
        insert_text | resize | back/forward/reload/stop/close_session)
  → WebSocket (text)
  → server (websocket.go): WS reader goroutine decodes JSON, bumps LastActivityAt
  → input.Dispatcher routes by "type":
        • navigate      → security.URLCheck (+ privateip)  --GATE--> browser.navigation → CDP Page.navigate
        • mouse/key/wheel/insert_text → CDP proto.InputDispatch{Mouse,Key}Event / InsertText
        • resize        → browser.viewport (device-metrics override)
        • back/forward/reload/stop → browser.navigation
        • close_session → session.Kill
  → Chromium applies the event
```

Invariant: **`navigate` never reaches `browser` unless `security` approves it.**
The SSRF/scheme gate sits on the only path that can point Chromium at a URL.

### 3.2 Outbound — Chromium → client (frames + notifications)

```text
Chromium renders
  → CDP Page screencast frame event
  → stream.Screencast: ACK frame (mandatory) → FPS-cap → drop-if-slow (keep latest)
        → encode (JSON+base64 [A] or meta+binary [B]) with seq
  → server: WS writer goroutine (single writer) → WebSocket
  → client.js: drawImage to canvas → send frame ack

Chromium navigation lifecycle
  → browser.navigation → status / url / title / navigation_error events
  → WS writer → client updates toolbar + status indicator

Chromium download event (CDP Browser domain)
  → download.Manager: policy (quarantine|block) + metadata (guid→path)
        → download_captured | download_blocked
  → WS writer → client downloads panel

Chromium process exit/crash
  → session monitor → browser_crashed
  → WS writer → client status
```

The client's frame **ack** closes the render loop and lets the streamer know the
last frame was consumed (input to the drop-when-slow decision).

---

## 4. Concurrency Model

**One goroutine set per session.** A session's identity (`*Session`) is created by
the `SessionManager`; when the WS connects, `server` starts these goroutines,
all scoped to a per-session `context.Context` that cancellation tears down:

| Goroutine | Owner | Role |
| --- | --- | --- |
| **WS reader** | `server` | Read frames off the socket, JSON-decode, hand to `input.Dispatcher`, bump `LastActivityAt`. Exactly one — the single *reader*. |
| **WS writer** | `server` | The single *writer*. All outbound messages (screencast frames, status/url/title, download notices, crash) funnel through one channel → this goroutine → the socket. |
| **CDP event loops (×2)** | `stream` + `download` | **Two** separate `EachEvent` subscriptions on **two** Rod handles: `page.EachEvent` (screencast frames, Page session) and `browser.EachEvent` (download will-begin/progress, Browser domain). Each `EachEvent` returns a wait-func run in its **own** goroutine and canceled on session close. Both are the producers feeding the writer channel. |
| **Screencast producer** | `stream` | Fed by the frame event loop; applies FPS cap + drop-when-slow, then enqueues to the writer via a **capacity-1 latest-wins channel**. |
| **Timeout sweeper** | `session` | A `time.Ticker`-driven goroutine in the manager scanning for idle/absolute expiry; per-session disconnect-grace timers on WS drop. |

**Shared-state rules:**
- **Session map** (`map[string]*Session`) is guarded by a `sync.RWMutex`:
  `RLock` for `Lookup`/`List` (hot path — every WS connect + debug call), `Lock`
  for `Create`/`Delete`.
- **`Session.Closed atomic.Bool`** lets any goroutine test/set closed without the
  manager lock; teardown is gated by `CompareAndSwap` so a timeout, a disconnect,
  a crash, and an explicit `close_session` racing each other all converge on a
  **single** idempotent cleanup.
- **Single-writer rule:** never write to the WS conn from more than one goroutine
  — mandated by Go WebSocket libraries (gorilla/websocket et al.), not merely
  stylistic. All producers post to the writer's channel; only the writer touches
  the socket. Confirm the exact library contract in STACK.md.
- **Backpressure:** the frame channel is capacity 1; if the writer is busy, the
  producer discards the older frame — this *is* the SPEC §14.5 drop-when-slow rule
  and keeps a slow client from stalling the server (SPEC §19 step 4 acceptance).
- **Input serialization:** CDP input calls are driven only from the single WS
  reader path, so input dispatch is naturally serialized — no extra lock needed.

**Teardown ordering (avoid leaks / double-close):** cancel the session
`context` + `Closed.CompareAndSwap(false, true)` → stop screencast (unsubscribe +
`StopScreencast`) → close Rod page/browser → kill Chromium process → drain/close
the writer channel → close the WebSocket → delete profile + download dirs →
remove from the map (SPEC §6.3). Each step is logged (SPEC §16 events).

---

## 5. Build Order

Aligned to SPEC §19's nine steps. Each step lists the components it needs and the
dependency reason the order holds. The through-line: **transport → browser →
command → render → input → hardening.** Cross-cutting `config` + `log` are stood
up as a thin skeleton inside step 1 (everything imports them).

**Step 0 (folded into Step 1) — Bootstrap:** `go mod init
github.com/postfix/GlassGate` (Go 1.26), `internal/config` skeleton (defaults +
flags), `internal/log` (slog JSON), `cmd/ssbp/main.go` wiring. *Why:* nothing
compiles or runs without the module + composition root.

1. **Basic server / WS skeleton** — `server` (http/routes/websocket),
   `session` (ID mint + registry stub, *no browser yet*), `web` (index +
   browser.html + minimal client.js WS connect), `config`, `log`.
   *Why first:* every later capability rides on HTTP+WS transport and session
   routing; there is nothing to test until a route exists to hit and a socket to
   connect. **Depends on:** nothing. **Accept (SPEC §19.1):** UI opens, random
   session ID minted, browser page connects to the WS.

2. **Per-session Chromium launch + lifecycle** — `browser` (launcher + rod +
   viewport), `session` (real `Create` → launch, `cleanup` → kill + delete dirs),
   `config` (chromium path, root dir, timeouts).
   *Why here:* a session must own a real Chromium before anything can render or be
   driven. Timeout/kill/delete is built **now, not last**, so leaked Chromium
   processes don't pile up through the rest of development. **Depends on:** step 1
   (session registry). **Accept (SPEC §19.2):** independent Chromium per session,
   no shared cookies, killed after timeout, profile dir deleted.

3. **Navigation + URL safety** — `security` (urlcheck + privateip),
   `browser.navigation`, server-events (`status`/`url`/`title`/`navigation_error`).
   *Why here:* navigation is the first meaningful command, and the **SSRF/scheme
   gate must land with the first navigation** — you never want an ungated
   `navigate` path to exist, especially before screencast/input widen the attack
   surface. **Depends on:** step 2 (a page to navigate). **Accept (SPEC §19.3):**
   `example.com` → `https://example.com`, URL+title returned, bad schemes rejected.

4. **Screencast render loop** — `stream` (screencast + frames), `browser`
   (start cast in launcher), client canvas draw + ack.
   *Why here:* you must **see** the page before input can be meaningfully verified
   — the frame stream is the test oracle for every later interaction step.
   **Depends on:** steps 2 (browser) + 3 (a navigated page worth viewing).
   **Accept (SPEC §19.4):** remote page visible in canvas, updates after
   navigation, server survives a slow client (drop-when-slow).

5. **Mouse input** — `input` (dispatcher + mouse), client mouse capture +
   coordinate scaling.
   *Why after frames:* "did the click land?" is only observable via the frame
   stream, so clicking is untestable before step 4. **Depends on:** step 4.
   **Accept (SPEC §19.5):** click links, scroll, interact with buttons.

6. **Keyboard input** — `input` (keyboard: key down/up + `insert_text`), client
   keyboard capture, `Ctrl+L` local intercept.
   *Why after mouse:* typing generally requires focusing a field first (a click),
   and text entry is verified through frames; the `insert_text` path also covers
   non-US layouts. **Depends on:** steps 4 + 5. **Accept (SPEC §19.6):** type into
   fields, Enter/Backspace work, `Ctrl+L` focuses the *local* URL bar, non-English
   text insertion works.

7. **Resize** — `input` (resize), `browser.viewport` (device-metrics override),
   client viewport measurement + canvas redraw.
   *Why here:* resize **changes the coordinate space** that mouse input (step 5)
   depends on, so it must come after input is proven correct at the default size
   and must re-validate the 1:1 mapping. **Depends on:** steps 4 + 5.
   **Accept (SPEC §19.7):** remote browser follows client size, click coordinates
   stay correct after resize.

8. **Downloads** — `download` (manager + metadata), `browser`
   (`SetDownloadBehavior` in launcher), `config` (mode, size cap), server-events
   (`download_captured`/`download_blocked`), client downloads panel.
   *Why late:* downloads are an independent side-channel triggered by user
   interaction, so the interaction loop (nav + clicks, steps 3/5) must work first
   to *reach* a download link. **Depends on:** steps 2/3/5. **Accept (SPEC §19.8):**
   remote download does **not** reach the local machine, server captures or blocks
   it, client sees a notification, file stays only in the server quarantine dir.

9. **Cleanup reliability** — `session.cleanup` (idle + absolute + disconnect-grace,
   orphan cleanup on startup), disconnect detection in `server.websocket`.
   *Why last:* hardening — the full resource set (browser, profile+download dirs,
   WS, screencast subscription, download watchers) now exists, so cleanup can be
   made correct against **every** resource; disconnect-grace depends on the WS
   lifecycle exercised by all prior steps. **Depends on:** ~everything.
   **Accept (SPEC §19.9):** closing the browser tab eventually kills Chromium,
   stale sessions are removed, a server restart cleans old session dirs.

**MVP done (SPEC §20)** when the full loop holds: open client → new session →
fresh Chromium → navigate a JS-heavy site → JS runs only server-side → page
rendered in canvas → click/scroll/type/navigate → downloads never auto-reach the
client (blocked/quarantined) → browser killed on timeout → profile deleted.

---

## 6. Go-Idiom Notes & Open Questions

**Idioms confirmed against current Go guidance:**
- **`cmd/` + `internal/` layout is the canonical Go "server project" shape.** The
  official guide: server projects "typically won't have packages for export … it's
  recommended to keep the Go packages implementing the server's logic in the
  `internal` directory," and "keep all Go commands together in a `cmd` directory,"
  with the project's non-Go directories (here `web/`, `configs/`) at the root.
  SPEC §18's layout matches this exactly — adopt it as-is.
- **`internal/` is a compiler-enforced privacy boundary** — packages under
  `internal/` cannot be imported outside the module, so the team is free to
  refactor package APIs without breaking anyone. Correct choice for a
  self-contained binary with no library surface.
- **`main.go` is a composition root, not a code dump** — "don't put a lot of code
  in the application directory." Wire dependencies via constructors from `main`
  downward; avoid global state (the logger is the only reasonable
  package-level exception).
- **Stdlib routing suffices.** Go 1.22+ `net/http.ServeMux` supports method +
  single-segment wildcard patterns (`GET /browser/{session_id}`,
  `POST /debug/kill/{session_id}`) resolved with `r.PathValue("session_id")` —
  stable through Go 1.26. **No chi/gorilla mux dependency is warranted** for these
  six routes.
- **`context.Context` per session** for coordinated cancellation of the goroutine
  set; **`sync.RWMutex`** for the session map; **`atomic.Bool`** for
  once-only teardown — all standard concurrency idioms and already reflected in
  the `Session` struct (SPEC §14.2).

**Open questions for the roadmap (not blockers):**
1. **Naming:** product/module is `GlassGate` (`github.com/postfix/GlassGate`) but
   SPEC §18's binary/dirs/config use the `ssbp` codename. Decide once — either keep
   `cmd/ssbp` + `configs/ssbp.yaml` (matches spec verbatim) or rename to
   `cmd/glassgate`. Recommend keeping `ssbp` internally to match the spec and avoid
   churn; surface `GlassGate` in user-facing strings.
2. **Frame transport:** ship Option A (JSON+base64) first for a working loop, then
   upgrade to Option B (meta + binary) once end-to-end is proven (SPEC §11) — an
   in-place upgrade of `stream/frames.go` + `client.js`, no structural change.
3. **`browser` package internal split:** SPEC §18 puts `navigation.go` under
   `browser/`, but navigation is also invoked by `input` (commands + navigate).
   Keep navigation in `browser` and have `input` call it — preserves the "only
   `browser` holds the page handle" boundary.
4. **Exact Rod/CDP proto names + WS library + versions:** owned by `STACK.md`.
   Confirmed structural facts already incorporated above (screencast/input via raw
   `proto`; downloads via the Browser domain).

---

## 7. Sources

| # | Source | Used for | Confidence |
| --- | --- | --- | --- |
| 1 | `SPEC.md` §6 (lifecycle), §7 (timeouts) | Session lifecycle, teardown ordering, timeout sweeper | HIGH (authoritative) |
| 2 | `SPEC.md` §11–13 (WebSocket protocol) | Inbound/outbound message set, data flow | HIGH (authoritative) |
| 3 | `SPEC.md` §14.1–14.6 (backend components) | Component responsibilities + boundaries | HIGH (authoritative) |
| 4 | `SPEC.md` §15 (URL safety) | Security component, SSRF ranges, navigate gate | HIGH (authoritative) |
| 5 | `SPEC.md` §16–17 (logging, config) | Log + Config components | HIGH (authoritative) |
| 6 | `SPEC.md` §18 (suggested layout) | Package → component mapping | HIGH (authoritative) |
| 7 | `SPEC.md` §19 (build sequence) + §20 (MVP) | Build order + acceptance | HIGH (authoritative) |
| 8 | Go Docs — "Organizing a Go module" (go.dev/doc/modules/layout) | cmd/ + internal/ server-project idiom; internal privacy; main = composition root | HIGH (official) |
| 9 | Go 1.22 `net/http.ServeMux` routing (method + `{wildcard}` patterns, `r.PathValue`) — go.dev release notes / net/http docs, verified current 2026 | Stdlib routing suffices; no third-party mux | HIGH (official, corroborated) |
| 10 | `.planning/research/STACK.md` (sibling, StackResearch) | Raw-CDP-proto boundaries: screencast (`PageStartScreencast`/`PageScreencastFrame`/`…Ack`), downloads (Browser domain `BrowserDownloadWillBegin/Progress`, `BrowserSetDownloadBehavior`), input (`InputDispatchMouseEvent/KeyEvent/InsertText`); exact versions | MEDIUM→HIGH (peer-confirmed via IRC; final names in STACK.md) |

*Confidence key:* HIGH = authoritative spec or official docs / peer-confirmed;
MEDIUM = corroborated secondary; LOW = single unverified source (none relied on
for structural claims).
