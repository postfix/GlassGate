---
author: architect
responsible: architect
artifact_kind: resume_handoff
status: active
emitted_at: 2026-07-10T16:30:00.000Z
parent_artifacts:
  - .planning/STATE.md
  - .planning/ROADMAP.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-DECISION.md
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-VERIFICATION.md
---

# RESUME — GlassGate v6.0 (context handoff)

Read this first after a context clear. Authoritative state: `.planning/STATE.md`. Ground in git + actual
repo state, not memory.

## Where we are

**Milestone v6.0 Semantic DOM Transport (Feasibility POC).** v1.0–v5.0 SHIPPED/closed.
- **Phase 31 — DOM-Transport Feasibility Gate: COMPLETE + COMMITTED.** Verdict `HYBRID-ONLY` (`D-31-gate`):
  DOM transport is a measured WIN for GO-class content (static docs, dashboards, low-motion forms), works-
  but-heavy for HYBRID (articles, infinite-scroll), and hits structural walls on canvas/WebGL/video/heavy
  churn (NO-GO → pixel fallback). REL-02 resolved REL-01-sufficient.
- **Phase 32 — DOM Producer, Asset Proxy & Reliable Delivery: COMPLETE + architect-verified `pass_with_debt`
  (`G-32-verify`), then HARDENED live against the real `ssbp` binary this session. UNCOMMITTED** (co-driver
  drives commits) on branch `anvil/phase-31-dom-transport-feasibility-gate`; `main` untouched (ADDITIVE-ONLY).

### Phase 32 — what was built + what was fixed live this session
Built (3 parallel slices): cookie-bearing MIME/SSRF-bounded `/proxy` (ASSET-02); watertight capture-phase
INPUT-02 suppression; client-side IME `compositionend`→`insert_text`; REL-01 content-hash snapshot dedup +
CDP `DOMSnapshot` drift oracle; slimDOM. Then **running the real `ssbp --transport dom` binary vs bbc.com
surfaced + fixed three bugs** (all verified live, screenshots in the phase history):
- **F-32-reconnect (reload → blank, `status: ready`) — FIXED.** Causes: reconnect re-ran `dom.Start`
  (re-`Expose` raced the immediate snapshot and lost it); kiosk re-navigated on reconnect (reloaded → resync
  caught the blank transitional state); client never re-drained `pending`. **Fix:** DOM producer now outlives
  a disconnect + a reconnect forces a fresh `FullSnapshot` through the WARM binding (`dom.Resync`, dedup
  reset); DOM transport navigates ONLY on the first connect; client drains `pending` on Replayer build.
- **F-32-iframe-flood (render → blank flicker on heavy sites) — FIXED.** `EvalOnNewDocument` injected the
  recorder into every sub-frame; BBC's cross-origin ad iframes each flooded the shared binding (1206
  snapshots/27s). **Fix:** record the TOP frame only (`if (window.self !== window.top) return;`) — rrweb
  serializes same-origin iframe content inline anyway. Result: snapshots 1206→1, body stable, no flicker.
- **F-32-leak — WITHDRAWN (my misdiagnosis).** A bounded controlled repro REFUTED it: `ssbp` in the default
  `shared` isolation runs ONE Chromium for all sessions and reaps it on SIGTERM. The ~661 procs / ~70 GB I saw
  were my OWN tooling churn (3 domgate runs + integration tests + browser automation), not a GlassGate defect.

**Live-verified (real binary):** bbc.com renders (451 KB, snaps=1) and **reload holds + stays stable**;
example.com reconnect solid across 5 reloads; no browser accumulation (shared mode = 1 process). Fidelity is
inert-DOM quality (target JS never runs client-side → JS-driven layout differs — expected HYBRID result).

## THE TASK ON RESUME (co-driver-gated)

Phase 32 is done + verified. **First step is a co-driver decision** — do NOT run unprompted:
1. **Commit Phase 32** (co-driver drives). Changed (uncommitted) code: `internal/dom/{dom,bootstrap}.go`,
   `internal/server/{proxy,websocket}.go`, `web/{client,dom-client}.js` + new `internal/dom/dom_rel_test.go`,
   `internal/server/proxy_test.go`. (`session.go` net-unchanged; `.planning/*` docs updated.)
