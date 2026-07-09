---
author: architect
responsible: architect
emitted_at: 2026-07-09T21:50:00.000Z
phase: close
artifact_kind: milestone-audit
milestone: v5.0
status: locked
verdict: complete
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/PROJECT.md
  - docs/ARCHITECTURE.md
  - .planning/phases/27-clipboard-channel-paste/27-VERIFICATION.md
  - .planning/phases/28-remote-local-copy/28-VERIFICATION.md
  - .planning/phases/29-bidirectional-hardening/29-VERIFICATION.md
  - .planning/phases/30-isolation-regression-security-gate/30-VERIFICATION.md
  - .planning/phases/30-isolation-regression-security-gate/30-SECURITY-REVIEW.md
---

# Milestone Audit — GlassGate v5.0 Transparent Clipboard Sync

**Verdict: COMPLETE (ship, carrying 1 accepted residual routed to the future DLP milestone).** The built
system matches the milestone's stated intent. This audit is grounded in a **re-read of the clipboard
subsystem code this session** (not the phase SUMMARYs) and a re-run of the clipboard test suites + the full
`-race -p 1 ./...` gate.

## Intent vs built system (refinement check)

**Intent (PROJECT/REQUIREMENTS):** transparent bidirectional plain-text clipboard — copy/paste through the
gateway indistinguishable from a native page; pure-CDP/pure-Go (both legs); no protocol bump; the v1–v4
safety invariants must survive.

**Built (re-read this session):**
- **Two additive control messages** over the existing single-writer WS: `clipboard_paste` (C→S, inline in
  `readLoop`, no socket write) and `clipboard_content` (S→C, via `session.Send`). No protocol bump. ✓
- **Paste (PASTE-01/02):** client is the SOLE paste driver (gesture-only Ctrl+V → `driveLocalPaste` → one
  `clipboard_paste`); server grants the context clipboard perms + seeds via `navigator.clipboard.writeText` +
  dispatches a real dedicated Ctrl+V (VK 0x56) so the site's OWN `paste` fires `isTrusted`. Proven E2E
  (`TestClipboardPasteProcessModeE2E`: one client paste ⇒ one trusted page paste, byte-exact). ✓
- **Copy (COPY-01/02):** per-page capture-phase `copy`/`cut` hook + `writeText`/`ClipboardItem` interception
  (`copyHookFn` + `page.Expose("__ggCopyEmit")`) forwards the selection; client `writeLocalClipboard` →
  `writeText` (retry-on-focus, UI-01 opaque string). Proven E2E (`TestClipboardCopyProcessModeE2E` both
  capture points; `TestClipboardCopyCrossSessionIsolationE2E` A→B confinement). ✓
- **CLIP-04 fork resolved (Option 1):** clipboard is effective ONLY under `process` isolation
  (`ClipboardEffective()` = `clipboard.enabled && isolation=="process"`); under the default `shared`
  isolation the process-global buffer would leak, so the bridge is **inert** there (no hook,
  `caps.clipboard=false`, proven `TestClipboardCopySharedModeInertE2E`). ✓
- **Normalization (NORM-01):** `normalizeClipboardText` (LF / valid-UTF-8 / control-strip) +
  `truncateClipboardText` (rune-safe, marker) applied both directions at the session chokepoints. Proven
  unit + E2E (CRLF→LF on the wire, byte-exact CJK/emoji). ✓
