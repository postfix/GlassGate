# Project Research Summary — GlassGate v5.0

**Project:** GlassGate (server-side browser gateway / remote browser isolation, Go 1.26)
**Domain:** Bidirectional plain-text clipboard sync for an RBI gateway
**Milestone:** v5.0 — Transparent Clipboard Sync
**Researched:** 2026-07-09
**Confidence:** HIGH — the clipboard mechanism is not only source-verified (go-rod v0.116.2 module cache + CDP `tot` docs + MDN) but **empirically confirmed by a live pure-CDP probe against this host's headless Chromium 149.0.7827.196**.

> Detailed docs in this dir: `STACK.md` (mechanism), `FEATURES.md` (prior art / scope), `ARCHITECTURE.md` (integration seams), `PITFALLS.md` (traps + phase mapping). Prior milestones archived under `v1.0/`, `v2.0/`.

## Executive Summary

v5.0 adds **transparent, bidirectional, plain-text clipboard sync** so copy/paste through GlassGate is indistinguishable from a native web page. GlassGate is positioned as an **access gateway**: clipboard is expected user-intent data flow, gated only by the *web platform's own* rules (user gesture + secure context), never by invented friction. DLP/policy, rich-HTML, and image clipboard are explicit future work.

The single de-risking result: the mechanism is a **pure-CDP / pure-Go** bridge that needs no OS clipboard binary (xclip/xsel/wl-copy) and ships identically in both build legs — and it was **proven live**, not assumed. Client→server paste = grant clipboard permission once (`Browser.setPermission`, scoped per session context), seed the page clipboard (`Runtime.evaluate` → `navigator.clipboard.writeText`), then dispatch a **real Ctrl+V** (`Input.dispatchKeyEvent`) so the target site's own `paste` handler fires with `isTrusted:true`. Server→client copy = an injected per-session capture-phase `copy`/`cut` hook (`Page.addScriptToEvaluateOnNewDocument` + go-rod `page.Expose`) that forwards the selection over the existing WS, which the client writes with `navigator.clipboard.writeText`. It rides GlassGate's existing seams (the `controlMessage` read loop, the single-writer `session.Send` pump, `internal/input`) as a purely additive control-message pair — no protocol bump, no new subsystem.

Because the mechanism risk is already retired, **there is no measurement-spike phase** (unlike v4.0). The remaining risk is entirely in *correctness discipline*: firing the site's REAL paste handler (not `Input.insertText`, which fires `input` not `paste`), text normalization, an echo/loop guard once both directions are live, and re-verifying the isolation invariants under the new channel. The one deliberate residual is **pastejacking** (a malicious page can stuff the local clipboard on copy) — consciously accepted because it is **native-equivalent** (any real tab can do the same), constrained to `text/plain` + size-capped + logged (a seam for the future DLP milestone), not a gap.

## Key Findings

### Recommended Stack (see STACK.md — HIGH, empirically verified)

No new dependencies — everything is go-rod v0.116.2 (already required) + CDP + Chromium 149, pure-CDP/pure-Go, both build legs.

**Core mechanism:**
- `Browser.setPermission` (clipboard-read/clipboard-write, per session `BrowserContextID`): grant once; persists, no per-op gesture needed server-side.
- `Runtime.evaluate` → `navigator.clipboard.writeText`: seed the page clipboard for paste.
- `Input.dispatchKeyEvent` (real Ctrl+V, reuse `internal/input`): fire the site's trusted `paste`. `Input.insertText` = fallback only (fires `input`, NOT `paste`).
- `Page.addScriptToEvaluateOnNewDocument` + go-rod `page.Expose`: per-session in-page copy/cut hook → JS→Go binding → WS push.
- **What NOT to use:** OS clipboard binaries (need a display; `wl-copy` absent on host; breaks build-leg parity), synthetic `ClipboardEvent` (`isTrusted:false`, rejected), `document.execCommand` (deprecated), `readText`-polling as primary (racy/stale for text fields).

