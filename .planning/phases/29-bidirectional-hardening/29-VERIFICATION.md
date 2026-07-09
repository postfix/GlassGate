---
author: qa
responsible: architect
emitted_at: 2026-07-09T20:55:00.000Z
phase: 29
artifact_kind: verification
status: passed
parent_artifacts:
  - .planning/phases/29-bidirectional-hardening/29-CONTEXT.md
  - .planning/phases/29-bidirectional-hardening/29-01-PLAN.md
  - .planning/phases/29-bidirectional-hardening/29-01-SUMMARY.md
  - .planning/phases/29-bidirectional-hardening/29-02-PLAN.md
  - .planning/phases/29-bidirectional-hardening/29-02-SUMMARY.md
verdict: passed
---

# Phase 29 Verification: Bidirectional Hardening — Normalization & Echo (NORM-01, NORM-02)

**Verdict: PASSED.** Verified goal-backward from the CONTEXT three-criterion contract + "the bar (hard)"
against code REALITY. NORM-01 normalizes the wire on both directions (LF / valid-UTF-8 / control-strip /
rune-safe truncation-with-marker), proven by unit + E2E (CRLF→LF on the wire, byte-exact runes). NORM-02
keeps the self-echo suppressed at its true source (the synchronous `__ggClipSeedGuard`, pinned by a
seed-echo regression), adds a correct gesture-bypass client guard, and explicitly rejects server-side
value dedup; no-storm + seed-echo regressions green. Both build legs green; touched-package `-race -p 1`
green.

## Per-criterion PASS/GAP table (CONTEXT "The phase contract")

| # | Criterion | Verdict | Evidence |
|---|-----------|---------|----------|
| NORM-01 | Canonical LF / UTF-8-rune-safe / control-strip / 256 KiB truncation point, BOTH directions | PASS | `clipboard_norm.go` `normalizeClipboardText` (CRLF/CR→LF, `ToValidUTF8`, C0 strip keeping \t/\n) + `truncateClipboardText` (rune-walk, marker, no rune split); wired in `ClipboardPaste` (paste-in) + `pushClipboardContent` (copy-out, drop→truncate). Unit tests + `TestClipboardCopyNoStormAndNormalizationE2E` (CRLF→LF, CJK/emoji byte-exact) PASS |
| NORM-02 | One-shot short-window self-echo guard; NO persistent value filter; gesture paste bypasses; seed suppressed at source | PASS | seed-guard kept + asserted (`TestClipboardPasteSeedNoEchoE2E`: paste emits no clipboard_content); client `shouldSuppressSelfEcho(text,isGesture)` + `lastSelfWrite` (2s, consumed-once) in `client.js`; `pushClipboardContent` documents NO server dedup; `TestClipboardCopyNoStormAndNormalizationE2E` no-storm settle PASS |
| Both legs | compile + run clipboard; touched `-race` green | PASS | `go build ./...` + `CGO_ENABLED=0 go build ./...` OK; nocgo test-compile clean; session+server `-race -p 1` green |

**No GAP rows.** The one honest scope note: the client self-echo guard is defense-in-depth that does not
fire in production (all pastes are gestures → bypass); this is the correct, non-harmful reading of NORM-02
given the gesture-driven architecture (documented in CONTEXT + 29-02 SUMMARY). The client.js guard path has
no automated JS unit test (no JS harness in-repo); its behavior is pinned by the server-side no-storm +
seed-echo regressions + the P27 paste E2E.

## "The bar (hard)" (CONTEXT)

| Bar item | Verdict | Evidence |
|----------|---------|----------|
| Multi-line Windows (\r\n) + emoji/CJK round-trip byte-exact both ways | PASS | `TestNormalizeRoundTripBothDirections` + `TestTruncateClipboardTextRuneSafe`/`WithinByteCap` + `TestClipboardCopyNoStormAndNormalizationE2E` (CRLF→LF, CJK/emoji byte-exact on the wire) |
| Oversize truncates on a rune boundary (no broken trailing rune) without wedging | PASS | `TestTruncateClipboardTextWithinByteCap` (≤cap, valid UTF-8, marker); 256 KiB < 1 MiB read limit |
| Copy "foo" ⇒ exactly ONE clipboard_content (no storm, no idle-CPU climb) | PASS | `TestClipboardCopyNoStormAndNormalizationE2E` no-storm settle (2s) |
| Copy "foo" then deliberate re-paste of "foo" STILL pastes | PASS | gesture bypass (`shouldSuppressSelfEcho(_,true)`→false) + P27 `TestClipboardPasteProcessModeE2E` (a paste of a value pastes exactly once) |
| Seed (paste) does NOT echo as a copy | PASS | `TestClipboardPasteSeedNoEchoE2E` (3s window, no clipboard_content) |
| Both build legs green | PASS | `go build ./...` + `CGO_ENABLED=0 go build ./...` OK |
| Touched-package `-race` green | PASS | session/server `-race -p 1` green; cgo-free subset green |

## Re-run evidence (host, headless Chromium 149.0.7827.196)

```
# Unit (both legs, pure)
go test -run 'Normalize|Truncate' ./internal/session/   -> ok (0.005s)

# Regression E2E (requireChromium, NOT skipped)
go test -race -p 1 -run 'TestClipboardCopyNoStorm|TestClipboardPasteSeedNoEcho' ./internal/server/  -> ok (10.035s)

# Full touched packages (-race -p 1, cgo)
go test -race -p 1 ./internal/session/ ./internal/server/   -> ok (session 59.700s, server 52.148s)

# Build (both legs) + client.js syntax
go build ./... ; CGO_ENABLED=0 go build ./...   -> OK
node --check web/client.js                       -> EXIT 0

# nocgo test-compile + cgo-free clipboard subset
CGO_ENABLED=0 go test ./...   -> all compile, no failures
CGO_ENABLED=0 go test -run 'Clipboard|Normalize|Truncate' ./internal/session/ ./internal/server/ ./internal/browser/ ./internal/config/  -> all ok
```

## Invariants re-verified under normalization/echo

- **#1 single-writer:** `clipboard_content` still rides `session.Send` (single pump); normalization is a
  pure transform at the chokepoint, no new writer. `-race` clean.
- **UI-01:** normalization produces a string written via `writeText` only (client) / seeded via CDP (server);
  no DOM/innerHTML. Control-char stripping does not widen the surface.
- **Wire budget (INV-05):** rune-safe truncation guarantees ≤256 KiB on the push; the read limit holds.
- **CLIP-02:** the 256 KiB cap is now the truncation point both directions (P28's inbound drop retained for
  socket protection; copy-out evolved drop→truncate).

## Records

```yaml
gate_result:
  id: G-29-verify
  phase: 29
  evaluator: qa
  verdict: passed
  criteria: [NORM-01, NORM-02]
  evidence:
    - clipboard_norm_test.go unit PASS
    - TestClipboardCopyNoStormAndNormalizationE2E PASS (CRLF->LF + no-storm)
    - TestClipboardPasteSeedNoEchoE2E PASS (seed no-echo)
    - both build legs green; touched -race -p 1 green
  notes: >-
    Echo storm structurally impossible (gesture-driven architecture); self-echo kept suppressed at the
    JS seed-guard source, pinned by regression. NO server value dedup (would false-positive on re-copy).
    Client guard = defense-in-depth (gesture bypass), no JS unit harness.
```
