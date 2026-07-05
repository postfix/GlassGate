---
title: FEATURES — GlassGate feature landscape
author: FeaturesResearch
phase: research
source_of_truth: SPEC.md
---

# GlassGate — Feature Landscape

**Confidence: HIGH** for the feature set and its categorization (derived directly
from `SPEC.md`, the authoritative spec). Complexity ratings and cross-feature
dependency ordering are reasoned engineering estimates for a Go/Rod/CDP POC and
are marked `[INFERENCE]` (MEDIUM confidence) where they go beyond what the spec
states literally. External RBI-baseline claims are corroborated by multiple
industry sources (see Sources) — HIGH.

## Framing: what "the point" is

GlassGate is a minimal **pixel-pushing Remote Browser Isolation (RBI)** system.
Web content executes only inside server-side Chromium; the endpoint receives a
stream of rendered JPEG frames and sends back input — it never receives target
HTML/JS/cookies/downloads (SPEC §1, §2, §23). Pixel-pushing is the industry's
containment-strongest RBI rendering model, at the cost of latency and bandwidth
[Skyhigh, Jimber, send.win — Sources 3/4/6/8]. GlassGate is the *simplest
end-to-end slice* of that model: one server, anonymous ephemeral sessions, CDP
screencast instead of WebRTC, and no container isolation.

**The POC has proven its point (SPEC §20) when:** a fresh isolated Chromium
profile launches per session, a JS-heavy page renders in the client `<canvas>`,
the user can click/scroll/type/navigate, downloads are quarantined or blocked
server-side (never auto-reaching the client), and the browser + profile are torn
down on timeout. Every **table-stakes** feature below is load-bearing for that
sentence; **differentiators** raise fidelity; **anti-features** are deliberately
out of scope (SPEC §3/§21/§22).

Complexity legend: **LOW** (well-trodden, hours), **MED** (real integration/edge
cases, days), **HIGH** (concurrency, protocol, or a known-hard problem).

---

## 1. Table Stakes — must-have for the POC to demonstrate its point

Without any one of these, the MVP acceptance criteria (SPEC §20) cannot pass.

