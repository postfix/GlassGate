---
author: architect
responsible: architect
emitted_at: 2026-07-10T13:30:00.000Z
phase: 37
artifact_kind: context
milestone: v6.1
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/phases/34-dom-transport-ux-perf-baseline-gate/34-BASELINE.md
status: active
---

# Phase 37: Clipboard in DOM Mode — Context

**Gathered:** 2026-07-10
**Status:** Ready for planning (spike-first — a feasibility spike precedes the build)

<domain>
## Phase Boundary

Give the branch-experimental DOM transport a working **bidirectional clipboard** for its GO/HYBRID content
classes, honoring the v5.0 isolation/normalization guardrails. Three requirements, all ADDITIVE-ONLY on the DOM
tier — the pixel path and the v5.0 pixel-session clipboard behavior are **byte-for-byte unchanged** (INV-11):

- **CLIP-05 (copy-out, spike-first)** — the user selects text in the reconstructed mirror and it reaches the
  LOCAL OS clipboard. The naive "native selection + Ctrl+C" is **physically blocked by construction** by the
  three DOM-client layers: the opacity:0 input-capture canvas overlay on top (z-index 3), the capture-phase
  suppress handlers inside the mirror doc (`paste`/`cut`/`mousedown`/…), and the mirror-iframe `inert` posture.
  So the resolution is **programmatic selection**: the TRUSTED parent realm (top document, `allow-same-origin`
  access to the mirror doc) uses `caretRangeFromPoint` + `Range` + `getSelection().setBaseAndExtent()` inside
  the inert mirror document, DRIVEN by the overlay's pointer gestures, plus a Ctrl/Cmd-C interception that reads
  the selection and calls `navigator.clipboard.writeText`. **No client-side target JS; the parent reads inert
  text only (UI-02). No relaxing the sandbox (`allow-scripts` stays off), overlay, `inert`, or the capture-phase
  suppress (that would regress INPUT-02) — the overlay-relaxation path is REJECTED.** Copy-out is purely
  client-side (no server clipboard buffer) so it works under EITHER isolation.
