---
author: architect
responsible: architect
emitted_at: 2026-07-05T09:47:11.000Z
phase: null
artifact_kind: roadmap
parent_artifacts:
  - .planning/PROJECT.md
  - .planning/REQUIREMENTS.md
  - .planning/research/SUMMARY.md
status: locked
---

# Roadmap: GlassGate

## Overview

Build the GlassGate POC as a risk-first, vertically-verifiable slice of the SPEC
§19 nine-step sequence, grouped into seven phases. We stand up the HTTP+WebSocket
transport and the single-writer discipline first, then give each session a real,
isolated, auto-killed Chromium, then gate the first navigation behind
browser-path SSRF enforcement. Only once a page can be safely navigated do we add
the screencast render loop (the visual oracle for everything after it), then input
(mouse/keyboard/resize) against that oracle, then server-side download quarantine,
and finally full lifecycle-cleanup hardening once every resource exists to tear
down. The two highest-risk items — SSRF-in-the-browser-path and screencast
backpressure — land at phases 3 and 4; the WS single-writer rule is established in
phase 1 because it is cheap early and painful to retrofit.

Naming: the binary, session dirs, and config keep the spec codename `ssbp`
(`cmd/ssbp`, `/tmp/ssbp`, `configs/ssbp.yaml`); the module and user-facing strings
are **GlassGate** (`github.com/postfix/GlassGate`).

## Phases

**Phase Numbering:**
- Integer phases (1, 2, 3): Planned milestone work
- Decimal phases (2.1, 2.2): Urgent insertions (marked with INSERTED)

- [x] **Phase 1: Transport & Session Skeleton** - HTTP + WebSocket + session routing + thin-client shell, no browser yet (completed 2026-07-05)
- [x] **Phase 2: Per-Session Browser Lifecycle** - isolated Chromium per session, launched via Rod, killed + cleaned on timeout (completed 2026-07-05)
- [x] **Phase 3: Navigation & SSRF Safety** - URL normalization, scheme allow-list, browser-path private-IP blocking, nav commands (completed 2026-07-05)
- [x] **Phase 4: Rendering Pipeline** - CDP screencast → acked, FPS-capped, drop-latest JPEG frames drawn to canvas (completed 2026-07-05)
- [x] **Phase 5: Input (Mouse, Keyboard, Resize)** - 1:1 coordinate mapping, text insertion, local-shortcut intercept, viewport resize (completed 2026-07-05)
- [x] **Phase 6: Downloads** - server-side quarantine/block via Browser-domain events, client notification only (completed 2026-07-05)
- [x] **Phase 7: Cleanup Reliability & Hardening** - full timeouts, disconnect grace, startup orphan sweep, idempotent teardown (completed 2026-07-05)

## Phase Details

### Phase 1: Transport & Session Skeleton
**Goal**: A user opens the thin client, the server mints a session and serves the browser page, and the client connects over a WebSocket — with config, structured logging, and the single-writer WS discipline in place. No Chromium yet.
**Depends on**: Nothing (first phase)
**Requirements**: SESS-01, SESS-03, UI-01, CFG-01, CFG-02, OBS-01
**Success Criteria** (what must be TRUE):
  1. Opening `/` serves the thin client (toolbar + canvas + status + downloads panel), which never injects remote HTML.
  2. `GET /session/new` mints a random ULID session ID and routes the user to `/browser/{session_id}`.
  3. The browser page connects to `GET /ws/{session_id}` and receives a `status` message; server logs `session_created` / `client_connected` as structured JSON.
  4. Config loads from `configs/ssbp.yaml` and CLI flags override it (e.g. `--listen`); a slow/absent reader never lets two goroutines write the socket concurrently (`-race` clean).
**Plans**: 3 plans

Plans:
- [x] 01-01: Bootstrap module + `internal/config` (YAML + flag precedence) + `internal/log` (slog JSON) + `cmd/ssbp` composition root
- [ ] 01-02: `internal/server` HTTP routes (`/`, `/session/new`, `/browser/{id}`, `/ws/{id}`) + WS upgrade + write-pump single-writer + `internal/session` ID/registry stub
- [ ] 01-03: `web/` thin client shell (index/browser.html, client.js WS connect + canvas placeholder, style.css)

