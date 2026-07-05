---
phase: "01"
name: "Transport & Session Skeleton"
created: 2026-07-05
author: architect
responsible: architect
artifact_kind: context
status: locked
phase_type: implementation
hard_bar: false
security_relevant: false
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/research/ARCHITECTURE.md
  - .planning/research/STACK.md
  - SPEC.md
---

# Phase 1: Transport & Session Skeleton - Context

**Goal (from ROADMAP):** A user opens the thin client, the server mints a session
and serves the browser page, and the client connects over a WebSocket — with
config, structured logging, and the single-writer WS discipline in place. **No
Chromium yet.**

**Phase contract (Hoare):**
`{P: nothing built}` → `{Q: a running ssbp server serves the thin client at /,
mints a ULID session on GET /session/new, routes to /browser/{id}, upgrades a
WebSocket at /ws/{id} and pushes a status message; every WS write flows through a
single writer goroutine (verified -race clean); config loads from YAML + flag
overrides; lifecycle events log as structured JSON.}`

**Requirements delivered:** SESS-01, SESS-03, UI-01, CFG-01, CFG-02, OBS-01.

## Decisions

- **Module & binary:** `module github.com/postfix/GlassGate`, Go 1.26. Binary entrypoint `cmd/ssbp/main.go` (composition root). Keep spec codename `ssbp` for binary/dirs/config; `GlassGate` in user-facing strings.
- **Config (`internal/config`):** stdlib `flag` + `gopkg.in/yaml.v3`. A `Config` struct mirrors SPEC §17 (`server`/`browser`/`sessions`/`streaming`/`downloads`/`security`). Precedence: built-in defaults → YAML file (`--config` path, default `configs/ssbp.yaml`, optional/absent-OK) → explicitly-set CLI flags win. Flags: `--config`, `--listen`, `--chromium`, `--headless`, `--allow-private-targets`. Server must run with **no config file present** (defaults only).
- **Logging (`internal/log`):** stdlib `log/slog` `JSONHandler`. Helper emitting `{"event":..,"session_id":..,...,"ts":..}` (SPEC §16). Phase 1 events: `session_created`, `client_connected`, `client_disconnected`, `session_closed`. Never log passwords/form contents (no such data yet).
- **Session IDs:** `github.com/oklog/ulid/v2`, encoded + prefixed `s_` (→ `s_01J…`). `crypto/rand` entropy.
- **Session registry (`internal/session`):** in-memory `map[string]*Session` guarded by `sync.RWMutex`. `Session` **stub** this phase: `ID`, `CreatedAt`, `LastActivityAt`, `ExpiresAt`, `Width`, `Height`, `DeviceScale`, `Closed atomic.Bool`, and the WS write channel. **No** browser/profile fields yet (Phase 2 adds `ProfileDir`, `RodBrowser`, `Page`, etc.). `Create`, `Get`, `Close`, `List`.
- **HTTP server (`internal/server`):** stdlib `net/http.ServeMux` with Go 1.22 method+wildcard patterns — **no third-party mux**. Routes this phase: `GET /`, `GET /session/new`, `GET /browser/{session_id}`, `GET /ws/{session_id}`. (`/debug/sessions`, `/debug/kill/{id}` are Phase 2 with real sessions.) `/session/new` mints a session, returns `303` redirect to `/browser/{id}`, or JSON `{session_id, browser_url}` when `Accept: application/json`.
- **WebSocket (`internal/server/websocket.go`):** `github.com/coder/websocket`. **One write-pump goroutine per session owns the socket** — all outbound frames/control/pings serialize through a buffered channel; nothing else writes the conn (the §14.5 backpressure seam + Pitfall 3 fix, established now). Read loop + write pump bound to a per-connection `context`. Read/write deadlines + periodic ping. JSON control via `coder/websocket/wsjson`; binary path reserved for Phase 4 frames. On connect, push `{"type":"status","state":"connected"}`.
- **Thin client (`web/`):** `index.html` (landing, "New session" → `/session/new`), `browser.html` (toolbar: back/forward/reload/URL/go + `<canvas id="viewport">` + `#status` + `#downloads`), `client.js` (open WS to `/ws/{id}`, render status, canvas placeholder; capture stubs wired in later phases), `style.css`. **The client NEVER injects remote page HTML** — image frames + status only (UI-01). Served via `go:embed` for a single static binary.
- **Message envelope:** JSON control messages typed by a `type` field (SPEC §11 Option A / §12–13). Phase 1 uses `status`; the switch is extended per phase.

## Discretion Areas (executor's judgment)

- Exact file split within each package (e.g. `session.go` vs `manager.go`).
- `go:embed` vs on-disk serving of `web/` — prefer `go:embed` (single binary), but on-disk is acceptable if simpler for iteration.
- Graceful shutdown (SIGINT/SIGTERM) wiring in `main.go`.
- Ping interval / read-write deadline constants (reasonable defaults, e.g. 30s/60s).
- Buffered write-channel capacity (small; control messages are infrequent this phase).
- Minimal CSS styling.

## Deferred Ideas

- `/debug/sessions` + `/debug/kill/{id}` → Phase 2 (need real sessions to list/kill).
- Binary frame transport (Option B) → v2 (Phase 4 ships Option A base64).

## Verification (what QA checks)

- `go build ./...` and `go vet ./...` clean; `go test ./... -race` clean.
- Server starts on `127.0.0.1:8080` with no config file (defaults).
- `GET /session/new` returns a `s_…` ULID and routes to `/browser/{id}`; JSON variant works with `Accept: application/json`.
- `/browser/{id}` serves the thin client; a WS client connecting to `/ws/{id}` receives a `status` message.
- Structured JSON logs emitted for `session_created` / `client_connected`.
- Unit tests: config precedence (defaults vs YAML vs flag), ULID `s_` formatting. Single-writer invariant exercised under `-race`.
