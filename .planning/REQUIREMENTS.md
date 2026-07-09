---
author: architect
responsible: architect
emitted_at: 2026-07-09T14:00:00.000Z
phase: null
artifact_kind: requirements
parent_artifacts:
  - .planning/PROJECT.md
  - .planning/research/SUMMARY.md
  - .planning/research/STACK.md
  - .planning/research/FEATURES.md
  - .planning/research/ARCHITECTURE.md
  - .planning/research/PITFALLS.md
  - .planning/codebase/MAP.md
  - SPEC.md
status: active
---

# Requirements: GlassGate v5.0 (Transparent Clipboard Sync)

Derived from the co-driver intake (2026-07-09) and the source-verified, **empirically-validated**
clipboard research (`.planning/research/` — STACK/FEATURES/ARCHITECTURE/PITFALLS/SUMMARY). v1.0
(POC), v2.0 (Streaming Perf & WebRTC), v3.0 (Session Persistence), and v4.0 (Adaptive Tile
Streaming) are validated and archived in git history; see `MILESTONES.md`. REQ-IDs use fresh
categories (CLIP / PASTE / COPY / NORM) and continue the `INV` series from v4.0 (→ 07/08).

## Why this milestone exists

GlassGate is positioned as an **access gateway**, not merely an isolation demo. Today a user can
browse an isolated site but cannot move text across the boundary: pressing Ctrl+V forwards only the
*keystroke* — the isolated page's clipboard is empty, so the site's paste gets nothing; and text
copied inside the isolated page never reaches the user's local clipboard. That is the one glaring
gap between "browsing through GlassGate" and "browsing natively." v5.0 closes it with a
**transparent, bidirectional, plain-text clipboard bridge**: copy/paste through the gateway must be
indistinguishable from a native web page.

## The value proposition (read this before scoping)

**Transparent = native parity, gated only by the web platform's own rules.** The co-driver directive
is explicit: there is **no meaningful difference** between copy/paste to a real web page and to
GlassGate, so v5.0 adds **no invented friction** — no confirmation dialog, no opt-in-per-paste, no
manual clipboard widget. The only gating is the browser's own (a user gesture on a secure context),
because that is exactly what a native page is subject to. Policy/DLP is a **future milestone**; v5.0
delivers the transparent bridge and a clean seam for that future policy layer, nothing more.

## Locked decisions (apply to the whole milestone)

- **Bidirectional, plain text.** Both client→server (paste) and server→client (copy); `text/plain`
  only. Rich-HTML clipboard, image clipboard, and DLP/content policy are **out of scope (future)**.
- **Transparent, on by default.** Clipboard sync is enabled by default and gesture-driven; an
  operator config toggle exists (default on) for parity with GlassGate's config-selectable posture
  (transport/isolation/persistence), but there is **no per-transfer UI friction**.
- **Pure-CDP / pure-Go mechanism — ships in BOTH build legs.** The bridge uses `Browser.setPermission`
  + `Runtime.evaluate`(`navigator.clipboard.writeText`) + a **real Ctrl+V** (`Input.dispatchKeyEvent`)
  for paste, and an injected in-page `copy`/`cut` hook (`Page.addScriptToEvaluateOnNewDocument` +
  go-rod `page.Expose`) for copy. **No OS clipboard binary** (xclip/xsel/wl-copy — `wl-copy` is absent
  on host anyway; they need a display, break headless + build-leg parity). Both `go build` and
  `CGO_ENABLED=0 go build` compile and run it. (STACK.md, HIGH — empirically proven against headless
  Chromium 149.0.7827.196.)
- **Real paste, not `Input.insertText`.** `Input.insertText` fires an `input` event, NOT a `paste`
  ClipboardEvent, so sites with paste handlers / rich editors / sanitizers break. The seed-clipboard +
  real-Ctrl+V path fires the site's own `paste` handler with `isTrusted:true`. `insertText` is a
  documented editable-field fallback only.