### Phase 2: Per-Session Browser Lifecycle
**Goal**: Each session owns an independent, isolated Chromium launched via Rod with an ephemeral profile; a basic timeout kills the process and deletes its directories so nothing leaks during the rest of development.
**Depends on**: Phase 1
**Requirements**: SESS-02, SESS-05, SESS-07
**Success Criteria** (what must be TRUE):
  1. Creating a session launches an independent Chromium with its own `--user-data-dir` under `/tmp/ssbp/sessions/{id}/profile`; two sessions share no cookies/storage/cache.
  2. Chromium launches successfully on the headless host (display strategy resolved: `--headless=new` or `xvfb-run`), with `--disable-dev-shm-usage` and the sandbox left enabled by default.
  3. When a session ends (basic timeout or explicit close), the Chromium process is killed and the profile + download directories are deleted; `pgrep chromium` returns to baseline after repeated sessions.
  4. `GET /debug/sessions` lists active sessions and `POST /debug/kill/{session_id}` force-kills one.
**Plans**: 3 plans

Plans:
- [x] 02-01: `internal/browser` launcher (Rod + `launcher`, per-session profile/download dirs, viewport, Leakless on) + display strategy
- [ ] 02-02: `internal/session` real `Create`→launch, `Close`→kill+`RemoveAll`, basic idle/absolute timer, `atomic.Bool` guard
- [ ] 02-03: `/debug/sessions` + `/debug/kill/{id}` endpoints

### Phase 3: Navigation & SSRF Safety
**Goal**: The user can navigate the remote browser by URL and back/forward/reload/stop, with server-side URL normalization, scheme allow-listing, and SSRF enforcement in the browser request path — before streaming or input widen the attack surface.
**Depends on**: Phase 2
**Requirements**: NAV-01, NAV-02, NAV-03, NAV-04, SEC-01
**Success Criteria** (what must be TRUE):
  1. Typing `example.com` navigates the remote browser to `https://example.com`; the client receives `url` and `title` updates and a `navigation_error` on timeout.
  2. Unsupported/dangerous schemes (`file`, `data`, `javascript`, `chrome`, `devtools`, `about` except `about:blank`, …) are rejected; only http/https navigate.
  3. Navigation to private / loopback / link-local / metadata targets is blocked by default — including a DNS-rebinding hostname, `169.254.169.254`, a redirect-to-private, and an in-page sub-resource (enforced in the browser path, not just the top-level URL); `--allow-private-targets` overrides.
  4. `back`, `forward`, `reload`, and `stop` commands drive the remote page.
**Plans**: 3 plans

Plans:
- [x] 03-01: (research spike) choose + prove the browser-path SSRF mechanism (Rod HijackRequests/Fetch vs `--proxy-server` vs netns) covering rebinding/redirect/sub-resource
- [ ] 03-02: `internal/security` urlcheck (normalize, trim, scheme allow-list) + privateip CIDR set (`net/netip`) wired into the browser request path
- [ ] 03-03: `internal/browser` navigation (navigate/back/forward/reload/stop) + `status`/`url`/`title`/`navigation_error` events

### Phase 4: Rendering Pipeline
**Goal**: The user sees the live remote page in the canvas via CDP screencast, with mandatory frame acknowledgement, an FPS cap, and drop-latest backpressure so the server stays responsive and bounded under a slow client.
**Depends on**: Phase 2, Phase 3
**Requirements**: STREAM-01, STREAM-02, STREAM-03
**Success Criteria** (what must be TRUE):
  1. After navigating, the remote page is visible in the client canvas and updates as the page changes.
  2. Every screencast frame is acked (`PageScreencastFrameAck`) so the stream keeps flowing; frames route through a 1-slot latest-wins mailbox and an FPS cap.
  3. With a deliberately slow client, server memory stays flat (frames dropped, not queued) and the server does not crash.
**Plans**: 2 plans

Plans:
- [x] 04-01: `internal/stream` screencast subscribe (`page.EachEvent(PageScreencastFrame)` + ack) + 1-slot mailbox + FPS cap; start cast in launcher
- [ ] 04-02: client canvas draw of JPEG frames (Option A base64 first) + status wiring

