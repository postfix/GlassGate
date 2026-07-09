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

Derived from the co-driver intake (2026-07-09), the source-verified, **empirically-validated**
clipboard research (`.planning/research/` — STACK/FEATURES/ARCHITECTURE/PITFALLS/SUMMARY), and an
**independent roadmap red-team pre-mortem folded 2026-07-09** (verdict: needs-rework; 2 BLOCKER + 4
MAJOR + 4 MINOR, all code-grounded — every one folded below; see `## Records`
`gate_result G-v5.0-roadmap-redteam`). v1.0 (POC), v2.0 (Streaming Perf & WebRTC), v3.0 (Session
Persistence), and v4.0 (Adaptive Tile Streaming) are validated and archived in git history; see
`MILESTONES.md`. REQ-IDs use fresh categories (CLIP / PASTE / COPY / NORM) and continue the `INV`
series from v4.0 (→ 07/08).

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
- **Pure-CDP / pure-Go mechanism — ships in BOTH build legs.** Paste = `Browser.setPermission` grant
  + `Runtime.evaluate`(`navigator.clipboard.writeText`) seed + a **dedicated real Ctrl+V**
  (`Input.dispatchKeyEvent`); copy = an injected in-page `copy`/`cut` **and `writeText`** hook
  (`Page.addScriptToEvaluateOnNewDocument` + go-rod `page.Expose`). **No OS clipboard binary**
  (xclip/xsel/wl-copy — `wl-copy` absent on host; need a display; break headless + build-leg parity).
  Both `go build` and `CGO_ENABLED=0 go build` compile and run it. (STACK.md, HIGH — empirically
  proven against headless Chromium 149.0.7827.196.)
- **Real paste, not `Input.insertText`, and NOT the printable-key `KeyDown` helper.** `Input.insertText`
  fires an `input` event, NOT a `paste`, so paste-intercepting sites break. The repo's existing
  `internal/input.KeyDown` sets `Text` + `WindowsVirtualKeyCode=0` for a printable 'v', which inserts a
  literal character, NOT the paste accelerator (folded red-team MAJOR-2). PASTE-02 dispatches a
  **dedicated** Ctrl+V (`VK=0x56`, `Code="KeyV"`, **no `Text`** on the ctrl-modified keydown) so the
  site's own `paste` handler fires with `isTrusted:true`. `insertText` is an editable-field fallback only.
- **`clipboard_paste` is the sole paste driver (folded red-team BLOCKER-1).** `web/client.js` already
  forwards `keydown` (incl. Ctrl+V) to the page as `key_down` input; if left alone, one user paste
  dispatches TWO Ctrl+V's (the forwarded one lands first, on an empty/stale page clipboard). The client
  MUST suppress the forwarded `key_down` for the paste combo when clipboard is enabled, so the only
  Ctrl+V the page sees is the server's post-seed dispatch. It MUST NOT suppress Ctrl+**C** — the copy
  direction relies on the forwarded Ctrl+C firing the server-side `copy` event.
- **Mechanism largely retired, but ONE load-bearing assumption is verified in-milestone, not assumed
  (folded red-team BLOCKER-2).** The mechanism is empirically proven for a *single* browser context.
  It was NOT proven that **shared-mode** incognito `BrowserContext`s (the DEFAULT isolation: N contexts
  in one Chromium process) have **independent clipboard buffers** — headless's async-clipboard store may
  be a single per-process `ui::Clipboard`, which would leak a seeded paste across sessions. There is NO
  full measurement-spike phase, but **CLIP-04 is a mandatory pre-build gate in Phase 27** that verifies
  this before the seed path ships; a process-global result triggers a design fork (confine clipboard to
  `process` isolation / clear+re-seed per paste / partition) resolved in discuss-phase-27.

## Milestone invariants (apply to every requirement)