### Expected Features (see FEATURES.md — HIGH)

**Must have (table stakes — missing any = "feels broken"):**
- Local→remote paste: Ctrl+V lands in the isolated page via its **real** paste handler.
- Remote→local copy: Ctrl+C in the page reaches the **local OS clipboard** (one-way is the #1 prior-art complaint).
- Zero extra clicks / gesture-driven only — no widget, no dialog (the transparent bar).
- Plain-text UTF-8 fidelity incl. unicode/emoji/CJK; CRLF↔LF normalized.
- Both directions **independently reliable** (and independently verified).

**Should have (differentiators):** pure-CDP/no-OS-binary (both build legs); fires the site's real handlers (rich SPAs work); zero-UI seamless by default on the localhost secure context; single-WS transport reuse.

**Defer (future):** manual widget fallback (non-Chromium), rich-HTML clipboard, image clipboard, DLP/content policy + audit.

### Architecture Approach (see ARCHITECTURE.md — HIGH)

Not a new subsystem — a new **control-message pair** threaded through the input seams, mirroring `Session.Input`.

**Major components (all additive):**
1. `web/client.js` — capture paste/copy gestures; `clipboard_paste` out; `clipboard_content` in → `writeText`.
2. `internal/server` `readLoop` — dispatch `clipboard_paste`; push via `session.Send` (single writer).
3. `internal/session` — `Session.ClipboardPaste` + per-session copy-hook wiring (mirror of `Session.Input`).
4. `internal/input`/`internal/browser` — the CDP inject/observe helpers (mechanism above), beside existing `proto.Input*`.

### Critical Pitfalls (see PITFALLS.md — HIGH; each phase-mapped)

1. **`Input.insertText` ≠ paste** — it fires `input`, not `paste`; rich/intercepting sites break. → Seed + real Ctrl+V.
2. **Clipboard API gating** — gesture/focus/permission/secure-context; silent `NotAllowedError`. → Drive from real gestures; write-retry on focus; assert secure context + degrade loudly; never poll.
3. **Echo storm / feedback loop** — bidirectional sync bounces its own writes. → Per-session last-synced-value dedup + origin tag; copy-once = exactly one round-trip.
4. **Normalization/bounds** — CRLF doubling, UTF-8 byte-slicing, empty overwrites, oversize wedges the socket. → LF on wire, rune-safe truncation, empty=no-op, hard ≤1 MiB cap BOTH ways (client caps before send; server caps its push — browser has no read limit, O26-B).
5. **Isolation regression** — clipboard touches script injection, CDP perms, the WS write path, per-session state. → Re-verify single-writer(INV-1)/SSRF/download-quarantine/session-isolation/UI-01/persistence; per-session-scoped hook; cross-session leak test.
6. **Pastejacking residual** — accepted consciously (native-equivalent, text/plain, capped, logged; DLP future); NOT a confirmation dialog.

## Implications for Roadmap

Research supports a **risk-retired, 4-phase vertical-slice** roadmap (no measurement spike — the probe already validated the mechanism). Phases start at **27** (continuing from v4.0's phase 26).

### Phase 27: Clipboard channel + local→remote paste
**Rationale:** The mechanism's highest-fidelity requirement (real trusted paste) is front-loaded; a pure "wire only" phase isn't demoable, so foundation + the first consumer ship together as one vertical slice.
**Delivers:** additive `clipboard_paste`/`clipboard_content` control-message pair on the forward-compatible envelope + size bound + config toggle (default on); client paste-gesture capture; server permission-grant + seed + **real Ctrl+V** injection.
**Addresses:** table-stakes local→remote paste. **Avoids:** Pitfalls 1, 2.

### Phase 28: Remote→local copy
**Rationale:** The second independent direction; needs the channel from P27.
**Delivers:** per-session injected `copy`/`cut` in-page hook → `session.Send` push → client `writeText`.
**Addresses:** table-stakes remote→local copy. **Avoids:** Pitfall 2 (write-on-focus), and scopes the copy hook per-session (Pitfall 5).

### Phase 29: Bidirectional hardening — normalization + echo/loop suppression
**Rationale:** These traps only exist once BOTH directions are live (P27+P28).
**Delivers:** LF/UTF-8/empty/size normalization; last-synced-value dedup + origin tag.
**Addresses:** unicode/CRLF fidelity, bounds. **Avoids:** Pitfalls 3, 4.

### Phase 30: Isolation regression + security-review gate (final)
**Rationale:** Mirrors the v3.0/v4.0 close pattern — a dedicated invariant/leak/security phase.
**Delivers:** re-verify INV-1(single-writer,`-race`)/SSRF/download-quarantine/session-isolation/UI-01/persistence under clipboard; cross-session leak test (shared-mode incognito); both build legs; record the pastejacking accepted residual + `text/plain`-only enforcement + logging seam.
**Addresses:** the milestone invariants. **Avoids:** Pitfalls 5, 6.

### Phase Ordering Rationale
- **No spike:** the empirical CDP probe retired the mechanism risk; v4.0 needed a measure-gate, v5.0 does not.
- **Vertical slices, risk-first:** the trusted-paste fidelity risk is in P27; each of P27/P28 is independently demoable; P29 exists precisely because its bugs are latent until both directions run.
- **Close-gate last:** isolation + security verification is a discrete final phase, consistent with prior milestones.

### Research Flags
- **Phase 27:** standard — mechanism already proven; discuss-phase decides permission scoping (per-context vs default) and the config knob shape.
- **Phase 28:** light — confirm the copy-hook selection extraction for `<input>`/`<textarea>` (read `activeElement.value[selectionStart..end]`, not just `getSelection()`), per the probe's text-field note.
- **Phases 29–30:** standard patterns, no external research needed.

## Confidence Assessment

| Area | Confidence | Notes |
| --- | --- | --- |
| Stack (mechanism) | HIGH | Source-verified + empirically proven live against headless Chromium 149. |
| Features | HIGH | Convergent RBI/VDI prior art (Guacamole/noVNC/Kasm/CRD/Cameyo), cited. |
| Architecture | HIGH | Integration seams verified against HEAD source. |
| Pitfalls | HIGH | Browser-API + pastejacking source-cited; phase-mapped. |

**Overall confidence:** HIGH.

### Gaps to Address
- **Text-field copy extraction:** the probe showed `getSelection()` is empty for `<input>`/`<textarea>`; the hook must read `activeElement.value[selectionStart..selectionEnd]`. With a real mouse-driven selection in the gateway this is genuine — validate in Phase 28.
- **Permission scoping in shared-mode:** grant per session `BrowserContextID` (mirror `downloadBehaviorCtx`); verify no cross-context leak in Phase 30.
- **Size-cap value:** pin the exact clipboard payload cap (≤1 MiB budget) at plan-time in Phase 27/29.

## Sources

### Primary (HIGH)
- go-rod v0.116.2 module cache (proto surface: `Input`/`Browser`/`Runtime`/`Page`/`Emulation`, `page.Expose`).
- Chrome DevTools Protocol `tot` (Browser.setPermission, Input.dispatchKeyEvent/insertText, Runtime.evaluate, Emulation.setFocusEmulationEnabled).
- MDN Clipboard API (writeText/readText secure-context + permission model).
- Live empirical CDP probe on this host (headless Chromium 149.0.7827.196, 2026-07-09).
- GlassGate HEAD source + `.planning/codebase/MAP.md`.

### Secondary (MEDIUM)
- Guacamole / noVNC / Kasm / Chrome Remote Desktop / Cameyo clipboard docs + issue threads.
- MITRE ATT&CK T1204.004 + pastejacking advisories.

---
*Research completed: 2026-07-09*
*Ready for roadmap: yes*
