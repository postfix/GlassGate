---
author: architect
responsible: architect
emitted_at: 2026-07-10T15:30:00.000Z
phase: 32
plan: 32-PLAN
artifact_kind: summary
milestone: v6.0
subsystem: dom-transport
status: complete
tags: [dom, asset-proxy, input, ime, rel-01, additive-only]
completed: 2026-07-10
parent_artifacts:
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-CONTEXT.md
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-PLAN.md
---

# Phase 32 — SUMMARY (DOM Producer, Asset Proxy & Reliable Delivery)

**The Phase-31 DOM-transport spike is productionized for the GO/HYBRID classes.** Built in three
parallel-agent slices (disjoint files) + an architect integration/verification wave that caught and fixed a
real reconstruction regression. `--transport dom` gives a faithful, reliable live mirror of the GO-class
content, with a cookie-bearing SSRF/MIME-bounded asset proxy, watertight client input suppression,
client-side IME composition capture, and content-hash REL-01 self-heal. The pixel path is byte-for-byte
unregressed; both build legs green; work stays branch-isolated on
`anvil/phase-31-dom-transport-feasibility-gate` (ADDITIVE-ONLY, NOT merged to `main`).

## What was built

### Asset proxy — ASSET-02 (`internal/server/proxy.go`, `internal/server/proxy_test.go`)
- `handleProxyAsset` now captures the session and, when `sess.Page != nil`, attaches the browser's cookies
  for the target via `sess.Page.Cookies([]string{target})` (Chromium origin-scopes the jar → no cross-site
  leak; a nil-Page test session skips safely).
- **Response MIME allow-list**: relays only passive subresource media (`image/`, `font/`, `video/`, `audio/`,
  `text/css`, `application/font-woff{,2}`, `application/octet-stream`, `application/vnd.ms-fontobject`) and
  **415-rejects active/markup content** (`text/html`, `application/javascript`, …) BEFORE copying the body —
  active content can never be relayed back into the reconstruction.
- Preserved: scheme allow-list, `security.HostIsBlocked` SSRF boundary, 1 MiB size cap, 10 s fetch timeout.
- Documented that origin-scoping to `VisitedOrigins()` is deliberately NOT applied (it tracks only
  navigation documents and would wrongly block legitimate third-party asset origins).

### Client input suppression + IME (`web/dom-client.js`, `web/client.js`)
- **INPUT-02 watertight** — `guardMirrorFocus()` (re-attached on every rrweb rebuild) now registers a
  capture-phase suppression handler on the mirror doc for `click`/`auxclick`/`dblclick`/`mousedown`/`mouseup`/
  `submit`/`keypress`/`contextmenu`/`wheel`/`dragstart`/`drag`/`drop`/`beforeinput`/`paste`/`cut`
  (`preventDefault`+`stopPropagation`), so a rebuilt `<a>`/`<form>` can never navigate/submit the client. The
  overlay canvas input path (INPUT-01) is untouched.
- **IME composition capture** — `client.js` now early-returns on `e.isComposing || e.keyCode === 229` (no
  premature `key_down`) and forwards the committed string on `compositionend` via the existing
  `insert_text` wire; `window.__ggIme` telemetry added. Closes the P31 D6 uplink caveat.

### Producer hardening — REL-01 + heavy-snapshot (`internal/dom/dom.go`, `internal/dom/bootstrap.go`, `internal/dom/dom_rel_test.go`)
- **REL-01 self-heal via content-hash dedup**: a FullSnapshot byte-identical (fnv64a) to the last one SENT is
  coalesced; any content-changing snapshot always passes. Bounds a pathological *identical* re-snapshot storm
  without ever dropping a content-bearing snapshot. (See the regression note below — the first cut used a
  time-based floor and was wrong.)
- **REL-01 drift oracle**: `DriftCheck(page)` captures the server DOM node count via CDP
  `DOMSnapshotCaptureSnapshot` — the documented mirror-vs-server-truth oracle, on-demand (off the hot path).
- **slimDOM**: `record({slimDOMOptions:{comment,headWhitespace,head*meta*}})` drops comment + head-metadata
  noise (fidelity-neutral).
- `websocket.go` dom-fork doc-comments reframed THROWAWAY → operator-opt-in production framing (no logic
  change; `dom.Start`/`RegisterStats`/`SetStreamStop` intact).

## Integration regression found & fixed (architect Wave 2)

