---
phase: "30"
plan: "30-01"
name: v5.0 Transparent Clipboard Sync — Security Review (INV-08)
author: architect
responsible: architect
artifact_kind: security-report
status: locked
verdict: pass_with_accepted_residual
milestone: v5.0
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/PITFALLS.md
  - .planning/phases/27-clipboard-channel-paste/27-VERIFICATION.md
  - .planning/phases/28-remote-local-copy/28-VERIFICATION.md
  - .planning/phases/29-bidirectional-hardening/29-VERIFICATION.md
---

# Phase 30 Security Review — GlassGate v5.0 Transparent Clipboard Sync (INV-08)

**Verdict: PASS with one accepted residual.** The v5.0 clipboard channel is an **additive** plain-text
control-message pair riding the existing single-writer WS — it widens the attack surface by exactly one
controlled seam (the clipboard bridge) and that seam's residual is **native-equivalent, text/plain-only,
size-capped, and logged (direction+size)**. No HIGH finding; one MEDIUM **accepted** residual (pastejacking)
recorded below as a conscious decision, not a gap. DLP/content policy is explicitly a **future milestone**
(changes the transparent contract).

## Threat surface added by v5.0

The channel is two directions over the existing WS control loop:
- **client→server paste** (`clipboard_paste`): client reads local clipboard on the Ctrl+V *gesture* → server
  seeds the isolated page's clipboard + dispatches a real Ctrl+V (the site's own `paste` fires, `isTrusted`).
- **server→client copy** (`clipboard_content`): an in-page hook forwards a copy/cut selection or a page
  `writeText` → client writes the local OS clipboard via `writeText`.

Both ride `session.Send` (single writer, invariant #1); both are gated on `caps.clipboard` (effective only
under process isolation, where per-session clipboard buffers are proven isolated — CLIP-04); both enforce the
256 KiB CLIP-02 cap (NORM-01 rune-safe truncation). Pure CDP/Go → both build legs, no OS clipboard binary.

## Finding S30-1 (MEDIUM, ACCEPTED) — copy-out pastejacking residual

**What:** a malicious isolated page can place an arbitrary plain-text payload on the user's LOCAL OS
clipboard when the user copies (a selection, or the page's own "Copy" button calling `writeText`). If the
user then pastes that text into a native shell/app, the payload executes — the classic pastejacking vector.

**Why accepted (native-equivalent + minimized blast radius):**
- **Native-equivalent.** Any real browser tab can `navigator.clipboard.writeText` on a copy gesture; this is
  not a risk GlassGate introduces or amplifies — browsing the site directly carries the identical risk. The
  RBI model contains the *site*; the clipboard bridge is the deliberate, transparent exception that makes
  copy/paste usable, and its risk equals the native case.
- **text/plain ONLY.** The hook forwards `getSelection().toString()` / the `writeText` text arg / the
  `ClipboardItem` `text/plain` blob — never `text/html` or other rich MIME types that could hide payloads in
  markup/styling/links. Rich formats are explicitly a future milestone (and would widen this residual).
- **Size-capped (CLIP-02).** NORM-01 rune-safe-truncates the push at 256 KiB; no unbounded payload.
- **Logged seam for DLP.** The single chokepoint (`pushClipboardContent`) logs the copy event (direction +
  size, **NOT content** — privacy-preserving). This is the attachment point the future DLP/content-policy
  milestone intercepts to inspect/allow/block clipboard payloads by policy.

**Disposition:** ACCEPTED as a documented, minimized, native-equivalent residual. Not a v5.0 gap. The home
for its full mitigation (payload inspection/content policy) is the deferred **DLP milestone**, which
deliberately changes the "transparent" contract and so cannot land inside v5.0.

```yaml
finding:
  id: S30-1
  severity: medium
  status: accepted
  title: copy-out pastejacking residual (malicious page writes local clipboard on copy)
  residual: native-equivalent, text/plain-only, CLIP-02-capped, logged (direction+size, not content)
  mitigation_home: future DLP / clipboard content-policy milestone (deferred — changes transparent contract)
```

## Invariants re-verified under the clipboard channel (INV-07)

| Invariant | Status | Evidence |
|-----------|--------|----------|
| #1 single-writer WS (`-race`) | GREEN | `clipboard_paste`/`clipboard_content` ride `session.Send` (single pump); no second writer. `-race -p 1` clean |
| SEC-01 SSRF guard | GREEN | clipboard is a control message, not a navigation; the SSRF `HijackRouter` is untouched (Phase 20 re-verify green) |
| DL download quarantine | GREEN | clipboard is text-only + size-capped → provably NOT a file-exfil path; the download router is untouched |
| ISO session isolation | GREEN | copy hook is per-page/per-context, installed only under process isolation; CLIP-04 buffer isolation (per-context + per-process) + `TestClipboardCopyCrossSessionIsolationE2E` (A copies, B receives none) |
| UI-01 no remote HTML in client DOM | GREEN | client writes clipboard via `writeText` ONLY (opaque string, never `innerHTML`/DOM) |
| Persistence unchanged | GREEN (structural) | `BrowserState` carries only Cookies + LocalStorage; clipboard flows only through `pushClipboardContent`/`ClipboardPaste`, never `Capture`/`Restore`/the Store → never captured/restored/logged-as-content |
| Copy-hook goroutine reaped | GREEN | `TestAllTriggersReleaseCopyHook` + `TestConcurrentTriggerReleasesCopyHookOnce` (six-trigger leak matrix, `-race`) |
| SPEC §20 MVP | GREEN | `spec20_regression_test.go` green; clipboard is additive, no §20 change |
| Both build legs | GREEN | `go build ./...` + `CGO_ENABLED=0 go build ./...` |

## Other directions considered (no residual)

- **Paste INTO the isolated page (PASTE-02):** the server seeds + dispatches a real Ctrl+V; the site's own
  paste handler fires on a trusted event = native behavior (the user chose to paste). The pasted text stays
  inside the server-side browser (RBI containment); it leaves only as rendered pixels. No GlassGate-introduced risk.
- **Shared-mode inertness (D-27-clip04-fork Option 1):** under the default shared isolation the process-global
  clipboard buffer would leak, so clipboard is **inert** there (no hook, `caps.clipboard=false`). Proven by
  `TestClipboardCopySharedModeInertE2E` + `TestClipboardSharedModeInertE2E`. No residual.

## Deferred (future milestone)

- **DLP / clipboard content policy + audit** — inspect/allow/block clipboard payloads by policy; the home for
  the S30-1 residual. Changes the transparent contract → its own milestone.
- Rich-format clipboard (text/html) — would widen pastejacking + DLP surface.
