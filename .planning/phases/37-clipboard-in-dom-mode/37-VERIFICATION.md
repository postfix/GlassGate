---
author: qa
responsible: qa
emitted_at: 2026-07-10T17:30:00.000Z
phase: 37
artifact_kind: verification
milestone: v6.1
status: complete
verdict: passed
requirements: [CLIP-05, CLIP-06, CLIP-07, INV-11]
parent_artifacts:
  - .planning/phases/37-clipboard-in-dom-mode/37-CONTEXT.md
  - .planning/phases/37-clipboard-in-dom-mode/37-PLAN.md
  - .planning/phases/37-clipboard-in-dom-mode/37-SUMMARY.md
---

# Phase 37: Clipboard in DOM Mode — INDEPENDENT VERIFICATION (qa gate)

Independent, code-first re-derivation of the Phase-37 verdict (I did NOT trust `G-37-clip-build`'s
self-report). I read the production code adversarially, traced the two gates + the F-37 fix, assessed the test
quality, and re-ran the authoritative regression on BOTH build legs. **VERDICT: PASS** — all three requirements
(CLIP-05/06/07) and INV-11/UI-02/INPUT-02 hold. One **low-severity test-quality finding** (F-QA-37-1: the
client-side F-37 fix has no regression-locking assertion) is recorded; it does NOT block the gate (the fix is
present and code-verified; both legs green). Uncommitted on `anvil/phase-31-dom-transport-feasibility-gate`.

## Per-success-criterion verdict

### SC1 — CLIP-05 copy-out (programmatic selection, EITHER isolation, no layer relaxed) — **PASS**
- **Mechanism is real programmatic selection, not native.** `web/dom-client.js:107-109` adds *additive*
  `mousedown`/`mousemove`/`mouseup` listeners on the overlay canvas → `onSelectStart/Move/End`
  (`web/dom-client.js:502-516`) → `setMirrorSelection` (`:471-485`) which builds the range with
  `mirrorCaret`=`caretRangeFromPoint` (`:458-465`) + `getSelection().setBaseAndExtent` (`:481`,
  direction-agnostic). Live read via `getSelectionText()`=`getSelection().toString()`
  (`web/dom-client.js:521-524`), exposed on `__ggDomClient` (`:532`).
- **Copy trigger gated on the DOM transport being active, NOT on caps.clipboard.** `web/client.js:1221` —
  `if (window.__ggTransport === "dom" && window.__ggDomClient && isCopyCombo(e)) { preventDefault();
  copyMirrorSelection(); return; }`. Keyup symmetric at `:1250-1253` so a lone Ctrl+C is never forwarded to
  the server. `isCopyCombo` matches C-only (`:431-435`) — never suppresses other keys.
- **No layer relaxed (verified by reading, not the summary):** sandbox `allow-same-origin` with NO
  `allow-scripts` (`web/dom-client.js:13, 228-229`), `UNSAFE_replayCanvas:false` (`:234`); overlay
  `opacity:0` / `pointer-events:auto` / `z-index 3` (`:91, 98, 100`); iframe `inert` (`:164-167`); full
  `MIRROR_SUPPRESS_EVENTS` incl. `beforeinput`/`paste`/`cut` capture-phase (`:202-205, 218-219`). The copy-out
  overlay listeners only READ `clientX/clientY` — no `preventDefault`/`stopPropagation` in `onSelect*`
  (`:502-516`), so INPUT-01 mouse forwarding is unaffected. **`git diff` shows the selection code and the
  guardrails are pure-additive — nothing removed from any guardrail** (dom-client removals are all Phase-36
  deflate/feed restructuring; the sole style edit is Phase-36 LOAD-02 `visibility:hidden`, `z-index:1`
  unchanged).
- **Proven E2E under BOTH isolations.** `TestDOMClipboardCopyOutE2E` runs `{shared, process}`
  (`internal/server/clipboard_dom_test.go:233`), drives a real overlay mouse gesture through the real
  `caretRangeFromPoint`+`setBaseAndExtent` path (`:135-166`), asserts `sel == wantText` (selection integrity,
  `:261-263`) and `navigator.clipboard.readText()` byte-exact incl. `café 中文 🚀` (`:266-268`). PASS (6.53s).

### SC2 — CLIP-06 paste-in (reuse v5.0 unchanged, ClipboardEffective gate, F-37 fix) — **PASS**
- **Server path reused UNCHANGED / not forked.** `internal/session/clipboard.go` and `clipboard_norm.go` are
  git-clean (`git status --short internal/session/` → empty). The `websocket.go` readLoop diff is *only* the
  Phase-36 `msg.Mode=="dom"` domDeflate ack — the `clipboard_paste` → `ClipboardPaste` effective-gate handler
  is untouched (transport-agnostic).
