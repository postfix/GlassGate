---
author: qa
responsible: architect
emitted_at: 2026-07-09T19:30:00.000Z
phase: 27
artifact_kind: verification
status: passed
parent_artifacts:
  - .planning/phases/27-clipboard-channel-paste/27-CONTEXT.md
  - .planning/phases/27-clipboard-channel-paste/27-01-PLAN.md
  - .planning/phases/27-clipboard-channel-paste/27-01-SUMMARY.md
  - .planning/phases/27-clipboard-channel-paste/27-02-SUMMARY.md
  - .planning/phases/27-clipboard-channel-paste/27-03-PLAN.md
  - .planning/phases/27-clipboard-channel-paste/27-03-SUMMARY.md
verdict: passed
---

# Phase 27 Verification: Clipboard Channel + Local→Remote Paste (CLIP-01..04, PASTE-01/02)

**Verdict: PASSED.** Verified goal-backward from the CONTEXT six-criterion contract + "the bar (hard)" against
code REALITY (every deliverable read; every clipboard test + the full touched-package `-race -p 1` re-run on this
host). The CLIP-04 fork is resolved (Option 1) and the build shipped exactly to it: **effective-clipboard =
`clipboard.enabled && browser.isolation == "process"`** is the single predicate the caps, the readLoop paste gate,
and the startup notice read. The real local→remote paste is proven end-to-end (one client paste ⇒ exactly one
trusted page paste, byte-exact) under process isolation, and provably inert under the default shared isolation.
Both build legs compile; touched-package `-race -p 1` is green.

---

## Per-criterion PASS/GAP table (CONTEXT "The phase contract")

| # | Criterion | Verdict | Evidence |
|---|-----------|---------|----------|
| CLIP-01 | Additive `clipboard_paste` (C→S) decoded + inline; `clipboard_content` (S→C) declared; `caps.clipboard` additive; client gates on it | PASS | `websocket.go` `caps.Clipboard` + `handleWS` `Clipboard:s.cfg.ClipboardEffective()`; `readLoop case "clipboard_paste"` inline `sess.ClipboardPaste` (no socket write); `clipboardContentMessage` declared; `web/client.js handleCaps` stores `clipboardEnabled`. `TestCapsAdvertisesClipboardEffectiveOnly` PASS |
| CLIP-02 | Hard payload bound ≤ `SetReadLimit(1<<20)`, both dirs; over-cap drop/truncate + log, never wedge | PASS | server `clipboardMaxBytes = 256 KiB` drop-with-log in `readLoop`; client `CLIP_MAX_BYTES` TextEncoder cap before send; both < 1 MiB uplink |
| CLIP-03 | `clipboard.enabled` config/CLI, default true; disabled ⇒ no grant/hook/message honored, `caps.clipboard=false`; no per-transfer UI | PASS | `config.go` `ClipboardConfig` default true + `--clipboard` flag; `ClipboardEffective()`; `server.New` enabled-but-inert `Warn`. `TestClipboardEnabledDefaultTrue`, `TestClipboardEffectiveRule`, `TestClipboardFlag/YAMLDisables` PASS |
| CLIP-04 | Shared-mode buffer-isolation gate settled BEFORE the seed ships; resolution honored | PASS | Gate DONE (27-02: process-global FORK) → resolved Option 1; the seed path runs only when `ClipboardEffective()` (process). Durable guard `internal/browser/clipboard_isolation_test.go` still green |
| PASTE-01 | Client capture, gesture-driven, SOLE paste driver; gated on caps; asserts secure-context + degrades loud; suppresses paste-combo `key_down`, NEVER Ctrl+C | PASS | `web/client.js`: `driveLocalPaste` (readText→cap→one `clipboard_paste`, event-driven); keydown/keyup suppress `isPasteCombo` (V only) + `preventDefault`; `clipboardAvailable()` loud degrade. Server-side one-paste proof below; client suppression → manual UAT (documented) |
| PASTE-02 | Server injects a REAL dedicated paste: grant (ctx-scoped) + `writeText` seed + dedicated Ctrl+V (VK 0x56, no Text); one client Ctrl+V ⇒ one trusted page `paste` w/ text; click-to-focus first | PASS | `browser.GrantClipboard`+`SeedClipboard`, `input.Paste` (dedicated Ctrl+V), `Session.ClipboardPaste`. **`TestClipboardPasteProcessModeE2E` PASS (1.36s):** count==1, isTrusted==true, text byte-exact |

**No GAP rows.** The one item routed to manual UAT (the client-side no-double-`key_down` suppression, folded
BLOCKER-1) is authorized by the CONTEXT + 27-03 plan and precisely documented — the automatable server half (one
`ClipboardPaste` ⇒ exactly one paste) is proven.

## "The bar (hard)" (CONTEXT)

