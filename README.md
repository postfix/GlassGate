# GlassGate

GlassGate is a proof-of-concept server-side browser gateway for JS-heavy websites.
It launches a per-session Chromium (isolated context — process-per-session or a
shared process with per-session incognito contexts), renders the target website
on the server, streams browser frames to a thin HTML client over WebSocket by
default (ws-binary JPEG; tile and base64 also selectable), with an opt-in
WebRTC/VP8 path for video, and
forwards user input back through Rod/CDP. The local browser acts only as a
terminal. Target-site JavaScript, cookies, storage, tracking, and downloads
remain inside the server-controlled browser session. **v3.0** adds optional,
off-by-default session persistence: a returning client's cookies + per-origin
localStorage can be restored from an encrypted store keyed by an opaque token.

> **POC, not a production security boundary.** One server, localhost / trusted
> network, anonymous sessions (no accounts). See `SPEC.md` §7,
> `.planning/MILESTONE-AUDIT.md`, and `docs/persistence-threat-model.md` (if
> persistence is enabled).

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

> **Full reference:** every flag, transport profile, and YAML key — with defaults
> and validation — is documented in [`docs/CONFIGURATION.md`](docs/CONFIGURATION.md).
> The table below is the common subset.

| Flag | Default | Purpose |
|---|---|---|
| `--listen <host:port>` | `127.0.0.1:8080` | HTTP listen address |
| `--headless` | `false` | Run Chromium headless (`--headless=new`) |
| `--chromium <path>` | `/usr/bin/chromium` | Path to the Chromium binary |
| `--config <path>` | `configs/ssbp.yaml` | YAML config file (optional — absent = built-in defaults) |
| `--isolation <mode>` | `shared` | Per-session browser isolation: `shared` (one process, N incognito contexts — resource-efficient) or `process` (one process per session — stronger crash isolation) |
| `--transport <mode>` | `ws-binary` | Transport profile: `ws-binary` (default, v4.1 — full-frame JPEG over WS; lowest server CPU), `ws-base64`, `auto`, `tile` (dirty-tile; with `--webrtc=true` hands sustained video off to WebRTC/VP8), or `dom` (opt-in DOM tier, v7.0 — inert reconstructed DOM; auto-falls back to pixels). Full profile guide: [`docs/CONFIGURATION.md`](docs/CONFIGURATION.md) |
| `--dom-fallback` | `true` | Automatic DOM→pixel fallback on NO-GO content (canvas/video/cross-origin). `--dom-fallback=false` keeps a `--transport dom` session on the DOM tier (degraded fidelity accepted; the DOS-01 over-cap memory guard still swaps) |
| `--codec <fmt>` | `jpeg` | Frame codec: `jpeg` or `webp` (webp requires a cgo build) |
| `--quality <1-100>` | `70` | Encoder quality (JPEG + WebP) |
| `--max-fps <n>` | `15` | Max delivered frames per second (0 = uncapped) |
| `--webrtc` | `false` | Opt-in WebRTC VP8 path (`--webrtc=true` to enable; auto-negotiated as the active transport unless `--transport tile`, where it is the adaptive video hand-off) |
| `--webrtc-bitrate <kbps>` | `6000` | WebRTC VP8 target bitrate |
| `--webrtc-keyframe-sec <n>` | `2` | Max seconds between WebRTC keyframes |
| `--allow-private-targets` | `false` | **Dev only**: allow navigation to private/loopback IPs (disables SSRF blocking) |
| `--no-sandbox` | `false` | **Dev only**: disable Chromium sandbox (locked-down hosts) |
| `--metrics` | `false` | Enable per-session performance metrics (`/debug/metrics`) |
| `--debug` | `false` | **Dev only**: enable the credential-bearing session-debug panel (`/debug/persistence`, `/debug/`) — exposes raw persisted cookies/localStorage values; never enable off a trusted local host |
| `--start-url <url>` | `https://www.bbc.com` | Kiosk URL opened at session start |
| `--clipboard` | `true` | Transparent clipboard bridge (v5.0); EFFECTIVE only under `--isolation process` |

