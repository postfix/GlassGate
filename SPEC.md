# Server-Side Browser Proxy POC Specification

## 1. Goal

Build a proof-of-concept server-side browser proxy that allows a user to browse JS-heavy websites through a thin client.
The target website runs entirely inside a server-side Chromium instance controlled by Go/Rod. The local user browser only receives rendered frames and sends navigation/input events back to the server.
The POC is not a production security boundary. It demonstrates the interaction model, browser lifecycle, rendering pipeline, and server-side control over downloads.

---

## 2. Core Concept

```text
User Browser
  └── Thin HTML client
        ├── Receives rendered browser frames
        ├── Displays them inside <canvas>
        ├── Captures mouse/keyboard/wheel/resize events
        └── Sends events to server over WebSocket

Go Server
  ├── Serves thin client
  ├── Creates browser session
  ├── Starts isolated Chromium profile per session
  ├── Controls Chromium through Rod/CDP
  ├── Streams rendered frames to client
  ├── Receives input events from client
  ├── Applies them to remote browser
  ├── Handles downloads on server side
  └── Kills browser after timeout or disconnect
```

The POC behaves like a primitive browser-in-browser system. (kiosk mode that opens the defined by cmd flag site "https://www.bbc.com" ) 

The client does **not** execute target website JavaScript.
The client does **not** receive target HTML directly.
The client does **not** directly download files from target websites.
The target website only interacts with server-side Chromium.
The clipboard synchronization betwen client-server

---

## 3. Non-Goals

This POC will not implement:

```text
authentication
multi-user accounts
container isolation
microVM isolation
production sandboxing
enterprise policy engine
DLP
malware scanning
WebRTC streaming
audio support
file upload passthrough
mobile touch optimization
censorship-resistance hardening
cluster deployment
persistent user profiles
```

These can be added later after the core browser-streaming loop works.

---

## 4. POC Security Assumptions

For the POC:

```text
one server
trusted local network or localhost deployment
anonymous sessions
random session ID used only for routing
new Chromium profile per session
browser killed after timeout
profile directory deleted after session end
downloads stored only on server side
no automatic forwarding of downloaded files to client
```

The POC protects the local endpoint from direct execution of remote website JavaScript and direct drive-by downloads.

However, it does **not** yet protect the server from browser compromise. That requires later containerization, syscall filtering, network policy, and stronger isolation.

---

## 5. Download Handling Model

Downloads happen inside server-side Chromium.
For the POC, all downloads are intercepted and handled by the server.

Default policy:

```text
download requested
  → save to server-side quarantine directory
  → do not auto-send to user
  → notify client that download was captured (as file downlaod)
  → expose metadata only:
        filename
        size
        MIME type if known
        source URL
        local quarantine ID
```

The POC should support two modes:

```text
BLOCK_ALL_DOWNLOADS
  - cancel all downloads
  - notify client

QUARANTINE_DOWNLOADS
  - allow download into server-controlled directory
  - never auto-open
  - never auto-forward to client
```

For POC default:

```text
QUARANTINE_DOWNLOADS
```

Example client event:

```json
{
  "type": "download_captured",
  "download_id": "dl_01J...",
  "filename": "invoice.pdf",
  "status": "quarantined"
}
```

No download release endpoint is required in the first POC.

---

## 6. Session Lifecycle

### 6.1 Session Creation

Client opens:

```text
GET /session/new
```

Server creates:

```text
session_id
temporary browser profile directory
Chromium process
Rod browser connection
initial blank page
WebSocket endpoint
timeout timer
```

Server redirects user to:

```text
/browser/{session_id}
```

or returns JSON:

```json
{
  "session_id": "s_01J...",
  "browser_url": "/browser/s_01J..."
}
```

### 6.2 Active Session

During active session:

```text
client connects to /ws/{session_id}
server starts screencast
client sends input events
server dispatches input into Chromium
server sends rendered frames
server sends URL/title/status updates
```

### 6.3 Session Termination

A session is terminated when:

```text
client disconnects and grace period expires
absolute session timeout expires
idle timeout expires
server receives explicit close command
Chromium crashes
```

