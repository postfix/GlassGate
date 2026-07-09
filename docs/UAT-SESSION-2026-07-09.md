# UAT Session — v5.0 Transparent Clipboard Sync (2026-07-09)

**Operator:** architect (autonomous close). **Build:** `./cmd/ssbp` cgo, HEAD @ v5.0 (uncommitted).
**Chromium:** headless `/usr/bin/chromium` 149.0.7827.196. **Goal:** exercise the v5.0 clipboard bridge
end-to-end as a user would, on the **shipped binary**, and record reach honestly.

## What was run

### 1. Live-server smoke (shipped binary) — PASS

Booted the real binary against a local clipboard UAT probe page:

```
./ssbp --listen 127.0.0.1:8792 --start-url http://127.0.0.1:8791/uat-clipboard.html \
       --isolation process --clipboard --headless --no-sandbox --allow-private-targets --transport ws-binary
```

Then drove the **real client** (`http://127.0.0.1:8792/session/new`) in a browser:

| Check | Result |
|---|---|
| Server boots, serves client | PASS — `GlassGate starting` → client HTTP 303 → `/browser/<id>` |
| Client connects over WS, stream live | PASS — `status: ready`, canvas present (1280×800), `client_connected` logged |
| **`caps.clipboard` effective (process isolation)** | **PASS** — client telemetry `__ggClipboard = {enabled:true, available:true, unavailable:false}`. `enabled` flips true ONLY when the real WS delivers `caps.clipboard===true`; `available` = secure context + `navigator.clipboard.readText` present (`isSecureContext:true`) |
| Session lifecycle under process isolation | PASS — dedicated profile per session; on disconnect: `session_grace_timeout → browser_killed → profile_deleted → session_closed` (clean, leak-free) |

This proves the **shipped binary** boots, advertises clipboard under `--isolation process`, the integrated
`client.js` gates on it, and the session tears down cleanly.

### 2. Clipboard data-flow UAT (real headless Chromium, requireChromium) — PASS