## Config file (optional)

> **Complete config surface** (all transport-profile knobs — `tile_*`, `dom_*`,
> `video_mode_*` — plus `asset_proxy`, `metrics`, `clipboard`, `debug`, and every
> validation rule) lives in [`docs/CONFIGURATION.md`](docs/CONFIGURATION.md).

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
  isolation: "shared"       # "shared" (one process, N incognito contexts) or "process" (one process per session)

sessions:
  root_dir: "/tmp/ssbp/sessions"
  idle_timeout: "10m"        # close if no input for 10 min
  absolute_timeout: "60m"    # hard cap on session lifetime
  disconnect_grace: "30s"    # keep browser alive 30s after WS disconnect (refresh survives)
  snapshot_interval: "30s"   # periodic persistence snapshot cadence (only when persistence is on)

streaming:
  transport: "ws-binary"     # v4.1 default; tile | auto | ws-base64 | dom (opt-in DOM tier) also valid — see docs/CONFIGURATION.md
  format: "jpeg"
  quality: 70                # JPEG quality 60–75
  max_fps: 15                # frame rate cap
  drop_frames_when_slow: true
  # Transport-specific knobs (tile_*, dom_*, video_mode_*) are omitted here — see docs/CONFIGURATION.md.

webrtc:
  enabled: false             # v4.1: opt-in VP8 path (set true, or transport: auto, for the video path)
  bitrate_kbps: 6000         # per-session VP8 target bitrate (raised 2026-07-07: 2000 showed real quantization artifacts under sustained scroll motion)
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

persistence:                # v3.0 session persistence — OFF unless a key is set (env GLASSGATE_PERSIST_KEY or key_file)
  db_path: "/tmp/ssbp/persist.db"
  key_file: ""               # path to a 32-byte AES-256 key (hex/base64) — or set GLASSGATE_PERSIST_KEY
  ttl: "24h"                  # retention: rows older than this are purged
  max_states: 1000            # retention cap: keep the newest N states
  cookie_secure: false        # Secure flag on the restore-token cookie — MUST be true in production (TLS)
```

**Precedence:** built-in defaults → YAML config → CLI flags (flags win).

## Using the client

**Pure kiosk mode — no client-side URL bar or toolbar.** The client is
`<canvas>` + `<video>` + a status overlay, nothing else (`web/browser.html`).
There is no address bar, no Back/Forward/Reload buttons, and no Ctrl+L
shortcut — `client.js`'s own comment states it plainly: "No URL bar in kiosk
mode — all keys go to the remote page." The site is fixed by `--start-url`
(default `https://www.bbc.com`) at session start.

- **Click**, **scroll**, **type** — forwarded to the remote page as input
  events; **in-page navigation works** by clicking links within the loaded
  site, exactly as if you were driving that browser directly.
- **Downloads** — quarantined server-side; you see a notification in the
  **Downloads** panel but no file reaches your local machine.
- To open a *different* site, restart the server with a different
  `--start-url` (or `server.start_url` in the config file) — there is
  currently no in-session way to navigate to an arbitrary URL from the
  client.

## Debug endpoints

| Endpoint | Method | Purpose |
|---|---|---|
| `/debug/sessions` | GET | List active sessions (JSON: id, timestamps, profile_dir) |
| `/debug/kill/{session_id}` | POST | Force-kill a session |
| `/debug/metrics` | GET | Per-session performance snapshots (only when `--metrics`) |
| `/debug/persistence` | GET | **Only when `--debug`**: raw persisted state (cookies + localStorage values) per session — credential-bearing, local debugging only |
| `/debug/` | GET | **Only when `--debug`**: an HTML panel rendering `/debug/sessions` + `/debug/persistence` together |