Termination steps:

```text
stop screencast
close Rod page
kill Chromium process
delete temporary profile directory
delete non-needed temporary files
mark session closed
close WebSocket
```

---

## 7. Timeouts

POC defaults:

```text
idle timeout:       10 minutes
absolute timeout:   60 minutes
disconnect grace:   30 seconds
navigation timeout: 30 seconds
```

Definitions:

```text
idle timeout
  No input events or navigation commands from client.

absolute timeout
  Maximum lifetime of session regardless of activity.

disconnect grace
  Time to keep browser alive after WebSocket disconnect in case of refresh.

navigation timeout
  Maximum wait for navigation lifecycle event before reporting warning.
```

---

## 8. Browser Profile Model

Each session receives a fresh Chromium profile:

```text
/tmp/ssbp/sessions/{session_id}/profile
```

Profile properties:

```text
ephemeral
unique per session
not reused
deleted after session
no shared cookies
no shared localStorage
no shared cache
no shared extensions
```

Recommended Chromium flags for POC:

```text
--user-data-dir=/tmp/ssbp/sessions/{session_id}/profile
--no-first-run
--no-default-browser-check
--disable-popup-blocking=false
--disable-dev-shm-usage
--window-size=1366,768
```

Avoid disabling Chromium sandbox unless required by the local environment.

Do **not** use persistent Chrome user profiles.

---

## 9. Rendering Pipeline

For the POC, use CDP screencast.

```text
Chromium Page
  → CDP Page.startScreencast
  → server receives image frames
  → server forwards frames over WebSocket
  → client draws frames into canvas
  → client acknowledges frames
```

POC frame format:

```text
JPEG
quality: 60–75
max FPS: 10–20
```

Initial viewport:

```text
1366x768
device scale factor: 1
mobile emulation: disabled
```

Resize flow:

```text
client detects canvas/browser size
client sends resize event
server updates Chromium viewport
new frames match new viewport
```

---

## 10. Client UI

The thin client contains:

```text
URL bar
Back button
Forward button
Reload button
Canvas viewport
Connection status indicator
Basic download notification panel
```

Minimal HTML structure:

```html
<div id="toolbar">
  <button id="back">Back</button>
  <button id="forward">Forward</button>
  <button id="reload">Reload</button>
  <input id="url" />
  <button id="go">Go</button>
</div>

<canvas id="viewport"></canvas>

<div id="status"></div>
<div id="downloads"></div>
```

The client must not inject remote page HTML into the DOM.

The client only renders image frames.

---

## 11. WebSocket Protocol

Endpoint:

```text
GET /ws/{session_id}
```

Transport:

```text
WebSocket
JSON control messages
binary frame messages for images
```

Two possible frame strategies are acceptable for POC:

### Option A: JSON frame with base64 image

Simpler, slower.

```json
{
  "type": "frame",
  "seq": 42,
  "format": "jpeg",
  "width": 1366,
  "height": 768,
  "data": "/9j/4AAQSkZJRg..."
}
```

### Option B: JSON metadata + binary payload

Better.

```json
{
  "type": "frame_meta",
  "seq": 42,
  "format": "jpeg",
  "width": 1366,
  "height": 768,
  "bytes": 81422
}
```

Followed by binary JPEG message.

For first implementation, Option A is acceptable. For better performance, move to Option B.

---

## 12. Client-to-Server Events

### 12.1 Navigate

```json
{
  "type": "navigate",
  "url": "https://example.com"
}
```

Server behavior:

```text
normalize URL
add https:// if scheme missing
reject unsupported schemes
navigate remote Chromium page
send status update
```

Allowed schemes:

```text
http
https
```

Rejected schemes:

```text
file
ftp
data
javascript
chrome
chrome-extension
devtools
about except about:blank
```

### 12.2 Mouse Move

```json
{
  "type": "mouse_move",
  "x": 402,
  "y": 311
}
```

### 12.3 Mouse Down

```json
{
  "type": "mouse_down",
  "x": 402,
  "y": 311,
  "button": "left",
  "click_count": 1
}
```

### 12.4 Mouse Up

