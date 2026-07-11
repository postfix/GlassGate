# GlassGate — Configuration & Transport Profiles

The complete reference for the `ssbp` server: every **transport profile**, every
YAML config key, and every CLI flag. This is the authoritative surface — the
source of truth is `internal/config/config.go` (`Defaults()` + `Load()`); this
document mirrors it.

## How configuration is resolved

Three layers, lowest precedence first:

```
built-in defaults  →  YAML config file (if present)  →  CLI flags (explicitly set)
```

- **Defaults** (`config.Defaults()`) make the server fully runnable with no file
  and no flags.
- **YAML** overlays whatever keys it sets. A missing config file is **not** an
  error — the server runs on defaults alone. Default path: `configs/ssbp.yaml`
  (override with `--config`).
- **CLI flags** win, but only the flags **explicitly present** on the command
  line override (unset flags do not clobber YAML/defaults).

Operator-facing values **fail loud**: a mistyped `--transport`, an out-of-range
quality, or a broken hysteresis band is a hard load error, never a silent
fallback. See [Validation](#validation-fail-loud) below.

---

## Transport profiles

A *transport profile* is the wire format the server uses to stream the
server-side page to the thin client. Select one with `streaming.transport`
(YAML) or `--transport` (CLI). Five profiles exist; **`ws-binary` is the default**
(since v4.1). Four are **pixel** transports (they ship rendered pixels — the
client only ever sees images); **`dom`** is a distinct *non-pixel* surface
(reconstructed inert DOM). All pixel transports share one `FrameSink` seam, so
switching among them is a sink swap, never a protocol change.

| Profile | Kind | Wire format | Default? | Best for |
|---|---|---|---|---|
| `ws-binary` | pixel | full-frame JPEG over WS, **binary** | **yes** (v4.1) | general browsing — lowest server CPU |
| `ws-base64` | pixel | full-frame JPEG over WS, **base64** | no | max compatibility / debugging fallback |
| `auto` | pixel | start `ws-base64`, upgrade to `ws-binary` on client select | no | let the client negotiate the best it can decode |
| `tile` | pixel | dirty-tile diff (PNG/JPEG/WebP tiles) | no (was default in v4.0) | static/text-heavy pages needing high fidelity |
| `dom` | **DOM** | inert serialized DOM + incremental mutations | no (opt-in, v7.0) | GO/HYBRID document content; auto-falls back to pixels |

Run one line per profile (headless, ephemeral loopback port — never `:8080` if occupied):

```bash
./ssbp --headless --listen 127.0.0.1:18099 --transport ws-binary   # default
./ssbp --headless --listen 127.0.0.1:18099 --transport ws-base64
./ssbp --headless --listen 127.0.0.1:18099 --transport auto
./ssbp --headless --listen 127.0.0.1:18099 --transport tile
./ssbp --headless --listen 127.0.0.1:18099 --transport tile --webrtc          # tile + adaptive video hand-off
./ssbp --headless --listen 127.0.0.1:18099 --transport dom                    # opt-in DOM tier
```

### `ws-binary` — default (v4.1)

Full-frame JPEG delivered as **binary** WebSocket messages. Chosen as the default
because it has near-identical quality/bandwidth/jitter to `tile` for interactive
browsing but far lower server CPU (~0.004 ms/frame marshal vs ~35 ms for tile).
Applicable knobs: `streaming.{format, quality, max_fps, drop_frames_when_slow}`.

### `ws-base64` — the working fallback (Option A)

Full-frame JPEG **base64-encoded** over WS. ~33% more wire bytes than binary, but
the most universally decodable. This is the always-available baseline the other
WS modes fall back to.

### `auto` — client-negotiated

Starts on `ws-base64` and upgrades to `ws-binary` when the client advertises it
can decode binary frames. If `webrtc.enabled`, `auto` also auto-negotiates the
WebRTC/VP8 video path as the active transport (see [WebRTC](#webrtc-the-media-path)).

### `tile` — dirty-tile transport (v4.0)

KasmVNC-inspired: capture near-lossless, split into fixed 256×256 tiles, FNV-1a
hash each tile, diff against the previous frame, and re-encode only the *changed*
tiles — **lossless PNG** for ≤256-colour text/UI, **lossy JPEG (or optional WebP)**
for photos — packed into one wire envelope the client composites onto a canvas.
When `--webrtc=true`, a per-session adaptive detector hands sustained video off to
WebRTC/VP8 and reverts on settle (see [Adaptive video-mode](#adaptive-video-mode-tile--webrtc)).
Applicable knobs: all `streaming.tile_*` and `streaming.video_mode_*` keys.

### `dom` — DOM transport (v7.0, opt-in)

**Opt-in** (`--transport dom`), a *coexisting* transport graduated to `main` in
v7.0 — the pixel paths stay byte-for-byte unchanged (invariant INV-11). Instead of
pixels, the server serializes its rendered DOM into **inert, script-free HTML/CSS**
and streams incremental mutations; the client reconstructs a live-looking DOM in a
**sandboxed iframe** (`allow-same-origin`, **no** `allow-scripts` — target-site JS
never runs client-side; invariant UI-02). Subresources (CSS/images/fonts) are
fetched through the server-side `/proxy` (SSRF-bounded, cookie-bearing).

It **fails safe to pixels**: a server-side, renderer-grounded NO-GO detector
transparently swaps the session to the pixel transport mid-session (no reconnect)
on canvas/WebGL, `<video>`, a viewport-dominating cross-origin iframe, a
serializer-blind closed shadow subtree, or heavy churn. Applicable knobs: all
`streaming.dom_*` keys. See `docs/ARCHITECTURE.md` → **"DOM Transport"** for the
full design, known gaps, and security posture.

This automatic content-class fallback is **on by default** and controlled by
`--dom-fallback` / `streaming.dom_fallback`. Pass **`--dom-fallback=false`** to keep
a DOM session on the DOM tier even on NO-GO content (accepting degraded fidelity — a
canvas/video shows as a blank/static box, a cross-origin embed as its inert
placeholder). The DOS-01 over-cap snapshot guard (an >8 MiB serialized DOM) is a
memory/DoS bound, **not** gated by this flag — it always swaps to pixels.

> The DOM tier is **operator-opt-in only**: `caps.dom` is advertised to the client
> *solely* when `--transport dom` is set, so a runtime user cannot stumble into it.

#### `--insecure` — DOM-only kiosk profile (reduced posture)

For a **trusted, non-hostile** thin-client kiosk where ~all content is DOM-friendly and
Chromium memory matters, `--insecure` / `insecure: true` (default **off**) selects a
DOM-ONLY profile: it **forces `--transport dom`** (a conflicting explicit `--transport`
is a load error) and **removes the pixel path entirely** — the NO-GO detector never
starts, so neither the content-class swap **nor** the DOS-01 over-cap swap fires, and
the pixel-transport caps (`binary`/`base64`/`tile`/`webrtc`) are **not advertised**. The
8 MiB heap bound still holds: an over-cap DOM is **dropped, never rendered** (a fidelity
degrade, not a weakened DoS bound). The name warns the operator: NO-GO content
(canvas/WebGL/`<video>`/closed-shadow) renders **degraded** instead of failing safe to
pixels, and the reconstruction attack surface is engaged for all content — a loud
startup `WARN` logs the active profile. Isolation is unchanged (default `shared` = one
ephemeral per-session incognito context, still fully isolated); DOM copy-out **and**
paste-in work under `shared`, so the kiosk keeps a working clipboard without
`--isolation process`.

### WebRTC — the media path

WebRTC is **not** a `--transport` value; it is an orthogonal media path
(`webrtc.enabled` / `--webrtc`), **OFF by default** since v4.1. A per-session
`pion` PeerConnection carries a VP8 video track (server-side JPEG→VP8 transcode),
coexisting with the WS transport as the always-available fallback.

- With `--transport tile --webrtc`: WebRTC is the **adaptive video hand-off**
  target — the tile session switches to it on sustained video and reverts on settle.
- With `--transport auto --webrtc` (or a non-`tile` WS mode + `--webrtc`): the
  client **auto-negotiates** WebRTC as the active transport.
- Over-cap sessions (`webrtc.max_sessions`, default 4) shed to `ws-binary`.

#### Adaptive video-mode (tile + WebRTC)

Inert unless `transport == "tile"` **and** `webrtc.enabled`. A detector enters
"video mode" on sustained near-cap produced-FPS **and** large changed-tile area,
and exits once motion settles. Separate ENTER/EXIT thresholds + dwell times give
hysteresis (no flap). Tuned via `streaming.video_mode_*`; the contract requires
`enter_fps > exit_fps` and `enter_area > exit_area`.

---

## Config file reference (YAML)

Every top-level section maps to one nested struct in `config.go`. `configs/ssbp.yaml`
is the shipped default file. Types: `dur` = Go duration string (`"10m"`, `"30s"`);
`bool`/`int`/`float`/`string` as written. "CLI" = the flag that overrides the key
(— = YAML-only, no flag).

### `server`

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `listen_addr` | string | `127.0.0.1:8080` | `--listen` | HTTP listen address (`host:port`) |
| `start_url` | string | `https://www.bbc.com` | `--start-url` | Kiosk URL opened at session start |

### `browser`

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `chromium_path` | string | `/usr/bin/chromium` | `--chromium` | Path to the Chromium binary |
| `default_width` | int | `1366` | — | Initial viewport width |
| `default_height` | int | `768` | — | Initial viewport height |
| `default_device_scale` | float | `1` | — | Device pixel ratio |
| `headless` | bool | `false` | `--headless` | Run Chromium headless (`--headless=new`) |
| `no_sandbox` | bool | `false` | `--no-sandbox` | **Dev only** — disable the Chromium sandbox (locked-down hosts) |
| `isolation` | string | `shared` | `--isolation` | `shared` (one process, N incognito contexts) or `process` (one process per session — stronger crash isolation; required for an effective clipboard) |

### `sessions`

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `root_dir` | string | `/tmp/ssbp/sessions` | — | Per-session profile/download dir root |
| `idle_timeout` | dur | `10m` | — | Close after no input for this long |
| `absolute_timeout` | dur | `60m` | — | Hard cap on session lifetime |
| `disconnect_grace` | dur | `30s` | — | Keep the browser alive this long after WS disconnect (a tab refresh survives) |
| `snapshot_interval` | dur | `30s` | — | Periodic persistence-snapshot cadence (only when persistence is on) |

### `streaming`

| Key | Type | Default | CLI | Applies to | Meaning |
|---|---|---|---|---|---|
| `transport` | string | `ws-binary` | `--transport` | all | Transport profile: `auto`/`ws-binary`/`ws-base64`/`tile`/`dom` |
| `format` | string | `jpeg` | `--codec` | pixel | Frame codec: `jpeg`, or `webp` (**cgo build only**) |
| `quality` | int | `70` | `--quality` | pixel | Encoder quality 1..100 (JPEG + WebP) |
| `max_fps` | int | `15` | `--max-fps` | pixel | Max delivered FPS (0 = uncapped) |
| `drop_frames_when_slow` | bool | `true` | — | pixel | Latest-wins backpressure when the client is slow |
| `tile_capture_format` | string | `png` | `--tile-capture-format` | `tile` | Near-lossless capture format: `png` or `jpeg` |
| `tile_capture_quality` | int | `95` | `--tile-capture-quality` | `tile` | JPEG capture quality 1..100 (only when capture format is `jpeg`) |
| `tile_lossy_format` | string | `jpeg` | `--tile-lossy-format` | `tile` | Per-tile >256-colour encoder: `jpeg` or `webp` (webp needs cgo; falls back to jpeg cgo-free) |
| `tile_refresh_frames` | int | `60` | `--tile-refresh-frames` | `tile` | Full-tile refresh every N frames (WIRE-05 self-heal; 0 = off) |
| `tile_refresh_interval` | dur | `2s` | `--tile-refresh-interval` | `tile` | Full-tile refresh at least every T (0 = off) |
| `dom_resnapshot_interval` | dur | `5s` (0 → producer default) | — | `dom` | Periodic full rrweb re-snapshot cadence (REL-01 self-heal) |
| `dom_deflate` | bool | `true` | — | `dom` | Payload-only raw-DEFLATE of the initial `dom_snapshot` (LOAD-01); pixel wire untouched (INV-11) |
| `dom_fallback_dwell` | dur | `1.5s` | — | `dom` | Hysteresis dwell before the automatic DOM→pixel fallback latches (HYBRID-03) |
| `dom_resnapshot_burst` | int | `8` | — | `dom` | Token-bucket capacity for client-driven `dom_resnapshot` recovery (DOS-02; ≥1) |
| `dom_fallback` | bool | `true` | `--dom-fallback` | `dom` | Automatic DOM→pixel fallback on a NO-GO content-class (canvas/video/cross-origin/closed-shadow). `false` keeps the DOM tier engaged (degraded fidelity accepted); the DOS-01 over-cap memory guard is NOT gated by it (HYBRID-03) |
| `video_mode_enter_fps` | float | `10` | `--video-mode-enter-fps` | `tile`+webrtc | Produced-FPS to ENTER video mode |
| `video_mode_exit_fps` | float | `4` | `--video-mode-exit-fps` | `tile`+webrtc | Produced-FPS below which to EXIT (must be < enter) |
| `video_mode_enter_area` | float | `0.5` | `--video-mode-enter-area` | `tile`+webrtc | Changed-tile-area fraction 0..1 to ENTER |
| `video_mode_exit_area` | float | `0.15` | `--video-mode-exit-area` | `tile`+webrtc | Changed-tile-area fraction to EXIT (must be < enter) |
| `video_mode_enter_dwell` | dur | `1s` | `--video-mode-enter-dwell` | `tile`+webrtc | How long enter conditions must hold before hand-off |
| `video_mode_exit_dwell` | dur | `2s` | `--video-mode-exit-dwell` | `tile`+webrtc | How long an exit condition must hold before revert |

### `webrtc`

Media path (VP8), OFF by default. See [WebRTC](#webrtc-the-media-path).

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `enabled` | bool | `false` | `--webrtc` | Enable the negotiated WebRTC VP8 path (coexists with WS fallback) |
| `bitrate_kbps` | int | `6000` | `--webrtc-bitrate` | Per-session VP8 target bitrate (≥1) |
| `keyframe_interval_sec` | int | `2` | `--webrtc-keyframe-sec` | Max seconds between keyframes (≥1) |
| `max_sessions` | int | `4` | — | Concurrent-WebRTC cap; over-cap sheds to ws-binary (≥1) |
| `keepalive_interval` | dur | `1s` | — | Re-encode cadence so a static page's stream stays live (>0) |

### `asset_proxy`

DOM-transport `/proxy` server-side performance (ASSET-04). Inert on every pixel
transport. The ASSET-03 security hardening is unconditional and **not** gated here.

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `cache_enabled` | bool | `true` | — | Enable the process-wide LRU asset cache + per-origin cookie-header amortization |
| `cache_max_bytes` | int64 | `67108864` (64 MiB) | — | LRU byte cap for cached assets |

### `downloads`

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `mode` | string | `quarantine` | — | `quarantine` (save server-side) or `block` (cancel) |
| `max_file_size_mb` | int | `100` | — | Per-file download size cap |

### `security`

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `allow_private_targets` | bool | `false` | `--allow-private-targets` | **Dev only** — allow navigation to private/loopback IPs (disables SSRF blocking) |
| `allowed_schemes` | []string | `[http, https]` | — | URL scheme allow-list |

### `metrics`

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `enabled` | bool | `false` | `--metrics` | Per-session perf metrics (`/debug/metrics` + session-end summary log) |

### `ui`

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `show_connection_indicator` | bool | `true` | — | Top-left connection-status overlay (`connecting`/`connected`/`disconnected`); set false for a chromeless kiosk |

### `persistence`

v3.0 session persistence — **OFF unless a key is resolvable** (see
[Persistence key](#persistence-key-resolution)). `db_path`/`ttl`/`max_states`
apply only when on.

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `db_path` | string | `/tmp/ssbp/persist.db` | — | Encrypted SQLite store path |
| `key_file` | string | `""` | — | Path to a 32-byte AES-256 key (hex/base64); empty = env or OFF |
| `ttl` | dur | `24h` | — | Retention: rows older than this are purged (0 = no DB purge, but the `ggrt` cookie becomes session-scoped) |
| `max_states` | int | `1000` | — | Retention cap: keep the newest N states |
| `cookie_secure` | bool | `false` | — | `Secure` flag on the `ggrt` restore-token cookie — **MUST be true in production (TLS)** |

### `clipboard`

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `enabled` | bool | `true` | `--clipboard` | Transparent clipboard bridge (v5.0): copy-echo + the process-mode real-Ctrl+V paste. **EFFECTIVE only under `browser.isolation: process`** — inert under the default `shared` (a shared process-global clipboard buffer would leak a seed across sessions, INV-07). NOTE: DOM-transport **paste-in works under `shared` too** — it is typed via `insert_text` (no clipboard buffer), independent of this knob (see `docs/ARCHITECTURE.md` → "DOM-mode clipboard") |

### `debug`

| Key | Type | Default | CLI | Meaning |
|---|---|---|---|---|
| `enabled` | bool | `false` | `--debug` | **Dev only** — expose the credential-bearing `/debug/persistence` + `/debug/` panel (raw cookies + localStorage). Never enable off a trusted local host |

---

## CLI flag reference

Every flag `ssbp` accepts (`./ssbp --help`). Boolean flags may be written
`--flag` or `--flag=false`. A flag overrides YAML/defaults only when explicitly
present.

| Flag | Default | Config key | Purpose |
|---|---|---|---|
| `--config <path>` | `configs/ssbp.yaml` | — | YAML config path (absent = built-in defaults) |
| `--listen <host:port>` | `127.0.0.1:8080` | `server.listen_addr` | HTTP listen address |
| `--start-url <url>` | `https://www.bbc.com` | `server.start_url` | Kiosk URL opened at session start |
| `--chromium <path>` | `/usr/bin/chromium` | `browser.chromium_path` | Chromium binary path |
| `--headless` | `false` | `browser.headless` | Run Chromium headless |
| `--no-sandbox` | `false` | `browser.no_sandbox` | **Dev only** — disable the Chromium sandbox |
| `--isolation <mode>` | `shared` | `browser.isolation` | `shared` or `process` |
| `--transport <mode>` | `ws-binary` | `streaming.transport` | `auto`/`ws-binary`/`ws-base64`/`tile`/`dom` |
| `--dom-fallback` | `true` | `streaming.dom_fallback` | Automatic DOM→pixel fallback on NO-GO content; `--dom-fallback=false` keeps the DOM tier engaged (the DOS-01 over-cap guard still swaps) |
| `--insecure` | `false` | `insecure` | **DOM-only kiosk profile (reduced posture)** — forces `--transport dom`, disables ALL pixel fallback (content-class + DOS-01 over-cap → dropped, not swapped), advertises no non-DOM caps; conflicting explicit `--transport` is a load error. Trusted/non-hostile deployments only (startup `WARN`) |
| `--codec <fmt>` | `jpeg` | `streaming.format` | `jpeg` or `webp` (webp needs cgo) |
| `--quality <1-100>` | `70` | `streaming.quality` | Encoder quality |
| `--max-fps <n>` | `15` | `streaming.max_fps` | Max delivered FPS (0 = uncapped) |
| `--tile-capture-format <fmt>` | `png` | `streaming.tile_capture_format` | `png` or `jpeg` (tile) |
| `--tile-capture-quality <n>` | `95` | `streaming.tile_capture_quality` | JPEG capture quality (tile, jpeg capture) |
| `--tile-lossy-format <fmt>` | `jpeg` | `streaming.tile_lossy_format` | `jpeg` or `webp` (tile) |
| `--tile-refresh-frames <n>` | `60` | `streaming.tile_refresh_frames` | Full-tile refresh every N frames (0 = off) |
| `--tile-refresh-interval <dur>` | `2s` | `streaming.tile_refresh_interval` | Full-tile refresh interval (0 = off) |
| `--video-mode-enter-fps <f>` | `10` | `streaming.video_mode_enter_fps` | Adaptive: ENTER-video produced-FPS |
| `--video-mode-exit-fps <f>` | `4` | `streaming.video_mode_exit_fps` | Adaptive: EXIT-video produced-FPS |
| `--video-mode-enter-area <f>` | `0.5` | `streaming.video_mode_enter_area` | Adaptive: ENTER changed-area fraction |
| `--video-mode-exit-area <f>` | `0.15` | `streaming.video_mode_exit_area` | Adaptive: EXIT changed-area fraction |
| `--video-mode-enter-dwell <dur>` | `1s` | `streaming.video_mode_enter_dwell` | Adaptive: ENTER dwell |
| `--video-mode-exit-dwell <dur>` | `2s` | `streaming.video_mode_exit_dwell` | Adaptive: EXIT dwell |
| `--webrtc` | `false` | `webrtc.enabled` | Opt-in WebRTC VP8 path (`--webrtc=false` to disable) |
| `--webrtc-bitrate <kbps>` | `6000` | `webrtc.bitrate_kbps` | WebRTC target bitrate |
| `--webrtc-keyframe-sec <n>` | `2` | `webrtc.keyframe_interval_sec` | Max seconds between keyframes |
| `--metrics` | `false` | `metrics.enabled` | Per-session performance metrics |
| `--clipboard` | `true` | `clipboard.enabled` | Clipboard bridge (effective only under `--isolation process`) |
| `--allow-private-targets` | `false` | `security.allow_private_targets` | **Dev only** — allow private/loopback IP navigation |
| `--debug` | `false` | `debug.enabled` | **Dev only** — credential-bearing debug panel |

> **DOM-transport tuning (`dom_resnapshot_interval`, `dom_deflate`,
> `dom_fallback_dwell`, `dom_resnapshot_burst`), asset-proxy, session timeouts,
> browser dims, downloads, `allowed_schemes`, `ui`, and persistence** have **no
> CLI flag** — set them in YAML.

---

## Persistence key resolution

Persistence is OFF unless a 32-byte AES-256 key is resolvable, in this order:

1. Environment: `GLASSGATE_PERSIST_KEY` (hex or base64).
2. `persistence.key_file` (path to a hex/base64 key).

No key → no store; the server runs in the default ephemeral posture. A
**configured-but-invalid** key **fails closed**: it logs loudly and runs
*without* persistence — never a plaintext write, never a crash.

---

## Validation (fail-loud)

`config.Load` rejects nonsensical operator input with a hard error at startup
(no silent degrade):

- `streaming.transport` ∈ `{auto, ws-binary, ws-base64, tile, dom}`.
- `streaming.format` resolvable by the codec registry — `webp` requires a **cgo**
  build (cgo-free build errors on `webp`).
- `streaming.tile_capture_format` ∈ `{png, jpeg}`; `tile_capture_quality` ∈ `1..100`;
  `tile_lossy_format` ∈ `{jpeg, webp}` (webp silently falls back to jpeg cgo-free);
  `tile_refresh_frames` ≥ 0; `tile_refresh_interval` ≥ 0.
- Adaptive band: `video_mode_enter_fps > exit_fps`, `enter_area > exit_area`, both
  areas ∈ `[0,1]`, `enter_dwell > 0`, `exit_dwell > 0`.
- `streaming.dom_fallback_dwell` > 0; `streaming.dom_resnapshot_burst` ≥ 1.
- `webrtc`: `max_sessions` ≥ 1, `bitrate_kbps` ≥ 1, `keyframe_interval_sec` ≥ 1,
  `keepalive_interval` > 0.
- `browser.isolation` ∈ `{shared, process}`.

---

## See also

- `docs/DEVELOPMENT.md` — build/run/test workflow.
- `docs/ARCHITECTURE.md` — the FrameSink seam, transport coexistence, and the full
  **DOM Transport** design (fail-safe posture, known gaps, security review).
- `configs/ssbp.yaml` — the shipped default config file (inline comments).
- `SPEC.md` §17 — the configuration specification.
