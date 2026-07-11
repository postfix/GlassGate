---
author: engineer
responsible: engineer
emitted_at: 2026-07-10T15:30:00.000Z
phase: 37
artifact_kind: summary
milestone: v6.1
status: complete
requirements: [CLIP-05, CLIP-06, CLIP-07]
parent_artifacts:
  - .planning/phases/37-clipboard-in-dom-mode/37-CONTEXT.md
  - .planning/phases/37-clipboard-in-dom-mode/37-PLAN.md
  - .planning/REQUIREMENTS.md
---

# Phase 37: Clipboard in DOM Mode — SUMMARY

Added a bidirectional clipboard to the branch-experimental DOM transport, honoring the v5.0
isolation/normalization guardrails. **Spike-first**: a real-Chromium feasibility spike CONFIRMED the two risky
unknowns before any build. Copy-out is **client-side programmatic selection** of the inert mirror (works under
EITHER isolation, gated on `caps.dom`); paste-in **reuses the v5.0 `isTrusted` mechanism UNCHANGED**
(transport-agnostic, gated on `ClipboardEffective` — process-only, inert under `shared`). ADDITIVE-ONLY /
branch-experimental (INV-11): the only changes are `web/client.js` (additive DOM-arms), `web/dom-client.js`
(additive copy-out), a new E2E test file, and docs — **no Go production file changed**, `internal/session/
clipboard.go` NOT forked, and no sandbox/overlay/`inert`/capture-suppress relaxed. UNCOMMITTED (co-driver
drives commits).

## Spike result (Step 1 — feasibility BEFORE the build)

A real Chromium spike (serial, reaped) against a page mirroring the client structure (opacity:0 overlay +
`sandbox="allow-same-origin"` NO-allow-scripts + `inert` + the full capture-phase suppress set):

- **RISK 1 — CONFIRMED.** The trusted parent realm programmatically selected + read inert text via
  `caretRangeFromPoint` + `Range` + `getSelection()` WITHOUT relaxing any layer. Both a full-line selection and
  a mid-text partial (`"CLIP-05"` from caret offsets 6..13) returned byte-exact, incl. non-ASCII
  (`café 中文 🚀`). Both read paths worked (`getSelection().toString()` and a direct `Range.toString()`).
- **RISK 2 — CONFIRMED.** A Ctrl/Cmd-C gesture over the overlay read the selection and
  `navigator.clipboard.writeText` succeeded (readback byte-exact `Hello CLIP-05 café 中文 🚀 world`) once the
  CDP `Browser.grantPermissions` clipboard grant was applied — the exact grant `internal/browser.GrantClipboard`
  performs.
- **RISK 3 — CONFIRMED** (by the DOM paste-in E2E, `--isolation process`): the v5.0 seed + dedicated Ctrl+V
  drives the real page's own `isTrusted` paste while the DOM transport is active.

→ **copy-out + paste-in FEASIBLE; proceeded to build.** (Had RISK 1 or RISK 3 been refuted, the phase would
have returned `verdict: blocked` with alternatives, per spike-first — no workaround forced.)

## What was built (each locked decision honored)

- **D-37-1 (CLIP-05 copy-out — programmatic selection).** `web/dom-client.js`: additive overlay pointer-gesture
  listeners (`onSelectStart`/`onSelectMove`/`onSelectEnd` on the `#viewport` overlay) build a programmatic
  selection in the mirror doc — `mirrorCaret` (`caretRangeFromPoint`) + `setMirrorSelection`
  (`getSelection().setBaseAndExtent`, direction-agnostic; a bare down+up selects anchor→up). `getSelectionText()`
  is exposed on `__ggDomClient` for the live selection. `web/client.js`: the keydown handler intercepts Ctrl/Cmd-C
  ONLY when `window.__ggTransport === "dom"` → `copyMirrorSelection()` (preventDefault + return, so Ctrl+C is
  never forwarded to the server); the copy combo's keyup is suppressed symmetrically in DOM mode.