```bash
curl http://127.0.0.1:8080/debug/sessions | python3 -m json.tool
curl -X POST http://127.0.0.1:8080/debug/kill/s_01KWS6...
# with --debug:
curl http://127.0.0.1:8080/debug/persistence | python3 -m json.tool
open http://127.0.0.1:8080/debug/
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

- **Create** (`GET /session/new`): mints a session ID, launches an isolated Chromium
  context (shared-mode incognito context or a dedicated process, per `browser.isolation`).
  If persistence is on and the client presents a known `ggrt` restore-token cookie,
  its prior cookies + localStorage are restored **before** the session is usable.
- **Active**: WebSocket at `/ws/{id}` streams frames (WebRTC or WS); input forwarded;
  URL/title/status events pushed to the client. If persistence is on, a periodic
  snapshot captures cookies + current-origin localStorage.
- **Timeouts**: idle (10 min, no activity) → close; absolute (60 min hard cap) →
  close; disconnect grace (30 s after WS disconnect — a tab refresh survives) → close.
- **Close**: if persistence is on and the browser is still live, captures the
  complete state (all origins) and persists it; then kills the Chromium
  process/disposes the incognito context, deletes the profile + download dirs,
  deregisters the session. A crash skips capture (last snapshot stands).
- **Startup sweep**: on server start, stale session dirs from a previous crash are
  removed.

## Stop

`Ctrl+C` — graceful shutdown (SIGINT/SIGTERM). Active sessions are torn down,
Chromium processes killed, dirs deleted.

## Architecture

```
cmd/ssbp/         composition root: config → logger → manager → persistence store (if keyed) → server
internal/
  config/         YAML + CLI flag config; precedence: defaults → YAML → flags
  log/            slog JSON structured logging
  server/         HTTP routes (stdlib ServeMux) + WebSocket (single-writer pump); restore-token cookie transport
  session/        session registry + lifecycle: Create/CreateWithToken, Close (+ persistence capture), sweeper, orphan sweep
  browser/        Rod/CDP: launcher (process mode) + shared (shared-mode incognito contexts), navigation, SSRF guard, downloads, state (capture/restore)
  browserstate/    the serializable BrowserState type (cookies + per-origin localStorage)
  persistence/     the Store seam: MemStore (tests) + SQLiteStore (pure-Go, AES-256-GCM at rest)
  stream/         CDP screencast: frame-ack, FPS cap, latest-wins backpressure
  webrtc/         per-session pion PeerConnection + VP8 track (coexists with the WS fallback)
  input/          raw CDP input: mouse, keyboard (insert_text), resize
  download/       Browser-domain download manager: quarantine/block, metadata-only
  security/       URL normalization + scheme allow-list + private-IP/SSRF classification
web/              thin client (go:embed): index.html, browser.html (+<video>), client.js, style.css
configs/          default ssbp.yaml
docs/             ARCHITECTURE.md, persistence-threat-model.md
```

**Stack:** Go 1.26 · [go-rod/rod](https://github.com/go-rod/rod) v0.116.2 ·
[coder/websocket](https://github.com/coder/websocket) v1.8.15 ·
[pion/webrtc/v4](https://github.com/pion/webrtc) v4.2.16 ·
[modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) v1.53.0 (pure-Go) ·
[yaml.v3](https://gopkg.in/yaml.v3) · [oklog/ulid](https://github.com/oklog/ulid) v2 ·
stdlib `flag` + `log/slog` + `net/http` + `crypto/{aes,cipher,rand,sha256}`.

See `docs/ARCHITECTURE.md` for details and `SPEC.md` for the full specification.

## Accepted POC limitations

SSRF DNS-rebinding TOCTOU · WS origin check disabled · WebRTC ICE exposes host
(local-IP) candidates · no file upload · no clipboard sync · no multi-tab · no
server-compromise isolation · shared-isolation-mode crash affects all sessions
(mitigated by persistence) · persistence key is co-located (not KMS-managed) ·
restore token is a bearer credential. See `SPEC.md` §21, `.planning/MILESTONE-AUDIT.md`,
and `docs/persistence-threat-model.md` (persistence threat model, if enabled).

## License

See `LICENSE`.