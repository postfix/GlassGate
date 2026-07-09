---
author: architect
responsible: architect
emitted_at: 2026-07-10T00:20:00.000Z
phase: 31
artifact_kind: plan
milestone: v6.0
status: active
parent_artifacts:
  - .planning/phases/31-dom-transport-feasibility-gate/31-CONTEXT.md
  - .planning/research/v6.0/ARCHITECTURE.md
  - .planning/REQUIREMENTS.md
---

# Phase 31 — PLAN (DOM-Transport Feasibility Spike & Gate)

Executable plan for the keystone gate. **Throwaway quality — built to MEASURE, not to ship.** Everything
lands on a dedicated branch `anvil/phase-31-dom-transport-feasibility-gate`; `main` never carries spike
edits. Grounded against real seams (confirmed this pass): `caps struct` (websocket.go:33), transport
`switch` (websocket.go:130-136), `stream.Start` (websocket.go:166), `handleCaps` (client.js:280), injection
precedent (clipboard.go:171/180 — `Expose`/`EvalOnNewDocument`), config transport validation switch
(config.go Load, ~:495).

## Plan 31-01 — Branch-isolated end-to-end throwaway slice

**Goal:** `--transport dom` live-mirrors a real page's DOM to the client (sandboxed-iframe rebuild) with
input round-tripping to the server; pixel path untouched; both build legs compile.

**Steps:**
1. `git switch -c anvil/phase-31-dom-transport-feasibility-gate` (isolation; project strategy is `none`, so
   the branch IS the additive-only guard). All 31-01/02/03 code commits here.
2. **Vendor rrweb 2.1.0** — fetch the `@rrweb/record` + `@rrweb/replay` UMD/IIFE browser bundles (MIT) into
   `web/vendor/rrweb/`; add to the `//go:embed` list (`web/embed.go`). Record the exact version + source URL
   + checksum in a `web/vendor/rrweb/PROVENANCE.md`.
3. **`internal/dom` package** — `dom.Start(page *rod.Page, sess *session.Session, cfg *config.Config, log
   *slog.Logger) (stop func(), err error)`:
   - `page.Expose("__ggDomEmit", …)` + `page.EvalOnNewDocument("("+rrwebRecordBootstrap+")()")` (bootstrap
     = load rrweb-record + `rrweb.record({emit: e => window.__ggDomEmit(JSON.stringify(e))})`), mirroring
     `clipboard.go`. Batch events in-page before emit to bound `bindingCalled` IPC.
   - Forward: `FullSnapshot` → `dom_snapshot` (binary `FrameEnvelope.Payload` via `sess.SendFrameEnvelope`);
     `IncrementalSnapshot`/others → `dom_mutation` (JSON `sess.Send`).
   - Periodic full re-snapshot every N s (REL-01 self-heal); `stop` bundles `unbind()` + `removeScript()` +
     ticker stop, stored via `sess.SetStreamStop`.
   - Server-side resource-URL rewrite (img/src/srcset/CSS `url()`) → `/proxy/{sid}?u=` (minimal).
4. **Negotiation (additive):** `caps.Dom bool` (websocket.go:33) advertised true when transport=="dom" &&
   Page!=nil; `case "dom"` in the transport switch (websocket.go:130 — no pixel Sink); make `stream.Start`
   conditional (websocket.go:166 — `dom.Start` on the dom branch, `stream.Start` otherwise); `"dom"` added
   to the config transport validation switch (config.go Load) + `--transport` help.
5. **Client `web/dom-client.js`** (+ embed + a `dom` rung FIRST in `handleCaps`, client.js:280): on
   `caps.dom` && `__ggConfig.transport==="dom"` → `startDomMode()`: `rebuildIntoSandboxedIframe` over the
   (hidden) canvas; on `dom_mutation` feed the live `Replayer.addEvent`. Bind existing input handlers
   (capture-phase) to the container with a 1:1 coord map (INPUT-01); **minimal** capture-phase
   `preventDefault` on click/submit/key (INPUT-02 minimal — measurement-sufficient). Canvas dormant.
6. **Bare `/proxy/{session_id}` route** (routes.go, additive) → `handleProxyAsset`: browser-mediated fetch
   where cheap; bare-Go fallback applies `security.HostIsBlocked` + scheme allow-list + a `1<<20` size cap.