```json
{
  "type": "mouse_up",
  "x": 402,
  "y": 311,
  "button": "left",
  "click_count": 1
}
```

### 12.5 Wheel

```json
{
  "type": "wheel",
  "x": 402,
  "y": 311,
  "delta_x": 0,
  "delta_y": 530
}
```

### 12.6 Key Down

```json
{
  "type": "key_down",
  "key": "a",
  "code": "KeyA",
  "ctrl": false,
  "alt": false,
  "shift": false,
  "meta": false
}
```

### 12.7 Key Up

```json
{
  "type": "key_up",
  "key": "a",
  "code": "KeyA",
  "ctrl": false,
  "alt": false,
  "shift": false,
  "meta": false
}
```

### 12.8 Text Input

For reliable text entry, the client should also support explicit text insertion:

```json
{
  "type": "insert_text",
  "text": "hello@example.com"
}
```

This helps with keyboard layout, IME, Cyrillic, Ukrainian, Russian, and non-US keyboard problems.

### 12.9 Resize

```json
{
  "type": "resize",
  "width": 1440,
  "height": 900,
  "device_scale_factor": 1
}
```

### 12.10 Browser Commands

```json
{ "type": "back" }
{ "type": "forward" }
{ "type": "reload" }
{ "type": "stop" }
{ "type": "close_session" }
```

---

## 13. Server-to-Client Events

### 13.1 Status

```json
{
  "type": "status",
  "state": "connected"
}
```

Possible states:

```text
starting
connected
navigating
ready
error
closing
closed
```

### 13.2 URL Update

```json
{
  "type": "url",
  "url": "https://example.com/dashboard"
}
```

### 13.3 Title Update

```json
{
  "type": "title",
  "title": "Example Dashboard"
}
```

### 13.4 Navigation Error

```json
{
  "type": "navigation_error",
  "url": "https://example.com",
  "error": "timeout"
}
```

### 13.5 Download Captured

```json
{
  "type": "download_captured",
  "download_id": "dl_01J...",
  "filename": "file.zip",
  "status": "quarantined"
}
```

### 13.6 Download Blocked

```json
{
  "type": "download_blocked",
  "url": "https://example.com/file.exe",
  "reason": "download policy"
}
```

### 13.7 Browser Crash

```json
{
  "type": "browser_crashed",
  "message": "remote browser process exited"
}
```

---

## 14. Backend Components

### 14.1 HTTP Server

Responsibilities:

```text
serve static client files
create sessions
serve browser page
upgrade WebSocket
expose debug session list for development
```

Routes:

```text
GET  /
GET  /session/new
GET  /browser/{session_id}
GET  /ws/{session_id}
GET  /debug/sessions
POST /debug/kill/{session_id}
```

No authentication in POC.

---

### 14.2 Session Manager

Responsibilities:

```text
create session
lookup session
track active sessions
track last activity
enforce idle timeout
enforce absolute timeout
kill session
cleanup temporary directories
```

Session struct:

```go
type Session struct {
    ID              string
    CreatedAt       time.Time
    LastActivityAt  time.Time
    ExpiresAt        time.Time

    ProfileDir       string
    DownloadDir      string

    BrowserProcess   *exec.Cmd
    RodBrowser       *rod.Browser
    Page             *rod.Page

    WS               *websocket.Conn
    Closed           atomic.Bool

    Width            int
    Height           int
    DeviceScale      float64
}
```

---

### 14.3 Browser Launcher

Responsibilities:

```text
create profile dir
create download dir
launch Chromium
connect Rod
open initial page
configure viewport
configure download behavior
start screencast
```

Initial page:

```text
about:blank
```

Default viewport:

```text
1366x768
```

---

### 14.4 Input Dispatcher

Responsibilities:

```text
convert WebSocket input events to CDP input events
dispatch mouse move/down/up
dispatch wheel
dispatch key down/up
dispatch text insertion
handle browser commands
```

Coordinate rule:

```text
client canvas coordinates must map 1:1 to remote browser viewport coordinates
```

If the canvas is CSS-scaled, the client must translate coordinates before sending.

---

### 14.5 Screencast Streamer

