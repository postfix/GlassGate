---
gsd_state_version: 1.0
status: active
stopped_at: "CHECKPOINT 2026-07-09 — v6.0 Semantic DOM Transport (Feasibility POC) KICKOFF. v5.0 committed (2d4138f). Framing confirmed (co-driver): DOM-reconstruction transport POC, rrweb-anchored, ADDITIVE-ONLY (pixel path stays the default main line — do NOT remove/regress until proven), fidelity-first / isolation-hardening deferred, hard feasibility gate before full build. PROJECT.md updated. NEXT: research-first (feasibility of transparent DOM streaming for heavy SPAs) → REQUIREMENTS → ROADMAP + red-team + co-driver approval."
last_updated: "2026-07-09T22:15:00.000Z"
last_activity: "2026-07-09 - v6.0 kickoff: v5.0 committed; co-driver chose a DOM-streaming feasibility POC (additive-only, fidelity-first). PROJECT.md updated. Running research-first."
progress:
  total_phases: 0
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

Milestone: **v6.0 Semantic DOM Transport (Feasibility POC)** — kicking off (not yet roadmapped).
Status: **Defining the milestone.** Framing confirmed with the co-driver; PROJECT.md updated with the v6.0
milestone, the ADDITIVE-ONLY constraint, and the fidelity-first / isolation-deferred decision.
Last activity: 2026-07-09 — v5.0 committed (`2d4138f`); v6.0 goal chosen (DOM streaming POC); running
research-first before requirements.

## ▶ Next Up — v6.0 kickoff (research-first)

1. **Research (feasibility-focused).** Parallel researchers →
   - **Frameworks/stack:** rrweb ecosystem (rrweb-snapshot / record / replay), CDP-based DOM serialization,
     Go-side integration (inject rrweb via `Page.addScriptToEvaluateOnNewDocument` + `page.Expose`), asset
     proxying options.
   - **Fidelity/features:** what's transparent vs what BREAKS on heavy interactive SPAs (canvas/WebGL/video,
     cross-origin iframes, shadow DOM / web components, CSS + fonts, input/focus/selection state, client-side
     routing, scroll, animations).
   - **Architecture:** integration with the transport-negotiation (`caps`) + `stream.Sink` seams + input
     forwarding; where serialization runs; the input→server→mutation round-trip; asset/subresource proxying.
   - **Pitfalls:** mutation storms on animated SPAs, interaction round-trip latency vs local DOM, event/state
     desync, MutationObserver CPU/memory at scale, and the ENUMERATED-BUT-DEFERRED isolation attack surface.
   Synthesize in-band → SUMMARY with a GO/NO-GO framing.
2. **REQUIREMENTS.md** — feasibility-POC scoped (fresh REQ-IDs; a measured feasibility gate as a first-class
   deliverable). Co-driver approval.
3. **ROADMAP.md** — research-first + a hard feasibility gate before full build (Phase-11 discipline); phases
   continue from 30 (v5.0 ended at phase 30 → v6.0 starts at phase 31). Independent roadmap red-team → fold.
   Co-driver approval.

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
