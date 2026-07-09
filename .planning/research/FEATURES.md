# Feature Research

**Domain:** Bidirectional plain-text clipboard sync for a server-side Remote Browser Isolation (RBI) gateway (v5.0 "Transparent Clipboard Sync")
**Researched:** 2026-07-09
**Confidence:** HIGH (RBI/VDI prior art + browser Clipboard API facts are all source-cited; the GlassGate-specific mechanism is cross-checked against the sibling `.planning/research/STACK.md` clipboard-mechanism research and the existing seams in `.planning/codebase/MAP.md`).

Scope guardrail for this whole document: **plain text, bidirectional, transparent.** Rich HTML clipboard, image clipboard, and DLP/content policy are explicitly OUT (future milestones) and appear only under Anti-Features / Future Consideration.

## Feature Landscape

Every mature browser-delivered remote-desktop / RBI product converges on the same shape: **two independent one-way plain-text channels** (local→remote and remote→local), each carried by a single small control message, ideally driven by the user's real Ctrl+C / Ctrl+V gesture so it feels native. The products split into two camps on UX:

- **Seamless (transparent) mode** — copy/paste "just works" via the browser's async Clipboard API, no extra clicks. Kasm and Chrome Remote Desktop default to this on Chromium-based local browsers. This is GlassGate's target bar.
- **Manual widget mode** — a clipboard text-area inside a menu that the user must open, paste into, and read from. Guacamole and Kasm's non-Chromium fallback use this. It is the anti-feature for a "transparent" product and only survives as a compatibility fallback.

### Table Stakes (Users Expect These)

Missing any of these makes clipboard sync feel broken.

| Feature | Why Expected | Complexity | Notes |
| --------- | ------------------ | --------------- | ---------------------- |
| Local→remote paste (Ctrl+V lands in the remote page) | Users assume pasting into a form in the isolated site works exactly like a native tab | MEDIUM | Client reads the local clipboard on the paste gesture (`paste` event / `navigator.clipboard.readText`), ships one control message; server seeds the server-side Chromium clipboard via CDP then dispatches Ctrl+V so the site's *own* `paste` handler fires (per `STACK.md`: `InputInsertText` alone does NOT fire a `paste` ClipboardEvent). Reuses the existing `controlMessage` envelope + `internal/input` key dispatch. |
| Remote→local copy (Ctrl+C in the remote page reaches the local clipboard) | Copying text out of the isolated site is half the value; a one-way clipboard is the #1 complaint | MEDIUM | Server intercepts in-page `copy`/`cut` (injected hook reading `event.clipboardData`/`getSelection()`, forwarded via a go-rod `Expose` binding), pushes one server→client control message via `session.Send`; client writes it to the local clipboard. |
| No extra clicks / native keystrokes only | "Transparent = indistinguishable from a native web page" is the milestone's core promise | MEDIUM | Must piggyback on the real copy/paste gestures, never a separate button or menu. This is what separates seamless mode (Kasm/CRD) from the manual widget (Guacamole). |
| Plain-text (UTF-8) fidelity, incl. unicode/emoji/CJK | Text must arrive byte-for-byte; mangled unicode reads as a bug | LOW–MEDIUM | Normalize line endings (CRLF↔LF) and preserve multi-byte UTF-8. The existing `input.InsertText` path already proves non-US/CJK/emoji entry works over CDP. |
| Obeys the platform's own clipboard rules | Native behavior *is* the gating; users expect the same gesture/permission prompts they'd see on any site | LOW | Client runs on localhost = a secure context, so `navigator.clipboard` is available; the user-gesture (transient-activation) requirement is satisfied naturally because the sync rides the actual Ctrl+C/Ctrl+V. No invented dialogs (co-driver directive). |
| Both directions independently reliable | The recurring failure across CRD/Kasm is "sync works one way only" | MEDIUM | Local→remote and remote→local are separate mechanisms and MUST be tested/verified separately (see PITFALLS "looks-done-but-isnt"). |

### Differentiators (Competitive Advantage)

Not required, but where GlassGate can be better than the prior art.