2. **Phase 33 — Hybrid Fallback, Coexistence & Invariant Re-verification** (closes v6.0): NEW DOM content-type
   detector → automatic pixel-fallback for canvas/WebGL/`<video>`/cross-origin/heavy-churn (reuse the v4.0
   `videoModeController` hysteresis, NOT its motion signal — MAJOR-5); DOM tier auto-`caps`-negotiated
   coexistence with `ws-binary` default (HYBRID-01/02); full v1–v5 invariant re-verify with the DOM tier
   present (single-writer `-race`, SSRF incl. `/proxy`, six-trigger leak matrix incl. rrweb injection/
   `bindingCalled` pump, SPEC §20, both legs — INV-09); milestone security review documents the enumerated
   reconstruction attack surface (INV-10). Optional: an independent qa pass on Phase 31+32 first.

## Debt / residuals (tracked, non-blocking — see 32-VERIFICATION.md)
- **D32-1 (→ Phase 33):** HYBRID article-class initial snapshot is intrinsically heavy (DOM-dominated); the
  `inlineStylesheet:false` CSS lever gave only ~6% at a cross-origin fidelity risk → rejected. Real mitigation
  is Phase-33 coexistence, not a snapshot trick.
- **D32-2 (qa/UAT):** client `compositionend`→`insert_text` verified by code + `node --check`; a synthetic
  composition-event browser UAT would close the automated gap.
- **D32-3 (hygiene, pre-existing):** `internal/config/config.go` + `perf/domgate/*` show Go-1.26 gofmt drift,
  UNMODIFIED by this phase; left untouched to avoid unrelated churn.
- **D32-4 (robustness):** `cmd/ssbp/main.go` closes only the sweeper on exit (`mgr.Shutdown()`), not live
  sessions → would orphan per-session browsers under the non-default `--isolation process` (benign under the
  default `shared`). Fix: close live sessions around `Shutdown` in `main.go`.
- **D32-5 (design option — co-driver suggestion):** use a **Service Worker** to intercept the reconstruction
  iframe's subresource fetches → `/proxy`, replacing the server-side URL rewrite (`rewriteAssetURLs`). Wins:
  no hot-path URL walk, uniform coverage of dynamic assets/CSS `@import`/fonts, SW cache reuse. Caveats: strict
  SW scope (must not touch `/ws`/`/static`/`/browser`), UI-02 must hold (asset bytes only), new security
  surface. Leading candidate to fold into the Phase-33 asset-hardening pass; does NOT solve JS-churn fidelity.

## Test / build conventions (so you don't rediscover)
- `go test -race -p 1 ./...` on BOTH the cgo and `CGO_ENABLED=0` legs (serialize `-p 1` — parallel browser
  tests OOM the host). `-race` needs cgo; the nocgo leg runs without it. Both build legs must compile.
- **NEVER run parallel browser tests / multiple `domgate` runs / many `--transport dom` sessions at once** —
  each spawns Chromium; the host thrashes (this session's own churn hit ~114 GB). Run browser work serially,
  kill servers + `pkill -9 -f chromium` after, verify `pgrep -fc chromium` == 0.
- Isolation default is **`shared`** (one Chromium, incognito context per session; clipboard inert here).
- Servers bind EPHEMERAL loopback ports, NEVER `:8080` (occupied). Chromium at `/usr/bin/chromium` (v149);
  `requireChromium(t, cfg)` skip-guards browser tests. Run the real binary: `go build -o /tmp/ggserver
  ./cmd/ssbp && /tmp/ggserver --config /tmp/none.yaml --listen 127.0.0.1:<eph> --transport dom --headless
  --start-url https://www.bbc.com` (`/` mints a session + kiosk-loads; reload `/browser/{id}` reconnects).
- Tracked `ssbp` + `domgate`/`log/`/`rod-cli.yaml`/`rod/` are benign strays — never commit them.

## v6.0 locked constraints
- **ADDITIVE-ONLY** — pixel path (`ws-binary` default / tile / WebRTC) stays default + unchanged; DOM tier is
  operator-opt-in (`--transport dom`); NOT merged to `main` until the hardening phases complete.
- **FIDELITY-FIRST, isolation-hardening deferred** — the sandboxed no-`allow-scripts` rebuild is day-one
  (UI-02: target JS never runs client-side); the reconstruction attack surface is enumerated (INV-10), closed
  in the deferred hardening/DLP milestone.

## Commit trail (co-driver drives commits)
v5.0 ship `2d4138f` · v6.0 reqs+roadmap `01198cb` · Phase-31 spike/gate/decision/UAT
`72ac7cb`→`532fd8c`→`541e797`→`eb5f758`→`eb7fcee`→`9ccca47`. **Phase 32 is UNCOMMITTED** (see file list above).