**Acceptance:** with `--transport dom`, Wikipedia (baseline) + one heavy SPA render as a live client
mirror; a click/scroll round-trips and produces mutations; `go build ./...` + `CGO_ENABLED=0 go build ./...`
both green; `--transport ws-binary` and `--transport tile` still stream (pixel smoke). No `main`-branch edits.

## Plan 31-02 — Pre-registered rubric + measurement harness

**Goal:** commit the GO/NO-GO/HYBRID thresholds BEFORE measuring (GATE-02a), and a harness that captures the
GATE-02 metric set.

**Steps:**
1. **`31-RUBRIC.md`** (committed BEFORE any corpus run) — per-content-class thresholds seeded from research
   (PITFALLS §P1/§P4/§P6): mutation records/sec + server long-task ceiling; steady-state bytes/CPU-vs-tile
   ceiling; glass-to-first-paint-vs-pixel ceiling; max drift events/min under REL-01; interaction/IME echo
   pass/fail; the P2 ordered-delivery signal (steady vs monotonic). Each class → GO / HYBRID / NO-GO bands.
2. **Harness** (`perf/domgate/` or similar, throwaway): drive the corpus via go-rod against a running server
   in `--transport dom`; capture per class — initial-snapshot bytes + glass-to-first-paint; steady-state
   bytes + server CPU (reuse `internal/metrics` where possible) vs a tile/pixel run; mutation records/sec +
   server long-task time; interaction→first-server-change latency + a typing/IME echo correctness check;
   server RSS + client heap at 1 vs N sessions (shared isolation); the P2 60 s-storm ordered-delivery
   latency/backlog for lossy+re-snapshot AND a bounded-ordered probe; rrweb-robustness on the
   anti-instrumentation + heavy-framework pages (captured / disabled / threw + re-snapshot recovery).
3. Emit machine-readable results (JSON) + p50/p95 with warm-up trim; label localhost-valid vs
   network-dependent.

**Acceptance:** `31-RUBRIC.md` committed before the run; the harness produces the full metric set on ≥1
sample page; results are JSON + human-readable.

## Plan 31-03 — Corpus run, pixel no-regression, and the typed DECISION

**Goal:** run the corpus, prove the pixel path unregressed, and emit the committed typed decision.

**Steps:**
1. Run the harness over the corpus (or the documented minimum gate subset spanning win→loss + the two
   adversarial pages). Commit raw results under `31-results/`.
2. **Pixel no-regression (GATE-01a):** a pixel smoke test (`ws-binary` + `tile` each render a real page to
   the client, or the existing pixel integration tests pass) + both build legs green — asserted + recorded.
3. **`31-DECISION.md` + a typed `decision:` record (D-31-gate):** score each content class against
   `31-RUBRIC.md` → GO / NO-GO / HYBRID-ONLY; the decision→phase table (NO-GO closes/reverts; GO/HYBRID run
   Phase 32 scoped to GO-class + Phase 33 always); and the resolved REL-02 fork {approach-fatal→NO-GO |
   REL-01-sufficient | REL-01-insufficient→REL-02}. Grounded in the committed measurements — no soft pass.
4. **`31-SUMMARY.md`** — what was built, what was measured, the decision, and (on NO-GO) the branch-drop /
   (on GO/HYBRID) the branch-merge-or-keep disposition.

**Acceptance:** committed raw results; pixel no-regression proven; `31-DECISION.md` + typed record score
per-class against the pre-registered rubric with the phase table + REL-02 resolution; `31-SUMMARY.md`
written. This is the phase's Q — the gate result the co-driver reviews.

## Notes for the engineer

- **Throwaway discipline:** favor the shortest path to a *trustworthy measurement*. Don't harden input
  suppression, the asset proxy, or delivery beyond what the metric needs — that's Phase 32.
- **Both build legs** must stay green at every commit; the DOM path is pure-Go/CDP + client JS (no cgo).
- **Never touch** `internal/stream`, `internal/tile`, `internal/webrtc`, `internal/input`, or the
  `FrameSink` bodies — the DOM tier is a distinct producer on the transport-agnostic mailbox.
- Live-site noise is expected: p50/p95 + warm-up trim; if a site is unreachable/blocks headless, record it
  and substitute the nearest corpus equivalent (note the substitution).
