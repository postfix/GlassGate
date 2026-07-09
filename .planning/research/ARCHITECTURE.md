# Architecture Research

**Domain:** Go server-side browser gateway — v5.0 "Transparent Clipboard Sync"
**Researched:** 2026-07-09
**Confidence:** HIGH (integration seams verified against HEAD source: `internal/server/websocket.go`, `internal/input`, `internal/session/session.go`+`input.go`, `web/client.js`, `.planning/codebase/MAP.md`). The CDP/OS *injection mechanism* itself is graded in `STACK.md`; this doc covers WHERE it plugs in, not the low-level CDP calls.

> Scope: ONLY the v5.0 clipboard bridge — a bidirectional **plain-text** clipboard channel between the thin client and the isolated server-side page. Everything else (sessions, SSRF, downloads, streaming transports, persistence) is unchanged v1–v4 machinery this reuses. Rich HTML, images, DLP/policy = OUT (future).

## Standard Architecture

The clipboard bridge is **not a new subsystem** — it is a new *message pair* threaded through the three seams GlassGate already uses for input: the client capture layer, the WS control channel, and the CDP dispatch boundary. It mirrors the existing input path almost exactly.

### System Overview

```
┌──────────────────────────── CLIENT (web/client.js) ──────────────────────────┐
│  copy/cut/paste DOM events + navigator.clipboard  ┌──────────────────────┐    │
│    ▲ writeText()                  readText() ▼    │  ws.onmessage switch  │    │
│    │                                              │  (+clipboard_content) │    │
│  ┌─┴───────────────┐              ┌───────────────┴──┐                    │    │
│  │ clipboard_content│◄── control ─┤ send({clipboard_ │  send()=ws.send()  │    │
│  │  handler (S→C)   │             │  paste, text})   │─── control (C→S) ──►│    │
│  └──────────────────┘             └──────────────────┘                    │    │
└──────────────────────────────────── single WebSocket ────────────────────────┘
                    │ MessageText JSON control (both ways)
┌──────────────────────────── SERVER (internal/server) ─────────────────────────┐
│  writePump ◄── session.Send({clipboard_content})     readLoop switch(msg.Type) │
│     (single writer)         ▲                          + case "clipboard_paste"│
│                             │                                    │             │
│                    ┌────────┴─────────┐                 ┌────────▼──────────┐  │
│                    │ page copy/cut     │                 │ session.Clipboard │  │
│                    │ hook (S→C source) │                 │ Paste(text) (C→S) │  │
│                    └────────┬──────────┘                 └────────┬──────────┘  │
└─────────────────────────────┼────────────────────────────────────┼────────────┘
                              │  CDP / go-rod (internal/browser, internal/input)  │
┌─────────────────────────────▼────────────────────────────────────▼────────────┐
│                    ISOLATED SERVER-SIDE CHROMIUM PAGE                            │
│  page clipboard  ◄── inject text ──┐   ┌── observe copy ──►  page selection     │
│  (site paste handler sees it)      └───┴── (mechanism: see STACK.md)            │
└─────────────────────────────────────────────────────────────────────────────────┘
```

### Component Responsibilities

| Component | Responsibility | Implementation (this milestone) |
| --- | --- | --- |
| `web/client.js` capture | Read the local clipboard on a paste gesture; send its text C→S. Write the local clipboard on a S→C `clipboard_content`. | New `paste`/`copy` (or keydown-driven) listeners + a `clipboard_content` case in the `ws.onmessage` `switch` (line ~178). Uses `navigator.clipboard.{readText,writeText}` (localhost = secure context). |
| `internal/server` `readLoop` | Decode + dispatch the new `clipboard_paste` control message. | New `case "clipboard_paste"` in `readLoop` `switch` (websocket.go:383). Runs inline like input (no WS write → single-writer invariant holds). |
| `internal/server` `writePump` | Push `clipboard_content` S→C. | No change — `session.Send(v any)` already enqueues arbitrary JSON control onto the write-pump mailbox (session.go:222). |
| `internal/session` | Session-scoped clipboard methods (mirror `Session.Input`): forward paste text into the page; own the page copy-hook wiring + forward captured copies via `Session.Send`. | New `Session.ClipboardPaste(text)` (+ copy-hook install on page ready). No-op on closed/nil page, never touches the socket — same discipline as `Session.Input` (input.go:12). |
| `internal/input` **or** `internal/browser` | The actual CDP mechanism to inject text into the page clipboard / observe a page copy. | Per `STACK.md` recommendation (candidate: `Runtime`/`page.Eval` + `Browser.setPermission`, and a `page.Expose`/injected `__gg` hook for copy). Lives beside the existing `proto.Input*` dispatch. |
| `internal/config` | Optional knob if a posture flag is wanted; per co-driver, clipboard is ON/transparent by default. | Likely a single `streaming`/`clipboard.enabled` (default true) — decided at discuss-phase. |