| # | Feature | Description | Complexity | Depends on | Spec |
|---|---------|-------------|:----------:|------------|------|
| T1 | **Session create + isolated profile** | `GET /session/new` mints a random `session_id`, creates a temp profile + download dir, launches Chromium with an ephemeral `--user-data-dir`, connects Rod, opens `about:blank`, starts a timeout timer, redirects to `/browser/{id}`. Profile is unique per session, never reused, deleted on close (no shared cookies/storage/cache). | MED | Config (T11) for chromium path & session root dir. **Foundation** for T2–T9. | §6.1, §8, §14.2, §14.3, §19 s1–2, §20#2–3 |
| T2 | **Frame streaming to canvas** | `Page.startScreencast` (CDP) → JPEG frames (quality 60–75, 10–20 FPS) → WebSocket → client draws into `<canvas>` and acks each frame (`screencastFrameAck`). Initial viewport 1366×768, device scale 1, mobile emulation off. | MED–HIGH | T1 (browser + page up), WebSocket upgrade (`/ws/{id}`). | §9, §11, §14.5, §19 s4, §20#6 |
| T3 | **Navigation: URL bar + normalization + scheme allow-list** | Client `navigate` event → server trims whitespace, rejects empty/control-char input, prepends `https://` when scheme missing, rejects non-`http(s)` schemes (`file`/`ftp`/`data`/`javascript`/`chrome`/`chrome-extension`/`devtools`/`about` except `about:blank`), navigates the Rod page, emits `status`/`url`/`title`. Toolbar has URL bar + Back/Forward/Reload/Go. | LOW–MED | T1, WebSocket. Gated by T8 (SSRF check) before dispatch. | §10, §12.1, §12.10, §13.1–13.3, §15, §19 s3, §20#4 |
| T4 | **Mouse input (move / down / up / wheel)** | WS mouse events (`mouse_move`, `mouse_down`, `mouse_up` with `button`+`click_count`, `wheel` with `delta_x/y`) translated to CDP `Input.dispatchMouseEvent`. Canvas coords map **1:1** to viewport coords; client pre-translates if the canvas is CSS-scaled. | MED | T2 (must see the page to click) + coordinate mapping shared with T6. | §12.2–12.5, §14.4, §19 s5, §20#7 |
| T5 | **Keyboard input incl. text insertion** | `key_down`/`key_up` (with `key`, `code`, ctrl/alt/shift/meta) → CDP key events; `insert_text` → `Input.insertText` for reliable/IME/non-US entry; basic shortcuts. `Ctrl+L` must focus the **local** URL bar, not the remote page. | MED | T2/T4 (input pipeline + focused remote page). | §12.6–12.8, §14.4, §19 s6, §20#7 |
| T6 | **Viewport resize** | Client measures canvas/viewport and sends `resize` (`width`, `height`, `device_scale_factor`); server updates Chromium viewport (`Emulation.setDeviceMetricsOverride`); subsequent frames match the new size; **click coordinates stay correct after resize**. | MED | T2 (frames), and the same coordinate-mapping contract as T4 — resize must not break click accuracy. | §9 (resize flow), §12.9, §14.3, §19 s7 |
| T7 | **Server-side download quarantine / block + client notification** | Configure Chromium download path (`Browser.setDownloadBehavior`/`Page.setDownloadBehavior`); detect new downloads; assign `download_id`; store metadata (filename/size/MIME/source URL/quarantine ID); emit `download_captured` (quarantined) or `download_blocked`. Two modes — `QUARANTINE_DOWNLOADS` (default) / `BLOCK_ALL_DOWNLOADS`. **Never** auto-open or auto-forward; no release endpoint. | MED–HIGH `[INFERENCE]` (CDP download interception + `downloadWillBegin`/`downloadProgress` events are finicky across Chromium versions). | T1, WebSocket (notification). | §5, §13.5–13.6, §14.6, §19 s8, §20#8–9 |
| T8 | **SSRF private-IP blocking** | Before navigating, resolve the target host and reject addresses in `127.0.0.0/8`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `169.254.0.0/16` (incl. metadata `169.254.169.254`), `::1/128`, `fc00::/7`, `fe80::/10`. **On by default**; override only via `--allow-private-targets`. | MED `[INFERENCE]` (must resolve hostnames, not just parse literals; naive URL parsing is bypassable — DNS-rebinding is out of POC scope but the resolve-then-check ordering matters). | T3 (validation sits in the navigate path). | §15, §12.1 |
| T9 | **Session timeouts + cleanup** | Enforce idle (10m), absolute (60m), disconnect grace (30s), navigation (30s) timeouts; also close on explicit `close_session`, WS disconnect+grace, or Chromium crash. Teardown: stop screencast → close Rod page → kill Chromium process → delete profile + download dirs → mark closed → close WS. Orphan session dirs cleaned on server startup. | MED–HIGH `[INFERENCE]` (concurrent lifecycle, reliable process kill, orphan sweep — the classic "leaks headless Chrome processes" trap). | T1 (session manager + launcher). | §6.2–6.3, §7, §14.2, §19 s9, §20#10–11 |
| T10 | **Structured logging** | Simple structured (JSON) logs for the defined lifecycle events (`session_created`, `browser_started`, `client_connected`, `navigate_requested`, `navigation_finished/failed`, `download_blocked/captured`, `client_disconnected`, `session_timeout`, `browser_killed`, `profile_deleted`, `session_closed`). **Must not log passwords or full form contents.** | LOW | Cross-cutting across all components. | §16 |
| T11 | **Config (file + CLI)** | YAML config with `server`/`browser`/`sessions`/`streaming`/`downloads`/`security` sections + CLI overrides (`--listen`, `--chromium`, `--headless`, `--allow-private-targets`). | LOW–MED | Foundational — read at startup, feeds T1/T2/T7/T8/T9. | §17 |

---

## 2. Differentiators — nice-to-have, improve fidelity/responsiveness

The POC is acceptable without these (SPEC explicitly permits the simpler path),
but each raises fidelity, performance, or dev ergonomics.