The server-side isolated page is rendered to the client as a **pixel canvas**, so the round-trip data flow
(copy/paste text crossing the wire + firing the site's own handlers) is exercised by the requireChromium
suite, which observes the server-side page's DOM directly (a browser client cannot). All green:

```
go test -race -p 1 -run 'ClipboardPaste|ClipboardCopy|ClipboardShared|ClipboardNoStorm|ClipboardPasteSeedNoEcho|ClipboardCopyCrossSession|ClipboardBuffer' ./internal/server/ ./internal/browser/
ok  internal/server   34.751s
ok  internal/browser   4.727s
```

| Scenario | Verdict |
|---|---|
| **Paste-in (PASTE-02):** one client `clipboard_paste` ⇒ exactly one trusted page `paste`, byte-exact (`isTrusted:true`) | PASS (`TestClipboardPasteProcessModeE2E`) |
| **Shared-mode paste inert:** `clipboard_paste` is a no-op under default shared isolation | PASS (`TestClipboardSharedModeInertE2E`) |
| **Copy-out selection (COPY-01):** DOM selection + Ctrl+C ⇒ one `clipboard_content` byte-exact | PASS (`TestClipboardCopyProcessModeE2E`) |
| **Copy-out writeText button (folded MAJOR-1):** page `writeText` ⇒ one `clipboard_content` byte-exact (CJK/emoji) | PASS (same) |
| **Empty/whitespace no-op:** whitespace selection ⇒ no push | PASS (same) |
| **Shared-mode copy inert:** no hook installed ⇒ no push | PASS (`TestClipboardCopySharedModeInertE2E`) |
| **Cross-session isolation:** A copies ⇒ one push to A, NONE to B | PASS (`TestClipboardCopyCrossSessionIsolationE2E`) |
| **CLIP-04 buffer isolation:** per-context + per-process independent buffers | PASS (`TestClipboardBufferIsolation*`) |
| **Normalization (NORM-01):** CRLF + CJK copy ⇒ LF + byte-exact on the wire | PASS (`TestClipboardCopyNoStormAndNormalizationE2E`) |
| **No echo storm (NORM-02):** one copy ⇒ one push (no second/echo within settle) | PASS (same) |
| **Seed no-echo:** a paste (seed writeText) emits no `clipboard_content` | PASS (`TestClipboardPasteSeedNoEchoE2E`) |

### 3. Manual desktop-OS-clipboard leg — NOT RUN (carried)

The one leg a headless automation cannot drive: with a real browser client on `http://localhost:<port>`,
copy text inside the isolated page, then **paste into a native app** — the local OS clipboard holds the
exact text; copy while backgrounded syncs on refocus. Recorded for the operator; this is the same reach
limit as the v2/v3/v4 browser-client UAT (the server-side page is pixels to a Go/browser client). Does not
block ship.

## Findings

- **ROOT CAUSE of the freeze — unhandled JavaScript dialogs. FIXED.** Interactive UAT on bbc.com sign-in:
  with unsaved input in the email field, navigating away raised a native **`beforeunload` "Leave site?"
  dialog**, and the whole session froze (stream + all input dead). GlassGate **enables the CDP Page domain**
  (for the screencast), which makes Chromium hand dialog control to the client — but GlassGate had **no
  `Page.javascriptDialogOpening` handler**, so the dialog stayed open and **wedged the renderer forever**
  (the pixel client has no native dialog UI to answer it). This freezes on ANY site using
  `beforeunload`/`alert`/`confirm`/`prompt`, not just BBC. **Fix:** `browser.HandleDialogs` auto-answers
  dialogs per session/page — beforeunload+alert ACCEPT (proceed/OK), confirm+prompt DISMISS (safe Cancel).
  Regressions: `TestJSDialogsAutoHandledNoWedge` (confirm/alert/prompt return, never wedge) +
  `TestBeforeunloadDoesNotBlockNavigation` (nav proceeds past an armed beforeunload). Both build legs + `-race` green.
- **Secondary hardening (not the freeze, but a real latency bug) — paste ran inline in the read loop. FIXED.**
  `clipboard_paste` blocked the read loop for its CDP seed round-trip. Now dispatched **off the read loop** +
  bounded by a 5s timeout (`TestClipboardPasteBoundedWhenSeedHangs`). Kept as defense-in-depth.
- **Clarification — the "malformed email" was a red herring.** The screenshot showed the email field held the
  GlassGate URL (`http://127.0.0.1:8091/`), not an email — the clipboard held the copied address-bar URL, so
  the paste was faithful and BBC correctly rejected a non-email. The freeze was the `beforeunload` dialog on
  leaving the page, not the paste or the validation. GlassGate's paste→input path is proven sound
  (`TestClipboardPasteThenInputStillWorks`).
- **Operator note (best-practices):** transparent clipboard is on by default **but inert under the default
  `shared` isolation** (CLIP-04). To actually use it, run `--isolation process`. Documented in `docs/best-practices.md`.
- **Accepted residual S30-1** (copy-out pastejacking): native-equivalent, `text/plain`-only, CLIP-02-capped,
  logged (direction+size). Mitigation home = future DLP milestone.
- **DEFECT FOUND — wrong initial resolution until refresh/resize. FIXED.** On first load the page rendered at
  the wrong size (cut off / partial) and only became correct after a manual refresh or window resize. Root
  cause: `handleWS` started the kiosk navigation (to the start URL) **concurrently with** the client's first
  `resize`, so a heavy SPA loaded + laid out at the **default 1366×768 viewport** before the real window size
  was applied. Fix: **defer the kiosk navigation until the client's first viewport (`resize`) is applied**
  (per-connection `firstResize` signal in `readLoop` → `handleWS` nav goroutine), with a short grace fallback
  so a client that never resizes still navigates. Regression: `TestKioskNavWaitsForClientViewport` (the page
  loads at the client's 1600-wide viewport, captured at load, not the 1366 default). Both build legs + `-race` green.

## Verdict

v5.0 Transparent Clipboard Sync **passes UAT** on the shipped binary (live smoke + full data-flow suite).
The only unexercised leg is the manual desktop-OS-clipboard paste, carried per the headless reach limit.