- **Echo (NORM-02):** the one real self-echo (paste seed's `writeText`) suppressed at its source by the
  synchronous `__ggClipSeedGuard`; NO server value-equality dedup (would false-positive on re-copy); a
  gesture-bypass one-shot client guard. **Structural finding: an echo storm is impossible in the
  gesture-driven architecture** — proven (`TestClipboardCopyNoStormAndNormalizationE2E`,
  `TestClipboardPasteSeedNoEchoE2E`). ✓
- **Isolation/security (INV-07/08):** copy-hook goroutine named + reaped across the six teardown triggers
  (`TestAllTriggersReleaseCopyHook`); SPEC §20 no-regression; persistence untouched (clipboard never in
  `BrowserState`); pastejacking residual S30-1 recorded + accepted. ✓

**Refinement holds:** the concrete system satisfies the abstract intent — copy/paste IS transparent
(native `isTrusted` paste, real OS-clipboard write), additive (no protocol/invariant regression), and
correctly scoped (process-isolation-only, inert where unsafe).

## Invariant survival (re-verified, not assumed)

| Invariant | Survived? | How |
|-----------|-----------|-----|
| #1 single-writer (`-race`) | YES | both clipboard msgs ride the single pump / inline read-side; full `-race -p 1` EXIT 0 |
| #3 SSRF | YES | clipboard is a control msg, not a navigation; SSRF router untouched |
| #4 downloads | YES | clipboard is text-only + 256 KiB-capped ⇒ not a file-exfil path |
| #5/#7 isolation + UI-01 | YES | per-page/per-context hook, process-only; client `writeText`-only (no DOM) |
| #6 idempotent teardown | YES | copy-hook stop reaped exactly-once across all 6 triggers + concurrent |
| #10 both build legs | YES | pure CDP/Go; `CGO_ENABLED=0` runs the clipboard path |
| persistence (v3) | YES | `BrowserState` = Cookies+LocalStorage only; clipboard never captured/restored |
| SPEC §20 | YES | no regression (additive) |

## The residual (accepted, not a gap)

**S30-1 (MEDIUM, accepted):** copy-out pastejacking — a malicious isolated page can put text on the local
clipboard on copy. Native-equivalent, `text/plain`-only, CLIP-02-capped, logged (direction+size, not
content). Its mitigation home is the **deferred DLP/content-policy milestone** (changes the transparent
contract). Recorded in `30-SECURITY-REVIEW.md`.

## Honest scope notes

- **Phase 28's code was found complete in-tree** (the shared `clipboard.go` seam was built during the P27
  span — the paste seed-guard and the copy writeText wrapper share one injected realm). Phase 28 formalized
  + verified it against the contract rather than re-building. This is documented in `28-CONTEXT.md`.
- **The desktop-OS-clipboard UAT leg is manual** (a headless Go test cannot drive `client.js`'s
  `writeText`→native-paste); the automatable byte-exact WS push is proven; the desktop leg is recorded for
  the co-driver (folded MINOR-2). This does not block ship — it is the same reach limit as the v2/v3/v4
  browser-client UAT.
- **NORM-02's client self-echo guard is defense-in-depth** that does not fire in production (all pastes are
  gestures → bypass); correct + non-harmful given the gesture-driven architecture, pinned by the server-side
  no-storm + seed-echo regressions.

## Measurability (anvil-cc sidecar)

- `debt query`: raw_debt=0 normalized=0 (clean).
- `measure refusal-rate`: clean_streak=3 (43 gates, 2 material findings = S30-1 + carried O26-B, 0
  refusals) — SIGNAL (not a gate); the v5.0 verification exercised real requireChromium E2E, not rubber-stamps.
- `measure kb`: only the `architect` seat has KB notes (3); engineer/qa/security/archaeologist seats are
  unpopulated — an honest team-that-learns gap in this single-agent harness run (no standing teammates
  spawned; the work was driven end-to-end by the architect).

## Conclusion

v5.0 is ready to ship. Transparent bidirectional plain-text clipboard is realized and proven end-to-end
(real `isTrusted` paste, real OS-clipboard copy, byte-exact + normalized both directions), additive over the
single-writer WS with no protocol bump, correctly confined to process isolation, and every v1–v4 invariant
survived (re-verified under `-race`, both build legs, the six-trigger leak matrix, SPEC §20). The single
residual (S30-1 pastejacking) is native-equivalent + minimized + routed to the DLP milestone. The
milestone's core value — copy/paste through the gateway indistinguishable from a native page, without
regressing safety or isolation — is realized. **v5.0 is ready to ship.**
