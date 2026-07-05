# Project Research Summary

**Project:** GlassGate
**Domain:** Server-side browser gateway / remote browser isolation (RBI) POC — Go + Rod/CDP + WebSocket
**Researched:** 2026-07-05
**Confidence:** HIGH

## Executive Summary

GlassGate is a minimal **pixel-pushing remote browser** POC: the target site runs
in server-side Chromium (driven by Rod/CDP), and a thin HTML client only renders
streamed JPEG frames into a `<canvas>` and forwards input over one WebSocket. This
"stream pixels, never ship HTML/JS" model is the containment-strongest RBI variant;
its accepted cost is latency (~50–200 ms/interaction, matching SPEC §21). Research
across four dimensions (stack, features, architecture, pitfalls) confirms the
spec-prescribed stack is sound and version-verified, and that the SPEC §19 nine-step
build sequence is a defensible dependency order.

The stack needs **almost no framework**: Go 1.26 stdlib (`net/http` ServeMux with
1.22+ method+wildcard routing, `log/slog`, `flag`) + Rod (Chromium/CDP) +
`coder/websocket` + `yaml.v3` + `oklog/ulid/v2`. Every CDP call GlassGate needs was
confirmed present in `go-rod/rod v0.116.2`.

Three findings are load-bearing and reshape how phases are gated:
1. **SSRF cannot be enforced with a Go `net.Dialer` guard** — the *browser* makes
   the request, so the Go process never dials it. Enforcement must live in the
   **browser path** (Rod request hijack / proxy / netns), at connect time, and cover
   DNS-rebinding/TOCTOU, redirects-to-private, and in-page sub-resources — not just
   the top-level navigate URL. This is the single highest-risk item.
2. **CDP screencast has no high-level Rod wrapper and every frame MUST be acked**
   (`PageScreencastFrameAck`) or Chromium stalls; a naive frame queue OOMs — use a
   1-slot latest-wins mailbox + FPS cap.
3. **WebSocket needs a single writer.** `coder/websocket` serializes internally
   (gorilla panics), but GlassGate still routes all writes through one write-pump
   goroutine for frame-drop backpressure. Establish this in phase 1, verify with `-race`.

## Key Findings

### Recommended Stack (from STACK.md — HIGH, versions verified via module proxy 2026-07-05)

- **Go** `1.26.0` — stdlib covers routing, structured logging, CLI, CIDR checks.
- **github.com/go-rod/rod** `v0.116.2` — Chromium/CDP; `proto` exposes screencast, input, download-behavior, device-metrics; bundled `leakless` reaps orphan Chromium.
- **github.com/coder/websocket** `v1.8.15` — context-first, zero deps, serializes writers.
- **gopkg.in/yaml.v3** `v3.0.1` + stdlib `flag` — config file + CLI overrides (§17).
- **stdlib `log/slog`** — the §16 structured JSON events with no third-party logger.
- **github.com/oklog/ulid/v2** `v2.1.1` — the `s_01J…`/`dl_01J…` ULID IDs.
- **Naming:** keep spec codename `ssbp` for binary / dirs / config (`cmd/ssbp`, `/tmp/ssbp`, `configs/ssbp.yaml`); surface **GlassGate** in the module path (`github.com/postfix/GlassGate`) and user-facing strings.
- **What NOT to use:** persistent Chrome profiles; `--no-sandbox` by default; Page-domain download events (absent — use **Browser** domain `BrowserDownloadWillBegin`/`Progress`); viper/cobra/zap/web-frameworks.
- **Deploy:** headful (`headless:false`) needs an X display (Xvfb present here); recommend `--headless=new` on servers, `xvfb-run` as fallback. Pure Go → `CGO_ENABLED=0` static build.

### Expected Features (from FEATURES.md — HIGH)

- **Table stakes:** session + isolated profile; frame streaming to canvas; navigation + URL normalize + scheme allow-list; mouse input; keyboard input incl. text insertion; resize; download quarantine/block + notify; SSRF blocking; timeouts + cleanup; structured logging; config.
- **Differentiators (v1 polish / v2):** binary frame transport (Option B) over base64 (A); frame-drop backpressure; non-US/IME text fidelity; status + download-notification UI; `/debug/sessions` + kill.
- **Anti-features (deliberate deferrals, SPEC §3/§21/§22):** auth/multi-user, container/microVM isolation, DLP/malware scan, WebRTC, audio, upload passthrough, download release, persistent profiles, multi-tab, crash recovery, clustering, clipboard sync (§2-vs-§21 ambiguity → deferred to v2).

### Architecture Approach (from ARCHITECTURE.md — HIGH)

Standard Go server layout (`cmd/ssbp` + `internal/*` + `web/` + `configs/`), 12 components mapped 1:1 to SPEC §14/§18. Boundary refinement: `browser` pkg owns the Rod high-level surface (launch/nav/viewport); `stream`/`input`/`download` use raw CDP `proto` over that session. **Two** separate `EachEvent` subscriptions — Page-domain for screencast, Browser-domain for downloads — each its own goroutine bound to the session context. Concurrency: per-session goroutine set (WS reader, single WS writer, 2 CDP loops, screencast producer, timeout sweeper); RWMutex-guarded session map; `atomic`/`sync.Once`-guarded idempotent teardown; capacity-1 latest-wins frame backpressure. Six routes fit stdlib `ServeMux` — no third-party mux.

### Critical Pitfalls (top 5 of 8, from PITFALLS.md — HIGH)