| Feature | Value Proposition | Complexity | Notes |
| --------- | ----------------- | --------------- | ---------------------- |
| Pure-CDP / no external OS binary | Ships in BOTH build legs (`go build` cgo AND `CGO_ENABLED=0`) — no dependency on `xclip`/`xdotool`/`xsel`, which many self-hosted VNC/RBI setups fight to install | MEDIUM | `STACK.md` verdict: headless Chromium v149 (`--headless=new`) reads/writes its clipboard via CDP (`Browser.setPermission` + `Runtime.evaluate` navigator.clipboard, Ctrl+V dispatch, in-page copy hook) with no Xvfb. Keeps the gateway self-contained. |
| Fires the site's real copy/paste handlers | Rich web apps (Google Docs-style editors, code editors) that intercept paste behave correctly, not just plain `<input>` fields | MEDIUM | The Ctrl+V-after-seed approach (vs naive text insertion) is what makes intercepting SPAs work; a differentiator over products that only stuff a text field. |
| Zero-UI seamless mode by default (localhost secure context) | Matches Kasm/CRD "seamless" tier without the Chromium-only caveat those hit, because GlassGate's client is always a localhost Chromium-class context | LOW | Kasm/Guacamole degrade to a manual widget on Firefox/Safari; GlassGate's controlled localhost client sidesteps that for v5.0. |
| Bounded, single-WebSocket transport reuse | No new socket, no new port — clipboard is just another control message on the existing pump | LOW | Reuses the single-writer write pump (`session.Send`) and the `controlMessage` read loop; additive and forward-compatible (unknown types already ignored). |

### Anti-Features (Commonly Requested, Often Problematic)

| Feature | Why Requested | Why Problematic | Alternative |
| --------- | ---------------- | ----------------- | ----------------- |
| Manual clipboard text-area / widget (Guacamole-style, Kasm non-Chromium fallback) | "Guarantees it works on every browser" | Breaks the transparent bar — an extra menu open + click + paste-into-box + read-from-box; it is the exact opposite of "indistinguishable from native" | Rely on gesture-driven async Clipboard API on the localhost client; keep a widget only as an OUT-of-scope future fallback for non-Chromium clients. |
| Confirmation dialog / per-paste opt-in "for safety" | Feels safer; some RBI vendors add a consent gate | Directly violates the co-driver directive (NO invented friction); not native; trains users to click through | The web platform's own user-gesture + secure-context rules are the only gate — that *is* native behavior. |
| Continuous background clipboard polling (sync without a gesture) | "Always in sync, no keystroke needed" | Chrome requires document focus + `clipboard-read` permission; polling spams `NotAllowedError` / "Document is not focused" DOMExceptions, is a privacy leak, and burns CPU | Event-driven only: local→remote on the `paste` gesture, remote→local on the page's `copy`/`cut` event. |
| Rich-HTML / formatted clipboard (`text/html`, styles) | Users copy formatted text and expect formatting kept | Large payloads, sanitization/XSS surface, breaks the 1 MiB wire budget, and is a DLP concern — all out of v5.0 scope | Plain text only (`text/plain`) for v5.0; formatted clipboard is a future milestone. |
| Image clipboard (`image/png` via `ClipboardItem`) | Screenshot copy/paste | Binary blobs, huge payloads, `write()`/`ClipboardItem` complexity, activation quirks (Safari) | OUT — future milestone, noted in Future Consideration. |
| DLP / content-inspection policy on clipboard | Enterprises want to block sensitive data crossing the boundary | v5.0 is intentionally transparent; adding policy now changes the contract and the milestone's purpose | OUT — future milestone. v5.0 accepts the residual pastejacking risk *consciously* (see PITFALLS Pitfall 1); DLP is where it gets addressed. |

## Feature Dependencies

```
[Local→remote paste (Ctrl+V)]
    └──requires──> [Clipboard control-message on the existing WS envelope]
                       └──requires──> [Wire-budget bound (reuse 1 MiB SetReadLimit uplink)]
    └──requires──> [CDP clipboard seed + Ctrl+V dispatch] ──uses──> [internal/input key path]

[Remote→local copy (Ctrl+C)]
    └──requires──> [In-page copy/cut hook injected server-side]
                       └──requires──> [server→client control push (session.Send single-writer pump)]
    └──requires──> [Text normalization (CRLF/LF, UTF-8, empty)]

[Echo-suppression] ──enhances──> [Local→remote paste] AND [Remote→local copy]  (needed once BOTH are wired)

[Manual widget fallback] ──conflicts──> [Transparent / no-extra-clicks table stake]
[DLP policy]             ──conflicts──> [Transparent gating (v5.0)]
```

