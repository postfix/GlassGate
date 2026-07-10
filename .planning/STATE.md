---
gsd_state_version: 1.0
status: active
stopped_at: "CHECKPOINT 2026-07-10 — v6.0 Phase 32 (DOM productionization) COMPLETE + verified (pass_with_debt, 32-VERIFICATION, gate_result G-32-verify). DOM tier productionized for the GO/HYBRID classes: cookie-bearing MIME/SSRF-bounded /proxy (ASSET-02), watertight INPUT-02 capture-phase suppression, client-side IME composition capture, REL-01 content-hash self-heal + CDP DOMSnapshot drift oracle, slimDOM trim. Wave-2 caught+fixed a blank-mirror regression (time-based re-snapshot floor dropped the real post-nav snapshot → content-hash dedup; locked by a regression test). Both build legs green; pixel path unregressed (real-Chromium TestTileBrowserPixelCorrectVsWSBinary PASS); DOM end-to-end confirmed via perf/domgate. Branch anvil/phase-31-dom-transport-feasibility-gate; main untouched; UNCOMMITTED (co-driver drives commits). Phase 31 gate=HYBRID-ONLY (done). NEXT: co-driver commits P32 + decides Phase 33 (pixel-fallback detector + coexistence + full INV re-verify). Assurance: architect integration-verification, NOT independent qa; qa re-run available."
last_updated: "2026-07-10T15:50:00.000Z"
last_activity: "2026-07-10 — Phase 32 built (3 parallel slices) + architect-verified pass_with_debt; regression caught+fixed; presenting commit/Phase-33 decision."
progress:
  total_phases: 3
  completed_phases: 0
  total_plans: 0
  completed_plans: 0
  percent: 0
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-09)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's code,
storage, and downloads stay entirely inside server-side Chromium — the local endpoint only sees rendered
pixels and sends input. **(v6.0 POC explores an ALTERNATIVE local surface — a reconstructed inert DOM
instead of pixels — additive + experimental; it does NOT replace the pixel path.)**
**Current focus:** **v6.0 Semantic DOM Transport (Feasibility POC)** — can a JS-heavy, interactive SPA be
transparently reconstructed on the thin client by serializing the server-rendered DOM + streaming
mutations (rrweb-anchored), instead of pushing pixels? Kicking off; research-first.

## Current Position

Milestone: **v6.0 Semantic DOM Transport (Feasibility POC)** — **Phase 32 (DOM productionization) COMPLETE**
(pass_with_debt). Phase 31 gate = HYBRID-ONLY (done). Phase 33 is the last remaining contingent phase.
Status: **DOM tier productionized for the GO/HYBRID classes.** Built in 3 parallel slices + architect
integration-verification: cookie-bearing MIME/SSRF-bounded `/proxy` (ASSET-02), watertight capture-phase
INPUT-02 suppression, client-side IME composition capture, REL-01 content-hash self-heal + CDP DOMSnapshot
drift oracle, slimDOM trim. Wave-2 caught + fixed a blank-mirror regression (a time-based re-snapshot floor
dropped the real post-navigation snapshot → replaced with content-hash dedup; locked by a regression test).
Both build legs green; pixel path unregressed (real-Chromium `TestTileBrowserPixelCorrectVsWSBinary` PASS);
DOM end-to-end confirmed via `perf/domgate` (reconstruction + `/proxy` + input echo + IME return-path).
Artifacts: 32-CONTEXT/PLAN/SUMMARY/VERIFICATION (`gate_result G-32-verify: pass_with_debt`). Branch
`anvil/phase-31-dom-transport-feasibility-gate`; `main` untouched; **UNCOMMITTED** (co-driver drives commits).
Assurance caveat: architect integration-verification, NOT an independent qa pass — a qa re-run is available.
Last activity: 2026-07-10 — Phase 32 built + verified (pass_with_debt); presenting the commit/Phase-33 decision.

**Live-server debugging THIS session (real `ssbp` binary vs bbc.com) — one CORRECTED, one FIXED:**
- **F-32-leak WITHDRAWN (misdiagnosis).** The reported ~661-Chromium / ~70 GB "leak" was REFUTED by a bounded
  controlled repro: `ssbp` in the default `shared` isolation runs ONE Chromium for all sessions (3 → 1 pid)
  and reaps it cleanly on SIGTERM. The mass chromium was the author's OWN tooling churn (3 domgate runs +
  integration tests + browser automation), not a GlassGate defect. Latent D32-4 (non-blocking): `main.go`
  doesn't close live sessions on exit → would orphan browsers under the non-default `process` isolation.
