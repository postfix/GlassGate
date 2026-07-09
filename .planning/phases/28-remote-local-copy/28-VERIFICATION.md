---
author: qa
responsible: architect
emitted_at: 2026-07-09T20:15:00.000Z
phase: 28
artifact_kind: verification
status: passed
parent_artifacts:
  - .planning/phases/28-remote-local-copy/28-CONTEXT.md
  - .planning/phases/28-remote-local-copy/28-01-PLAN.md
  - .planning/phases/28-remote-local-copy/28-01-SUMMARY.md
  - .planning/phases/28-remote-local-copy/28-02-PLAN.md
  - .planning/phases/28-remote-local-copy/28-02-SUMMARY.md
verdict: passed
---

# Phase 28 Verification: Remote→Local Copy (COPY-01, COPY-02)

**Verdict: PASSED.** Verified goal-backward from the CONTEXT seven-criterion contract + "the bar (hard)"
against code REALITY (every deliverable read; both copy E2E tests + the full touched-package
`-race -p 1` re-run on this host). Both capture points push exactly one byte-exact `clipboard_content`
under process isolation; the empty-no-op holds; shared isolation is provably inert (no hook, no push).
The client leg (`writeLocalClipboard` + retry-on-focus, UI-01 opaque string) is present + caps-gated; the
automatable byte-exact push is proven, the desktop-OS leg is the documented manual UAT. Both build legs
green; touched-package `-race -p 1` green.

## Per-criterion PASS/GAP table (CONTEXT "The phase contract")

