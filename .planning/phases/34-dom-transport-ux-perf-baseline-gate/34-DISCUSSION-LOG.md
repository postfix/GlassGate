# Phase 34: DOM-Transport UX/Perf Baseline & Gate - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md - this log preserves the alternatives considered.

**Date:** 2026-07-10
**Phase:** 34-dom-transport-ux-perf-baseline-gate
**Areas discussed:** Article-class fixture, Waterfall counter source, First-paint zero-point, Reconnect + clipboard "before" shape

---

## Article-class fixture

| Option                            | Description                                                                                                                   | Selected |
| --------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- | -------- |
| Add realistic `article.html`      | New local fixture: real-shaped article DOM (prose/headings/inline styles/image+font subresources), realistic heavy range. Deterministic + loopback-valid. Live Wikipedia/bbc.com stay separate qualitative. | ✓        |
| Reuse `heavy-app.html` + live Wikipedia | No new fixture; heavy-app as heavy-DOM proxy + live Wikipedia for article class. Article-class deterministic signal then absent. |          |

**User's choice:** Add realistic `article.html`
**Notes:** The HYBRID article class is LOAD-01's main compression target (Wikipedia ~3.6 MB snapshot). A synthetic-huge fixture was rejected as gameable — the compression win must generalize from a realistic article shape.

---

## Waterfall counter source

| Option                     | Description                                                                                                                                              | Selected |
| -------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- |
| Server-side `/proxy` metrics | Counters on `handleProxyAsset` (invocations, redundant-URL, dial-vs-reuse via httptrace, bytes, TLS dial-count). Exact + deterministic + exact code Phase 35 changes. Client resource-timing as cross-check. | ✓        |
| Client-side only           | PerformanceResourceTiming / CDP Network from the mirror; proxy.go untouched. Cannot see server-side connection reuse directly.                             |          |

**User's choice:** Server-side `/proxy` metrics
**Notes:** Instrumentation only (no egress-behavior change → ADDITIVE-ONLY-clean; ASSET-02 bounds intact). Counters live in a per-sid registry mirroring `dom.StatsFor`, NOT `session.Metrics()` (frame pump). TLS-handshake count is a loopback dial-count proxy, labeled as such.

---

## First-paint zero-point

| Option                          | Description                                                                                                                       | Selected |
| ------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- | -------- |
| Record both, headline = WS-connect | (a) WS-connect → first non-blank snapshot [headline LOAD-03] + (b) session-create/kiosk-nav → first paint [server-render-inclusive]. | ✓        |
| WS-connect only                 | Just WS-connect → first non-blank; simpler but re-baseline needed if Phase 36 wants the server-render component.                    |          |

**User's choice:** Record both, headline = WS-connect
**Notes:** LOAD-03 (Phase 36) is scored against this baseline; an instant cannot be added later without re-baselining, so record both now. Reported as a localhost-valid latency signal, p50/p95.

---

## Reconnect + clipboard "before" shape

| Option                     | Description                                                                                                                     | Selected |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------- | -------- |
| Outcome + failed assertion | Reconnect = pass/fail (no-blank/no-flicker, F-32 conditions) + re-snapshot count. Clipboard = recorded failed copy-out + paste-in assertion. | ✓        |
| Add reconnect timing too   | Same + a reconnect re-render timing metric. Phase-38 concern; noisy on loopback; risks implying a variance-bound signal.          |          |

**User's choice:** Outcome + failed assertion
**Notes:** Phase 38 owns reconnect hardening; loopback reconnect timing is noisy. The clipboard-absent "before" is a real failed-assertion, not a prose note (honest Phase-37 baseline).

---

## the agent's Discretion

- Report JSON field names/shape and how the new signals thread through `report.go` / `main.go`'s corpus list (consistent with existing `ClassResult`).
- Article fixture subresource sizing/sourcing (must be realistic, deterministic, loopback-served).
- Exact `httptrace` wiring + the per-sid proxy-stats registry lifecycle (mirror `dom.StatsFor`).

## Deferred Ideas

- All optimization (Phases 35/36/38); reconnect re-render timing metric (Phase 38); the ASSET-05 SW fork + CLIP-05 spike (discuss-phase 35/37). No scope creep surfaced.