## Recommended Project Structure

Additive only — no new top-level package required; clipboard rides the input/session seams:

```
internal/
├── input/            # existing CDP input dispatch (proto.Input*)
│   └── clipboard.go  # NEW: ClipboardInject/observe CDP helpers (mechanism per STACK.md)
├── session/
│   ├── input.go      # existing Session.Input
│   └── clipboard.go  # NEW: Session.ClipboardPaste + copy-hook wiring + Send forward
├── server/
│   └── websocket.go  # +controlMessage clipboard fields, +readLoop case
web/
└── client.js         # +clipboard capture listeners, +clipboard_content onmessage case
```

### Structure Rationale
- **Beside `internal/input`:** clipboard injection is CDP dispatch on a `*rod.Page`, exactly what `input` already owns; a new package would duplicate the boundary discipline for no gain.
- **`session.ClipboardPaste` mirrors `session.Input`:** same "server calls a session method → session forwards to CDP, never touches the WS" pattern (single-writer invariant), so the concurrency reasoning is already proven.
- **`Session.Send` reuse (S→C):** the copy direction needs zero new transport — the control mailbox already exists.

## Architectural Patterns

### Pattern 1: New control-message pair on the existing forward-compatible envelope
**What:** Add `clipboard_paste` (C→S) and `clipboard_content` (S→C) message types. `controlMessage` (websocket.go:318) already tolerates unknown keys and the client `switch` already ignores unknown `type`s, so this is purely additive — no protocol version bump (same discipline as `select_transport`/`webrtc_*` were added).
**Trade-offs:** Reuses proven plumbing; the only new field on `controlMessage` is arguably the existing `Text string` (already present for `insert_text`) — a `clipboard_paste` can reuse it.

### Pattern 2: Session-method boundary for the CDP side (mirror of `Session.Input`)
**What:** The server never drives CDP directly; it calls `sess.ClipboardPaste(text)`, which is nil-/closed-safe and forwards to the `input`/`browser` CDP helper. The copy-observer is installed once per page (on ready), and forwards via `sess.Send`.
**Trade-offs:** Consistent with every other browser interaction; keeps `server` free of `*rod.Page` coupling.

### Pattern 3: Web-platform-native gating (NOT invented gating)
**What:** The client reads/writes the local clipboard only inside the browser's own permitted moments (a user paste/copy gesture on a secure context). That is the *native* web behavior — the co-driver's "transparent" bar — not a GlassGate confirmation step.
**Trade-offs:** Zero added UX friction; the only constraint is the platform's (a gesture is required to touch the async Clipboard API), which is identical to using any real web page.

## Data Flow

### Client → Server (paste local text into the isolated site)
```
User presses Ctrl+V (or paste event) in the client
    ↓  client.js: navigator.clipboard.readText()  (gesture-permitted)
send({type:"clipboard_paste", text})  ── WS MessageText ──►
    ↓  server readLoop: case "clipboard_paste"
sess.ClipboardPaste(text)
    ↓  internal/input|browser: set page clipboard + dispatch paste (mechanism: STACK.md)
Target site's paste handler fires with the client's text  ✓ transparent
```

### Server → Client (copy from the isolated site to the local clipboard)
```
User selects + copies inside the isolated page (Ctrl+C / copy event)
    ↓  server-side page hook observes the copy, extracts text (mechanism: STACK.md)
sess.Send({type:"clipboard_content", text})
    ↓  writePump (single writer) ── WS MessageText ──►
client.js ws.onmessage: case "clipboard_content"
    ↓  navigator.clipboard.writeText(text)  (gesture-permitted)
Local OS clipboard now holds the page's text  ✓ transparent
```