- **D-37-2 (two gates).** Copy-out is gated on `window.__ggTransport === "dom"` (caps.dom) — client-side, no
  server buffer, **EITHER isolation**. Paste-in stays gated on `caps.clipboard = ClipboardEffective`
  (process-only) — **inert under shared**.
- **D-37-3 (CLIP-06 paste-in — reuse v5.0 unchanged).** The server `clipboard_paste` → `ClipboardPaste` path is
  transport-agnostic and reused UNCHANGED (no server code, no fork). The ONLY client change: the clipboard-cap
  block was factored into `applyClipboardCap(msg)` and is now called in the DOM rung of `handleCaps` (which
  returned early before it — the real gap: DOM-mode paste never armed). Now DOM+process arms `clipboardEnabled`
  and the existing `driveLocalPaste` keydown path fires.
- **D-37-4 (CLIP-07 normalization + guardrails).** `web/client.js` gained JS `normalizeClipboardText`
  (CRLF/CR→LF; strip C0 controls except `\t`/`\n`) + `truncateClipboardText` (code-point-safe 256 KiB UTF-8 cap
  + `\n…[truncated]` marker) mirroring `internal/session/clipboard_norm.go`; `copyMirrorSelection` normalizes
  then NO-OPs on empty/whitespace (never clobbers the local clipboard — the pushClipboardContent MAJOR-4 guard).
  Paste-in normalization stays server-side (`ClipboardPaste`, unchanged). `ggClipboard.copyOut` telemetry added.
  Self-echo: copy-out is local→local, so it neither triggers nor needs `__ggClipSeedGuard` (unchanged).
- **D-37-5 (tests).** `internal/server/clipboard_dom_test.go` (new) — see below.

## INV-11 / UI-02 evidence

- **No pixel-path change.** Phase 37 modified ONLY `web/client.js`, `web/dom-client.js`, the new test file, and
  `docs/ARCHITECTURE.md` (`git status` for this phase: `M web/client.js`, `M web/dom-client.js`, `??
  clipboard_dom_test.go`, `?? .planning/phases/37-…`). No Go production file was touched; the v5.0 pixel
  clipboard mechanism (`internal/session/clipboard.go`) is used UNCHANGED, not forked. (Other Go files in a
  repo-wide `git diff --stat` are pre-existing UNCOMMITTED Phase-35/36 work, not this phase.)
- **No guardrail relaxed.** `web/dom-client.js` still creates the mirror with `sandbox="allow-same-origin"` and
  NO `allow-scripts` (`UNSAFE_replayCanvas:false`), the overlay stays `opacity:0`/`pointer-events:auto`, and
  `MIRROR_SUPPRESS_EVENTS` still cancels the full native-interaction set incl. `paste`/`cut`/`beforeinput`
  (capture-phase). The copy-out arm is gated on `__ggTransport==="dom"` so the pixel Ctrl+C path and pixel
  paste path are behavior-identical (INV-11); `applyClipboardCap` is the exact prior clipboard-cap logic,
  extracted.
- **Pixel smoke + both legs green.** The full `internal/server` + `internal/session` suites pass on BOTH build
  legs (incl. the real-Chromium `TestTileBrowserPixelCorrectVsWSBinary` pixel-byte-identity smoke and the
  unchanged v5.0 pixel clipboard E2E).

## Tests run

- `go build ./...` + `CGO_ENABLED=0 go build ./...` OK; `gofmt -l` clean (phase files); `go vet
  ./internal/... ./perf/...` clean; `node --check web/dom-client.js web/client.js` OK.
- cgo `go test -race -p 1 ./internal/server/... ./internal/session/...` **PASS** (server 121.7s, session 61.3s).
- nocgo `CGO_ENABLED=0 go test -p 1 ./internal/server/... ./internal/session/...` **PASS** (server 118.5s,
  session 58.0s).