| # | Feature | Description | Complexity | Depends on | Spec |
|---|---------|-------------|:----------:|------------|------|
| D1 | **Binary frame transport (Option B) over base64 (Option A)** | Send a small JSON `frame_meta` (`seq`/`format`/`width`/`height`/`bytes`) followed by a **binary** WS message carrying the raw JPEG, instead of base64-in-JSON. Eliminates ~33% base64 inflation + JSON encode/decode cost per frame; the spec calls Option A acceptable first, Option B "better." | MED `[INFERENCE]` (binary WS frames, client `ArrayBuffer` handling, correlating meta↔payload ordering). | T2 (get the loop working in Option A first). | §11 (Option A/B) |
| D2 | **Frame drop / backpressure** | If the previous frame is still being written to a slow client, drop the newer frame / keep only the latest; enforce the FPS cap; "prefer responsiveness over perfect delivery." | MED | T2 (streaming). | §9, §14.5 (backpressure rule), §19 s4 acceptance ("no crash if client slow") |
| D3 | **Non-US / IME text fidelity** | Robust `insert_text` handling for Cyrillic/Ukrainian/Russian and non-US keyboard layouts, beyond raw key events. The spec flags "keyboard layout bugs likely" (§21), so getting this *right* is a genuine fidelity differentiator. | MED–HIGH `[INFERENCE]` (keyboard-layout/IME correctness is a known-hard problem in remote-input systems). | T5 (keyboard input). | §12.8, §19 s6 acceptance, §21 |
| D4 | **Connection-status + download-notification UI** | Client-side status indicator reflecting server `status` states (`starting`→`connected`→`navigating`→`ready`/`error`→`closing`→`closed`) plus a download panel listing captured/blocked files. Turns already-emitted server events into user-visible feedback. | LOW | T3 (status events), T7 (download events). | §10, §13.1, §13.5–13.6 |
| D5 | **`/debug/sessions` + kill endpoint** | `GET /debug/sessions` lists active sessions; `POST /debug/kill/{id}` force-terminates one. Dev-only observability/control (no auth). | LOW | T1/T9 (session manager). | §14.1 (routes) |

---

## 3. Anti-Features — deliberately NOT built (SPEC §3 non-goals, §21, §22)

These are excluded **on purpose**. Notably, industry/production RBI (e.g. Kasm
Workspaces) treats several of them — containerization, WebRTC/WebTransport
streaming, clipboard transfer, upload — as *baseline* [Kasm, Sources 1/2/4/6].
GlassGate's exclusions are therefore conscious deferrals of the production
baseline to keep the POC to its core loop, **not** overlooked gaps. Most reappear
in the SPEC §22 production roadmap.

| # | Excluded feature | Why out of scope | Spec | Future? |
|---|------------------|------------------|------|:-------:|
| A1 | **Authentication / multi-user accounts** | Anonymous sessions only; random session ID used solely for routing. "No authentication in POC." | §3, §4, §14.1 | §22 |
| A2 | **Container / microVM isolation** (production sandboxing, syscall filtering, network policy) | POC explicitly does **not** protect the server from browser compromise — the single hardest production gap. | §3, §4, §21 | §22 |
| A3 | **DLP / malware scanning** of quarantined downloads | Files are quarantined but not inspected. | §3 | §22 |
| A4 | **WebRTC video streaming** | POC uses CDP screencast (acknowledged "not production-grade"); WebRTC is the named production successor. | §3, §21, §22 | §22 |
| A5 | **Audio support** | No audio capture/streaming. | §3, §21 | — |
| A6 | **File-upload passthrough** | Client cannot push local files into the remote browser's file inputs. | §3, §21 | §22 (upload policy) |
| A7 | **Download release-to-client** | No endpoint to fetch a quarantined file to the client; files stay server-side only. "No download release endpoint required in the first POC." | §5, §14.6 | §22 (safe file release workflow) |
| A8 | **Persistent user profiles** | Ephemeral per-session profile, deleted on close. "Do not use persistent Chrome user profiles." | §3, §8 | — |
| A9 | **Multi-tab UI** | Single page per session. | §21 | — |
| A10 | **Browser crash recovery** | A crash emits `browser_crashed` and terminates the session — **no** auto-restart/reattach. (Crash *detection* T9 exists; recovery does not.) | §13.7, §21 | — |
| A11 | **Clustering / horizontal scaling** (+ egress routing, admin UI, abuse/rate controls) | Single-server POC on localhost / trusted network. | §3, §21, §22 | §22 |
| A12 | **Clipboard sync** | **Ambiguity flag:** §2 (core concept) lists "clipboard synchronization between client-server," but §21 explicitly states "copy/paste not implemented" and §22 lists "add clipboard policy" as future. Treat as **out of scope for the POC** (the §21/§22 statements are the operative ones); revisit only if a stakeholder promotes the §2 mention. | §2 (aspirational) vs §21, §22 | §22 |
| A13 | **Mobile touch optimization / censorship-resistance hardening** | Named non-goals; desktop viewport + trusted-network assumptions only. | §3 | — |

---

## 4. Cross-feature dependency map

Build order follows SPEC §19 (server → chromium → navigation → screencast → mouse
→ keyboard → resize → downloads → cleanup). The load-bearing edges:

- **T1 (session+browser) is the foundation** — nothing streams or dispatches
  without a live Rod page.
