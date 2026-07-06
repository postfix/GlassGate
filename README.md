# GlassGate

GlassGate is a proof-of-concept server-side browser gateway for JS-heavy websites.
It launches a fresh Chromium profile per session, renders the target website on the
server, streams browser frames to a thin HTML client over WebSocket, and forwards
user input back through Rod/CDP. The local browser acts only as a terminal.
Target-site JavaScript, cookies, storage, tracking, and downloads remain inside the
server-controlled browser session.

> **POC, not a production security boundary.** One server, localhost / trusted
> network, anonymous ephemeral sessions. See `SPEC.md` §7 and
> `.planning/MILESTONE-AUDIT.md`.

## Prerequisites

| Requirement | Notes |
|---|---|
| **Go 1.26+** | Build toolchain |
| **Chromium** | `/usr/bin/chromium` or `/usr/bin/google-chrome` (v149+; `--headless=new` supported) |
| **X display** (if headful) | `DISPLAY=:0` or `xvfb-run`; only needed without `--headless` |

## Quick start

```bash
cd ~/go/src/github.com/postfix/GlassGate

# Build
go build -o ssbp ./cmd/ssbp

# Run (headless — no display needed)
./ssbp --headless --listen 127.0.0.1:8080

# Open the client
open http://127.0.0.1:8080/
```

Click **"New session"**, type a URL in the URL bar (e.g. `example.com`), press **Go**.
The remote page renders in the canvas. Click, scroll, type — input is forwarded to
the server-side Chromium.

**If port 8080 is occupied**, pick a free one:

```bash
./ssbp --headless --listen 127.0.0.1:18099
```

## CLI flags

```
./ssbp --help
```

| Flag | Default | Purpose |
|---|---|---|
| `--listen <host:port>` | `127.0.0.1:8080` | HTTP listen address |
| `--headless` | `false` | Run Chromium headless (`--headless=new`) |
| `--chromium <path>` | `/usr/bin/chromium` | Path to the Chromium binary |
| `--config <path>` | `configs/ssbp.yaml` | YAML config file (optional — absent = built-in defaults) |
| `--allow-private-targets` | `false` | **Dev only**: allow navigation to private/loopback IPs (disables SSRF blocking) |
| `--no-sandbox` | `false` | **Dev only**: disable Chromium sandbox (locked-down hosts) |

## Config file (optional)

A config file is **optional** — the server runs with built-in defaults if absent.
Edit `configs/ssbp.yaml` or pass `--config /path/to/your.yaml`:

```yaml
server:
  listen_addr: "127.0.0.1:8080"

browser:
  chromium_path: "/usr/bin/chromium"
  default_width: 1366
  default_height: 768
  headless: false

sessions:
  root_dir: "/tmp/ssbp/sessions"
  idle_timeout: "10m"        # close if no input for 10 min
  absolute_timeout: "60m"    # hard cap on session lifetime
  disconnect_grace: "30s"    # keep browser alive 30s after WS disconnect (refresh survives)

streaming:
  format: "jpeg"
  quality: 70                # JPEG quality 60–75
  max_fps: 15                # frame rate cap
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
  mode: "quarantine"         # "quarantine" (save server-side) or "block" (cancel)
  max_file_size_mb: 100

security:
  allow_private_targets: false   # SSRF protection: block private IPs
  allowed_schemes: [http, https]
```

**Precedence:** built-in defaults → YAML config → CLI flags (flags win).

## Using the client

- Type a URL in the **URL bar** (e.g. `example.com`) and press **Go**.
- **Click**, **scroll**, **type** — forwarded to the remote page.
- **Back / Forward / Reload** — toolbar buttons drive the remote browser.
- **Ctrl+L** — focuses the local URL bar (does not reach the remote page).
- **Downloads** — quarantined server-side; you see a notification in the
  **Downloads** panel but no file reaches your local machine.

## Debug endpoints

| Endpoint | Method | Purpose |
|---|---|---|
| `/debug/sessions` | GET | List active sessions (JSON: id, timestamps, profile_dir) |
| `/debug/kill/{session_id}` | POST | Force-kill a session |

```bash
curl http://127.0.0.1:8080/debug/sessions | python3 -m json.tool
curl -X POST http://127.0.0.1:8080/debug/kill/s_01KWS6...
```

## Tests

```bash
# All tests (incl. real headless Chromium, race detector)
go test ./... -race

# SSRF adversarial suite
go test ./internal/browser/ -run Guard -v

# Screencast integration
go test ./internal/stream/ -run Screencast -v

# Session lifecycle
go test ./internal/session/ -run 'Idle|Grace|Sweep|Goroutine|Concurrent' -v
```

Integration tests spawn a **real headless Chromium** and are time-bounded. They
`t.Skip` if the Chromium binary is absent.

## Session lifecycle

- **Create** (`GET /session/new`): mints a ULID session ID, launches a fresh
  isolated Chromium with its own `--user-data-dir` under
  `/tmp/ssbp/sessions/{id}/profile`.
- **Active**: WebSocket at `/ws/{id}` streams frames; input forwarded; URL/title/
  status events pushed to the client.
- **Timeouts**: idle (10 min, no activity) → close; absolute (60 min hard cap) →
  close; disconnect grace (30 s after WS disconnect — a tab refresh survives) → close.
- **Close**: kills the Chromium process tree, deletes the profile + download dirs,
  deregisters the session.
- **Startup sweep**: on server start, stale session dirs from a previous crash are
  removed.

## Stop

`Ctrl+C` — graceful shutdown (SIGINT/SIGTERM). Active sessions are torn down,
Chromium processes killed, dirs deleted.

## Architecture

```
cmd/ssbp/         composition root: config → logger → manager → server
internal/
  config/         YAML + CLI flag config; precedence: defaults → YAML → flags
  log/            slog JSON structured logging
  server/         HTTP routes (stdlib ServeMux) + WebSocket (single-writer pump)
  session/        session registry + lifecycle: Create, Close, sweeper, orphan sweep
  browser/        Rod/CDP: launcher, navigation, SSRF guard (HijackRequests), downloads
  stream/         CDP screencast: frame-ack, FPS cap, latest-wins backpressure
  input/          raw CDP input: mouse, keyboard (insert_text), resize
  download/       Browser-domain download manager: quarantine/block, metadata-only
  security/       URL normalization + scheme allow-list + private-IP/SSRF classification
web/              thin client (go:embed): index.html, browser.html, client.js, style.css
configs/          default ssbp.yaml
```

**Stack:** Go 1.26 · [go-rod/rod](https://github.com/go-rod/rod) v0.116.2 ·
[coder/websocket](https://github.com/coder/websocket) v1.8.15 ·
[yaml.v3](https://gopkg.in/yaml.v3) · [oklog/ulid](https://github.com/oklog/ulid) v2 ·
stdlib `flag` + `log/slog` + `net/http`.

See `docs/ARCHITECTURE.md` for details and `SPEC.md` for the full specification.

## Accepted POC limitations

SSRF DNS-rebinding TOCTOU · WS origin check disabled · no audio/WebRTC · no file
upload · no clipboard sync · no multi-tab · no crash recovery · no server-compromise
isolation. See `SPEC.md` §21 and `.planning/MILESTONE-AUDIT.md`.

## License

See `LICENSE`.