- New DOM clipboard E2E (`TestDOMClipboard*`): copy-out both isolations (byte-exact incl. `café 中文 🚀`,
  programmatic selection == full node, empty=no-op), paste-in process (isTrusted, exactly one paste,
  byte-exact), shared INERT — all PASS. Serial browser runs; `pgrep -fc chromium == 0` after each.

## Records

```yaml
evidence:
  record_author: engineer
  accountable_owner: engineer
  evidence_producer: real Chromium spike (browser tool, serial + reaped)
  commissioned_by: engineer
  id: E-37-spike
  subject_ref: web/dom-client.js + web/client.js (CLIP-05 mechanism)
  kind: feasibility_spike
  issuance:
    kind: substrate_issued
  warrant:
    kind: observed_behavior
    scope:
      - web/dom-client.js
      - web/client.js
    rationale: >
      In a real Chromium against a page mirroring the client structure (opacity:0 overlay + allow-same-origin
      NO-allow-scripts + inert + full capture-suppress), the trusted parent programmatically selected + read
      inert text via caretRangeFromPoint+Range+getSelection WITHOUT relaxing any layer: full-line + mid-text
      partial ("CLIP-05" offsets 6..13) byte-exact incl. café/中文/🚀; both getSelection().toString() and direct
      Range.toString() paths. Ctrl+C over the overlay -> navigator.clipboard.writeText succeeded (readback
      byte-exact) after CDP Browser.grantPermissions (the grant browser.GrantClipboard performs). RISK 1 + RISK 2
      CONFIRMED; RISK 3 (paste-in in DOM process mode) confirmed by the DOM paste-in E2E.
  freshness:
    status: fresh
    checked_against: HEAD
```

```yaml
evidence:
  record_author: engineer
  accountable_owner: engineer
  evidence_producer: go test
  commissioned_by: engineer
  id: E-37-tests
  subject_ref: internal/server (clipboard_dom_test.go) + internal/session
  kind: test_run
  issuance:
    kind: substrate_issued
  warrant:
    kind: tests_passed
    scope:
      - internal/server
      - internal/session
    rationale: >
      cgo `go test -race -p 1 ./internal/server/... ./internal/session/...` PASS and nocgo `CGO_ENABLED=0 go test
      -p 1 ...` PASS. New DOM clipboard E2E: copy-out under BOTH isolations (programmatic selection == full node,
      readText byte-exact incl. café/中文/🚀, exactly one write, empty-selection=no-op leaves a pre-seeded
      sentinel intact), paste-in DOM+process (caps.dom && caps.clipboard true, real page paste isTrusted exactly
      once byte-exact), DOM+shared INERT (caps.clipboard false, clipboard_paste no-op). Includes the unchanged
      v5.0 pixel clipboard E2E + the real-Chromium pixel-byte-identity smoke TestTileBrowserPixelCorrectVsWSBinary
      (INV-11). gofmt/vet clean; both build legs compile; node --check both client JS OK. Serial browser runs;
      chromium reaped to 0 after each.
  freshness:
    status: fresh
    checked_against: HEAD
```

```yaml
finding:
  record_author: engineer
  accountable_owner: engineer
  id: F-37-domcaps-early-return-gap
  subject_ref: web/client.js handleCaps
  kind: defect_fixed
  statement: >
    The DOM rung of handleCaps returned early (before the shared clipboard-cap block), so clipboardEnabled was
    NEVER armed in DOM mode and Ctrl/Cmd-V never drove a paste — DOM-mode paste-in was silently dead even under
    process isolation. FIXED by factoring the block into applyClipboardCap(msg) and calling it in the DOM rung
    too (paste-in stays gated on caps.clipboard/ClipboardEffective, so it remains inert under shared). This was
    the ONLY client-side defect for CLIP-06; the server path was already transport-agnostic.
  severity: medium
  status: resolved
```