- **Mechanism risk already retired ⇒ no measurement-spike phase.** Unlike v4.0 (unproven perf win →
  measure-gate), the v5.0 mechanism is empirically confirmed; the milestone goes straight to build.
  The remaining risk is *correctness discipline*, addressed by the phase structure.

## Milestone invariants (apply to every requirement)

- **Invariant preservation, re-verified not assumed.** The v1.0–v4.0 safety invariants MUST survive
  the clipboard channel: **single-writer WS** (`docs/ARCHITECTURE.md` invariant #1, `-race`), **SSRF
  guard** (clipboard adds no navigation/fetch), **download quarantine** (clipboard is text-only +
  bounded → not a file-exfil path), **session isolation** (clipboard + the injected hook are
  per-session / per incognito `BrowserContext`; no cross-session leak, especially shared-mode),
  **UI-01 no-target-HTML-in-client-DOM** (invariant #7 — the client writes received clipboard via
  `writeText` only, never `innerHTML`/DOM), and **encrypted persistence** (clipboard text is
  ephemeral — never captured into the store, never logged).
- **Single writer.** The server→client copy push goes through `session.Send` (the write pump) — never
  a second goroutine writing the socket.
- **Wire budget.** Every clipboard payload obeys a hard size cap within the 1 MiB `SetReadLimit(1<<20)`
  contract, in BOTH directions (the browser client sets no read limit — MAP.md finding O26-B — so the
  server caps its push explicitly).
- **Both build legs.** The pure-CDP mechanism compiles + runs under `cgo` and `CGO_ENABLED=0`.
- **No echo.** Once both directions are live, a bidirectional cycle must not storm the WS — a copy
  produces exactly one round-trip.

## v5.0 Requirements

### Clipboard Channel Foundation (CLIP) — Phase 27

- [ ] **CLIP-01** *(additive control-message pair)*: A new pair of control messages rides the existing
  forward-compatible envelope — `clipboard_paste{text}` (client→server) decoded in the
  `internal/server/websocket.go` `readLoop`, and `clipboard_content{text}` (server→client) pushed via
  `session.Send` through the single-writer write pump. Unknown-type tolerance is preserved (no protocol
  version bump; the client `switch` already ignores unknown `type`s). C→S dispatch runs inline in the
  read loop (never writes the socket); S→C serializes through the one pump goroutine (single-writer
  invariant #1 preserved).
- [ ] **CLIP-02** *(payload bound, both directions)*: A hard maximum clipboard payload size (pinned at
  plan-time, ≤ the 1 MiB `SetReadLimit` budget) is enforced on BOTH directions — the client caps a
  paste before sending so an oversize paste never trips the uplink read limit and drops the socket; the
  server caps its `clipboard_content` push explicitly (the browser client has no read limit, O26-B).
  Over-cap payloads truncate-with-marker or drop-with-log; they NEVER wedge the socket.
- [ ] **CLIP-03** *(config toggle, default on)*: Clipboard sync is operator-controllable via a single
  config/CLI knob (e.g. `clipboard.enabled`), **default true**, mirroring GlassGate's config-selectable
  posture (transport/isolation/persistence). When disabled, no hook is injected, no permission granted,
  no clipboard control message is honored — the v1–v4 no-clipboard posture is unchanged. There is **no
  per-transfer UI** either way (the co-driver's transparency directive).

### Local → Remote Paste (PASTE) — Phase 27

- [ ] **PASTE-01** *(client capture, gesture-driven)*: `web/client.js` captures the user's paste
  gesture (the `paste` event and/or a Ctrl+V keydown), reads the local clipboard text via
  `navigator.clipboard.readText()` (transient activation present by construction), and sends one
  `clipboard_paste{text}` control message. It is **event-driven only — never polling**. It asserts
  `window.isSecureContext` + `navigator.clipboard` presence at bridge init and degrades **loudly** (a
  logged status), never silently; every clipboard promise rejection is handled.
- [ ] **PASTE-02** *(server injects a REAL paste)*: On `clipboard_paste`, the server (via a new
  `Session.ClipboardPaste(text)` mirroring `Session.Input`, nil-/closed-page-safe, never touching the
  socket) (1) grants the session's browser context `clipboard-read`+`clipboard-write` once via
  `Browser.setPermission` **scoped to the session's `BrowserContextID`** (mirror
  `internal/browser/downloads.go` `downloadBehaviorCtx`), (2) seeds the page clipboard via
  `Runtime.evaluate`→`navigator.clipboard.writeText(text)`, then (3) dispatches a **real Ctrl+V** via
  `Input.dispatchKeyEvent` so the target site's own `paste` handler fires with `isTrusted:true` and the
  correct `clipboardData`. `Input.insertText` is the documented fallback (fires `input`, not `paste`).
  Verified against a paste-intercepting target (contenteditable / SPA), not only a plain `<input>`.

### Remote → Local Copy (COPY) — Phase 28

- [ ] **COPY-01** *(per-session in-page copy/cut hook → push)*: The server injects, **per session /
  per incognito `BrowserContext`**, a capture-phase `copy`/`cut` listener via
  `Page.addScriptToEvaluateOnNewDocument` + a go-rod `page.Expose` JS→Go binding. On a user copy it
  reads the selected text — `getSelection().toString()` for DOM selections, and
  `activeElement.value[selectionStart..selectionEnd]` for `<input>`/`<textarea>` (per the STACK.md
  text-field note) — and forwards it to Go, which pushes one `clipboard_content{text}` via
  `session.Send`. **No `readText` polling.** The binding + injected script are session-scoped so no
  session can observe another's clipboard (session-isolation invariant).
- [ ] **COPY-02** *(client writes the local clipboard)*: On `clipboard_content`, `web/client.js` writes
  the text to the local OS clipboard via `navigator.clipboard.writeText()`. If the write rejects because
  the document is not focused, it queues the last value and retries on the next `focus`/`visibilitychange`
  (never drops silently). The received text is treated as an **opaque string written via `writeText`
  only — never `innerHTML`/DOM insertion** (UI-01). Verified that copied text reaches the real OS
  clipboard (paste into a native app), not just a client JS variable.

### Bidirectional Hardening: Normalization & Echo Suppression (NORM) — Phase 29

- [ ] **NORM-01** *(text normalization & bounds)*: Clipboard text is normalized on the wire — canonical
  **LF** line endings (no CRLF doubling across the Windows-client/Linux-Chromium boundary), **UTF-8
  rune-safe** end-to-end (never byte-slice for truncation; truncate on rune boundaries), an **empty
  clipboard is a no-op** (never send `""`, never overwrite the other side with empty), and embedded
  NUL/control characters are handled defensively. The CLIP-02 size cap is enforced here as the
  truncation point.
- [ ] **NORM-02** *(echo/loop suppression)*: With both directions live, a per-session **last-synced
  value** (hashed) per direction + an **origin tag** suppress a sync whose payload equals the value just
  pushed/received, so a server→client write the client re-observes does not bounce back — a single user
  copy produces **exactly one round-trip**, no echo storm, no idle-CPU climb. Read-back-your-own-write is
  never treated as new remote content.

### Invariant Re-verification & Security Gate (INV, continuing the series → 07/08) — Phase 30

- [ ] **INV-07** *(isolation regression under clipboard)*: All v1.0–v4.0 safety invariants are
  **re-verified** to survive the clipboard channel, exercised with clipboard active: single-writer WS
  (`-race`), SSRF guard, download quarantine (clipboard proven text-only + size-capped → not a file-exfil
  path), **session isolation** (a cross-session test proves session A cannot read session B's clipboard,
  including shared-mode incognito contexts; the hook/permission are per-context), UI-01 (client writes
  clipboard via `writeText` only), and encrypted persistence unchanged (clipboard text never
  captured/restored, never logged). **Both build legs** (`go build` + `CGO_ENABLED=0 go build`) compile
  and run the clipboard path. No regression in the SPEC §20 MVP acceptance criteria.
- [ ] **INV-08** *(security posture + accepted residual)*: The security review records the **pastejacking
  residual** as a **conscious accepted risk** in `.planning/MILESTONE-SECURITY-REVIEW.md`: a malicious
  isolated page can place a payload on the user's local clipboard on copy, but this is **native-equivalent**
  (any real tab can `writeText` on a copy gesture) and constrained to the minimum blast radius — `text/plain`
  **only** (never rich formats that hide payloads), size-capped (CLIP-02), and **session-scoped clipboard
  event logging** (direction + size, **NOT content**) provides the seam the future DLP milestone attaches to.
  It is a documented decision, not a gap; DLP/content policy is explicitly deferred.

## Future Requirements (Deferred)

- [ ] **DLP / clipboard content policy + audit** — inspect/allow/block clipboard payloads by policy; the
  home for the pastejacking residual (INV-08). Changes the transparent contract → its own milestone.
- [ ] **Rich-HTML clipboard** (`text/html`) — sanitization/XSS surface + payload size + DLP entanglement.
- [ ] **Image clipboard** (`ClipboardItem` / `image/png`) — binary payloads, activation quirks.
- [ ] **Manual clipboard widget fallback** — a degraded path for a real non-Chromium / permission-denied
  client (Guacamole/Kasm-style), only if such a client appears; conflicts with the transparent bar as the
  primary path, so fallback-only.
- [ ] **Idle re-sync on window focus** — only if event-driven sync proves insufficient in practice.
- [ ] Carried v1–v4 debt (SPEC §22): SSRF rebinding TOCTOU · WS Origin check · WebRTC ICE local-IP
  disclosure + UDP egress · PLI-flood rate limiting · live Chromium-crash watcher · off-host/KMS key mgmt ·
  real auth/accounts · sessionStorage/IndexedDB persistence · shared-mode crash blast radius · O26-B
  chunked-manifest full-frame tile bound.

## Out of Scope

- **DLP / clipboard content inspection / policy** — v5.0 is intentionally transparent; policy is a future
  milestone (see Future Requirements). The pastejacking residual is consciously accepted (INV-08).
- **Rich-HTML and image clipboard** — plain `text/plain` only in v5.0.
- **Confirmation dialogs / per-paste opt-in / manual clipboard widget as the primary path** — violates the
  transparency directive; the web platform's own gesture/secure-context gating is the only gate.
- **Background/polling clipboard sync** — event-driven (real copy/paste gesture) only.
- **OS-clipboard bridging (xclip/xsel/wl-copy) / headed Chromium for clipboard** — the pure-CDP mechanism
  makes them unnecessary and they break headless + build-leg parity.
- All v1.0–v4.0 out-of-scope items remain out of scope (container/microVM isolation, audio, upload
  passthrough, download release-to-client, multi-tab UI, clustering, admin UI, real accounts — SPEC §3, §22).

## Traceability

Requirement → phase mapping (from `.planning/ROADMAP.md`). Every v5.0 requirement maps to exactly one phase.

| REQ-ID | Phase |
| ------ | ----- |
| CLIP-01 | Phase 27 — Clipboard Channel + Local→Remote Paste |
| CLIP-02 | Phase 27 — Clipboard Channel + Local→Remote Paste |
| CLIP-03 | Phase 27 — Clipboard Channel + Local→Remote Paste |
| PASTE-01 | Phase 27 — Clipboard Channel + Local→Remote Paste |
| PASTE-02 | Phase 27 — Clipboard Channel + Local→Remote Paste |
| COPY-01 | Phase 28 — Remote→Local Copy |
| COPY-02 | Phase 28 — Remote→Local Copy |
| NORM-01 | Phase 29 — Bidirectional Hardening (Normalization & Echo) |
| NORM-02 | Phase 29 — Bidirectional Hardening (Normalization & Echo) |
| INV-07 | Phase 30 — Isolation Regression & Security Gate |
| INV-08 | Phase 30 — Isolation Regression & Security Gate |
