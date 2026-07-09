---
author: architect
responsible: architect
emitted_at: 2026-07-09T20:30:00.000Z
phase: 29
artifact_kind: context
phase_type: implementation
status: active
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/PITFALLS.md
  - .planning/phases/28-remote-local-copy/28-VERIFICATION.md
hard_bar: true
security_relevant: false
design_fork: false
---

# Phase 29 — CONTEXT: Bidirectional Hardening — Normalization & Echo (NORM-01, NORM-02)

## Goal

With BOTH clipboard directions live (Phase 27 paste + Phase 28 copy), make the channel robust: fuller
wire **normalization** (NORM-01) and a correctly-scoped **self-echo guard** (NORM-02). These traps are
latent until both directions run; this phase is the bidirectional hardening that PITFALLS §4/§5 say MUST
land once both directions are live. Pure-Go + a small client.js touch → both build legs.

## Depends on

- **Phase 27** (paste: `Session.ClipboardPaste`, the readLoop `clipboard_paste` cap, `SeedClipboard`).
- **Phase 28** (copy: `pushClipboardContent` chokepoint, the `copyHookFn` writeText wrapper + `__ggClipSeedGuard`).
- The single-writer WS control loop; `clipboardMaxBytes` (256 KiB, mirrored in session + server).

## The phase contract (what must be TRUE) — the bar

1. **NORM-01 (wire normalization & bounds):** clipboard text is normalized on the wire on **BOTH**
   directions:
   - **canonical LF** — `\r\n` and lone `\r` → `\n` (no CRLF doubling across the Windows-client /
     Linux-Chromium boundary);
   - **UTF-8 rune-safe end-to-end** — invalid UTF-8 repaired/dropped; **truncation on rune boundaries,
     never a byte-slice** (emoji/CJK never split into );
   - **NUL / C0 control chars** handled defensively (stripped, except `\n`/`\t`);
   - the **CLIP-02 256 KiB cap is the truncation point** on BOTH directions — over-cap
     **rune-safe-truncates with a marker** (evolving P28's drop-with-log), never wedges the socket.
   - **Regression:** multi-line Windows text (`\r\n`) + emoji/CJK round-trip **byte-exact** both ways;
     an oversize payload truncates on a rune boundary (no broken trailing rune) without wedging.

2. **NORM-02 (correctly-scoped self-echo guard):** the write→read-back self-echo COPY-01's writeText
   interception could introduce is suppressed — **correctly scoped**, never a persistent value filter:
   - a **one-shot, short-window** guard, consumed by the single expected read-back;
   - it does **NOT** persistently value-equality-filter (a server-side value-equality filter would
     false-positive on a *genuine* re-copy of the same text — explicitly rejected);
   - a **user-gesture-initiated paste BYPASSES** the guard entirely (the gesture proves intent);
   - the PASTE-02 server-seed self-echo stays suppressed at its TRUE source — the synchronous
     `window.__ggClipSeedGuard` around `SeedClipboard`'s `writeText` (P28 seam) — which is correct because
     the guard check runs synchronously inside the wrapper before the `finally` clears it.
   - **Regression:** a copy of "foo" ⇒ exactly ONE `clipboard_content` (no echo storm, no idle-CPU climb);
     a copy of "foo" followed by a deliberate user re-paste of "foo" STILL pastes.

3. **Both build legs** compile + run the clipboard path; touched-package `-race -p 1` green.

## Structural finding (NORM-02 design input — read before judging)

**An echo storm is structurally impossible in the gesture-driven architecture:**
- client→server paste is **gesture-only** (`driveLocalPaste` on the Ctrl+V keydown — never a clipboard
  watcher);
- server→client copy is **event-only** (the remote page's `copy`/`cut` + `writeText` interception);
- the two clipboards are **distinct** — the copy hook lives in the remote isolated page; the client's
  `writeLocalClipboard` writes the *local* OS clipboard the hook never observes;
- there is **no clipboard-change watcher** on either side that would re-emit a written value.

Therefore NORM-02 delivers the **correct, non-harmful** echo discipline, not a value-equality filter:
- **keep the seed suppression at its true source** (the JS `__ggClipSeedGuard` — proven correct: the
  wrapper's guard check is synchronous within the `writeText` call, completing before `finally` clears it;
  add a focused regression asserting the seed never re-pushes);
- **origin-tag discipline:** every `clipboard_content` that reaches the wire is genuine remote-origin
  content (the seed is suppressed upstream) — documented + asserted;
- **a client-side one-shot self-write guard** (`lastSelfWrite`, short-window, consumed-once) checked in
  `driveLocalPaste` with an explicit **gesture=true bypass** — correct defense-in-depth: production pastes
  are always gestures (bypass), so the guard is a latent safety net against a future non-gesture read path,
  unit-tested on its gesture=false suppression + one-shot + expiry behavior;
- **explicitly NO server-side value-equality dedup** (would false-positive on a genuine re-copy of the same
  value within the window — the PITFALL §5 anti-pattern).

## Non-goals (explicitly deferred)

- **INV-07/08** (Phase 30): full v1–v4 invariant re-verification under clipboard + the security gate.
- `text/html` / formatted clipboard (future milestone — widens pastejacking + DLP surface; SPEC §22).
- The desktop-OS-clipboard UAT leg (carried manual from P28).

## Implementation seam map (grounded)

- `internal/session/clipboard.go` — `ClipboardPaste` (paste-in normalize) + `pushClipboardContent`
  (copy-out normalize + rune-safe truncate); `clipboardMaxBytes`.
- **NEW** `internal/session/clipboard_norm.go` — `normalizeClipboardText`, `truncateClipboardText`
  (rune-safe); pure functions, both-legs (no cgo).
- **NEW** `internal/session/clipboard_norm_test.go` — CRLF/UTF-8/control/oversize round-trip tests.
- `internal/server/clipboard_test.go` / `clipboard_copy_test.go` — bidirectional normalization + no-storm
  regression (requireChromium where a real page is needed).
- `web/client.js` — `driveLocalPaste` gesture-bypass self-write guard + `lastSelfWrite` tracker.
