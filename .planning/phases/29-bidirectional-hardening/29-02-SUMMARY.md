---
phase: "29"
plan: "29-02"
name: correctly-scoped self-echo guard (gesture-bypass) + no-storm regression
subsystem: browser / session / client
tags:
  - NORM-02
  - self-echo
  - seed-guard
  - gesture-bypass
  - no-storm
author: engineer
responsible: architect
artifact_kind: summary
status: locked
completed: 2026-07-09
parent_artifacts:
  - .planning/phases/29-bidirectional-hardening/29-CONTEXT.md
  - .planning/phases/29-bidirectional-hardening/29-02-PLAN.md
---

# Phase 29 — SUMMARY (29-02: correctly-scoped self-echo guard)

**Verdict: DONE.** The bidirectional clipboard is echo-safe. **Structural finding (asserted, not assumed):
an echo storm is impossible in the gesture-driven architecture** — client→server paste is gesture-only,
server→client copy is event-only, the two clipboards are distinct, and there is no clipboard-change watcher.
The ONE real self-echo — the PASTE-02 server seed re-emitted by COPY-01's `writeText` wrapper — stays
suppressed at its true source by the synchronous `window.__ggClipSeedGuard` (the wrapper's guard check runs
inside the `writeText` call before `finally` clears it), now pinned by a dedicated regression. There is
**deliberately NO server-side value-equality dedup** (would false-positive on a genuine re-copy). A
client-side one-shot self-write guard (`lastSelfWrite`, short-window, consumed-once) with an explicit
**gesture bypass** is added as defense-in-depth. No-storm regression green.

## What was built (NORM-02)

### Server (kept + documented, NOT a value filter)
- The JS `__ggClipSeedGuard` (P28 seam) is the correct one-shot seed suppression — kept, and now asserted
  end-to-end (`TestClipboardPasteSeedNoEchoE2E`).
- `pushClipboardContent` documents the explicit decision: NO server value-equality dedup (PITFALLS §5
  anti-pattern; would suppress a genuine re-copy of the same text within the window).

### Client (`web/client.js`)
- **`shouldSuppressSelfEcho(text, isGesture)`** — returns false on gesture (bypass); else one-shot
  consumed-once match of `lastSelfWrite` within a 2s window; never persistent.
- **`lastSelfWrite`** — armed in `writeLocalClipboard`'s success callback (the remote→local write).
- **`driveLocalPaste`** calls the guard with `isGesture=true` (a paste is always the Ctrl+V gesture) →
  bypassed in production; the guard is a latent safety net against a future non-gesture read path.

## Proven

- `TestClipboardCopyNoStormAndNormalizationE2E` PASS: one copy ⇒ ONE push, no second/echo within a 2s
  settle window (no storm, no idle-CPU climb).
- `TestClipboardPasteSeedNoEchoE2E` PASS: a `clipboard_paste` (seed writeText + Ctrl+V) emits NO
  `clipboard_content` — the seed never echoes (the `__ggClipSeedGuard` holds end-to-end).
- The P27 paste E2E already proves a deliberate paste of a value pastes exactly once (gesture works);
  combined with the no-storm test, "copy 'foo' then re-paste 'foo' still pastes" holds.
- Touched packages `-race -p 1` green; both build legs green; client.js syntax valid (`node --check`).

## Notes

- The guard is defense-in-depth that is correct but does not fire in production (all pastes are gestures →
  bypass). This is the honest, non-harmful reading of NORM-02: the architecture already prevents the loop;
  the guard + regression pin it so a future change cannot silently introduce one.
- A server-side value-equality filter was explicitly considered and rejected (would false-positive on a
  genuine re-copy) — documented at `pushClipboardContent`.
