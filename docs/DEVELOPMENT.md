# GlassGate — Development

## Build & run

```bash
# Build (cgo default: enables WebRTC/VP8 + WebP; needs a C toolchain + libvpx + libwebp)
go build ./cmd/ssbp

# Cgo-free fallback build (no WebRTC, no WebP; WS/JPEG only) — still compiles + streams
CGO_ENABLED=0 go build ./cmd/ssbp

# Run (defaults from configs/ssbp.yaml; CLI flags override)
./ssbp --listen 127.0.0.1:8080
./ssbp --headless                    # headless Chromium (servers without a display)
./ssbp --webrtc                      # enable the negotiated WebRTC VP8 path (coexists with WS)
./ssbp --transport ws-binary         # tile is the default (v4.0); override to a WS mode: auto | ws-binary | ws-base64
./ssbp --codec webp                  # frame codec: jpeg (default) | webp (cgo)
./ssbp --metrics                     # per-session perf metrics (/debug/metrics + session-end log)
./ssbp --allow-private-targets       # dev: allow navigation to private IPs (SSRF off)
./ssbp --no-sandbox                  # dev: disable Chromium sandbox (locked-down hosts only)
./ssbp --isolation process --clipboard  # v5.0: transparent clipboard is EFFECTIVE only under process isolation (CLIP-04); under the default shared mode it is inert

# Open the client
open http://127.0.0.1:8080           # → "New session" → browse
```

> **Toolchain:** the default (cgo) build needs a C compiler + `pkg-config` and system
> `libvpx` (VP8) and `libwebp` (WebP). Without them, build cgo-free (`CGO_ENABLED=0`) —
> WebRTC and WebP are unavailable, the WS/JPEG path is unaffected.
>
> **Note:** if port 8080 is occupied, use `--listen 127.0.0.1:<free-port>`.

## Test

```bash
gofmt -l .                           # format check
go build ./... && CGO_ENABLED=0 go build ./...   # both build legs compile
go vet ./...
go test -race -p 1 ./internal/...    # all tests, serialized (browser tests OOM if parallel)
CGO_ENABLED=0 go test -p 1 ./internal/...        # fallback leg (cgo tests excluded)
```

- Run tests **serialized** (`-p 1`): the real-Chromium integration tests spawn browsers
  and a busy machine OOMs if they run in parallel.
- Integration tests spawn a **real headless Chromium** (`/usr/bin/chromium`); they
  `t.Skip` if absent. The SSRF hijack suite is **adversarial**.
- The WebRTC media path is proven browser-free by an in-process **pion loopback**
  (`internal/webrtc`) and a **pion client over the real WS** (`internal/server`) that
  decode VP8 via the cgo decoder (both `//go:build cgo`).
- **Perf** (`perf/`, measure-first): `go run ./perf/cmd/...` regenerates baselines;
  headline numbers live in `perf/BENCHMARKS.md`. vp8bench + the webp path need cgo.

## Config (SPEC §17)

`configs/ssbp.yaml` (defaults):

```yaml
browser:   { chromium_path: "/usr/bin/chromium", default_width: 1366, default_height: 768, headless: false, isolation: "shared" }
sessions:  { root_dir: "/tmp/ssbp/sessions", idle_timeout: "10m", absolute_timeout: "60m", disconnect_grace: "30s" }
streaming: { format: "jpeg", quality: 70, max_fps: 15, drop_frames_when_slow: true, transport: "tile" }
webrtc:    { enabled: true, bitrate_kbps: 6000, keyframe_interval_sec: 2, max_sessions: 4, keepalive_interval: "1s" }
ui:        { show_connection_indicator: true }
downloads: { mode: "quarantine", max_file_size_mb: 100 }
security:  { allow_private_targets: false, allowed_schemes: [http, https] }
metrics:   { enabled: false }
clipboard: { enabled: true }              # v5.0 transparent clipboard (CLIP-03); EFFECTIVE only under browser.isolation="process" — inert under the default "shared"
```

CLI flags: `--config`, `--listen`, `--chromium`, `--headless`, `--no-sandbox`,
`--allow-private-targets`, `--start-url`, `--transport`, `--codec`, `--quality`,
`--max-fps`, `--metrics`, `--webrtc`, `--webrtc-bitrate`, `--webrtc-keyframe-sec`,
`--isolation` (shared default | process), `--clipboard` (default on; effective only under `--isolation process`).

## Project layout

See `docs/ARCHITECTURE.md`. Source: `cmd/ssbp` + `internal/*` + `web/` + `configs/` + `perf/`.
Planning artifacts (roadmap, phases, research, audit): `.planning/`.
