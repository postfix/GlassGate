# Stack Research

**Domain:** Server-side browser gateway (RBI) — bidirectional **plain-text** clipboard sync between a thin web client and a server-side (headless) Chromium page, driven in Go via go-rod v0.116.2 / CDP
**Researched:** 2026-07-09
**Confidence:** HIGH (every claim below is source-verified against the go-rod module cache, the Chrome DevTools Protocol `tot` docs, or MDN — **and** empirically confirmed by a live pure-CDP probe against this host's headless Chromium 149.0.7827.196; see *Empirical Verification*)

> ## THE mechanism, per direction (read this first)
>
> **Client → server (paste INTO the isolated page) — RECOMMENDED:**
> **Seed + real Ctrl+V.** On a `clipboard_paste{text}` control message: (1) grant the session's
> browser context `clipboard-read`+`clipboard-write` once via CDP `Browser.setPermission`; (2)
> `navigator.clipboard.writeText(text)` via `Runtime.evaluate` (go-rod `page.Eval`) to seed the page's
> clipboard; (3) dispatch a **real** Ctrl+V via `Input.dispatchKeyEvent` (reuse `internal/input`).
> The target site's own `paste` handler then fires with `isTrusted:true` and the correct
> `clipboardData` — indistinguishable from native. Pure CDP/JS: **no OS binary, ships in both build legs.**
> *Fallback:* if a site swallows Ctrl+V, `Input.insertText` (already in `internal/input/keyboard.go`)
> types the text into the focused editable (fires `input`, **not** `paste`).
>
> **Server → client (copy FROM the isolated page) — RECOMMENDED:**
> **In-page copy/cut event hook.** Inject (`Page.addScriptToEvaluateOnNewDocument`, or go-rod
> `page.Expose` binding) a capture-phase `copy`/`cut` listener that reads the selection
> (`activeElement.value[selectionStart..selectionEnd]` for `<input>`/`<textarea>`, else
> `getSelection().toString()`) and forwards it to Go over the existing WebSocket; the client writes
> it to the local clipboard with `navigator.clipboard.writeText()`. Fires exactly when the user
> copies; deterministic; pure CDP/JS.
> *Fallback:* with `clipboard-read` granted, poll `navigator.clipboard.readText()` — works for
> DOM/contenteditable selections but is racy/stale for text-field copies, so it is a fallback only.
>
> **What NOT to use:** OS clipboard (`xclip`/`xsel`/`wl-copy`) — needs a display, fails pure-headless,
> external binary breaks `CGO_ENABLED=0` parity of "no OS deps"; synthetic `new ClipboardEvent()` via
> `Runtime.evaluate` — `isTrusted:false`, rejected by strict handlers; `document.execCommand` — deprecated.

## Recommended Stack

### Core Technologies

| Technology | Version | Purpose | Why Recommended |
| --- | --- | --- | --- |
| **CDP `Input.dispatchKeyEvent` (real Ctrl+V)** | Chromium 149 / CDP `tot` | Client→server: trigger the site's native `paste` after seeding the clipboard | Only path that produces a **trusted** `paste` event (`isTrusted:true`) carrying `clipboardData` the target's own handler reads — the "transparent/native" requirement. go-rod `proto.InputDispatchKeyEvent` (`lib/proto/input.go:177`, `ProtoReq "Input.dispatchKeyEvent"` `:232`); CDP [Input.dispatchKeyEvent](https://chromedevtools.github.io/devtools-protocol/tot/Input/#method-dispatchKeyEvent). Already wired in `internal/input/keyboard.go` (`KeyDown`/`KeyUp`, modifiers Ctrl=2). **HIGH** (empirically: paste fired, `isTrusted:true`, text correct). |
| **CDP `Runtime.evaluate` → `navigator.clipboard.writeText()`** | Chromium 149 / CDP `tot` | Client→server: seed the page clipboard before Ctrl+V | Pure-JS, no OS clipboard. go-rod `proto.RuntimeEvaluate` (`lib/proto/runtime.go:887`; fields `UserGesture:916`, `AwaitPromise:920`, `ReturnByValue:910`) or `page.Eval`/`page.Evaluate` (`page_eval.go:118,123` → `Runtime.callFunctionOn`, `.ByUser()` sets `UserGesture` `page_eval.go:100`). MDN: `writeText` is secure-context only, throws `NotAllowedError` if not allowed ([writeText](https://developer.mozilla.org/en-US/docs/Web/API/Clipboard/writeText)). **HIGH**. |
| **CDP `Browser.setPermission` (clipboard-read / clipboard-write)** | Chromium 149 / CDP `tot` | Grant the session's browser context standing clipboard permission so writeText/readText need no per-op gesture | MDN Chromium rule: *"Writing requires either the `clipboard-write` permission **or** transient activation. If the permission is granted, it persists, and further transient activation is not required."* ([Clipboard_API §Security](https://developer.mozilla.org/en-US/docs/Web/API/Clipboard_API)). go-rod `proto.BrowserSetPermission` (`lib/proto/browser.go:222`, `ProtoReq "Browser.setPermission"` `:238`) with `BrowserPermissionDescriptor{Name, AllowWithoutSanitization}` (`:160-182`). CDP marks `Browser.grantPermissions` **Deprecated → use setPermission** ([Browser](https://chromedevtools.github.io/devtools-protocol/tot/Browser/#method-setPermission)). Scope per-session via `BrowserContextID` exactly like `downloadBehaviorCtx` (`internal/browser/downloads.go:27-40`). **HIGH** (empirically granted + used). |
| **In-page copy/cut hook via `Page.addScriptToEvaluateOnNewDocument` + go-rod `page.Expose`** | go-rod v0.116.2 | Server→client: capture what the user copies inside the page and hand it to Go | The copy event is the deterministic capture point (fires on user copy, survives to the JS→Go binding). go-rod `page.Expose` (`page_eval.go:186`) wires `Runtime.addBinding` + injects the binding via `EvalOnNewDocument` (`page.go:879` → `proto.PageAddScriptToEvaluateOnNewDocument`, `lib/proto/page.go:1673`) and pumps `Runtime.bindingCalled` through `page.EachEvent` (`page.go:683`). **HIGH** (copy interception empirically captured DOM selection text with `isTrusted:true`). |
| **go-rod v0.116.2 / CDP** | v0.116.2 (Chromium 149.0.7827.196) | The Go↔Chromium control surface all of the above ride on | Already the project's browser layer (`internal/browser`). `*rod.Browser` and `*rod.Page` both satisfy `proto.Client` (`browser.go:240`, `page.go:1008`), so `proto.*{...}.Call(browser|page)` is the uniform call convention. Pure Go — compiles in **both** `go build` (cgo) and `CGO_ENABLED=0 go build` legs. **HIGH**. |

### Supporting Libraries

| Library | Version | Purpose | When to Use |
| --- | --- | --- | --- |
| `internal/input` (`keyboard.go`) | in-repo | `KeyDown`/`KeyUp` (Ctrl+V) and `InsertText` | Reuse `KeyDown`/`KeyUp` for the real Ctrl+V; `InsertText` is the paste fallback. No new code path needed for key dispatch. |
| `internal/server/websocket.go` (`controlMessage` / `readLoop` / `writePump`) | in-repo | Transport for `clipboard_paste` (client→server) and `clipboard_copy` (server→client) control messages | Add two `controlMessage` types; unknown types are already ignored, so it is backward-compatible. Server→client push via `session.Send` + the single write pump. |
| `proto.EmulationSetFocusEmulationEnabled` | go-rod v0.116.2 | Force the headless page to be treated as focused/active | Belt-and-suspenders for headless focus edge cases before copy/paste. `lib/proto/emulation.go:307`; CDP [Emulation.setFocusEmulationEnabled](https://chromedevtools.github.io/devtools-protocol/tot/Emulation/#method-setFocusEmulationEnabled). On this host `document.hasFocus()` was already `true` under `--headless=new`, so this is optional hardening, not required. **MEDIUM** (available + verified present; not strictly needed here). |
| `proto.BrowserGrantPermissions` (`BrowserPermissionTypeClipboardReadWrite` / `ClipboardSanitizedWrite`) | go-rod v0.116.2 | Alternative one-shot permission grant | `lib/proto/browser.go:245`, enum consts `:73-77`. Simpler API but **Deprecated** in CDP — prefer `setPermission`. Use only if descriptor plumbing is inconvenient. **MEDIUM**. |

### Development Tools

| Tool | Purpose | Notes |
| --- | --- | --- |
| `--headless=new` | Run server-side Chromium without a display | Chromium 149 ships the "new" headless (full browser code path); its clipboard is an **in-process buffer** reachable via CDP — no X server, no Xvfb, no OS clipboard needed (empirically confirmed). |
| Secure context = `http://127.0.0.1` / `http://localhost` | Satisfy the Clipboard API secure-context precondition | The Clipboard API requires a secure context; loopback origins are treated as potentially trustworthy. The GlassGate client already runs on localhost. **HIGH** (probe: `isSecureContext === true`). |
| `Xvfb` / `xvfb-run` (present on host) | Only if a **headed** Chromium is chosen | Not needed for the recommended pure-CDP mechanism. Relevant only if you deliberately run headed for other reasons; then the OS clipboard becomes reachable but is still not recommended (see What NOT to Use). |

## Installation

```bash
# No new dependencies. Everything is go-rod v0.116.2 (already required) + CDP + Chromium 149.
# Confirm the module surface used by the mechanism:
go list -m github.com/go-rod/rod        # -> github.com/go-rod/rod v0.116.2
/usr/bin/chromium --version             # -> Chromium 149.0.7827.196

# Both build legs must stay green (clipboard is pure-Go / pure-CDP, so both compile):
go build ./...
CGO_ENABLED=0 go build ./...
```

*No `go get`, no OS packages. The recommended mechanism deliberately avoids `xclip`/`xsel`/`wl-copy` so it ships identically in the cgo and `CGO_ENABLED=0` legs.*

## Alternatives Considered

| Recommended | Alternative | When to Use Alternative |
| --- | --- | --- |
| Seed clipboard + real Ctrl+V (client→server) | `Input.insertText` only (`internal/input/keyboard.go:89`) | When the target field is a plain editable and the site does **not** listen on `paste` (e.g. a bare `<textarea>`). insertText inserts into the focused editable and fires only an `input` event (empirically: `inputType:"insertText"`, `isTrusted:true`, **no** `paste`). It is the fallback when Ctrl+V is swallowed, but it is **not** a real paste — sites with `paste` handlers, rich editors, or paste-sanitizers will behave differently. **HIGH** on the distinction. |
| `Browser.setPermission` clipboard grant | `Runtime.evaluate` with `userGesture:true` (transient activation) and no permission grant | If you prefer not to grant standing permission: `writeText` succeeds under `userGesture:true` alone (empirically: denied without gesture → `NotAllowedError`; **ok** with `userGesture:true`). But `readText` still needs `clipboard-read` permission (empirically denied with gesture-only), so for bidirectional you end up granting the permission anyway. Grant-once is simpler and persists. **HIGH**. |
| In-page copy/cut hook (server→client) | Poll `navigator.clipboard.readText()` after copy | Viable only for DOM/contenteditable selections, where the browser's default copy writes to the async clipboard (empirically: `readText` returned the selected `<div>` text). For `<input>`/`<textarea>` copies it was **stale** in-probe (default copy did not update the async buffer under synthetic input), and polling adds latency + a change-detection loop. Use the event hook; keep readText as a fallback. **MEDIUM/HIGH**. |
| Pure-CDP mechanism | OS clipboard bridge: `xclip`/`xsel` (+ `wl-copy`) then Ctrl+V / `xclip -o` | Only if you are already running **headed** Chromium on a real/Xvfb display for unrelated reasons and want the browser's *own* Ctrl+C/Ctrl+V to hit the OS clipboard. Even then it needs an external binary (absent in some deploys; `wl-copy` is **not installed** on this host), needs a display, and is not part of the pure-Go build guarantee. **HIGH** against it for v5.0. |
| `page.Expose` binding for JS→Go | Raw `Runtime.addBinding` + `Runtime.bindingCalled` via `page.EachEvent` | If you need to avoid go-rod's random binding name / auto-reinjection and manage the binding lifecycle yourself. `page.Expose` already does exactly this (`page_eval.go:186-226`) and survives reloads, so prefer it unless you need finer control. **HIGH**. |

## What NOT to Use

| Avoid | Why | Use Instead |
| --- | --- | --- |
| Synthetic `new ClipboardEvent('paste', {clipboardData})` dispatched via `Runtime.evaluate` | Script-created events are `isTrusted:false`; the browser **does not** let page JS populate a trusted `clipboardData` this way, and strict site handlers reject `isTrusted:false` (well-documented `isTrusted` gate). It cannot masquerade as a native paste — violates the transparency goal. | Seed clipboard + real `Input.dispatchKeyEvent` Ctrl+V (trusted paste). |
| `document.execCommand('paste' / 'copy')` | Deprecated; `paste` via execCommand is blocked for web content in Chromium; MDN explicitly says prefer the async Clipboard API ([execCommand](https://developer.mozilla.org/en-US/docs/Web/API/Document/execCommand), [Clipboard_API note](https://developer.mozilla.org/en-US/docs/Web/API/Clipboard_API)). | `navigator.clipboard.writeText/readText` + real Ctrl+V, or the copy-event hook. |
| OS clipboard binaries `xclip` / `xsel` / `wl-copy` | Require a display server (X/Wayland); fail in pure `--headless=new`; external OS dependency breaks the "no OS binary, both build legs" constraint; `wl-copy` is **absent** on this host (only `xclip`/`xsel`/`Xvfb` present). Adds an OS-clipboard cross-session leak surface. | Pure-CDP: `navigator.clipboard` (in-process headless buffer) + CDP permission + Ctrl+V. |
| `navigator.clipboard.readText()` **polling** as the primary copy path | Racy/stale for `<input>`/`<textarea>` copies (empirically stale), adds latency and a diffing loop, and reads the whole clipboard rather than the user's intended copy. | In-page `copy`/`cut` event hook that reads the selection and forwards it. |
| Relying on `Input.insertText` for "paste" | Fires `input`, never `paste` (empirically confirmed). Sites with paste handlers, formatters, or `beforeinput`/`paste` sanitizers won't see a paste — breaks transparency. | Real Ctrl+V for true paste semantics; keep insertText as an editable-field fallback only. |

## Stack Patterns by Variant

**If `browser.isolation = "shared"` (default; one process, per-session incognito `BrowserContext`):**
- Grant clipboard permission scoped to the session's `BrowserContextID` on `proto.BrowserSetPermission{..., BrowserContextID: ctxID}`.
- Because: this mirrors the existing per-context `downloadBehaviorCtx` pattern (`internal/browser/downloads.go:27-40`) so one session's clipboard permission never leaks into another context sharing the process (ISO-01). Grant once at page/context construction (`internal/browser/shared.go` alongside the incognito context + download wiring).

**If `browser.isolation = "process"` (dedicated Chromium per session):**
- Grant with an empty `BrowserContextID` (default context) — same call, `Origin` optionally pinned to the session's origin (or omitted = all origins in that isolated process).
- Because: the process is already single-tenant, so default-context scoping is sufficient.

**If running headless (`--headless=new`, the expected deployment):**
- Use the pure-CDP mechanism as-is; the clipboard is an in-process buffer (no display, no Xvfb, no OS binary). Optionally call `Emulation.setFocusEmulationEnabled{enabled:true}` before clipboard ops as focus hardening.
- Because: empirically `isSecureContext`, `navigator.clipboard` read/write, trusted Ctrl+V paste, and copy interception all worked headless on this host.

**If running headed (not required for v5.0):**
- The same pure-CDP mechanism still works; do **not** switch to OS-clipboard bridging just because a display exists.
- Because: OS bridging reintroduces the external-binary + cross-session-leak problems the pure-CDP path avoids.

**Build-leg variant (`go build` vs `CGO_ENABLED=0 go build`):**
- Identical code path in both — the mechanism touches only `internal/input` (CDP), `internal/browser` (go-rod/CDP), and `internal/server` (WS control messages). No cgo, no OS clipboard.
- Because: clipboard must ship in both legs per the milestone constraint; a pure-Go/pure-CDP mechanism guarantees it.

## Version Compatibility

| Package A | Compatible With | Notes |
| --- | --- | --- |
| `github.com/go-rod/rod v0.116.2` | Chromium 149.0.7827.196 (`/usr/bin/chromium`) | Verified: probe drove this exact Chromium via CDP `tot`; all clipboard/input/permission methods present in the v0.116.2 proto package. |
| `Browser.setPermission` (CDP `tot`) | Chromium 149 | Marked **Experimental** but stable and present; `Browser.grantPermissions` is **Deprecated** (use setPermission). Descriptor `name` values `clipboard-read`/`clipboard-write`; `PermissionType` enum values `clipboardReadWrite`/`clipboardSanitizedWrite`. |
| `Input.insertText` (CDP `tot`) | Chromium 149 | Marked **Experimental**; already relied on by `internal/input/keyboard.go:89`. Fires `input`, not `paste`. |
| `navigator.clipboard` (async Clipboard API) | Secure context (localhost OK) | Requires secure context; Chromium permission model per MDN (write: permission or activation; read: permission + focus). |

## Empirical Verification

Live pure-CDP probe (no Go source touched; raw CDP over WebSocket) against this host on 2026-07-09:
Chromium `--headless=new` v149.0.7827.196, page served on `http://127.0.0.1` (secure context).

| Test | Result | Meaning |
| --- | --- | --- |
| `isSecureContext`, `navigator.clipboard` present | `true`, `true` | Clipboard API available headless on localhost. |
| `writeText` — no permission, no gesture | `NotAllowedError: Write permission denied` | Baseline gate holds. |
| `writeText` — `userGesture:true`, no permission | `ok` | Transient activation alone satisfies write. |
| `readText` — gesture only, no `clipboard-read` | `NotAllowedError` | Read needs the permission, not just a gesture. |
| `Browser.setPermission` clipboard-read + clipboard-write | granted | CDP grant works (browser/context level). |
| `writeText` — permission granted, no gesture | `ok` | Grant persists; no per-op gesture (matches MDN). |
| `readText` — permission granted, no gesture | returns exact seeded value | Bidirectional read works purely via CDP. |
| **Seed `writeText` + real Ctrl+V (`Input.dispatchKeyEvent`)** | page `paste` handler fired, `isTrusted:true`, `clipboardData` text == seeded, textarea populated | **Client→server transparent paste confirmed.** |
| `Input.insertText` | `input` event only (`inputType:"insertText"`, `isTrusted:true`); **no** `paste` | insertText ≠ paste (fallback semantics). |
| **Copy interception (DOM selection) + Ctrl+C** | `copy` handler captured selection text, `isTrusted:true`; `readText` also returned it | **Server→client copy hook confirmed** for DOM selections. |
| Copy from `<input>`/`<textarea>` (synthetic selection) | `getSelection()` empty (per spec); synthetic `setSelectionRange` collapsed under synthetic Ctrl+C → capture empty | Text-field copies must read `activeElement.value[selectionStart..selectionEnd]`; with a **real** (mouse-driven) selection in the gateway this is genuine. Note the fragility → hook, not readText-poll. |
| `document.hasFocus()` under `--headless=new` | `true` | Focus emulation optional here; keep `Emulation.setFocusEmulationEnabled` as hardening. |

## Sources

- go-rod module cache `github.com/go-rod/rod@v0.116.2` (`go list -m -f '{{.Dir}}'`) — **HIGH** (primary):
  - `lib/proto/input.go:177` `InputDispatchKeyEvent` (`Input.dispatchKeyEvent`); `:239` `InputInsertText` (`Input.insertText`)
  - `lib/proto/browser.go:222` `BrowserSetPermission`; `:160-182` `BrowserPermissionDescriptor` (`Name`, `AllowWithoutSanitization`); `:73-77` `BrowserPermissionTypeClipboardReadWrite`/`ClipboardSanitizedWrite`; `:245` `BrowserGrantPermissions`
  - `lib/proto/runtime.go:887` `RuntimeEvaluate` (`UserGesture`, `AwaitPromise`, `ReturnByValue`); `:744` `RuntimeCallFunctionOn` (`UserGesture`)
  - `lib/proto/page.go:1673` `PageAddScriptToEvaluateOnNewDocument`; `lib/proto/emulation.go:307` `EmulationSetFocusEmulationEnabled`
  - `page_eval.go:118` `Page.Eval`, `:123` `Page.Evaluate`, `:100` `EvalOptions.ByUser` (UserGesture), `:186` `Page.Expose` (Runtime.addBinding + bindingCalled); `page.go:683` `Page.EachEvent`, `:879` `Page.EvalOnNewDocument`, `:1008` `Page.Call`; `browser.go:240` `Browser.Call` (both satisfy `proto.Client`, `lib/proto/a_interface.go:13`)
- Chrome DevTools Protocol (`tot`) — **HIGH**:
  - Browser: <https://chromedevtools.github.io/devtools-protocol/tot/Browser/#method-setPermission> (Experimental), `#type-PermissionDescriptor` (`allowWithoutSanitization`), `#type-PermissionType` (`clipboardReadWrite`, `clipboardSanitizedWrite`), `#method-grantPermissions` (Deprecated → use setPermission)
  - Input: <https://chromedevtools.github.io/devtools-protocol/tot/Input/#method-dispatchKeyEvent>, `#method-insertText` (Experimental)
  - Runtime: <https://chromedevtools.github.io/devtools-protocol/tot/Runtime/#method-evaluate> (`userGesture`, `awaitPromise`, `returnByValue`)
  - Emulation: <https://chromedevtools.github.io/devtools-protocol/tot/Emulation/#method-setFocusEmulationEnabled>
- MDN — **HIGH**:
  - <https://developer.mozilla.org/en-US/docs/Web/API/Clipboard/writeText> (secure context, `NotAllowedError`)
  - <https://developer.mozilla.org/en-US/docs/Web/API/Clipboard/readText> (secure context)
  - <https://developer.mozilla.org/en-US/docs/Web/API/Clipboard_API> (Chromium rules: write = permission OR transient activation, permission persists; read = permission + focus; execCommand deprecated)
- Empirical probe on this host (headless Chromium 149.0.7827.196 + pure CDP over WS, 2026-07-09) — **HIGH** (see *Empirical Verification*)
- Host tooling: `which` → `xclip`, `xsel`, `xvfb-run`, `Xvfb` present; **`wl-copy` absent** — **HIGH**
- GlassGate codebase: `internal/input/keyboard.go` (`KeyDown`/`KeyUp`/`InsertText`), `internal/browser/downloads.go:27-40` (`downloadBehaviorCtx` per `BrowserContextID`), `internal/browser/shared.go` (per-session incognito context), `internal/server/websocket.go` (`controlMessage`/`readLoop`/`writePump`), `.planning/codebase/MAP.md` — **HIGH**
- `isTrusted` gate on synthetic events (multiple developer sources; corroborates why synthetic ClipboardEvent fails) — **MEDIUM**

---
*Stack research for: bidirectional plain-text clipboard sync (Go / go-rod v0.116.2 / CDP; server-side headless Chromium RBI gateway)*
*Researched: 2026-07-09*
