---
author: architect
responsible: architect
emitted_at: 2026-07-05T09:47:11.000Z
phase: null
artifact_kind: requirements
parent_artifacts:
  - .planning/PROJECT.md
  - SPEC.md
status: locked
---

# Requirements: GlassGate (v1 POC)

Derived from `SPEC.md` §19 (build sequence) and §20 (MVP acceptance criteria).
All v1 requirements are hypotheses until the POC ships and the MVP criteria pass.

## v1 Requirements

### Sessions & Lifecycle (SESS)

- [ ] **SESS-01**: User can create a new anonymous session (`GET /session/new`) and be routed to `/browser/{session_id}` (or receive JSON with `session_id` + `browser_url`).
- [ ] **SESS-02**: Server launches a fresh, isolated Chromium profile per session — no cookies, storage, or cache shared between sessions.
- [ ] **SESS-03**: Client connects to the session over WebSocket (`GET /ws/{session_id}`) and receives status updates (starting/connected/ready/error/closing/closed).
- [ ] **SESS-04**: Server enforces idle, absolute, and disconnect-grace timeouts and closes the session when they expire.
- [ ] **SESS-05**: On session end (timeout, disconnect, explicit `close_session`, or Chromium crash), the browser process is killed and the profile + download directories are deleted.
- [ ] **SESS-06**: On server startup, stale session directories from prior runs are cleaned up.
- [ ] **SESS-07**: Developer can list active sessions (`GET /debug/sessions`) and force-kill one (`POST /debug/kill/{session_id}`).

### Rendering / Streaming (STREAM)

- [ ] **STREAM-01**: User sees the remote page rendered in the client `<canvas>` via streamed JPEG frames (CDP screencast → WebSocket → canvas).
- [ ] **STREAM-02**: Frame rate is capped and frames are dropped when the client is slow — the server stays responsive and does not crash under a slow client.
- [ ] **STREAM-03**: The rendered view updates after navigation and remote page changes.

### Navigation & URL Safety (NAV / SEC)

- [ ] **NAV-01**: User can type a URL with or without a scheme and the remote browser navigates to the normalized `https://` URL (whitespace trimmed, empty/control-char input rejected).
- [ ] **NAV-02**: Server rejects unsupported/dangerous schemes (`file`, `ftp`, `data`, `javascript`, `chrome`, `chrome-extension`, `devtools`, `about` except `about:blank`); only `http`/`https` allowed.
- [ ] **NAV-03**: Client receives current URL updates, page title updates, and navigation errors (e.g. timeout).
- [ ] **NAV-04**: User can go back, forward, reload, and stop navigation via toolbar commands.
- [ ] **SEC-01**: Server blocks navigation to private / link-local / loopback / metadata IP ranges by default (SSRF protection per SPEC §15), overridable only via the `--allow-private-targets` dev flag.

### Input (INPUT)

- [ ] **INPUT-01**: User can click links and buttons in the remote page — mouse move/down/up map 1:1 to remote viewport coordinates (correct under CSS scaling / device scale factor).
- [ ] **INPUT-02**: User can scroll the remote page via wheel events.
- [ ] **INPUT-03**: User can type into remote input fields (key down/up); Enter and Backspace work.
- [ ] **INPUT-04**: Non-US / IME text (e.g. Cyrillic) can be entered reliably via explicit text insertion.
- [ ] **INPUT-05**: Local browser shortcuts (e.g. Ctrl+L to focus the client URL bar) act on the client, not the remote page.
- [ ] **INPUT-06**: The remote viewport follows client canvas resize, and click coordinates remain correct after resize.

### Downloads (DL)

- [ ] **DL-01**: Downloads triggered in the remote page never reach the local machine automatically.
- [ ] **DL-02**: In quarantine mode (default), downloads are saved to a server-side directory and the client is notified with metadata (filename, status), file staying only in server quarantine.
- [ ] **DL-03**: In block mode, downloads are cancelled and the client is notified (`download_blocked`).

### Observability (OBS)

- [ ] **OBS-01**: Server emits simple structured logs for the defined lifecycle events (SPEC §16) and never logs typed passwords or full form contents.