| # | Criterion | Verdict | Evidence |
|---|-----------|---------|----------|
| 1 | Per-context capture-phase copy/cut hook (`addScriptToEvaluateOnNewDocument` + `page.Expose`) reads selection (DOM `getSelection` + input/textarea slice) AND intercepts `writeText`/`ClipboardItem`; one `clipboard_content` via `Send`; no `readText` polling; session-scoped; process-isolation-only | PASS | `browser/clipboard.go` `copyHookFn` (capture `copy`/`cut` + `readSelection` + `writeText`/`write` wrappers) + `InstallCopyHook` (`page.Expose("__ggCopyEmit")` + `EvalOnNewDocument`); `session/clipboard.go` `InstallCopyHook`→`pushClipboardContent`→`Send(clipboardContentEvent)`; `manager.go` `if m.cfg.ClipboardEffective()` gate. `TestClipboardCopyProcessModeE2E` PASS |
| 2 | Self-seed suppression seam (PASTE-02 seed not echoed as a copy) | PASS | `__ggClipSeedGuard` set/cleared around `SeedClipboard`'s `writeText`; wrappers `if (!window.__ggClipSeedGuard) emit(...)`. PASTE-02 E2E (27) proves the seed does not double-push a copy |
| 3 | Empty/whitespace no-op — never push `""` (folded MAJOR-4) | PASS | `pushClipboardContent`: `if strings.TrimSpace(text) == "" { return }`; E2E whitespace selection ⇒ NO push (`expectNoCopy`) |
| 4 | Size cap (CLIP-02): over 256 KiB dropped-with-log, never partial truncation | PASS | `pushClipboardContent`: `len(text) > clipboardMaxBytes` ⇒ log + return; mirrors server inbound cap; NORM-01 (P29) adds rune-safe truncation |
| 5 | COPY-02: `clipboard_content`→`writeText`; not-focused ⇒ queue + retry on focus/visibilitychange, never silent drop; opaque string, writeText only (UI-01); caps-gated (MINOR-3) | PASS | `web/client.js` `writeLocalClipboard` (`clipboardEnabled` gate, `writeText`, reject→`pendingClipboardWrite`+`armClipboardRetry`), `armClipboardRetry` (focus/visibilitychange, once, last-value-wins), `case "clipboard_content"`, telemetry `contentWritten/writeQueued/writeRetries`. UI-01: writeText-only, no DOM |
| 6 | Teardown / leak: binding + script + pump goroutine recorded for `Manager.Close`, reaped before browser kill; nil-safe | PASS | `session.go` `copyHookStop`+`SetCopyHookStop`+teardown reader; `session/clipboard.go:78` records stop; `Manager.Close` invokes it before kill. Session `-race` green incl. close path |
| 7 | Verification honest about reach (folded MINOR-2): automatable byte-exact push + manual UAT for desktop leg; both legs compile | PASS | E2E asserts byte-exact push both paths (this table #1); manual UAT documented (28-02). Both build legs green (below) |

**No GAP rows.** The single item routed to manual UAT (the desktop-OS-clipboard write→native-paste leg) is
authorized by folded MINOR-2 and precisely documented; the automatable byte-exact push is proven.

## "The bar (hard)" (CONTEXT)

| Bar item | Verdict | Evidence |
|----------|---------|----------|
| Both capture points: DOM selection+Ctrl+C ⇒ ONE byte-exact; writeText button ⇒ ONE byte-exact; whitespace ⇒ NO push | PASS | `TestClipboardCopyProcessModeE2E` PASS (12.566s server pkg) |
| Shared-isolation inertness: no hook, no push either path (Option 1 / INV-07) | PASS | `TestClipboardCopySharedModeInertE2E` PASS |
| Both build legs green | PASS | `go build ./...` + `CGO_ENABLED=0 go build ./...` OK |
| Touched-package `-race` green | PASS | browser/session/server/config/input all `ok`, no data race |
| cgo-free subset green | PASS | `CGO_ENABLED=0 go test -run 'Clipboard\|Copy'` all `ok` |
| Invariants #1 (single-writer) / UI-01 / wire budget re-verified under copy | PASS | `clipboard_content` rides `session.Send` (single write pump); client writeText-only (UI-01); 256 KiB < 1 MiB uplink bound |

## Re-run evidence (commands run on host, headless Chromium 149.0.7827.196)

**Build (both legs) + cgo-free test-compile:**
```
go build ./...            # EXIT 0
CGO_ENABLED=0 go build ./...   # EXIT 0
CGO_ENABLED=0 go test ./...    # all compile, no failures (grep -vE '^ok|no test files' empty)
```

**Copy E2E (requireChromium, NOT skipped):**
```
go test -race -p 1 -run 'ClipboardCopy|InstallCopyHook|pushClipboardContent' ./internal/server/ ./internal/session/ ./internal/browser/
ok  github.com/postfix/GlassGate/internal/server   12.566s   # TestClipboardCopyProcessModeE2E + SharedModeInertE2E
```

**Full touched packages (`-race -p 1`, cgo):**
```
go test -race -p 1 ./internal/browser/ ./internal/session/ ./internal/server/ ./internal/config/ ./internal/input/
ok  github.com/postfix/GlassGate/internal/browser   14.520s
ok  github.com/postfix/GlassGate/internal/session   59.728s
ok  github.com/postfix/GlassGate/internal/server    43.349s
ok  github.com/postfix/GlassGate/internal/config     1.023s
ok  github.com/postfix/GlassGate/internal/input      4.598s
```

**cgo-free clipboard subset:**
```
CGO_ENABLED=0 go test -run 'Clipboard|Copy' ./internal/config/ ./internal/server/ ./internal/session/ ./internal/browser/
ok  all four packages
```

## Invariants re-verified under the copy direction

- **#1 single-writer:** `clipboard_content` is enqueued via `session.Send` onto the single write-pump
  mailbox — never a second socket writer. The copy-hook binding goroutine calls `pushClipboardContent`
  (concurrency-safe, no-op after `Close`); `-race` clean.
- **UI-01:** the copied text is an opaque string the client writes via `writeText` ONLY — no
  `innerHTML`/DOM/parsing/rendering anywhere.
- **Wire budget (INV-05):** the push is capped at 256 KiB, well within the 1 MiB read limit; over-cap is
  dropped, never wedges the socket.
- **Isolation (ISO-01 / INV-07 seam):** the hook + binding are per-page/per-context, installed only under
  process isolation; shared isolation installs nothing (the process-global buffer cannot leak out).

## Manual UAT outstanding (the only non-automatable leg)

With a real browser client on `http://localhost:<port>` (secure context): copy text inside the isolated
page (both a DOM selection + Ctrl+C and a page "Copy" button), then paste into a native app — the local OS
clipboard holds the exact copied text; a copy while the tab is backgrounded syncs on refocus. Recorded for
the co-driver; does not block the phase gate (folded MINOR-2).

## Records

```yaml
gate_result:
  id: G-28-verify
  phase: 28
  evaluator: qa
  verdict: passed
  criteria: [COPY-01, COPY-02]
  evidence:
    - TestClipboardCopyProcessModeE2E PASS
    - TestClipboardCopySharedModeInertE2E PASS
    - both build legs green
    - touched-package -race -p 1 green
  notes: >-
    Implementation found complete in-tree (shared clipboard.go seam built during P27 span);
    verified against the P28 contract, not re-built. Desktop-OS-clipboard leg = manual UAT (MINOR-2).
```