1. **SSRF the Go dialer can't stop** — enforce in the browser path (hijack/proxy), cover rebinding + redirects + sub-resources. *(Phase 3, designed with Phase 2.)*
2. **Screencast flow control** — missing frame-ack stalls; naive queue OOMs. 1-slot mailbox + ack + FPS cap. *(Phase 4.)*
3. **WS single-writer** — interleaved frame/control/ping corrupts/panics; write-pump + deadlines + ping/pong; verify `-race`. *(Phase 1.)*
4. **Coordinate mapping** — CSS scale, DPR, screencast metadata, resize race; pin deviceScale=1, client pre-scale, resize barrier. *(Phases 5 & 7-resize.)*
5. **Orphaned Chromium / profile dirs** — kill process-group + delete-after-exit + startup orphan sweep; keep Leakless on. *(Phases 2 & 7.)*
   (Also: keyboard/IME/shortcut leakage → Phase 5; lifecycle races/double-close → Phase 7; headful-on-headless launch → Phase 2.)

## Implications for Roadmap

Suggested phase structure (Standard granularity, risk-first, aligned to SPEC §19 + the pitfall→phase map):

- **Phase 1 — Transport & Session Skeleton:** module bootstrap, config+slog, HTTP server + 6 routes + WS upgrade, session ID/registry stub (no browser), thin-client shell, **single-writer WS discipline** (prevents Pitfall 3). *Delivers SESS-01/03, UI-01, CFG, OBS.*
- **Phase 2 — Per-Session Browser Lifecycle:** Rod launcher, isolated profile, viewport, session Create→launch, kill+delete, **timeouts stubbed early** to prevent leaks, headless/display strategy (prevents Pitfalls 1 & 8). *Delivers SESS-02/05/07.*
- **Phase 3 — Navigation & SSRF Safety:** URL normalize + scheme allow-list, **browser-path SSRF enforcement** (the big risk), nav commands, url/title/status/error events (prevents Pitfall 6). *Delivers NAV-01..04, SEC-01.*
- **Phase 4 — Rendering Pipeline (Screencast):** start cast, mandatory ack, drop-latest backpressure, FPS cap, canvas draw (prevents Pitfall 2). *Delivers STREAM-01..03.* The frame stream becomes the test oracle for all later input.
- **Phase 5 — Input (Mouse, Keyboard, Resize):** 1:1 coordinate mapping, wheel, key events + `insert_text`, Ctrl+L intercept, device-metrics resize + resize barrier (prevents Pitfalls 4 & 5). *Delivers INPUT-01..06.*
- **Phase 6 — Downloads:** `SetDownloadBehavior` allowAndName/deny, Browser-domain events, quarantine dir, `download_captured`/`_blocked`, client panel. *Delivers DL-01..03.*
- **Phase 7 — Cleanup Reliability & Hardening:** full idle/absolute/grace timeouts, startup orphan sweep, idempotent teardown (CAS/Once), goroutine-leak audit, `-race`/`pprof` gates (prevents Pitfall 7). *Delivers SESS-04/06.*

### Phase Ordering Rationale

- WS single-writer must exist **before** frames are added (Phase 1) — cheapest to get right early, painful to retrofit.
- SSRF gate lands with the **first** navigation (Phase 3) — never allow an ungated `navigate` path to exist, especially before streaming/input widen the surface.
- Screencast **before** input (Phase 4 < 5): "did the click land?" is only observable via frames.
- Resize **after** mouse (within/after Phase 5): resize changes the coordinate space mouse depends on.
- Cleanup hardening **last** (Phase 7): the full resource set exists, so teardown can be made correct against every resource; but a *basic* timeout-kill is built in Phase 2 so processes don't leak during development.

### Research Flags

- **Phase 3 (SSRF):** needs a spike on the exact Rod enforcement mechanism (HijackRequests/Fetch vs `--proxy-server` vs netns) and how it covers sub-resources + redirects. Highest design risk.
- **Phase 4 (screencast):** verify frame metadata (`pageScaleFactor`/`offsetTop`) handling for later coordinate mapping.
- **Phase 2 (deploy):** confirm the headless-vs-Xvfb decision on the actual host.
- Phases 1, 6 use well-trodden stdlib/CDP patterns — lighter planning.

## Confidence Assessment

| Area | Confidence | Notes |
| --- | --- | --- |
| Stack | HIGH | Versions verified via module proxy; CDP `proto` symbols confirmed in rod v0.116.2 source |
| Features | HIGH | Spec-grounded; RBI corroboration; complexity/dependency estimates MEDIUM/[INFERENCE] |
| Architecture | HIGH | 1:1 to SPEC §14/§18; build order dependency-justified; cross-checked with stack findings |
| Pitfalls | HIGH | API names verified against 2026 CDP/go-rod/Go docs; each maps to a SPEC §19 step |

**Overall confidence:** HIGH

### Gaps to Address

- **SSRF enforcement mechanism** — resolve during Phase 3 planning (spike Rod hijack vs proxy). Handle: research-phase before Phase 3.
- **Headless vs headful on the deploy host** — resolve during Phase 2 (`--headless=new` default vs `xvfb-run`).
- **Coordinate mapping under DPR≠1** — validate empirically in Phase 5 with a known-position target.

## Sources

### Primary (HIGH)
- `SPEC.md` §1–§23 — authoritative POC spec.
- Go module proxy (`proxy.golang.org`) — all dependency versions, 2026-07-05.
- go-rod/rod v0.116.2 source — CDP `proto` surface (screencast/input/download/device-metrics).
- chromedevtools.github.io — CDP Page/Browser/Input domains.
- go.dev server-project layout + Go 1.22 ServeMux docs.

### Secondary (MEDIUM)
- RBI product references (Kasm, VirtualBrowser, etc.) — feature-baseline corroboration.
- Chromium `--headless=new` availability at rev 149 (confirmed installed locally).

---
*Research completed: 2026-07-05*
*Ready for roadmap: yes*