### Configuration (CFG)

- [ ] **CFG-01**: Server behavior is configurable via a config file (listen addr, chromium path, timeouts, streaming, downloads, security) per SPEC §17.
- [ ] **CFG-02**: Key settings are overridable via CLI flags (e.g. `--listen`, `--chromium`, `--headless`, `--allow-private-targets`).

### Thin Client UI (UI)

- [ ] **UI-01**: Thin client provides a toolbar (back / forward / reload / URL bar / go), a canvas viewport, a connection-status indicator, and a download-notification panel — and never injects remote page HTML into the DOM (renders image frames only).

## v2 Requirements (Deferred)

- [ ] Binary frame transport (SPEC §11 Option B: JSON metadata + binary JPEG payload) as a performance upgrade over base64 (Option A).
- [ ] Clipboard synchronization between client and server (SPEC §21 marks copy/paste not implemented in POC; §22 lists clipboard policy as future).
- [ ] Download release-to-client workflow (SPEC §5: no release endpoint in first POC).

## Out of Scope

- **Authentication / multi-user accounts** — anonymous sessions only (SPEC §3, §4).
- **Container / microVM isolation, syscall filtering, production sandboxing** — the POC does not protect the server from browser compromise (SPEC §3, §4).
- **Enterprise policy engine, DLP, malware scanning** of quarantined downloads (SPEC §3).
- **WebRTC video streaming** — POC uses CDP screencast (SPEC §3, §22).
- **Audio support** (SPEC §3).
- **File upload passthrough** (SPEC §3).
- **Mobile touch optimization, censorship-resistance hardening** (SPEC §3).
- **Cluster deployment / horizontal worker pool, egress routing, abuse/rate controls, admin UI** (SPEC §3, §22).
- **Persistent user profiles, multi-tab UI, browser crash recovery** (SPEC §3, §21).

## Traceability

Requirement → phase mapping (from `.planning/ROADMAP.md`). Every v1 requirement maps to exactly one phase.

| REQ-ID | Phase |
| ------ | ----- |
| SESS-01 | Phase 1 — Transport & Session Skeleton |
| SESS-03 | Phase 1 — Transport & Session Skeleton |
| UI-01 | Phase 1 — Transport & Session Skeleton |
| CFG-01 | Phase 1 — Transport & Session Skeleton |
| CFG-02 | Phase 1 — Transport & Session Skeleton |
| OBS-01 | Phase 1 — Transport & Session Skeleton |
| SESS-02 | Phase 2 — Per-Session Browser Lifecycle |
| SESS-05 | Phase 2 — Per-Session Browser Lifecycle |
| SESS-07 | Phase 2 — Per-Session Browser Lifecycle |
| NAV-01 | Phase 3 — Navigation & SSRF Safety |
| NAV-02 | Phase 3 — Navigation & SSRF Safety |
| NAV-03 | Phase 3 — Navigation & SSRF Safety |
| NAV-04 | Phase 3 — Navigation & SSRF Safety |
| SEC-01 | Phase 3 — Navigation & SSRF Safety |
| STREAM-01 | Phase 4 — Rendering Pipeline |
| STREAM-02 | Phase 4 — Rendering Pipeline |
| STREAM-03 | Phase 4 — Rendering Pipeline |
| INPUT-01 | Phase 5 — Input (Mouse, Keyboard, Resize) |
| INPUT-02 | Phase 5 — Input (Mouse, Keyboard, Resize) |
| INPUT-03 | Phase 5 — Input (Mouse, Keyboard, Resize) |
| INPUT-04 | Phase 5 — Input (Mouse, Keyboard, Resize) |
| INPUT-05 | Phase 5 — Input (Mouse, Keyboard, Resize) |
| INPUT-06 | Phase 5 — Input (Mouse, Keyboard, Resize) |
| DL-01 | Phase 6 — Downloads |
| DL-02 | Phase 6 — Downloads |
| DL-03 | Phase 6 — Downloads |
| SESS-04 | Phase 7 — Cleanup Reliability & Hardening |
| SESS-06 | Phase 7 — Cleanup Reliability & Hardening |