- **F-32-reconnect FIXED.** A client reload went blank (`status: ready`). Root: reconnect re-ran `dom.Start`
  (re-Expose raced + lost the snapshot), the kiosk re-navigated on reconnect (reloaded → captured a blank
  transitional snapshot), and the client never re-drained `pending`. Fix: the DOM producer now outlives a
  disconnect + a reconnect forces a fresh snapshot through the WARM binding (`dom.Resync`); the DOM transport
  navigates only on the first connect; the client drains `pending` on Replayer build. Verified live
  (screenshots): example.com AND bbc.com reload → re-render every time (bbc.com 447,825 B on 5 consecutive
  reloads), no browser accumulation.

## ▶ Next Up — co-driver: commit Phase 32 + decide Phase 33

Phase 32 is complete + verified (uncommitted). The only remaining v6.0 work is Phase 33 (the last contingent phase):
1. **Commit Phase 32** (co-driver drives commits) — 7 modified files + 3 new (the `32-` phase dir,
   `internal/dom/dom_rel_test.go`, `internal/server/proxy_test.go`) on the DOM branch; `main` stays untouched.
2. **Phase 33 — Hybrid Fallback, Coexistence & Invariant Re-verification** — a NEW DOM content-type detector →
   automatic pixel-fallback for the NO-GO structural walls (canvas/WebGL, `<video>`, cross-origin iframes,
   closed shadow DOM) reusing the v4.0 `videoModeController` hysteresis; DOM tier auto-`caps`-negotiated
   coexistence with `ws-binary` staying default; full v1–v5 invariant re-verify with the DOM tier present
   (single-writer `-race`, SSRF incl. `/proxy`, six-trigger leak matrix incl. the rrweb injection/`bindingCalled`
   pump, SPEC §20, both legs); the milestone security review documents the enumerated reconstruction attack
   surface (INV-10). Closes the milestone.

**Carried Phase-32 debt (non-blocking; 32-VERIFICATION):** D32-1 heavy article-snapshot is intrinsic →
mitigated by Phase-33 coexistence (measured: CSS lever only ~6%, fidelity-risky, rejected); D32-2 IME
client-forwarding needs a synthetic-composition-event browser UAT; D32-3 pre-existing gofmt drift in
unmodified files left untouched.

**Options at this pause:** (a) proceed into Phase 33 (discuss→plan→execute→verify); (b) independent qa re-run
of the P31 gate + P32 first; (c) commit P32 then pause.

**Pause points (anvil-autonomous contract):** genuine design forks, blockers/refusals, and the milestone-close gate.

**Locked v6.0 constraints (apply to the whole milestone):**
- **ADDITIVE-ONLY.** The pixel path (ws-binary / tile / WebRTC) stays the default main line — no removal, no
  regression, no default-switch until the DOM approach is proven (co-driver directive, 2026-07-09).
- **Fidelity-first, isolation-hardening deferred.** The reconstruction attack surface is enumerated, not
  closed, in this milestone.
- **Feasibility gate before full build.** The milestone may honestly conclude GO / NO-GO / HYBRID-ONLY.

## Shipped Milestones
- **v1.0 POC** — SHIPPED 2026-07-05 (phases 1–7).
- **v2.0 Streaming Performance & WebRTC** — SHIPPED 2026-07-06 (phases 8–14).
- **v3.0 Session Persistence via Isolated Contexts** — SHIPPED 2026-07-07 (phases 15–20).
- **v4.0 Adaptive Tile Streaming (KasmVNC-inspired)** — SHIPPED 2026-07-08 (phases 21–26). 1 accepted v4.1
  debt (O26-B). See `MILESTONE-AUDIT.md`.
- **v5.0 Transparent Clipboard Sync** — SHIPPED 2026-07-09 (phases 27–30), COMMITTED `2d4138f`. 1 accepted
  residual (S30-1 pastejacking → future DLP milestone). See `MILESTONE-AUDIT.md`.

