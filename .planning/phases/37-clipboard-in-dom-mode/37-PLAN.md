---
author: engineer
responsible: engineer
emitted_at: 2026-07-10T14:15:00.000Z
phase: 37
artifact_kind: plan
milestone: v6.1
status: active
phase_type: implementation
hard_bar: true
security_relevant: true
parent_artifacts:
  - .planning/phases/37-clipboard-in-dom-mode/37-CONTEXT.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md
---

# Phase 37: Clipboard in DOM Mode — PLAN

Executable translation of the locked CONTEXT (D-37-1..5). Adds a bidirectional clipboard to the branch-
experimental DOM transport, honoring the v5.0 isolation/normalization guardrails. **Spike-first**: a feasibility
spike (Step 1) precedes the build; if it refuted feasibility the phase returns `blocked` before building.
ADDITIVE-ONLY / branch-experimental (INV-11): Phase-37 code lands ONLY in `web/client.js` (additive DOM-arms),
`web/dom-client.js` (additive copy-out), a new test file, and docs — **no Go production file changes** (the v5.0
paste-in server path is transport-agnostic and reused UNCHANGED; `internal/session/clipboard.go` is NOT forked).
Uncommitted (co-driver drives commits).

## Map to the 3 ROADMAP Success Criteria

- **SC1 (CLIP-05 copy-out, spike-first):** programmatic selection of the inert mirror + Ctrl/Cmd-C →
  `navigator.clipboard.writeText`, gated on the DOM transport being active (`caps.dom`), works under EITHER
  isolation, no layer relaxed (UI-02/INPUT-02) → **Steps 1, 2, 5**.
- **SC2 (CLIP-06 paste-in):** reuse the v5.0 `isTrusted` mechanism into the real page in DOM mode, gated on
  `ClipboardEffective` (process-only), E2E under `--isolation process`; the client fix is arming
  `clipboardEnabled` in the DOM rung → **Steps 3, 5**.
- **SC3 (CLIP-07 guardrails):** paste-in inert under `shared`; copy-out client-side (no server buffer);
  LF/UTF-8/256 KiB normalization both directions; empty=no-op; no self-echo; caps-advertised no-op → **Steps
  2, 3, 4, 5**.

## Ordered steps

### Step 0 — CONTEXT (done)
`37-CONTEXT.md`: two-gate design, the pre-resolved CLIP-05 fork (programmatic selection; overlay-relaxation
REJECTED), gray-area defaults, D-37-1..5.

### Step 1 — SPIKE (feasibility, before the build)
Prove in a real Chromium (serial, reaped): RISK 1 the trusted parent programmatically selects + reads inert
text in the `allow-same-origin` (no allow-scripts), `inert`, capture-suppressed iframe via `caretRangeFromPoint`
+ `Range` + `getSelection()`; RISK 2 Ctrl/Cmd-C over the overlay drives `writeText` byte-exact; RISK 3 the v5.0
paste-in mechanism drives into the real page in DOM mode under `--isolation process`. **REFUTE → STOP + return
`blocked`.** (Outcome: CONFIRMED — see 37-SUMMARY evidence `E-37-spike` / gate `G-37-spike`.)

### Step 2 — CLIP-05 copy-out (D-37-1)
- `web/dom-client.js`: additive overlay pointer-gesture listeners (`mousedown`/`mousemove`/`mouseup`) building a
  programmatic selection in the mirror doc via `mirrorCaret` (`caretRangeFromPoint`) + `setMirrorSelection`
  (`getSelection().setBaseAndExtent`, direction-agnostic); `getSelectionText()` exposed on `__ggDomClient` for
  the live selection. NO layer relaxed — the overlay (opacity:0/pointer-events:auto), the sandbox
  (allow-same-origin, no allow-scripts), `inert`, and `MIRROR_SUPPRESS_EVENTS` are UNTOUCHED.
- `web/client.js`: the keydown DOM-arm intercepts Ctrl/Cmd-C when `window.__ggTransport === "dom"` →
  `copyMirrorSelection()`; keyup suppresses the copy combo in DOM mode (never forwarded to the server). Pixel
  Ctrl+C path unchanged (INV-11).

### Step 3 — CLIP-06 paste-in (D-37-3)
- `web/client.js`: factor the clipboard-cap block into `applyClipboardCap(msg)` and call it in BOTH the pixel
  rungs (existing site) AND the DOM rung of `handleCaps` (which returned early before it) — so DOM+process arms
  `clipboardEnabled` and the existing `driveLocalPaste` keydown path fires. No server change; no fork.

### Step 4 — CLIP-07 guardrails (D-37-4)
- `web/client.js`: `normalizeClipboardText` (CRLF/CR→LF, strip C0 controls except `\t`/`\n`) +
  `truncateClipboardText` (code-point-safe 256 KiB UTF-8 cap + marker) mirroring the Go session normalize;
  `copyMirrorSelection` normalizes then no-ops on empty/whitespace; `ggClipboard.copyOut` telemetry.
- Paste-in normalization stays server-side (`ClipboardPaste`, unchanged); paste-in inert under shared (asserted
  by the shared-mode E2E).

### Step 5 — tests (D-37-5, mirror the v5.0 patterns)
`internal/server/clipboard_dom_test.go`:
- `TestDOMClipboardCopyOutE2E` — real client `rod.Browser` vs a DOM-transport server with a known selectable
  fixture, under BOTH isolations: grant client clipboard, wait mirror, drive programmatic selection via overlay
  gestures + Ctrl+C, assert `readText()` byte-exact incl. non-ASCII + exactly one write; empty selection =
  clipboard unchanged.
- `TestDOMClipboardPasteInProcessModeE2E` — server-driven DOM+process: `clipboard_paste` → real page paste
  `isTrusted` once, byte-exact.
- `TestDOMClipboardPasteInSharedModeInertE2E` — DOM+shared: `caps.clipboard=false`, `clipboard_paste` INERT.
- `requireChromium`-guarded, `-p 1`-safe, serial; `node --check` both client JS.

### Step 6 — docs / handoff
`docs/ARCHITECTURE.md` DOM-transport clipboard note; `37-SUMMARY.md` (spike result, built, decisions,
INV-11/UI-02 evidence, tests) + typed records; ROADMAP Phase 37 `[ ]`→`[x]` + outcome; `STATE.md` Next Up →
Phase 38. (`37-VERIFICATION.md` is the independent qa gate's — NOT authored here.)

## Acceptance (scoped commands only)
- `go build ./...` + `CGO_ENABLED=0 go build ./...` OK; `gofmt -l` clean (this phase's files); `go vet
  ./internal/... ./perf/...` clean; `node --check web/dom-client.js web/client.js` OK.
- cgo `go test -race -p 1 ./internal/server/... ./internal/session/...` PASS; nocgo `CGO_ENABLED=0 go test -p 1
  ...` PASS (incl. the new DOM clipboard E2E + the v5.0 pixel clipboard + the INV-11 pixel smoke).
- INV-11/UI-02: no pixel-path change, no sandbox/overlay/inert/suppress relaxation; serial browser runs,
  `pgrep -fc chromium`==0 after each; everything UNCOMMITTED; branch/main unchanged.
