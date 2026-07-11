---
author: qa
responsible: qa
emitted_at: 2026-07-11T10:30:00.000Z
phase: 42
artifact_kind: context
milestone: v7.0
phase_type: verification
hard_bar: true
security_relevant: true
gates_milestone_close: false
status: complete
parent_artifacts:
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
  - .planning/PROJECT.md
  - .planning/STATE.md
  - .planning/phases/38-stream-robustness-additive-reverify/38-VERIFICATION.md
  - .planning/phases/26-invariant-reverification-leak-audit/26-VERIFICATION.md
  - .planning/phases/39-hybrid-fallback-coexistence/39-VERIFICATION.md
  - .planning/phases/40-dos-hardening-latent-fixes/40-VERIFICATION.md
  - .planning/phases/41-reconstruction-security-review/41-VERIFICATION.md
---

# Phase 42 — CONTEXT (Full Invariant Re-verification & Leak Audit, INV-09)

This is the v7.0 **verify GATE** (red-team F4): the FULL v1–v6 safety-invariant suite re-verified with the
DOM transport tier PRESENT + reachable, plus the six-trigger × DOM-goroutine leak matrix, SPEC §20
no-regression, both build legs. INV-09 must be GREEN before the Phase-43 merge of the DOM tier into `main`
(discharges `O-v7.0-inv09-before-merge`). QA is **read-only on source** — a failing invariant, a leak, or an
unproven-reaped DOM-tier goroutine is a GAP that routes UP to the architect (no fix, no new test).

## Hoare frame

- **{P} precondition:** v7.0 Phases 39–41 landed + independently qa-verified (`G-39/40/41-verify` all passed):
  Phase 39 the hybrid pixel-fallback detector (`runHybridDetector`) + F2-safe mid-session swap +
  `contentGate` hysteresis; Phase 40 the DoS bounds (8 MiB decompression cap → fallback, non-blocking
  `dom_resnapshot` token-bucket limiter) + FIX-01 `CloseAll` + F-39 `hijack.go` nil-guard; Phase 41 the
  reconstruction-exfil mitigations (load-bearing DOM CSP + producer sanitization). Branch
  `anvil/phase-31-dom-transport-feasibility-gate`, HEAD `354f089`, everything UNCOMMITTED.
- **{S} statement:** re-verify every v1–v6 invariant against CODE + tests + empirical runs with the DOM tier
  present, exercise the six teardown triggers with a DOM session, confirm SPEC §20 holds under every
  transport, and prove BOTH legs green — WITHOUT editing any source or test.
- **{Q} postcondition:** all v1–v6 invariants hold with the DOM tier present + reachable; every DOM-tier
  goroutine (rrweb injection, `bindingCalled` pump, resnapshot ticker, the Phase-39 hybrid detector, the
  Phase-40 limiter) is reaped on all six teardown triggers → goroutine/Chromium-process/DB-handle counts
  return to baseline; the pixel path is byte-identical (INV-11); SPEC §20 unregressed; both legs green.
  ⇒ **INV-09 GREEN**, `O-v7.0-inv09-before-merge` dischargeable, the Phase-43 merge unblocked.

## Invariant checklist (the property set INV-09 re-verifies, with the DOM tier PRESENT)