### Dependency Notes

- **Both directions require the wire-budget bound:** every clipboard payload (both ways) must respect a hard size cap; the uplink already has `c.SetReadLimit(1 << 20)` (1 MiB) in `handleWS`, so client→server paste is bounded for free, and the server→client copy push must enforce the same cap explicitly (the browser sets no read limit — see MAP.md finding O26-B). Over-cap payloads truncate/drop, they never wedge the socket.
- **Echo-suppression enhances (and becomes mandatory for) both directions:** with only one direction wired there is no loop; the moment both are live, a server→client copy that the client writes locally can re-trigger the client's own paste/clipboard-change and bounce back — so echo-suppression is a dependency of "bidirectional," not an optional extra.
- **Copy capture depends on the single-writer pump:** the remote→local push MUST go through `session.Send` so it serializes with frames/control on the one write goroutine (invariant INV-1); a second writer corrupts the socket.
- **Manual widget conflicts with the transparent table stake:** they are mutually exclusive as the *primary* path; the widget is only ever an out-of-scope fallback.

## MVP Definition

### Launch With (v1 = the v5.0 milestone)

Minimum viable transparent plain-text clipboard.

- [ ] Local→remote paste (Ctrl+V) via the existing control envelope + CDP seed + Ctrl+V dispatch — the core "paste into isolated site" behavior.
- [ ] Remote→local copy (Ctrl+C) via injected copy/cut hook + `session.Send` push + local `writeText` — the other half; a one-way clipboard is a known anti-pattern.
- [ ] Plain-text normalization: CRLF↔LF, UTF-8 preserved, empty-clipboard no-op, size cap ≤ 1 MiB.
- [ ] Echo/loop suppression once both directions are live (last-synced-value dedup).
- [ ] Isolation regression gate: SSRF (INV-3), download-quarantine (INV-4), session-isolation (INV-5), single-writer (INV-1), no-target-HTML-in-client-DOM (INV-7), persistence all re-verified as preserved.

### Add After Validation (v1.x)

- [ ] Manual clipboard widget fallback — trigger: a real non-Chromium / permission-denied client appears and needs a degraded path.
- [ ] Idle re-sync on window focus — trigger: users report stale clipboard after switching away and back (only if event-driven proves insufficient).

### Future Consideration (v2+)

- [ ] Rich-HTML clipboard (`text/html`) — defer: sanitization/XSS + payload size + DLP entanglement.
- [ ] Image clipboard (`ClipboardItem` / `image/png`) — defer: binary payload + activation quirks.
- [ ] DLP / clipboard content policy + audit — defer: changes the transparent contract; this is where the accepted pastejacking residual is finally addressed.

## Feature Prioritization Matrix

| Feature | User Value | Implementation Cost | Priority |
| --------- | --------------- | ------------------- | -------- |
| Local→remote paste (Ctrl+V) | HIGH | MEDIUM | P1 |
| Remote→local copy (Ctrl+C) | HIGH | MEDIUM | P1 |
| Text normalization + size cap | MEDIUM | LOW | P1 |
| Echo/loop suppression | HIGH (correctness) | LOW–MEDIUM | P1 |
| Isolation regression gate | HIGH (safety) | LOW | P1 |
| Manual widget fallback | LOW | MEDIUM | P3 |
| Rich-HTML / image / DLP | MEDIUM | HIGH | P3 (future) |

**Priority key:** P1 = must have for the v5.0 launch · P2 = should have, add when possible · P3 = nice to have / future.

## Competitor Feature Analysis