Responsibilities:

```text
start CDP screencast
receive frames
send frames to WebSocket
acknowledge frames to CDP
drop frames if client is slow
limit FPS
stop on session close
```

Backpressure rule:

```text
if previous frame is still being sent, drop newer frame or keep only latest
```

The POC should prefer responsiveness over perfect frame delivery.

---

### 14.6 Download Manager

Responsibilities:

```text
configure Chromium download path
detect new downloads
assign download IDs
store metadata
notify client
optionally block downloads
```

Directory layout:

```text
/tmp/ssbp/sessions/{session_id}/downloads/
```

Metadata:

```go
type Download struct {
    ID        string
    SessionID string
    URL       string
    Filename  string
    Path      string
    Size      int64
    CreatedAt time.Time
    Status    string
}
```

POC statuses:

```text
blocked
downloading
quarantined
failed
```

No automatic release to client.

---

## 15. URL Normalization and Safety

When user enters:

```text
example.com
```

Server converts to:

```text
https://example.com
```

Rules:

```text
trim whitespace
reject empty URL
reject control characters
reject unsupported schemes
allow only http/https
optional: block localhost and private IP ranges
optional: block metadata IPs such as 169.254.169.254
```

For POC, private IP blocking should be enabled by default to avoid the remote browser becoming an SSRF tool.

Blocked address ranges:

```text
127.0.0.0/8
10.0.0.0/8
172.16.0.0/12
192.168.0.0/16
169.254.0.0/16
::1/128
fc00::/7
fe80::/10
```

Allow override only with explicit development flag:

```text
--allow-private-targets
```

---

## 16. Logging

POC logs should be simple structured logs.

Log events:

```text
session_created
browser_started
client_connected
navigate_requested
navigation_finished
navigation_failed
download_blocked
download_captured
client_disconnected
session_timeout
browser_killed
profile_deleted
session_closed
```

Example:

```json
{
  "event": "navigate_requested",
  "session_id": "s_01J...",
  "url": "https://example.com",
  "ts": "2026-07-05T10:20:00Z"
}
```

Do not log typed passwords or full form contents.

---

## 17. Configuration

Config file:

```yaml
server:
  listen_addr: "127.0.0.1:8080"

browser:
  chromium_path: "/usr/bin/chromium"
  default_width: 1366
  default_height: 768
  default_device_scale: 1
  headless: false

sessions:
  root_dir: "/tmp/ssbp/sessions"
  idle_timeout: "10m"
  absolute_timeout: "60m"
  disconnect_grace: "30s"

streaming:
  format: "jpeg"
  quality: 70
  max_fps: 15
  drop_frames_when_slow: true

webrtc:
  enabled: true              # negotiated VP8 path (coexists with the WS fallback)
  bitrate_kbps: 2000         # per-session VP8 target bitrate
  keyframe_interval_sec: 2   # max seconds between keyframes
  max_sessions: 4            # concurrent-WebRTC cap; over-cap sheds to ws-binary
  keepalive_interval: "1s"   # re-encode cadence so a static page stays live

ui:
  show_connection_indicator: true   # top-left connection status overlay (default on)

downloads:
  mode: "quarantine"
  max_file_size_mb: 100

security:
  allow_private_targets: false
  allowed_schemes:
    - "http"
    - "https"
```

CLI override examples:

```text
ssbp --listen 127.0.0.1:8080
ssbp --chromium /usr/bin/google-chrome
ssbp --headless=false
ssbp --allow-private-targets
```

---

## 18. Suggested Project Layout

```text
ssbp/
  cmd/
    ssbp/
      main.go

  internal/
    server/
      http.go
      routes.go
      websocket.go

    session/
      manager.go
      session.go
      cleanup.go

    browser/
      launcher.go
      rod.go
      viewport.go
      navigation.go

    stream/
      screencast.go
      frames.go

    input/
      dispatcher.go
      mouse.go
      keyboard.go

    download/
      manager.go
      metadata.go

    security/
      urlcheck.go
      privateip.go

    config/
      config.go

    log/
      log.go

  web/
    index.html
    browser.html
    client.js
    style.css

  configs/
    ssbp.yaml

  README.md
```

