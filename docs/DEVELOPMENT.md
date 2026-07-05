# GlassGate — Development

## Build & run

```bash
# Build
go build ./cmd/ssbp

# Run (defaults from configs/ssbp.yaml; CLI flags override)
./ssbp --listen 127.0.0.1:8080
./ssbp --headless                    # headless Chromium (servers without a display)
./ssbp --allow-private-targets       # dev: allow navigation to private IPs (SSRF off)
./ssbp --no-sandbox                  # dev: disable Chromium sandbox (locked-down hosts only)

# Open the client
open http://127.0.0.1:8080           # → "New session" → browse
```

> **Note:** if port 8080 is occupied, use `--listen 127.0.0.1:<free-port>`.

## Test

```bash
gofmt -l .                           # format check
go build ./...                       # compile
go vet ./...                         # vet
go test ./... -race                  # all tests (incl. real-Chromium integration)
```

Integration tests spawn a **real headless Chromium** (`/usr/bin/chromium`). They
`t.Skip` if the binary is absent and are time-bounded. The SSRF hijack suite is
**adversarial** (loopback/metadata/hostname/redirect blocked by default, allowed only
with `--allow-private-targets`).

## Config (SPEC §17)

`configs/ssbp.yaml` (defaults):

```yaml
server:    { listen_addr: "127.0.0.1:8080" }
browser:   { chromium_path: "/usr/bin/chromium", default_width: 1366, default_height: 768, headless: false }
sessions:  { root_dir: "/tmp/ssbp/sessions", idle_timeout: "10m", absolute_timeout: "60m", disconnect_grace: "30s" }
streaming: { format: "jpeg", quality: 70, max_fps: 15, drop_frames_when_slow: true }
downloads: { mode: "quarantine", max_file_size_mb: 100 }
security:  { allow_private_targets: false, allowed_schemes: [http, https] }
```

CLI flags: `--config`, `--listen`, `--chromium`, `--headless`, `--allow-private-targets`, `--no-sandbox`.

## Project layout

See `docs/ARCHITECTURE.md`. Source: `cmd/ssbp` + `internal/*` + `web/` + `configs/`.
Planning artifacts (roadmap, phases, research, audit): `.planning/`.