| # | Invariant | Origin | Mapped coverage (re-verified this phase) |
|---|---|---|---|
| 1 | **Single-writer WS** (one writePump; no second writer; `SetReadLimit(1<<20)`) | v1/v2 | `internal/server` full suite under `-race` (binary/transport/websocket); a 2nd writer surfaces as a data race |
| 2 | **SSRF guard** (scheme allow-list + private-IP block; `/proxy` + per-hop redirect re-check) | v1 SEC-01 / v6.1 ASSET-03 | `internal/security`; `internal/server` proxy + proxy_redirect; `session` `TestInvariantReverifySSRFFUnderSaveRestore` (both modes, save/restore) |
| 3 | **Download quarantine** (never auto-forward; per-context; no cross-session route) | v1 DL / v3 ISO | `browser` `TestDownloadRouterRoutesByFrameNoCrossSessionLeak`; `session` `TestInvariantReverifyDownloadDirIsolation` (both modes) |
| 4 | **Session isolation + cross-session leak** (no shared cookies/storage/clipboard/downloads) | v3 ISO / v5 INV-07 | `browser` clipboard_isolation + downloads_shared; `persistence` adversarial (forged-token scoping); download-dir isolation |
| 5 | **UI-01** (no remote HTML in the client TOP DOM; sandboxed mirror; textContent-only affordance) | v1 | spec20 gate; DOM mirror is a sandboxed iframe; fallback notice `el.textContent` (39/41 E2E) |
| 6 | **UI-02** (no client-side target JS executes; no-`allow-scripts` sandbox) | v6.0 | `server` `TestDOMReconstructionSanitizationE2E` (`window.__evil` unset in BOTH realms) |
| 7 | **Persistence** (AES-256-GCM encrypted store, restore-token scoping, fail-closed, DB-handle release) | v3 | `persistence` sqlite/adversarial/db_handle; `session` persistence-ON invariant reverify |
| 8 | **Clipboard** (process-isolation-only gating; inert under shared) | v5 / v6.1 | `browser` clipboard_isolation (CLIP-04); `server` clipboard_dom copy/paste E2E |
| 9 | **INV-11 ADDITIVE-ONLY** (pixel byte-identity; no pixel-transport prod file changed) | v6.0/v6.1 | `TestTileBrowserPixelCorrectVsWSBinary` both legs + git blast-radius |
| L | **Six-trigger leak matrix** (idle/absolute/grace/disconnect/explicit/crash → baseline) incl. EVERY DOM-tier goroutine | v2→v7 | `session` AllTriggersRelease{WebRTC,CopyHook}; `server` VideoModeDetectorGoroutineReaped + DOM swap E2E; ChromiumReclamation; db_handle |
| S | **SPEC §20** MVP acceptance — no regression under any transport (pixel default + DOM opt-in + hybrid fallback) | v1 | `session` Spec20Regression{MVP,TileTransport,ProcessMode} (persistence off+on) |

## The DOM-tier goroutines the leak matrix must account for (STATE.md + code)

1. **rrweb injection** — `page.EvalOnNewDocument(bootstrap)` (CDP script, `dom.go:256`); reaped by `removeScript()` in the producer stop.
2. **`bindingCalled` pump** — go-rod `page.Expose("__ggDomEmit", …)` (`dom.go:244`); reaped by `unbind()` in the producer stop (backstopped by browser kill).
3. **resnapshot ticker** — in-page rrweb `checkoutEveryNms` (JS-side, `dom.go:255`); reaped by in-page `window.__ggDomRecStop()` + `removeScript()`.
4. **Phase-39 hybrid detector** — `go s.runHybridDetector(ctx, …)` (`hybrid_fallback.go:204`); ctx = child of `sess.Context()`; reaped by `s.cancel()`. Its nested `page.Context(detectCtx).EachEvent(…)` reaped by `defer cancel()`.
5. **Phase-40 resnapshot limiter** — a lock-free token-bucket LOCAL in `readLoop` (`websocket.go:501-509`), NOT a goroutine; dies when readLoop returns on ctx cancel.

Producer stop (1/2/3) is registered via `sess.SetStreamStop(stop)` (`websocket.go:242`) and invoked by
`Manager.Close → s.stopStream()`; the detector (4) is reaped by `Manager.Close → s.cancel()`. All six
teardown triggers converge on `Manager.Close` — the same convergence every prior milestone's leak matrix
(v2/v3/v4/v5) closed on.

## The bar (hard)

- BOTH legs: `go test -race -p 1 -count=1 ./...` (cgo) + `CGO_ENABLED=0 go test -p 1 -count=1 ./...` (nocgo). `-p 1` NEVER dropped. Browser SERIAL; `pkill -9 -f chromium` + `pgrep -fc chromium == 0` after each browser run.
- Every invariant → a passing, non-vacuous test tied to CODE (not to a phase summary's prose).
- The six-trigger leak matrix property holds EMPIRICALLY with a DOM session, incl. every DOM-tier goroutine.
- SPEC §20 no regression under any transport. INV-11 pixel byte-identity.
- Typed `gate_result` (`G-42-verify`, property INV-09, evaluator qa) that DISCHARGES `O-v7.0-inv09-before-merge` on pass.
- Any failing invariant / leak / unreaped DOM goroutine ⇒ `gaps_found` (BLOCKS the Phase-43 merge), routed UP.