| Bar item | Verdict | Evidence |
|----------|---------|----------|
| CLIP-04 empirically settled before the seed ships | PASS | 27-02 gate (FORK) recorded + resolved Option 1; seed path gated to process isolation |
| Six criteria TRUE with real code + tests | PASS | table above |
| Both build legs green | PASS | `go build ./...` + `CGO_ENABLED=0 go build ./...` OK; cgo-free test-compile OK |
| Touched-package `-race` green | PASS | config/input/browser/session/server all `ok`, no data race |
| requireChromium paste E2E green | PASS | process E2E PASS 1.36s; shared-inert E2E PASS 4.26s (both NOT skipped) |
| Invariants #1/#3/#4/#5/#7/#11 + wire budget re-verified | PASS | see Invariants below |

---

## Re-run evidence (commands run on host, headless Chromium 149.0.7827.196)

**Build (both legs) + cgo-free test-compile:**
```
$ go build ./... && CGO_ENABLED=0 go build ./...                       # both OK
$ CGO_ENABLED=0 go test -run xNONEx ./internal/{config,input,browser,session,server}/  # all [no tests to run]
```

**Clipboard E2E + caps matrix:**
```
$ go test -race -p 1 -run 'TestClipboardPasteProcessModeE2E' -v ./internal/server/
--- PASS: TestClipboardPasteProcessModeE2E (1.36s)          # count==1, isTrusted==true, text byte-exact
$ go test -race -p 1 -run 'TestClipboardSharedModeInertE2E' -v ./internal/server/
--- PASS: TestClipboardSharedModeInertE2E (4.26s)           # caps.clipboard=false; page paste count stays 0
$ go test -race -p 1 -run 'TestCapsAdvertisesClipboardEffectiveOnly' -v ./internal/server/
--- PASS: TestCapsAdvertisesClipboardEffectiveOnly (0.01s)  # process→true; shared/disabled→false
```

**Full touched-package `-race -p 1` (no regression):**
```
ok  github.com/postfix/GlassGate/internal/config    1.02s
ok  github.com/postfix/GlassGate/internal/input     4.66s
ok  github.com/postfix/GlassGate/internal/browser  14.48s
ok  github.com/postfix/GlassGate/internal/session  60.15s
ok  github.com/postfix/GlassGate/internal/server   32.92s
```

---

## Invariants exercised (re-verified, not assumed)
- **#1 single-writer WS** — `clipboard_paste` is C→S only, dispatched inline in `readLoop` (never writes the
  socket); `Session.ClipboardPaste` never touches the WS. `-race -p 1` green on `internal/server`.
- **#5 session isolation / INV-07** — process-mode paste fires; shared-mode paste is inert (caps.clipboard=false +
  readLoop drop), so NO seed ever enters the shared process-global buffer (the CLIP-04 leak). The durable
  buffer-isolation gate test remains green.
- **#7 UI-01** — client touches only `navigator.clipboard`; no remote HTML enters the DOM.
- **#3 SSRF / #4 download quarantine** — clipboard adds no navigation/fetch; text-only + 256 KiB capped → not a
  file-exfil path.
- **#11 encrypted persistence** — clipboard text is ephemeral; never captured/restored; never logged (only
  lengths/reasons).
- **Wire budget** — 256 KiB cap enforced client + server within the 1 MiB `SetReadLimit(1<<20)` contract.

---

## Records

```yaml
gate_result:
  phase: "27"
  plans: ["27-01", "27-03"]   # 27-02 (CLIP-04 gate) done separately; verdict FORK → resolved Option 1
  kind: hard_bar_phase
  verdict: passed
  basis: >
    Effective-clipboard rule (clipboard.enabled && browser.isolation=="process") implemented as the single gate
    for caps advertise, the readLoop paste dispatch, and the startup notice (D-27-clip04-fork Option 1). Real
    local->remote paste proven end-to-end under process isolation (TestClipboardPasteProcessModeE2E: one client
    clipboard_paste -> exactly one page paste, isTrusted:true, text byte-exact); shared isolation proven inert
    (TestClipboardSharedModeInertE2E: caps.clipboard=false + no paste on a driven clipboard_paste). Both build
    legs green; touched-package -race -p 1 green. INV-07 preserved (no seed ever enters the shared process-global
    buffer). Client sole-paste-driver suppression proven server-side (single paste) + documented for manual UAT.
  manual_uat:
    - "process isolation: focus an editable in the isolated site, press Ctrl+V once -> exactly ONE paste with the local text (not two, not empty); window.__ggClipboard.pasteSent==1 / keydownSuppressed==1"
  invariants_exercised: ["#1", "#3", "#4", "#5", "#7", "#11", "wire-budget", "INV-07-precursor"]
  decision: proceed_to_phase_28
```

*Phase: 27-clipboard-channel-paste*