The first producer cut bounded the re-snapshot storm with a **500 ms time floor** (drop a non-first snapshot
arriving within the floor). Wave-2 domgate verification caught that this **blanked the mirror on every class**
(`initSnap` a uniform 436 B; blank 5.3 KB screenshots; `click echo=false`; empty IME mirror). Root cause: the
kiosk flow emits an empty `about:blank` snapshot, then the **real** post-navigation snapshot ~200 ms later —
the floor dropped the real one. Replaced with **content-hash dedup** (drop only byte-identical repeats), which
fixes reconstruction (per-class snapshot sizes restored to P31 parity — static-doc 79.6 KB, heavy-app
325.5 KB; real screenshots) while still bounding the identical-storm case. Locked by
`TestSnapshotCoalesceEmptyThenContent`.

## Verification evidence (architect, serial Chromium)

| Criterion | Evidence | Result |
|---|---|---|
| ASSET-02 proxy | `proxy_test.go`: allowed-MIME passthrough, `text/html`→415, private-target→403, `u=""`→400, nil-Page no-panic | **5 tests PASS** |
| ASSET-01 end-to-end | domgate: Wikipedia infobox images render through `/proxy` (reconstructed screenshot 253 KB) | **works** |
| INPUT-02 no client nav | domgate interaction (dom): `click rt=102ms echo=true` (server owns behavior; client didn't navigate) | **holds** |
| IME return-path | domgate IME: sent `你好世界` → mirrored correct, rt 113 ms | **correct** |
| REL-01 dedup + oracle | `TestSnapshotCoalesce` (5) + `TestSnapshotCoalesceEmptyThenContent` regression guard; `DriftCheck` compiles/exposed | **PASS** |
| Mirror reconstruction | domgate: per-class snapshots real + varying (79.6 KB / 325.5 KB / …), drift 0, storm steady 60/s | **restored** |
| No pixel regression | both build legs exit 0; `TestTileBrowserPixelCorrectVsWSBinary` (real Chromium) PASS; transport-negotiation tests PASS | **PASS** |

Commands: `go build ./...` + `CGO_ENABLED=0 go build ./...` (0); `go vet ./internal/...` (clean);
`gofmt -l` clean on all changed files; `go test -race -p 1 ./internal/dom ./internal/config ./internal/input`
+ `./internal/server -run TestProxy` PASS.

## Honest caveats / deviations

- **Criterion 5 (heavy-snapshot reduction) — NOT met by a snapshot trick, and that is the honest finding.**
  slimDOM is fidelity-neutral but negligible on real pages (Wikipedia 3.608 MB → unchanged: the bytes are
  DOM-dominated, not head-noise). The measured `inlineStylesheet:false` + proxied-CSS lever cut Wikipedia only
  **3.608 MB → 3.390 MB (~6 %)** with preserved fidelity — marginal, single-run/network-noisy, and it carries
  a real cross-origin-CSS fidelity risk (a page whose CSS `/proxy` can't fetch renders unstyled, with no
  Phase-33 fallback yet to catch it). **Rejected under FIDELITY-FIRST; reverted.** Conclusion: the article
  class is *intrinsically* heavy (a large rendered DOM) — which is exactly why the gate rated it HYBRID, not
  GO. Its real mitigation is **Phase-33 coexistence/pixel-fallback**, not a Phase-32 snapshot optimization.
  slimDOM is kept as the safe, fidelity-neutral trim.
- **IME client-forwarding** is verified by code review + `node --check`; the domgate harness drives
  `insert_text` directly (not a synthetic `compositionend`), so the new `compositionend`→`insert_text` client
  path itself is not exercised by an automated composition-event E2E — a manual/qa browser UAT would close it.
- **Anti-instrument re-snapshots** are NOT reduced (88 remain) because they are *distinct* (a mutating page);
  content-dedup correctly keeps distinct snapshots, and the cap-1 latest-wins frames mailbox bounds delivery.
  A hard rate-limit that dropped distinct snapshots is unsafe (it caused the blank-mirror bug) and was rejected.
- **Pre-existing gofmt drift** in `internal/config/config.go` + `perf/domgate/*` (Go-1.26 gofmt vs last format;
  files UNMODIFIED by this phase) is left untouched to avoid unrelated churn — a tracked hygiene item.

## Scope boundary (NOT this phase)

Phase 33 owns: the pixel-fallback content-type detector (HYBRID-01), auto-coexistence/`caps` negotiation
(HYBRID-02), and full v1–v5 invariant re-verification with the DOM tier present (INV-09). The reconstruction
attack surface (CSS exfil, auto-fetch beacons, mXSS, `/proxy` abuse) stays enumerated-and-deferred (INV-10)
for the milestone security review / hardening milestone. DOM stays operator-opt-in (`--transport dom`).

*Phase: 32-dom-producer-asset-proxy-reliable-delivery*
*Summary authored 2026-07-10 by architect (integrator of the 3 build slices + Wave-2 verification).*