| Feature | Apache Guacamole | noVNC | Kasm Workspaces | Chrome Remote Desktop | Cameyo (VAD) | Our Approach (GlassGate v5.0) |
| --------- | ---------------- | ----- | --------------- | --------------------- | ------------ | ------------ |
| Protocol shape | `clipboard` instruction (stream w/ mimetype `text/plain`) each way | `clipboard` event (server→client, `detail.text`) + `RFB.clipboardPasteFrom(text)` (client→server) | Async Clipboard API bridged into KasmVNC | Native RDP-style clipboard channel | HTML5 session clipboard bridge | One additive `clipboard` control message each way on the existing single WebSocket |
| Transparent (no clicks) | No — manual text-area in menu (auto-sync only if Clipboard API enabled) | Depends on integrator; event/method are the primitives | Yes on Chromium-based local browsers ("seamless clipboard") | Yes (Ctrl+C/Ctrl+V), needs "Enable clipboard synchronization" | Yes on HTTPS + Chromium; consent prompt by default | Yes — gesture-driven, zero UI, localhost secure context |
| Non-Chromium fallback | The manual text-area IS the mechanism | Integrator-provided | Manual clipboard widget (Firefox/Safari/IE) | Limited | Manual paste over HTTP; block on non-secure | OUT of v5.0 (future widget) |
| Client permission handling | Clipboard API permission when enabled; else manual box | Uses standard Clipboard API in the wrapper | Async Clipboard API prompt (Chromium) | Browser clipboard permission | Consent-to-share prompt; requires HTTPS | Rely on platform gesture + secure-context (localhost); no invented dialog |
| Privacy affordance | Clipboard contents hidden until user clicks ("Click to view") | n/a | n/a | n/a | Allow/Block at session launch | Transparent by design; DLP deferred (residual accepted) |
| Known failure mode | Requires opening menu + pasting into box | `clipboardPasteFrom` no-ops if not applied correctly | "works one way only" bug reports (Chrome container) | "sync only works one way" support threads | Fails silently over plain HTTP | Guard against one-way + echo loops explicitly (PITFALLS) |

## Sources

- Apache Guacamole Manual v1.6.0 — "Copying/pasting text" (menu text-area, `Ctrl+Alt+Shift`, auto-sync when Clipboard API enabled, "Click to view clipboard contents" privacy banner): https://guacamole.apache.org/doc/gug/using-guacamole.html
- Apache Guacamole `clipboard` protocol instruction + `guacamole-server/src/common/clipboard.c`: https://github.com/apache/guacamole-server/blob/main/src/common/clipboard.c ; protocol overview https://deepwiki.com/apache/guacamole-client/3.2-protocol-and-tunneling
- noVNC API — `clipboard` event (`detail.text` DOMString, server→client) and `RFB.clipboardPasteFrom(text)` (client→server): https://novnc.com/noVNC/docs/API.html
- Kasm Workspaces — "seamless clipboard for Chromium based browsers", manual clipboard control for non-Chromium: https://www.kasmweb.com/cloud-personal/docs/latest/control_panel.html ; Browser Isolation guide https://www.kasmweb.com/docs/latest/guide/browser_isolation.html ; KasmVNC clipboard discussion https://github.com/kasmtech/KasmVNC/discussions/248 ; one-way clipboard bug https://github.com/kasmtech/workspaces-issues/issues/85
- Chrome Remote Desktop — bidirectional clipboard sync, "Enable clipboard synchronization", recurring one-way-only reports: https://support.google.com/chrome/thread/275918447 (sync only works one way) ; https://superuser.com/questions/1444735/
- Cameyo (Virtual App Delivery) — HTML5 session clipboard for text, HTTPS required, consent-to-share prompt, ChromeOS Clipboard Connector: https://helpcenter.cameyo.com/support/solutions/articles/80000212618-clipboard-support-in-html5-sessions ; https://support.google.com/cameyo/answer/16475834 ; https://helpcenter.cameyo.com/support/solutions/articles/80001061605-re-enabling-copy-paste-feature-if-blocked
- MDN Clipboard API (`readText`/`writeText` secure-context + security requirements): https://developer.mozilla.org/en-US/docs/Web/API/Clipboard/readText ; web.dev "Unblocking clipboard access" (async model auto-prompts): https://web.dev/articles/async-clipboard
- Sibling GlassGate research: `.planning/research/STACK.md` (CDP + go-rod clipboard mechanism, headless verdict) and `.planning/codebase/MAP.md` (seams: `controlMessage`/`readLoop`, `session.Send` single-writer pump, `internal/input` `InputInsertText`, `SetReadLimit(1<<20)`).

---
*Feature research for: bidirectional plain-text clipboard sync in a server-side RBI gateway*
*Researched: 2026-07-09*
