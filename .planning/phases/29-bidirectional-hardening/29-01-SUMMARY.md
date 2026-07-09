---
phase: "29"
plan: "29-01"
name: fuller wire normalization (LF / UTF-8-rune-safe / control-char / oversize truncation), both directions
subsystem: session / browser / client
tags:
  - NORM-01
  - normalization
  - rune-safe
  - CRLF
  - UTF-8
author: engineer
responsible: architect
artifact_kind: summary
status: locked
completed: 2026-07-09
parent_artifacts:
  - .planning/phases/29-bidirectional-hardening/29-CONTEXT.md
  - .planning/phases/29-bidirectional-hardening/29-01-PLAN.md
---

# Phase 29 — SUMMARY (29-01: wire normalization, both directions)

**Verdict: DONE.** Clipboard text is now normalized on the wire on BOTH directions. `normalizeClipboardText`
canonicalizes to LF (CRLF/CR→LF, order-correct so no doubling), drops invalid UTF-8, and strips C0 control
chars (except `\t`/`\n`). `truncateClipboardText` rune-safe-truncates to the 256 KiB cap with a marker
(evolution of P28's drop-with-log) — never splits a multi-byte rune. Both are applied at the single
session-layer chokepoints: `ClipboardPaste` (paste-in) and `pushClipboardContent` (copy-out). Pure Go →
both build legs. Proven by unit tests (CRLF/UTF-8/control/rune-safe-truncation) + an E2E asserting a CRLF
writeText copy arrives on the wire as LF with CJK/emoji byte-exact.

## What was built (NORM-01)

### `internal/session/clipboard_norm.go` (new)
- **`normalizeClipboardText(s)`** — `\r\n`→`\n` then `\r`→`\n`; `strings.ToValidUTF8`; rune-walk strips C0
  controls (0x00–0x08, 0x0B, 0x0C, 0x0E–0x1F), keeps `\t`/`\n`; bytes ≥0x80 left for UTF-8 handling. Pure,
  allocation-light (Grow-hinted builder).
- **`truncateClipboardText(s, maxBytes)`** — rune-walk (`utf8.DecodeRuneInString`) keeps the largest
  whole-rune prefix ≤ `maxBytes - len(marker)`; appends `"\n…[truncated]"` if cut; never splits a rune;
  identity when the whole string fits.

### `internal/session/clipboard.go` (wired)
- **`ClipboardPaste`** — `text = normalizeClipboardText(text)` before grant/seed/dispatch (paste-in).
- **`pushClipboardContent`** — normalize FIRST (so a control-only string collapses to "" → no-op), then
  rune-safe-truncate over-cap (replacing P28's drop-with-log).

## Proven

- `clipboard_norm_test.go` green (both legs, pure unit): line-endings, control-chars, UTF-8 validity,
  rune-safe truncation (no broken trailing rune), within-byte-cap, idempotent round-trip.
- `TestClipboardCopyNoStormAndNormalizationE2E` PASS (requireChromium): a CRLF + CJK/emoji writeText copy
  ⇒ exactly ONE `clipboard_content` on the wire as LF, byte-exact runes, no surviving CR.
- Touched packages `-race -p 1` green; both build legs green; cgo-free subset green.

## Notes

- The writeText-button path forwards the raw arg verbatim through the COPY-01 wrapper (unlike a DOM
  selection, which the browser LF-normalizes itself), so it is the faithful probe for server normalization.
- Normalization is idempotent: the canonical form is stable through a second normalize (LF text is unchanged).