```yaml
gate_result:
  record_author: engineer
  accountable_owner: engineer
  id: G-37-clip-build
  kind: implementation_gate
  gates_subject: CLIP-05 / CLIP-06 / CLIP-07 (Phase 37 build)
  evaluator: engineer
  verdict: pass
  status: proposed
  method:
    - "spike-first: real-Chromium feasibility CONFIRMED (E-37-spike) before building — copy-out programmatic selection reads inert text + writeText byte-exact; no layer relaxed"
    - "CLIP-05 copy-out (programmatic selection via caretRangeFromPoint+setBaseAndExtent, Ctrl/Cmd-C -> writeText) gated on caps.dom, EITHER isolation, client-side only; CLIP-06 paste-in reuses the v5.0 isTrusted mechanism UNCHANGED, gated on ClipboardEffective (process-only); CLIP-07 LF/UTF-8/256 KiB normalize both ways + empty=no-op + caps-advertised no-op + shared-inert"
    - "both build legs compile; gofmt/vet clean; node --check both client JS; cgo -race -p 1 and nocgo -p 1 server+session suites PASS incl. the new DOM clipboard E2E, the unchanged v5.0 pixel clipboard E2E, and the pixel-identity smoke (INV-11)"
    - "ADDITIVE-ONLY: no Go production file changed, internal/session/clipboard.go NOT forked, no sandbox/overlay/inert/suppress relaxed (INV-11/UI-02/INPUT-02); serial browser runs, chromium reaped to 0"
  evidence_refs:
    - E-37-spike
    - E-37-tests
  note: >
    Proposed, not accepted — the independent qa gate owns 37-VERIFICATION.md and the accept verdict.
```

**QA gap-close (2026-07-10, test-only — Phase37GapClose):** regression-locked the F-37 fix and tightened the copy-out write-count assertion in `internal/server/clipboard_dom_test.go`; no production Go/JS/config change; UNCOMMITTED. `go test -race -p 1 -run TestDOMClipboard ./internal/server/` PASS (fresh, not cached); revert-and-restore CONFIRMED the lock bites (see F-QA-37-1). gofmt/vet clean; both build legs compile; chromium reaped to 0 after each run.

```yaml
finding:
  record_author: qa
  accountable_owner: qa
  id: F-QA-37-1
  subject_ref: internal/server/clipboard_dom_test.go TestDOMClipboardCopyOutE2E
  kind: test_gap
  statement: >
    RESOLVED (gap-close, test-only). The suggested regression-lock is now in place: TestDOMClipboardCopyOutE2E
    (client-browser, web/client.js loaded, caps received) asserts window.__ggClipboard.enabled === true under
    process isolation and === false under shared, after caps are processed (waitDOMMirrorText guarantees
    handleCaps ran; applyClipboardCap is synchronous, so enabled is set before the first dom_snapshot arrives).
    Proven to bite via revert-and-restore: commenting out the DOM-rung applyClipboardCap(msg) FAILS the process
    assertion (clipboard_dom_test.go:269 "__ggClipboard.enabled = false, want true"); restoring it PASSES. No
    production change; no existing assertion weakened.
  severity: low
  status: resolved
```

```yaml
finding:
  record_author: qa
  accountable_owner: qa
  id: F-QA-37-2
  subject_ref: internal/server/clipboard_dom_test.go TestDOMClipboardCopyOutE2E
  kind: test_weakness
  statement: >
    RESOLVED (tightened). Copy-out part (a) now asserts copyOut == 1 after a single Ctrl+C (immediately after
    waitClientCopyOut resolves the async write). Deterministically correct: one Ctrl+C is one copyMirrorSelection
    -> one writeText -> exactly one copyOut increment (there is no keyup copy path and no copy-out retry), so a
    single gesture can never double-write. No flakiness introduced.
  severity: info
  status: resolved
```

*Built 2026-07-10 (engineer build span, spike-first). Leave uncommitted — the co-driver drives commits.*