- **Input requires vision:** mouse (T4) and keyboard (T5) are only meaningful once
  frames render (T2) and the WebSocket carries input both ways.
- **Coordinate mapping is shared by T4 and T6:** resize must preserve the 1:1
  canvas→viewport mapping, or clicks land in the wrong place (§19 s7 acceptance).
- **SSRF check (T8) gates navigation (T3)** — it lives *inside* the navigate path,
  before Rod dispatches.
- **Download notifications (T7) and status/download UI (D4)** need the WebSocket +
  server events already flowing.
- **Config (T11) + logging (T10) cut across everything** and are read/used at
  startup and throughout the lifecycle.
- **Differentiators depend on their table-stakes base:** D1/D2 ⟵ T2, D3 ⟵ T5,
  D4 ⟵ T3/T7, D5 ⟵ T1/T9.

```mermaid
graph TD
  T11[T11 Config] --> T1[T1 Session + isolated profile]
  T11 --> T8[T8 SSRF blocking]
  T1 --> T2[T2 Frame streaming]
  T1 --> T3[T3 Navigation + normalize]
  T1 --> T7[T7 Download quarantine/block]
  T1 --> T9[T9 Timeouts + cleanup]
  T8 --> T3
  T2 --> T4[T4 Mouse input]
  T2 --> T6[T6 Resize]
  T2 --> T5[T5 Keyboard input]
  T4 -. shared coord mapping .- T6
  T2 --> D1[D1 Binary frames]
  T2 --> D2[D2 Frame drop/backpressure]
  T5 --> D3[D3 IME / non-US text]
  T3 --> D4[D4 Status + download UI]
  T7 --> D4
  T1 --> D5[D5 /debug/sessions + kill]
  T9 --> D5
  T10[T10 Structured logging] -.-> T1
  T10 -.-> T3
  T10 -.-> T7
  T10 -.-> T9
```

---

## 5. Sources

**Primary (authoritative) — HIGH:**
- `SPEC.md` (repo root) — §1–2 (goal/core concept), §3 (non-goals), §5 (downloads),
  §6–7 (session lifecycle/timeouts), §8 (profile model), §9 (rendering), §10 (client
  UI), §11 (WS protocol / Option A vs B), §12–13 (client↔server events), §14
  (backend components incl. §14.1 routes, §14.5 backpressure, §14.6 downloads), §15
  (URL normalization/SSRF), §16 (logging), §17 (config), §19 (9-step build
  sequence), §20 (MVP acceptance), §21 (known limitations), §22 (future direction),
  §23 (final principle).
- `.planning/PROJECT.md` — Requirements / Out-of-Scope / Key Decisions (corroborates
  the categorization above).

**External — RBI baseline corroboration (HIGH; multiple independent sources):**
1. VirtualBrowser — "Pixel Pushing vs DOM rendering" — https://www.virtualbrowser.com/en/post/rendering-technology-rbi-pixel-pushing-vs-dom-comparison (rendering-model taxonomy).
2. SASE.cloud — "Remote Browser Isolation Explained" — https://sase.cloud/guides/remote-browser-isolation (approach comparison / bandwidth trade-offs).
3. Skyhigh Security — "What Is Remote Browser Isolation" — https://www.skyhighsecurity.com/cybersecurity-atlas/browser-security/what-is-remote-browser-isolation-and-how-does-rbi-work (pixel pushing = render remotely, send interactive image/video stream).
4. Jimber — "Browser Isolation 2026" — https://jimber.io/blog/browser-isolation-in-2026-how-pixel-based-rendering-stops-zero-day-threats/ (pixel-based = strongest containment).
6. send.win — "Pixel Pushing Browser Isolation Guide 2026" — https://blog.send.win/pixel-pushing-browser-isolation-browser-isolation-guide-2026/ (pixel-pushing considered most secure RBI form).
8. send.win — "What Is RBI Explained 2026" — https://blog.send.win/what-is-remote-browser-isolation-rbi-explained-complete-guide-tips-2026/ (pixel streaming adds ~50–200ms interaction latency — corroborates SPEC §21 latency limitation).
- Kasm Workspaces — Browser/Web Isolation product pages — https://kasm.com/solutions/web-isolation (production RBI baseline: containerized/disposable sessions, pixel streaming, clipboard transfer, download control — the features GlassGate deliberately defers as anti-features).

**Grading note:** All feature *existence/categorization* claims are HIGH (spec-cited).
Complexity ratings and dependency edges marked `[INFERENCE]` are MEDIUM — reasoned
from the Go/Rod/CDP implementation shape, not stated verbatim in the spec.