### Phase 5: Input (Mouse, Keyboard, Resize)
**Goal**: The user can click, scroll, type (including non-US text), use local shortcuts safely, and resize — with client canvas coordinates mapping 1:1 to the remote viewport and staying correct across resize.
**Depends on**: Phase 4
**Requirements**: INPUT-01, INPUT-02, INPUT-03, INPUT-04, INPUT-05, INPUT-06
**Success Criteria** (what must be TRUE):
  1. The user can click links and buttons (a known-position target is hit at default size and on a DPR≠1 display) and scroll via the wheel.
  2. The user can type into fields; Enter and Backspace work; a Cyrillic/non-US string enters correctly via `insert_text`.
  3. `Ctrl+L` focuses the local client URL bar and does not reach the remote page.
  4. The remote viewport follows client canvas resize, and click coordinates remain correct after resize (input against a stale viewport is discarded).
**Plans**: 3 plans

Plans:
- [x] 05-01: `internal/input` mouse (move/down/up/wheel) via `proto.InputDispatch*` + client capture + coordinate pre-scale
- [ ] 05-02: `internal/input` keyboard (key down/up, `insert_text`) + client capture + `Ctrl+L` local intercept
- [ ] 05-03: `internal/input` resize + `internal/browser` viewport device-metrics override + resize barrier

### Phase 6: Downloads
**Goal**: Downloads triggered in the remote page are captured or blocked entirely server-side and never reach the local machine; the client is notified with metadata only.
**Depends on**: Phase 2, Phase 3, Phase 5
**Requirements**: DL-01, DL-02, DL-03
**Success Criteria** (what must be TRUE):
  1. A download triggered on the remote page never reaches the local browser's Downloads folder.
  2. In quarantine mode (default), the file is saved only to the server-side `/tmp/ssbp/sessions/{id}/downloads/` dir and the client receives a `download_captured` notification with filename + status.
  3. In block mode, the download is cancelled and the client receives `download_blocked`.
**Plans**: 2 plans

Plans:
- [x] 06-01: `internal/download` manager + metadata (Browser-domain `BrowserDownloadWillBegin`/`Progress`, `SetDownloadBehavior` allowAndName/deny, GUID→path map)
- [ ] 06-02: `download_captured`/`download_blocked` events + client downloads panel + config (mode, max size)

### Phase 7: Cleanup Reliability & Hardening
**Goal**: Every session-termination path reliably kills Chromium and deletes its directories, stale sessions are swept on startup, and teardown is idempotent and leak-free under all triggers.
**Depends on**: Phase 6 (needs the full resource set: browser, profile+download dirs, WS, screencast subscription, download watchers)
**Requirements**: SESS-04, SESS-06
**Success Criteria** (what must be TRUE):
  1. All six termination triggers (idle timeout, absolute timeout, disconnect-grace expiry, explicit close, Chromium crash, client disconnect) kill the process and delete the profile + download dirs.
  2. Disconnect-grace keeps the browser alive briefly and is cancelled on reconnect (refresh survives).
  3. Restarting the server with stale session dirs present removes them and leaves no stray Chromium.
  4. After many short sessions, goroutine and process counts return to baseline (`pprof` + `pgrep`), and teardown is race-free (`-race` clean, no double-close panic).
**Plans**: 2 plans

Plans:
- [x] 07-01: `internal/session` full idle/absolute/disconnect-grace timers + idempotent teardown (`CompareAndSwap`/`sync.Once`) + ctx-bound per-session goroutines
- [ ] 07-02: startup orphan sweep (stale `/tmp/ssbp/sessions` dirs + stray Chromium) + disconnect detection in `server.websocket` + `-race`/`pprof` verification

## Progress

**Execution Order:**
Phases execute in numeric order: 1 → 2 → 3 → 4 → 5 → 6 → 7

| Phase | Plans Complete | Status | Completed |
|-------|----------------|--------|-----------|
| 1. Transport & Session Skeleton | 1/1 | Complete   | 2026-07-05 |
| 2. Per-Session Browser Lifecycle | 1/1 | Complete   | 2026-07-05 |
| 3. Navigation & SSRF Safety | 1/1 | Complete   | 2026-07-05 |
| 4. Rendering Pipeline | 1/1 | Complete   | 2026-07-05 |
| 5. Input (Mouse, Keyboard, Resize) | 1/1 | Complete   | 2026-07-05 |
| 6. Downloads | 1/1 | Complete   | 2026-07-05 |
| 7. Cleanup Reliability & Hardening | 1/1 | Complete   | 2026-07-05 |