## Tracked debts / carry-forward (non-blocking)
- **O26-B (v4.1 tracked debt).** Worst-case full-frame tile envelope Payload breaches the 1 MiB
  `SetReadLimit` at ≥2560×1440; shipping browser sets no read limit → no desync. Fix v4.1: chunked manifest.
  Details: `26-SECURITY-REVIEW.md`, `MILESTONE-AUDIT.md`.
- **S30-1 pastejacking residual (v5.0, accepted → future DLP milestone).** A malicious isolated page can put
  text on the local clipboard on copy. Native-equivalent, text/plain-only, CLIP-02-capped, logged. Mitigation
  home: the deferred DLP/content-policy milestone.
- **anvil-cc derivation residual (co-driver directive: don't reconcile).** The anvil-cc STATE derivation is
  scoped/skewed for this project (excludes archived v1.0; reads stale ROADMAP phase markers) — e.g. it still
  reports v5.0 `verifying` though v5.0 is CLOSED + committed. Trust the authored artifacts (STATE/PROJECT/
  MILESTONE-AUDIT) over the derived command. Resolvable by an anvil-cc derivation fix (harness).
- **Carried SPEC §22 debt:** SSRF rebinding TOCTOU · WS Origin check · WebRTC ICE local-IP disclosure ·
  PLI-flood rate limiting · live Chromium-crash watcher · off-host/KMS key mgmt · real auth/accounts ·
  sessionStorage/IndexedDB persistence · shared-mode crash blast radius.

## Test / build conventions (so a fresh phase-runner doesn't rediscover)
- `go test -race -p 1 ./...` on BOTH the cgo and `CGO_ENABLED=0` legs (serialize `-p 1` — a busy machine OOMs
  with many parallel browser tests). `-race` needs cgo; the nocgo leg runs without it.
- Toolchain: Go 1.26, go-rod v0.116.2, cgo (cc/gcc/pkg-config), libwebp 1.5.0, libvpx 1.15.0,
  pion/webrtc/v4. Chromium at `/usr/bin/chromium` (v149, `--headless=new`). `requireChromium(t, cfg)`
  skip-guards browser tests. `xclip`/`xsel`/`Xvfb` present; `wl-copy` ABSENT.
- Servers bind EPHEMERAL loopback ports, NEVER `:8080` (occupied). Client on localhost = secure context. The
  tracked `ssbp` binary is always git-dirty (benign, never commit); `log/` + `rod-cli.yaml` + `rod/` are
  unrelated untracked files — never commit them.
- Transport/streaming seams (relevant to v6.0): the v2 Phase-9 `stream.Sink` interface + the v4 `caps`
  negotiation are where a new transport tier plugs in; `internal/server/websocket.go` (single-writer pump,
  `controlMessage`/`readLoop`/`writePump`), `internal/session` (`Session.Input`/`Send`), `internal/input`
  (CDP `proto.Input*`), `web/client.js` (`send()`, `ws.onmessage` switch, keydown forwarding), and the
  screencast producer (`internal/session`) that currently hands each JPEG frame to the active Sink.
  Injected-JS mechanism precedent: `Page.addScriptToEvaluateOnNewDocument` + go-rod `page.Expose` (used by the
  v5.0 clipboard copy hook — the same mechanism rrweb-record would use). Invariants in `docs/ARCHITECTURE.md`.
- **v6.0 rule: ADDITIVE-ONLY.** A DOM tier is added alongside the pixel Sinks; the pixel path stays default +
  unchanged until the feasibility gate proves the DOM approach.

## Session Continuity
Session 2026-07-09 (this run): ran anvil-new-milestone for v6.0. First committed the v5.0 ship (`2d4138f`,
62 files, excluding benign strays ssbp/log/rod-cli.yaml/rod/). Co-driver chose a **DOM-streaming feasibility
POC** (serialize the server-rendered DOM → inert semantic HTML/CSS → stream mutations → thin-client rebuild)
as an alternative to pixel streaming, to test whether heavy interactive SPAs can be reconstructed
transparently. Confirmed framing: rrweb-anchored; **ADDITIVE-ONLY** (co-driver interjection: do not remove/
regress the proven pixel path until the new approach works); **fidelity-first, isolation-hardening deferred**.
Grounded the landscape (rrweb serialize/rebuild/mutation-stream; RBI DOM-reconstruction vs pixel-pushing).
Updated PROJECT.md. NEXT: research-first → REQUIREMENTS → ROADMAP.