- **Client F-37 fix is REAL.** `handleCaps` DOM rung now calls `applyClipboardCap(msg)` at
  `web/client.js:324` — **before** the early `return` at `:325`. `applyClipboardCap` (`:365-379`) arms
  `clipboardEnabled = true` (`:369`) iff `msg.clipboard === true` (`:366`). The prior inline
  `if (msg.clipboard === true){…}` block (which the DOM rung returned before) was extracted *verbatim* into
  `applyClipboardCap` (`git diff` removals == exactly that block) and is also still called on the pixel path
  (`:355`) — behavior-preserving refactor. Paste-in fires via `clipboardEnabled && isPasteCombo(e)`
  (`:1226`) → `driveLocalPaste` (`:483-507`, guarded by `if (!clipboardEnabled) return`).
- **Effective gate = process-only, inert under shared.** `caps.clipboard = ClipboardEffective`
  (`internal/server/websocket.go:135`, unchanged). E2E `TestDOMClipboardPasteInProcessModeE2E` asserts
  `caps.dom && caps.clipboard` true, then one WS `clipboard_paste` → the real page's own paste fires
  **exactly once**, `isTrusted:true`, byte-exact incl. tab+non-ASCII `GG-DOM-PASTE-«clip»-café-中-9\ttab`
  (`clipboard_dom_test.go:337-345`). PASS (2.12s).

### SC3 — CLIP-07 guardrails (shared-inert, normalize both ways, empty no-op, no self-echo, caps no-op) — **PASS**
- **Inert under shared.** `TestDOMClipboardPasteInSharedModeInertE2E` asserts `caps.clipboard=false`
  (`clipboard_dom_test.go:368-370`) and a WS `clipboard_paste` leaves the page paste count at 0 for a 3 s
  window (`:380-386`) — the server readLoop effective gate is the enforced boundary. PASS (5.08s).
- **Copy-out normalization mirrors the Go rules.** `normalizeClipboardText` (`web/client.js:514-524`):
  CRLF/CR→LF then strip C0 except `\t`/`\n` — matches `internal/session/clipboard_norm.go:31-44`.
  `truncateClipboardText` (`:530-548`): code-point-safe UTF-8 byte cap + `\n…[truncated]` marker — matches
  `clipboard_norm.go:53-78`; cap `CLIP_MAX_BYTES = 256*1024` (`web/client.js:415`) == `clipboardMaxBytes`.
  (Benign, unreachable-at-256-KiB divergence: when `maxBytes < len(marker)` Go truncates the marker, JS drops
  it — noted, not a defect.)
- **Empty/whitespace = NO-OP.** `copyMirrorSelection` (`:559-572`) `if (text.trim() === "") return;` (`:562`)
  — mirrors `pushClipboardContent`'s MAJOR-4 guard. E2E seeds a sentinel, collapses the selection, copies, and
  asserts the sentinel survives + `copyOut` did not advance (`clipboard_dom_test.go:270-286`).
- **No self-echo.** Copy-out is local→local `writeText` (no server seed), so it neither triggers nor needs
  `__ggClipSeedGuard` — which is git-untouched (`git diff web/client.js` has no `ClipSeedGuard`/`lastSelfWrite`
  hit). Paste-in normalization stays server-side (`ClipboardPaste`, unchanged).
- **caps-advertised no-op.** Copy-out no-ops unless `__ggTransport==="dom"` (`:1221`) AND secure context +
  `navigator.clipboard` (`:564`); paste-in no-ops unless `clipboardEnabled` (`:1226`). A non-DOM / non-clipboard
  client falls through to the unchanged pixel paths.

### The two gates + F-37 fix — **CONFIRMED (traced in code)**
| Path | Gate (code) | shared | process |
|------|-------------|--------|---------|
| copy-out | `__ggTransport==="dom"` (`client.js:1221`) — independent of caps.clipboard | works | works |
| paste-in | `clipboardEnabled` armed only when `msg.clipboard===true`=`ClipboardEffective` (`client.js:366,369`; `websocket.go:135`) | INERT | works |
- F-37 fix: DOM rung `applyClipboardCap(msg)` at `client.js:324` before `return` at `:325`; without it
  `clipboardEnabled` never armed in DOM mode → paste silently dead. **Present and correct.**