---

## 19. POC Implementation Sequence

### Step 1: Basic Server

Implement:

```text
GET /
GET /session/new
GET /browser/{session_id}
GET /ws/{session_id}
```

Acceptance:

```text
user can open local web UI
server creates random session ID
browser page connects to WebSocket
```

---

### Step 2: Launch Chromium Per Session

Implement:

```text
new profile dir per session
Chromium launch
Rod connect
initial page open
timeout cleanup
```

Acceptance:

```text
each session starts independent Chromium
cookies are not shared between sessions
browser process is killed after timeout
profile directory is deleted
```

---

### Step 3: Navigation

Implement:

```text
URL bar
navigate message
server-side URL normalization
Rod page navigation
URL/title updates
```

Acceptance:

```text
typing example.com navigates remote browser to https://example.com
client receives current URL and page title
unsupported schemes are rejected
```

---

### Step 4: Screencast

Implement:

```text
CDP screencast
frame forwarding over WebSocket
canvas rendering
frame ack
basic FPS cap
```

Acceptance:

```text
remote page is visible in client canvas
page updates after navigation
server does not crash if client is slow
```

---

### Step 5: Mouse Input

Implement:

```text
mouse move
mouse down
mouse up
wheel
coordinate mapping
```

Acceptance:

```text
user can click links
user can scroll pages
user can interact with buttons
```

---

### Step 6: Keyboard Input

Implement:

```text
key down
key up
insert text
basic shortcuts
```

Acceptance:

```text
user can type into input fields
Enter works
Backspace works
Ctrl+L focuses local URL bar, not remote page
text insertion works for non-English text
```

---

### Step 7: Resize

Implement:

```text
client viewport measurement
resize event
server viewport update
canvas redraw
```

Acceptance:

```text
remote browser follows client viewport size
click coordinates remain correct after resize
```

---

### Step 8: Downloads

Implement:

```text
server-side download directory
download behavior config
download metadata tracking
client notification
no automatic client download
```

Acceptance:

```text
download from remote page does not download to local machine
server captures or blocks it
client sees notification
file remains only in server quarantine directory
```

---

### Step 9: Cleanup Reliability

Implement:

```text
idle timeout
absolute timeout
disconnect grace
process kill
directory deletion
orphan cleanup on startup
```

Acceptance:

```text
closing browser tab eventually kills Chromium
stale sessions are removed
server restart cleans old session dirs
```

---

## 20. MVP Acceptance Criteria

The POC is successful when:

```text
1. User opens local web client.
2. User creates a new session.
3. Server launches fresh Chromium profile.
4. User navigates to a JS-heavy website.
5. Website JS runs only inside server-side Chromium.
6. User sees rendered page in canvas.
7. User can click, scroll, type, and navigate.
8. Downloads do not reach local browser automatically.
9. Downloads are blocked or quarantined server-side.
10. Browser is killed after timeout.
11. Profile directory is deleted after session.
```

---

## 21. Known POC Limitations

Expected limitations:

```text
higher latency than local browsing
no audio
no video optimization
CDP screencast not production-grade
no GPU acceleration tuning
keyboard layout bugs likely
copy/paste not implemented
file upload not implemented
no multi-tab UI
no browser crash recovery
no server compromise isolation
no production abuse controls
```

These are acceptable for the first POC.

---

## 22. Future Production Direction

After POC, production evolution should be:

```text
replace CDP screencast with WebRTC video streaming
add container or microVM per session
add authentication
add user/session policy engine
add malware scanning for quarantined downloads
add optional safe file release workflow
add upload policy
add clipboard policy
add audit logging
add horizontal worker pool
add egress routing by region
add admin UI
add abuse/rate controls
```

The long-term product is not a CGI proxy. It is a secure remote browser gateway.

---

## 23. Final POC Principle

The local browser is only a terminal.
The server-side Chromium is the real browser.
The target website never sends executable application code to the local endpoint.

All dangerous activity — JavaScript execution, downloads, tracking, browser exploits, and web storage — happens inside the server-controlled browser session.