- **Invariant preservation, re-verified not assumed.** The v1.0–v4.0 safety invariants MUST survive
  the clipboard channel: **single-writer WS** (`docs/ARCHITECTURE.md` invariant #1, `-race`), **SSRF
  guard** (clipboard adds no navigation/fetch), **download quarantine** (clipboard is text-only +
  bounded → not a file-exfil path), **session isolation** (clipboard + the injected hook are
  per-session / per incognito `BrowserContext`; no cross-session leak — including the clipboard *buffer*
  itself, CLIP-04), **UI-01 no-target-HTML-in-client-DOM** (invariant #7 — the client writes received
  clipboard via `writeText` only, never `innerHTML`/DOM), and **encrypted persistence** (clipboard text
  is ephemeral — never captured into the store, never logged).
- **Single writer.** The server→client copy push goes through `session.Send` (the write pump) — never
  a second goroutine writing the socket.
- **Wire budget.** Every clipboard payload obeys a hard size cap within the 1 MiB `SetReadLimit(1<<20)`
  contract, in BOTH directions (the browser client sets no read limit — MAP.md finding O26-B — so the
  server caps its push explicitly).
- **Both build legs.** The pure-CDP mechanism compiles + runs under `cgo` and `CGO_ENABLED=0`.
- **No echo.** Once both directions are live, a bidirectional cycle must not storm the WS — a copy
  produces exactly one round-trip — while a legitimate deliberate re-paste of just-copied text still works.

## v5.0 Requirements

### Clipboard Channel Foundation (CLIP) — Phase 27

- [ ] **CLIP-01** *(additive control-message pair + caps flag)*: A new pair of control messages rides the
  existing forward-compatible envelope — `clipboard_paste{text}` (client→server) decoded in the
  `internal/server/websocket.go` `readLoop`, and `clipboard_content{text}` (server→client) pushed via
  `session.Send` through the single-writer write pump. Unknown-type tolerance is preserved (no protocol
  version bump). The `caps` handshake advertises a `clipboard` capability flag (additive, same discipline
  as `webrtc`), and the client **gates all local-clipboard access on it** — a clipboard-disabled server
  ⇒ the client never touches `navigator.clipboard` (folded MINOR-3). C→S dispatch runs inline in the read
  loop (never writes the socket); S→C serializes through the one pump goroutine (invariant #1 preserved).
- [ ] **CLIP-02** *(payload bound, both directions)*: A hard maximum clipboard payload size (pinned at
  plan-time, ≤ the 1 MiB `SetReadLimit` budget) is enforced on BOTH directions — the client caps a
  paste before sending so an oversize paste never trips the uplink read limit and drops the socket; the
  server caps its `clipboard_content` push explicitly (the browser client has no read limit, O26-B).
  Over-cap payloads truncate-with-marker or drop-with-log; they NEVER wedge the socket.
- [ ] **CLIP-03** *(config toggle, default on)*: Clipboard sync is operator-controllable via a single
  config/CLI knob (e.g. `clipboard.enabled`), **default true**, mirroring GlassGate's config-selectable
  posture. When disabled: no hook is injected, no permission granted, no clipboard control message
  honored, and `clipboard:false` is advertised in `caps` (so the client never reads the local clipboard)
  — the v1–v4 no-clipboard posture is unchanged. There is **no per-transfer UI** in either state.
- [ ] **CLIP-04** *(shared-mode clipboard-buffer isolation gate — pre-build, folded BLOCKER-2)*: BEFORE
  the paste seed path ships, empirically confirm that two incognito `BrowserContext`s in one shared-mode
  Chromium process have **independent clipboard buffers**: grant clipboard + seed `writeText` in context
  A, then assert context B — with its own grant — CANNOT `readText` A's value. **GO** ⇒ proceed with the
  seed-based paste. **Process-global** ⇒ a design fork (confine clipboard to `browser.isolation=process`
  and degrade/refuse in shared; OR clear+re-seed the buffer around each paste; OR partition) resolved in
  discuss-phase-27. INV-07 later asserts the chosen guarantee explicitly. This retires the one mechanism
  assumption the single-context empirical probe never exercised.

### Local → Remote Paste (PASTE) — Phase 27

- [ ] **PASTE-01** *(client capture, gesture-driven, sole paste driver)*: `web/client.js` captures the
  user's paste gesture (the `paste` event and/or a Ctrl+V keydown), reads the local clipboard text via
  `navigator.clipboard.readText()` (transient activation present by construction), and sends one
  `clipboard_paste{text}` control message. It is **event-driven only — never polling**, gated on the
  `caps.clipboard` flag, asserts `window.isSecureContext` + `navigator.clipboard` at init, and degrades
  **loudly** (a logged status), never silently. **It is the SOLE paste driver (folded BLOCKER-1):** when
  clipboard is enabled the keydown handler SUPPRESSES the forwarded `key_down` for the paste combo
  (Ctrl/Cmd+V) so the page sees only the server's post-seed Ctrl+V — and it MUST NOT suppress Ctrl+C.
- [ ] **PASTE-02** *(server injects a REAL, dedicated paste)*: On `clipboard_paste`, the server (via a
  new `Session.ClipboardPaste(text)` mirroring `Session.Input`, nil-/closed-page-safe, never touching the
  socket) (1) grants the session's browser context `clipboard-read`+`clipboard-write` once via
  `Browser.setPermission` **scoped to the session's `BrowserContextID`** (mirror
  `internal/browser/downloads.go` `downloadBehaviorCtx`), (2) seeds the page clipboard via
  `Runtime.evaluate`→`navigator.clipboard.writeText(text)`, then (3) dispatches a **dedicated Ctrl+V** —
  `WindowsVirtualKeyCode=0x56`, `Code="KeyV"`, **no `Text`** on the ctrl-modified keydown, Control-down →
  V-down (+ matching keyups), NOT the printable-key `KeyDown` path (folded MAJOR-2) — so the target
  site's own `paste` handler fires with `isTrusted:true` and correct `clipboardData`. The paste lands
  only in a **focused** editable, which relies on the user's prior forwarded click/focus gesture, so the
  E2E clicks-to-focus first (folded MINOR-4). Verified against a paste-intercepting target
  (contenteditable / SPA), not only a plain `<input>`: one client Ctrl+V ⇒ exactly ONE page `paste` event
  carrying the seeded text. `Input.insertText` is the documented editable-field fallback.

### Remote → Local Copy (COPY) — Phase 28

- [ ] **COPY-01** *(per-session copy/cut + writeText hook → push)*: The server injects, **per session /
  per incognito `BrowserContext`**, a capture-phase hook via `Page.addScriptToEvaluateOnNewDocument` + a
  go-rod `page.Expose` JS→Go binding that (a) reads the selection on a `copy`/`cut` event —
  `getSelection().toString()` for DOM, `activeElement.value[selectionStart..selectionEnd]` for
  `<input>`/`<textarea>` (per the STACK.md text-field note) — AND (b) **intercepts page-initiated
  `navigator.clipboard.writeText()` / `ClipboardItem` text** (wrap the original, call it, forward the
  string), because modern "Copy" buttons call `writeText` directly and fire NO copy event (folded
  MAJOR-1). Each pushes one `clipboard_content{text}` via `session.Send`. The server-side PASTE-02 seed
  also calls `writeText`, so that self-trigger MUST be tagged so NORM-02 suppresses it. An
  **empty/whitespace-only** selection/writeText is a **no-op — never push `""`** (folded MAJOR-4, pulled
  forward from NORM so a copy cannot clobber the user's real local clipboard the instant P28 lands). **No
  `readText` polling.** The binding + injected script are session-scoped so no session can observe
  another's clipboard.
- [ ] **COPY-02** *(client writes the local clipboard)*: On `clipboard_content`, `web/client.js` writes
  the text to the local OS clipboard via `navigator.clipboard.writeText()`. If the write rejects because
  the document is not focused, it queues the last value and retries on the next `focus`/`visibilitychange`
  (never drops silently). The received text is treated as an **opaque string written via `writeText`
  only — never `innerHTML`/DOM insertion** (UI-01). Verification is honest about its reach (folded
  MINOR-2): the automatable requireChromium E2E asserts the client's own `navigator.clipboard.readText()`
  returns the byte-exact text (the E2E "client" is headless Chromium — an in-process buffer); a separate
  **manual UAT** step confirms the true desktop-OS-clipboard leg (paste into a native app).

### Bidirectional Hardening: Normalization & Echo Suppression (NORM) — Phase 29

- [ ] **NORM-01** *(text normalization & bounds)*: Clipboard text is normalized on the wire — canonical
  **LF** line endings (no CRLF doubling across the Windows-client/Linux-Chromium boundary), **UTF-8
  rune-safe** end-to-end (never byte-slice for truncation; truncate on rune boundaries), and embedded
  NUL/control characters handled defensively; multi-line Windows text + emoji/CJK round-trip byte-exact
  both ways. The CLIP-02 size cap is enforced here as the truncation point. *(The empty-clipboard no-op
  landed earlier in COPY-01/Phase 28, since a copy-out can clobber the local clipboard before P29.)*
- [ ] **NORM-02** *(correctly-scoped self-echo guard, folded MAJOR-3)*: A **one-shot, short-window**
  guard, consumed by the single expected read-back, suppresses the write→`readText` self-echo introduced
  by COPY-01's `writeText` interception (the server seed, or a value the client just wrote to its own
  local clipboard). It does **NOT** persistently value-equality-filter, and a user-**gesture**-initiated
  paste **BYPASSES** dedup entirely (the gesture proves intent) — so a legitimate deliberate re-paste of
  just-copied text still pastes. A per-session origin tag distinguishes a self-write from genuine content.
  Verified: a copy of "foo" then a deliberate re-paste of "foo" STILL pastes; no echo storm, no idle-CPU
  climb.

### Invariant Re-verification & Security Gate (INV, continuing the series → 07/08) — Phase 30

- [ ] **INV-07** *(isolation regression under clipboard)*: All v1.0–v4.0 safety invariants are
  **re-verified** to survive the clipboard channel, exercised with clipboard active: single-writer WS
  (`-race`), SSRF guard, download quarantine (clipboard proven text-only + size-capped → not a file-exfil
  path), **session isolation** — a cross-session test asserts the CLIP-04 clipboard-**buffer** isolation
  explicitly (buffer partition AND per-context permission-scoping, not merely "A can't read B"), including
  shared-mode incognito contexts — UI-01 (client writes clipboard via `writeText` only), and encrypted
  persistence unchanged (clipboard text never captured/restored, never logged). The leak audit
  **enumerates the copy-hook `page.Expose`/`EachEvent(bindingCalled)` goroutine + per-session binding by
  name** (folded MINOR-1, matching the v3/v4 named-goroutine precedent), across the six teardown triggers.
  **Both build legs** compile and run the clipboard path. No regression in the SPEC §20 MVP criteria.
- [ ] **INV-08** *(security posture + accepted residual)*: The security review records the **pastejacking
  residual** as a **conscious accepted risk** in `.planning/MILESTONE-SECURITY-REVIEW.md`: a malicious
  isolated page can place a payload on the user's local clipboard on copy, but this is **native-equivalent**
  (any real tab can `writeText` on a copy gesture) and constrained to the minimum blast radius — `text/plain`
  **only** (never rich formats that hide payloads), size-capped (CLIP-02), and **session-scoped clipboard
  event logging** (direction + size, **NOT** content) provides the seam the future DLP milestone attaches to.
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
| CLIP-04 | Phase 27 — Clipboard Channel + Local→Remote Paste |
| PASTE-01 | Phase 27 — Clipboard Channel + Local→Remote Paste |
| PASTE-02 | Phase 27 — Clipboard Channel + Local→Remote Paste |
| COPY-01 | Phase 28 — Remote→Local Copy |
| COPY-02 | Phase 28 — Remote→Local Copy |
| NORM-01 | Phase 29 — Bidirectional Hardening (Normalization & Echo) |
| NORM-02 | Phase 29 — Bidirectional Hardening (Normalization & Echo) |
| INV-07 | Phase 30 — Isolation Regression & Security Gate |
| INV-08 | Phase 30 — Isolation Regression & Security Gate |

## Records

```yaml
gate_result:
  id: G-v5.0-roadmap-redteam
  gate: roadmap-red-team-pre-mortem
  evaluator: independent-red-team
  phase: null
  milestone: v5.0
  emitted_at: 2026-07-09T14:00:00.000Z
  verdict: needs-rework
  disposition: folded
  summary: >
    Independent adversarial pre-mortem of the v5.0 roadmap (phases 27-30), grounded in the real code
    seams. All findings folded into REQUIREMENTS.md + ROADMAP.md before ratification.
  findings:
    - id: B1
      severity: blocker
      title: Ctrl+V double-dispatch (existing client key_down forwarding collides with PASTE-02's dispatched Ctrl+V)
      fold: PASTE-01 makes clipboard_paste the sole paste driver — client suppresses the forwarded key_down for the paste combo (Ctrl/Cmd+V), never Ctrl+C.
    - id: B2
      severity: blocker
      title: Shared-mode (default) clipboard buffer likely per-process, not per-BrowserContext -> cross-session seed leak; contradicts the "no spike" premise
      fold: New CLIP-04 pre-build buffer-isolation gate in Phase 27; INV-07 asserts buffer isolation explicitly; contingent design fork resolved in discuss-27; "no spike" premise softened.
    - id: M1
      severity: major
      title: copy/cut-event hook misses page-initiated navigator.clipboard.writeText() (modern Copy buttons)
      fold: COPY-01 also intercepts writeText/ClipboardItem; the PASTE-02 self-seed is tagged for NORM-02 suppression.
    - id: M2
      severity: major
      title: repo internal/input.KeyDown produces a char-insert (Text set, VK=0), not the paste accelerator
      fold: PASTE-02 dispatches a dedicated Ctrl+V (VK=0x56, Code=KeyV, no Text); not the printable-key KeyDown path.
    - id: M3
      severity: major
      title: persistent value-equality echo dedup wrongly suppresses a legitimate user re-paste
      fold: NORM-02 reframed to a one-shot short-window self-echo guard; user-gesture paste bypasses dedup.
    - id: M4
      severity: major
      title: empty-clipboard no-op + normalization needed at P28 (copy-out), not deferred to P29 -> empty copy clobbers local clipboard
      fold: empty/whitespace no-op pulled forward into COPY-01/Phase 28; fuller normalization stays NORM-01/Phase 29.
    - id: m1
      severity: minor
      title: copy-hook binding-pump goroutine not named in the P30 leak matrix
      fold: INV-07 enumerates the page.Expose/EachEvent(bindingCalled) goroutine + per-session binding by name.
    - id: m2
      severity: minor
      title: P28 "real OS clipboard" acceptance is not automatable in a headless-Chromium E2E
      fold: COPY-02 verifies the automatable client readText byte-exact + a separate manual UAT for the desktop-OS leg.
    - id: m3
      severity: minor
      title: caps handshake does not advertise clipboard.enabled -> client reads local clipboard even when disabled
      fold: CLIP-01 adds a clipboard flag to caps; the client gates all local-clipboard access on it.
    - id: m4
      severity: minor
      title: PASTE-02 assumes the correct editable is focused server-side
      fold: PASTE-02 states the paste relies on the forwarded focus gesture; the P27 E2E clicks-to-focus first.
```