### Key Data Flows
1. **Paste bridge (C→S):** local clipboard → WS control → CDP injection → site paste handler.
2. **Copy bridge (S→C):** page copy event → CDP observe → WS control → local clipboard write.
3. **Wire budget:** clipboard text rides the *text* control channel (JSON), which is subject to the same `SetReadLimit(1<<20)` = 1 MiB contract as every control message (see O26-B / INV-05). Plain-text clipboard is normally tiny; a very large paste MUST be bounded (see PITFALLS).

## Anti-Patterns

### Anti-Pattern 1: Forwarding only the Ctrl+V *keystroke* and calling it clipboard sync
**What people do:** Rely on the already-forwarded `key_down{ctrl,V}` event reaching the page.
**Why it's wrong:** The keystroke arrives, but the *isolated page's clipboard is empty* — the site's paste gets nothing (or the server-side OS clipboard's stale content). The client's actual clipboard text never crossed the boundary.
**Do this instead:** Bridge the text explicitly via `clipboard_paste`, inject it into the page clipboard, THEN the paste has content.

### Anti-Pattern 2: Silent/background clipboard polling
**What people do:** Poll `navigator.clipboard.readText()` on a timer to "keep in sync."
**Why it's wrong:** Breaks the native model (browsers reject non-gesture reads), spams permission prompts, and turns a transparent feature into a covert channel. Also a feedback-loop risk (S→C write re-observed as a C→S copy).
**Do this instead:** Event-driven only — act on the user's actual copy/paste gesture, each way, once. Guard against the echo loop (don't re-emit a just-received clipboard value).

### Anti-Pattern 3: A separate clipboard socket / new goroutine writer
**What people do:** Open a side channel or write the WS from the clipboard code path.
**Why it's wrong:** Violates the single-writer WS invariant (Pitfall 3 discipline; only `writePump` writes).
**Do this instead:** C→S dispatch inline in `readLoop` (no write); S→C via `Session.Send` (mailbox → the one writer).

## Integration Points

### Internal Boundaries

| Boundary | Communication | Notes |
| --- | --- | --- |
| client.js ↔ server | New `clipboard_paste` (C→S) + `clipboard_content` (S→C) JSON control on the existing WS | Additive to the forward-compatible envelope; no version bump |
| server `readLoop` ↔ session | `sess.ClipboardPaste(text)` (inline, no WS write) | Mirrors `sess.Input(ev)` exactly |
| session ↔ CDP page | `internal/input`/`internal/browser` helper on `*rod.Page` | Mechanism + confidence in `STACK.md`; must work headless + in BOTH build legs |
| session → client (copy) | `sess.Send(v any)` → writePump | Zero new transport |

### Invariants that MUST be re-verified as preserved (INV re-verify phase)
- **Session isolation:** clipboard is per-session; no cross-session clipboard leakage (esp. shared-mode: one Chromium process, N incognito contexts — the copy-hook + any OS-clipboard use must not bleed between contexts).
- **SSRF guard / download-quarantine:** clipboard adds no navigation and no file path; confirm no new egress.
- **Persistence:** clipboard text is transient — never captured into the encrypted store, never logged (credential-adjacent, like the restore token).
- **Single-writer WS + 1 MiB read-limit budget:** clipboard control obeys both.
- **cgo-free leg:** the chosen mechanism must stream under `CGO_ENABLED=0`.

## Sources
- `.planning/codebase/MAP.md` — subsystem/seam reference (HEAD @ v4.0).
- `internal/server/websocket.go` — `controlMessage`, `readLoop`, `writePump`, forward-compatible handshake discipline.
- `internal/session/session.go` (`Send`, `SendFrameEnvelope`), `internal/session/input.go` (`Session.Input`) — the mirrored boundary pattern.
- `internal/input/dispatcher.go` + `keyboard.go` — existing CDP dispatch (`proto.InputInsertText`, key events) clipboard sits beside.
- `web/client.js` — `send()`, `ws.onmessage` `switch`, keydown/keyup capture (Ctrl+C/V already forwarded).

---
*Architecture research for: GlassGate v5.0 Transparent Clipboard Sync*
*Researched: 2026-07-09*