### INV-11 / UI-02 / INPUT-02 — **PASS**
- **Blast-radius:** Phase-37 scope is ONLY `web/client.js`, `web/dom-client.js`,
  `internal/server/clipboard_dom_test.go`, `docs/ARCHITECTURE.md`, `.planning/*`. Every Go **production** diff
  in `git diff --stat` (dom.go, proxy.go, config.go, websocket.go, http.go, proxy_metrics*, perf/domgate/*) is
  pre-existing Phase-35/36 uncommitted work: websocket.go = LOAD-01 domDeflate only; config.go "clipboard"
  hits are context-only (no `+`); `internal/session/` fully clean. **CONFIRMED: no new Phase-37 change to
  clipboard-relevant server logic; no Go production file changed for CLIP-05/06/07.**
- **No guardrail relaxed** (see SC1) — INPUT-02 (native-nav suppression + capture-suppress intact, copy-out
  listeners read-only), UI-02 (no `allow-scripts`, parent reads inert text only) preserved.
- **Pixel path byte-unchanged + both legs green:** full-module `./...` on BOTH legs PASS incl. the INV-11
  pixel-identity smoke `TestTileBrowserPixelCorrectVsWSBinary` and the unchanged v5.0 clipboard E2E suite
  (`TestClipboardPaste/CopyProcessModeE2E`, `*SharedModeInertE2E`, `TestCapsAdvertisesClipboardEffectiveOnly`).

## Test-quality assessment (adversarial)
**Strong.** The copy-out E2E exercises the genuine inert/overlay path (real CDP mouse gestures on the actual
`#viewport` overlay → real `caretRangeFromPoint`/`setBaseAndExtent`), asserts selection integrity
(`sel==wantText`), byte-exact readback incl. non-ASCII, both isolations, and a seeded-sentinel empty-selection
no-op — a plausible bug (broken caret mapping, clobbering empty copy, wrong isolation gate) fails a specific
assertion. The paste-in E2Es assert exactly-once + `isTrusted` + byte-exact (process) and count-stays-0
(shared-inert). Real-browser infra, `requireChromium`-guarded (`clipboard_dom_test.go:65`), serial, chromium
reaped.

**Gaps (recorded as findings, non-blocking):**
- **F-QA-37-1 (low):** No assertion locks the client-side F-37 fix. The process-mode paste-in E2E injects
  `clipboard_paste` over a RAW WS (`dialRaw`, no client.js), bypassing the client keydown→`driveLocalPaste`
  path; the copy-out E2E runs client.js but never reads `window.__ggClipboard.enabled`/`clipboardEnabled`. So
  reverting `applyClipboardCap(msg)` in the DOM rung would re-introduce the exact "DOM paste-in silently dead"
  bug yet leave the whole suite green. The fix IS present + correct today (code-verified); only the
  regression-lock is missing. → architect.
- **F-QA-37-2 (info):** Copy-out part (a) waits `copyOut >= 1`, not `== 1` (`clipboard_dom_test.go:265`), so a
  hypothetical double-write on a single Ctrl+C is not strictly caught in (a) — though the empty-no-op subtest
  does verify counter accuracy. Trivial.

## Re-run commands (real output)
- `node --check web/dom-client.js web/client.js` → **JS SYNTAX OK**.
- `git status --short internal/session/clipboard.go internal/session/clipboard_norm.go` → empty (**unchanged**).
- cgo `go test -race -p 1 ./...` → **PASS** (wall 136s; `internal/server` ran fresh **121.991s**, `perf`
  9.568s, `internal/session` **cached**, all other pkgs ok/cached). chromium reaped → 0.
- nocgo `CGO_ENABLED=0 go test -p 1 ./...` → **PASS** (wall 130s; `internal/server` fresh **118.711s**,
  `internal/session` cached, all ok). chromium reaped → 0.
- targeted `go test -race -p 1 -v -run TestDOMClipboard ./internal/server/` → **PASS** (14.746s), tests RAN not
  skipped: `TestDOMClipboardCopyOutE2E` {shared,process} 6.53s; `TestDOMClipboardPasteInProcessModeE2E` 2.12s;
  `TestDOMClipboardPasteInSharedModeInertE2E` 5.08s. chromium reaped → 0.
- `gofmt -l internal/server/clipboard_dom_test.go` → clean; `go vet ./internal/server/` → OK.
- `anvil-cc debt query` → `raw_debt=0 normalized=0` (**clean**).
- Host safety: `pgrep -fc chromium == 0` confirmed before start and after every browser run; serial only.
- D6.0-4 (process-mode orphan-on-exit debt) acknowledged: the process-isolation paste-in E2E ran under the
  standard session `t.Cleanup`; the post-run reap confirmed **0** orphaned chromium.

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G-37-verify
  kind: verification_gate
  gates_subject: CLIP-05 / CLIP-06 / CLIP-07 + INV-11 (Phase 37 clipboard in DOM mode)
  evaluator: qa
  verdict: pass
  status: accepted
  method:
    - "code-first, adversarial re-derivation (not trusting G-37-clip-build): read web/dom-client.js + web/client.js + clipboard_dom_test.go; traced both gates and the F-37 fix; confirmed internal/session/clipboard.go + websocket.go clipboard_paste path UNCHANGED"
    - "CLIP-05: real programmatic selection (caretRangeFromPoint+setBaseAndExtent) driven by read-only overlay gestures, Ctrl/Cmd-C gated on __ggTransport==='dom' (client.js:1221) NOT caps.clipboard; E2E both isolations byte-exact incl café/中文/🚀 + empty=no-op"
    - "CLIP-06: server mechanism reused unchanged (transport-agnostic clipboard_paste->ClipboardPaste); F-37 fix present (applyClipboardCap in DOM rung, client.js:324 before return :325) arming clipboardEnabled; process E2E fires isTrusted paste exactly once byte-exact; shared E2E INERT (count stays 0)"
    - "CLIP-07: JS normalize/truncate mirror internal/session (LF/C0-strip/256 KiB code-point-safe), empty=no-op (client.js:562), no self-echo (__ggClipSeedGuard untouched), caps-advertised no-op; paste-in normalize stays server-side"
    - "INV-11/UI-02/INPUT-02: no Go production change for Phase 37 (websocket.go=LOAD-01 domDeflate only, session clean); no sandbox/overlay/inert/MIRROR_SUPPRESS_EVENTS relaxation (pure-additive git diff); pixel path byte-unchanged"
    - "regression: cgo `go test -race -p 1 ./...` PASS (server 121.991s fresh) + nocgo `CGO_ENABLED=0 go test -p 1 ./...` PASS (server 118.711s) incl. TestTileBrowserPixelCorrectVsWSBinary + v5.0 clipboard E2E; targeted TestDOMClipboard PASS (ran, not skipped); node --check OK; gofmt/vet clean; debt=0; chromium reaped to 0 after each"
  evidence_refs:
    - E-37-spike
    - E-37-tests
    - web/client.js:324
    - web/client.js:365-379
    - web/client.js:1221
    - web/dom-client.js:202-234
    - internal/server/clipboard_dom_test.go:232-387
  note: >
    PASS. All three requirements + INV-11/UI-02/INPUT-02 hold, both build legs green, guardrails intact, two
    gates + F-37 fix confirmed in code. One low finding (F-QA-37-1: no regression-lock for the client F-37 fix)
    + one info finding (F-QA-37-2) recorded; neither blocks the gate. Gaps route to the architect (I verify;
    I do not fix).
```

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F-QA-37-1
  subject_ref: internal/server/clipboard_dom_test.go (CLIP-06 coverage)
  kind: test_gap
  statement: >
    No test assertion locks the client-side F-37 fix (applyClipboardCap in the DOM rung arming clipboardEnabled).
    TestDOMClipboardPasteInProcessModeE2E injects clipboard_paste over a raw WS (dialRaw, no client.js), bypassing
    the client keydown->driveLocalPaste path; TestDOMClipboardCopyOutE2E runs client.js but never reads
    window.__ggClipboard.enabled/clipboardEnabled. Reverting `applyClipboardCap(msg)` from the DOM rung would
    re-introduce the exact "DOM paste-in silently dead" defect (F-37) while the entire suite stayed green. The fix
    is present and code-verified today; only the regression-lock is absent. Suggested lock: assert
    window.__ggClipboard.enabled===true in the process-mode copy-out subtest (client-browser, DOM+process) and
    ===false in the shared subtest.
  severity: low
  status: open
```

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: F-QA-37-2
  subject_ref: internal/server/clipboard_dom_test.go:265
  kind: test_weakness
  statement: >
    Copy-out part (a) waits copyOut>=1 (waitClientCopyOut), not ==1, so a hypothetical double writeText on a
    single Ctrl+C is not strictly caught in (a). The empty-selection subtest (before==after) does verify counter
    accuracy, so the risk is minimal. Informational.
  severity: info
  status: open
```

*Independently verified 2026-07-10 (qa gate, code-first + both-leg regression). Uncommitted; the co-driver
drives commits. Gaps route to the architect.*