- **CLIP-06 (paste-in)** — local clipboard text pastes into the server's REAL page, reusing the v5.0 mechanism
  UNCHANGED (`internal/session` `ClipboardPaste`: permission grant + `navigator.clipboard.writeText` seed + a
  dedicated real Ctrl+V so the site's OWN `paste` fires with `isTrusted:true`). Gated by `ClipboardEffective =
  clipboard.enabled && isolation=="process"`, so its E2E proof runs under **`--isolation process`** (the
  default `shared` drops it — `caps.clipboard=false`).
- **CLIP-07 (guardrails)** — DOM paste-in is **inert by design under default `shared` isolation**; copy-out
  (client-side) does not touch the server buffer and is unaffected; LF / UTF-8-rune-safe / 256 KiB
  normalization BOTH directions (reuse the v5.0 normalize rules); no self-echo (`__ggClipSeedGuard` +
  the client self-echo guard); `caps`-advertised so a non-clipboard/non-DOM client no-ops.

## THE TWO DISTINCT GATES (get this exactly right)

| Path | Touches server clipboard buffer? | Gate | Works under `shared`? | Works under `process`? |
|------|----------------------------------|------|-----------------------|------------------------|
| **CLIP-05 copy-out** | **NO** (client-side read of the inert mirror + local `writeText`) | **`caps.dom`** (DOM transport active) | **YES** | **YES** |
| **CLIP-06 paste-in** | **YES** (grant+seed the per-process buffer, dedicated Ctrl+V) | **`caps.clipboard` = `ClipboardEffective`** (process-only) | **NO (inert)** | YES |

`caps.clipboard` already encodes `ClipboardEffective` (`internal/server/websocket.go:135`). `caps.dom` is
`Streaming.Transport=="dom" && sess.Page!=nil` (websocket.go:138). Copy-out MUST NOT be gated on
`caps.clipboard` — that would wrongly disable it under `shared`, where it is legitimately client-side and safe.

## What already works vs. what must change (grounded in code)

- **Server paste-in is TRANSPORT-AGNOSTIC.** The `clipboard_paste` readLoop handler (websocket.go:548-585) gates
  on `ClipboardEffective()` and calls `sess.ClipboardPaste(text)` on the REAL page — identical under any
  transport (the DOM transport only changes the SINK, not the readLoop). **No server change for CLIP-06.** Do
  NOT fork `internal/session/clipboard.go`.
- **Client paste-in is 90% wired but has a real gap.** The shared `document` keydown handler (client.js:1114)
  already intercepts the paste combo → `driveLocalPaste` → `clipboard_paste` when `clipboardEnabled`. BUT
  `handleCaps` (client.js:307-319) **returns early in the DOM branch, BEFORE the clipboard-cap block
  (lines 349-362)** — so `clipboardEnabled` is never armed in DOM mode and paste never fires. **The CLIP-06
  client fix is to apply the clipboard cap in the DOM branch too** (factor the block into `applyClipboardCap`).
- **Copy-out is entirely new client code** in `web/dom-client.js` (gesture-driven programmatic selection +
  `getSelectionText`) + `web/client.js` (the DOM-arm Ctrl/Cmd-C interception + `writeText` + JS normalize).

</domain>

<decisions>
## Implementation Decisions

All gray areas below resolve to the conservative/recommended default and are documented. The one true fork
(the CLIP-05 approach) is **PRE-RESOLVED** by the locked reqs + red-team (programmatic selection; overlay-
relaxation rejected) — no `verdict: design_fork` surfaces this phase.

### CLIP-05 copy-out mechanism (the pre-resolved fork)
- **Selection:** parent-realm `mirrorDoc.caretRangeFromPoint(x,y)` at the overlay's pointer coords (client CSS
  px == mirror-iframe viewport coords because both fill the root at `inset:0`, transform:none, 1:1), then
  `getSelection().setBaseAndExtent(anchor,focus)` — direction-agnostic (handles backward drags). Gesture state:
  mousedown = anchor (clear prior selection); mouseup = finalize anchor→up (a bare down+up selects without a
  move, robust for E2E and real drags). Read at copy time via `getSelection().toString()` (live), so a stale
  post-re-render selection just yields "" → no-op.
- **Copy trigger:** Ctrl/Cmd-C intercepted in the top-document keydown handler ONLY when
  `window.__ggTransport === "dom"`; `preventDefault` + suppress both keydown/keyup so it is NOT forwarded to the
  server (copy is client-side; avoids a redundant process-mode server copy-hook push). Non-DOM transports are
  untouched — the pixel Ctrl+C copy path (v5.0 server copy hook) is unchanged (INV-11).
- **Reads inert text only.** The overlay stays `opacity:0`/`pointer-events:auto`; the mirror iframe stays
  `allow-same-origin` WITHOUT `allow-scripts`; capture-phase suppress stays complete; nothing is relaxed.

### CLIP-06 paste-in
- Server: unchanged (transport-agnostic `clipboard_paste` → `ClipboardPaste`). Client: `applyClipboardCap(msg)`
  refactor applied in BOTH the pixel rungs (existing site) and the DOM branch of `handleCaps`, so DOM+process
  arms `clipboardEnabled` and the existing `driveLocalPaste` path fires. Inert under `shared`
  (`caps.clipboard=false` → `clipboardEnabled=false` → no paste).

### CLIP-07 guardrails (gray-area defaults)
- **Copy-out normalization is client-side JS** (there is no server round-trip to reuse the Go path for a
  client-only op): a faithful JS mirror of `internal/session/normalizeClipboardText` (CRLF/CR→LF, strip C0
  controls except `\t`/`\n`) + `truncateClipboardText` (rune/codepoint-safe 256 KiB cap by UTF-8 byte length +
  the `\n…[truncated]` marker). Paste-in normalization stays server-side (`ClipboardPaste` already normalizes).
- **Empty/whitespace copy = NO-OP** (never clobber the local clipboard with "") — the `trim()===""`-after-
  normalize check, mirroring `pushClipboardContent`'s MAJOR-4 guard.
- **Self-echo:** copy-out is local→local (no server seed), so it neither triggers nor needs the `__ggClipSeedGuard`
  / client self-echo guard; those stay solely for the paste seed. No change.
- **caps-advertised no-op:** copy-out is a no-op unless `__ggTransport==="dom"` and `navigator.clipboard`
  + secure context are present; paste-in a no-op unless `clipboardEnabled` (caps.clipboard).

### Tests (mirror the v5.0 patterns)
- **Copy-out E2E:** a REAL client `rod.Browser` (mirror is client-side) against a DOM-transport server with a
  known selectable fixture, under BOTH isolations (subtests) — grant clipboard on the client, wait for the
  mirror, drive a programmatic selection via real CDP overlay mouse gestures, Ctrl+C, assert
  `navigator.clipboard.readText()` byte-exact (incl. non-ASCII) + exactly one write; empty selection = clipboard
  unchanged. Mirrors `clipboard_copy_test.go`'s single-write / byte-exact / empty-no-op assertions.
- **Paste-in E2E:** server-driven (mirrors `TestClipboardPasteProcessModeE2E`) — DOM+process, `clipboard_paste`
  over WS → the real page's paste fires once, `isTrusted`, byte-exact; DOM+shared INERT (no paste).
- `requireChromium`-guarded, `-p 1`-safe, serial; `pgrep -fc chromium`==0 after each browser run.

</decisions>

<spike>
## Spike plan (Step 1 — feasibility BEFORE the build)

Prove the risky unknowns in a real Chromium (serial, cleanup after). If REFUTED, STOP and return
`verdict: blocked` with the basis + alternatives (do NOT force a workaround).
1. **RISK 1 (highest):** the trusted parent can PROGRAMMATICALLY select + read inert text in a
   `sandbox="allow-same-origin"` (no allow-scripts), `inert`, capture-suppressed iframe via
   `caretRangeFromPoint`+`Range`+`getSelection()` — without relaxing any layer.
2. **RISK 2:** a Ctrl/Cmd-C gesture over the overlay reads the selection and `navigator.clipboard.writeText`
   succeeds (byte-exact incl. non-ASCII), given a CDP clipboard grant.
3. **RISK 3:** under `--isolation process` the v5.0 paste-in mechanism (seed + dedicated Ctrl+V, `isTrusted`)
   drives into the real page in DOM transport (transport-agnostic server path).

**Spike outcome (recorded in 37-SUMMARY as evidence/gate_result): RISK 1 + RISK 2 CONFIRMED** in a real
Chromium (partial + full selections byte-exact incl. `café 中文 🚀`; Ctrl+C → writeText → readback byte-exact
after `Browser.grantPermissions`). RISK 3 confirmed by the DOM-mode paste-in E2E. → **copy-out + paste-in
FEASIBLE; proceed to build.**

</spike>

<context>
## Grounding references

### Requirements & locked decisions (v6.1)
- `.planning/REQUIREMENTS.md` — **CLIP-05/06/07** (lines 127-147); pain #3 (lines 40-43); **INV-11** (line
  165, ADDITIVE-ONLY + preserve INPUT-02/UI-02); the folded `gate_result G-v6.1-roadmap-redteam` **F1/F11**
  (programmatic selection not native; paste-in needs `--isolation process`).
- `.planning/ROADMAP.md` §"Phase 37" — Goal + 3 Success Criteria + "Plans: 3 (spike + 2 build)".
- `.planning/phases/34-.../34-BASELINE.md` — the clipboard-absent Phase-37 "before".

### v5.0 clipboard mechanism (REUSE, understand, do NOT fork)
- `internal/session/clipboard.go` — `ClipboardPaste` (grant+seed+`input.Paste`), `InstallCopyHook`,
  `pushClipboardContent` (MAJOR-4 empty no-op + rune-safe truncate), `clipboardMaxBytes` (256 KiB).
- `internal/session/clipboard_norm.go` — `normalizeClipboardText` / `truncateClipboardText` (the rules the JS
  copy-out normalize mirrors).
- `internal/server/websocket.go` — `caps.Clipboard=ClipboardEffective()` (135), `caps.Dom` (138), the
  `clipboard_paste` effective gate (548-585), the `select_transport{mode:dom}` arm (604-613).
- `web/client.js` — `handleCaps` (293-363, the early-return gap at 319), `driveLocalPaste` (456), the paste-combo
  keydown interception (1114-1141), `writeLocalClipboard` / self-echo guard, `__ggClipboard` telemetry.
- `web/dom-client.js` — the overlay (`makeCanvasOverlay`), the mirror sandbox + capture-suppress
  (`guardMirrorFocus`, `MIRROR_SUPPRESS_EVENTS`), `getMirrorDoc` (allow-same-origin), `__ggDomClient`.
- v5.0 E2E patterns to mirror: `internal/server/{clipboard_test.go, clipboard_copy_test.go}`
  (process/shared, single-write, byte-exact, empty-no-op, `requireChromium`).

### Files this phase touches (ADDITIVE-ONLY)
- `web/dom-client.js` — copy-out selection gestures + `getSelectionText` on `__ggDomClient`.
- `web/client.js` — `applyClipboardCap` refactor + DOM-branch call; DOM-arm Ctrl/Cmd-C copy-out +
  `copyMirrorSelection` + JS `normalizeClipboardText`/`truncateClipboardText`; `ggClipboard.copyOut` counter.
- `internal/server/clipboard_dom_test.go` (new) — DOM copy-out + paste-in E2E.
- `docs/ARCHITECTURE.md` — the Experimental DOM Transport clipboard note.
- NO change to the pixel path, `internal/session/clipboard.go`, `internal/server` production Go, or the
  sandbox/overlay/inert/suppress.

</context>

## Records

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-37-1
  subject_ref: web/dom-client.js + web/client.js
  statement: >
    CLIP-05 copy-out is programmatic selection in the trusted parent realm: overlay pointer gestures drive
    mirrorDoc.caretRangeFromPoint + getSelection().setBaseAndExtent inside the inert allow-same-origin (no
    allow-scripts) mirror iframe; a Ctrl/Cmd-C interception reads getSelection().toString() and calls
    navigator.clipboard.writeText. The overlay, iframe inert posture, and capture-phase suppress are UNCHANGED
    (not relaxed).
  author: architect
  chosen: parent-realm programmatic selection (caretRangeFromPoint+Range+setBaseAndExtent) + Ctrl/Cmd-C -> writeText
  why: >
    Native selection AND clipboard are blocked by construction (overlay + inert + capture-suppress). The parent
    has allow-same-origin access to read inert text WITHOUT client-side target JS (UI-02) and WITHOUT relaxing
    any layer (INPUT-02). Confirmed feasible by the Phase-37 spike (RISK 1 + RISK 2).
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: relax the input-capture overlay / iframe inert / capture-phase suppress to allow native selection
      reason: regresses INPUT-02 (native <a>/<form> could act on the client) — REJECTED by the reqs + red-team F1
    - alternative: add allow-scripts / target JS in the mirror to expose the selection
      reason: violates UI-02 (target JS never runs client-side); the whole DOM tier's day-one safety posture
    - alternative: read rrweb-replayed selection instead of building one
      reason: fragile dependency on rrweb selection recording being enabled; the locked design is programmatic
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-37-2
  subject_ref: web/client.js + internal/server/websocket.go
  statement: >
    Two distinct gates. Copy-out (client-side, no server buffer) is enabled whenever the DOM transport is active
    (window.__ggTransport==="dom" / caps.dom), under EITHER isolation. Paste-in (touches the per-process
    clipboard buffer) is gated on caps.clipboard=ClipboardEffective (clipboard.enabled && isolation=="process"),
    so it is INERT under the default shared isolation.
  author: architect
  chosen: copy-out on caps.dom (either isolation); paste-in on ClipboardEffective (process-only)
  why: >
    Copy-out never seeds the process-global buffer (INV-07 is irrelevant to it) so the CLIP-04/INV-07 process-
    only constraint applies ONLY to the server-buffer-touching paste-in. Gating copy-out on caps.clipboard would
    wrongly disable a safe client-side feature under shared.
  status: locked
  dependency_scope: cross_role
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-37-3
  subject_ref: web/client.js
  statement: >
    CLIP-06 paste-in reuses the v5.0 mechanism UNCHANGED (transport-agnostic server clipboard_paste ->
    ClipboardPaste seed+dedicated-Ctrl+V; no server change, no fork of internal/session/clipboard.go). The ONLY
    client change is factoring the clipboard-cap block into applyClipboardCap(msg) and calling it in the DOM
    branch of handleCaps (which previously returned early before it), so DOM+process arms clipboardEnabled and
    the existing driveLocalPaste keydown path fires.
  author: architect
  chosen: reuse v5.0 paste path; fix the handleCaps DOM-branch early-return so clipboardEnabled arms in DOM mode
  why: >
    The server path already works in DOM transport (proven by the DOM paste-in E2E). The only defect was the
    client never arming clipboardEnabled in the DOM rung. Minimal, additive, no fork.
  status: locked
  dependency_scope: cross_role
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-37-4
  subject_ref: web/client.js
  statement: >
    CLIP-07 normalization for copy-out is a faithful JS mirror of internal/session normalizeClipboardText
    (CRLF/CR->LF, strip C0 controls except tab/newline) + truncateClipboardText (codepoint-safe 256 KiB UTF-8
    byte cap + "\n…[truncated]" marker), applied before writeText; empty/whitespace-after-normalize is a NO-OP
    (never clobber the local clipboard). Paste-in normalization stays server-side (ClipboardPaste, unchanged).
  author: architect
  chosen: client-side JS normalize mirroring the Go rules; empty=no-op; server normalize unchanged for paste-in
  why: >
    Copy-out has no server round-trip, so the Go normalize cannot be "reused" directly — the SAME rules are
    applied in JS. Empty-no-op mirrors pushClipboardContent's MAJOR-4 guard so a stray Ctrl+C never clears the
    user's local clipboard.
  status: locked
  dependency_scope: local_only
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-37-5
  subject_ref: internal/server/clipboard_dom_test.go
  statement: >
    Copy-out E2E uses a REAL client rod.Browser (the mirror + selection + writeText are all client-side) against
    a DOM-transport server with a known selectable fixture, under BOTH isolations, driving programmatic selection
    via real CDP overlay mouse gestures + Ctrl+C and asserting navigator.clipboard.readText byte-exact + one
    write + empty=no-op. Paste-in E2E is server-driven (mirrors the v5.0 pattern): DOM+process clipboard_paste ->
    real page paste isTrusted once byte-exact; DOM+shared INERT. requireChromium, -p 1, serial, chromium reaped.
  author: architect
  chosen: client-browser copy-out E2E (both isolations) + server-driven paste-in E2E (process + shared-inert)
  why: >
    Copy-out physically requires a client browser (the mirror is client-side); paste-in is a server-page effect
    provable via the transport-agnostic WS path without a second browser. Host-safe (serial, reaped).
  status: locked
  dependency_scope: cross_role
```

*Context gathered: 2026-07-10*
