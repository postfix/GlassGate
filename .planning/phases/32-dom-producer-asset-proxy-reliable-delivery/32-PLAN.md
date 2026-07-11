---
author: architect
responsible: architect
emitted_at: 2026-07-10T14:35:00.000Z
phase: 32
plan: 32-PLAN
artifact_kind: plan
milestone: v6.0
status: active
parent_artifacts:
  - .planning/phases/32-dom-producer-asset-proxy-reliable-delivery/32-CONTEXT.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-DECISION.md
requirements: [DOM-01, DOM-02, DOM-03, DOM-04, ASSET-01, ASSET-02, INPUT-01, INPUT-02, REL-01]
---

# Phase 32 — PLAN (DOM Producer, Asset Proxy & Reliable Delivery)

Productionize the P31 DOM spike for the GO/HYBRID classes. Three independent build slices (Wave 1, parallel —
disjoint files) + an architect integration/verification wave (Wave 2, serial). **OOM rule: Wave-1 agents run
`go build` both legs + `go vet` + NON-browser unit tests ONLY; ALL `requireChromium`/`domgate` runs are
serialized in Wave 2 by the architect.** Branch `anvil/phase-31-dom-transport-feasibility-gate`; ADDITIVE-ONLY.

## Grounded anchors (verified against HEAD)

- `internal/server/proxy.go:40` `handleProxyAsset` — bare-Go fetch; `s.mgr.Get(sid)` result discarded (`_`).
- `internal/session/session.go:466` `VisitedOrigins()`; `Session.Page *rod.Page` (`:92`); go-rod `page.Cookies(urls []string) → []*proto.NetworkCookie`.
- `internal/browser/hijack.go:31` `InstallGuard` (SSRF boundary lives in the browser); `security.HostIsBlocked`.
- `web/dom-client.js:148` `guardMirrorFocus()` (re-attaches mirror-doc listeners on every rebuild via `fullsnapshot-rebuilded` + poll) — the seam for watertight INPUT-02 suppression.
- `web/client.js:1102` document `keydown` → `send({type:"key_down",…})`; `web/client.js:1014` `send(obj)`.
- Input wire: `insert_text` → `internal/input/dispatcher.go:53` `InsertText(page, ev.Text)` (field `text`); `key_down` fields `key,code,ctrl,alt,shift,meta`.
- `internal/dom/dom.go:134` `forward` (batch→snapshot/mutation); `internal/dom/bootstrap.go:56` `record({…})` config.

---

## Plan 32-01 — Asset proxy hardening (ASSET-02) — Wave 1

**Files:** `internal/server/proxy.go`, new `internal/server/proxy_test.go`. **No browser test here.**

<task>
<action>
In `handleProxyAsset`: (1) capture the session — change `if _, ok := s.mgr.Get(sid); !ok` to
`sess, ok := s.mgr.Get(sid); if !ok`. (2) After the SSRF/scheme checks pass and before `client.Do`, attach
the session's cookies for the target: `if sess.Page != nil { cookies, _ := sess.Page.Cookies([]string{target.String()}); ... }`
build a `Cookie:` header of `name=value; …` from the returned `[]*proto.NetworkCookie` (Chromium scopes
`Cookies([url])` to the target origin, so no cross-site leak). (3) Add a RESPONSE MIME allow-list after the
fetch: parse `resp.Header.Get("Content-Type")` (strip params via `mime.ParseMediaType`); ALLOW media subresource
types only — prefixes `image/`, `font/`, `video/`, `audio/`, and exact `text/css`, `application/font-woff`,
`application/font-woff2`, `application/octet-stream`, `application/vnd.ms-fontobject`; REJECT everything else
(esp. `text/html`, `application/javascript`, `text/javascript`, `application/xhtml+xml`) with HTTP 415 and a
debug log — a reconstructed page must never pull active/markup content back through the proxy. Keep the existing
scheme allow-list + `HostIsBlocked` + `proxyMaxBytes` size cap + `proxyFetchTimeout`. Update the doc-comment:
production framing, "cookie-bearing bare-Go fetch with independent SSRF+MIME enforcement; browser cookie jar via
page.Cookies". NOTE (document in-code): origin-scoping to `VisitedOrigins()` is intentionally NOT applied —
it only tracks navigation documents, so it would wrongly block legitimate CDN subresource origins; the enforced
scope is the scheme allow-list + `HostIsBlocked` SSRF boundary + MIME + size.
</action>
<read_first>internal/server/proxy.go; internal/server/routes.go:49-57; internal/security (HostIsBlocked, AllowedSchemes); internal/session/session.go:461-476</read_first>
<acceptance_criteria>
- `proxy.go` contains `sess, ok := s.mgr.Get(sid)` and `sess.Page.Cookies(`.
- `proxy.go` contains a 415 rejection path and `mime.ParseMediaType`.
- New `internal/server/proxy_test.go` with `httptest` origin(s) proves: (a) an allowed image/css MIME passes through; (b) a `text/html` response yields HTTP 415; (c) a blocked/private host (with `AllowPrivateTargets=false`) yields 403 on the bare-Go path; (d) a request with `u=""` yields 400. Use a fake/nil-Page session so the cookie step is skipped safely (assert nil-Page path does not panic).
- `go build ./... && CGO_ENABLED=0 go build ./...` exit 0; `go vet ./internal/server` clean; `go test ./internal/server -run TestProxy` passes (non-browser).
</acceptance_criteria>
</task>

---

## Plan 32-02 — Watertight input suppression (INPUT-02) + client IME capture — Wave 1

**Files:** `web/dom-client.js`, `web/client.js`. **No Go test; verified by architect browser-UAT in Wave 2.**

<task>
<action>
(A) INPUT-02 watertight suppression — in `web/dom-client.js` `guardMirrorFocus()` (the fn re-attached on every
rebuild): in addition to the existing keydown/keyup/focusin listeners on the mirror doc `idoc`, add
CAPTURE-PHASE (`true`) listeners that call `e.preventDefault()` + `e.stopPropagation()` for the full native-
interaction set: `click`, `auxclick`, `dblclick`, `mousedown`, `mouseup`, `submit`, `keypress`, `contextmenu`,
`wheel`, `dragstart`, `drag`, `drop`, `beforeinput`, `paste`, `cut`. Define the handler ONCE at closure scope
(so `addEventListener` de-dups per doc across rebuilds, matching the existing `onMirrorKey` pattern). Do NOT
suppress on the top document — only inside the mirror `idoc`. Goal: a rebuilt `<a href>`/`<form>` never
navigates/submits the CLIENT; input still round-trips to the server via the unchanged overlay (INPUT-01
untouched — do not modify the overlay canvas handlers or the `send()` path).
(B) Client IME composition capture — in `web/client.js`: (1) in the document `keydown` handler (~line 1102),
add at the TOP `if (e.isComposing || e.keyCode === 229) return;` so composing keystrokes are NOT forwarded as
`key_down` (they'd be premature/duplicate). (2) Add document-level `compositionend` listener that sends the
composed string via the existing input path: `if (e.data) send({ type: "insert_text", text: e.data });`
(compositionstart/update need no send — only the committed string). Reuse the existing `send()` fn. Add a small
telemetry counter on `window.__ggDomStats` or a new `window.__ggIme = {compositions:0,inserted:0}` for the UAT
to read (UI-01-safe, no DOM injection).
</action>
<read_first>web/dom-client.js:96-180 (start/guardMirrorFocus); web/client.js:1090-1130 (keydown forward); web/client.js:1010-1020 (send); web/client.js:300-312 (dom caps arm)</read_first>
<acceptance_criteria>
- `web/dom-client.js` `guardMirrorFocus` adds capture-phase `preventDefault` listeners for at least click/submit/contextmenu/wheel/beforeinput/paste on `idoc`.
- `web/client.js` keydown handler early-returns on `e.isComposing || e.keyCode === 229`.
- `web/client.js` has a `compositionend` listener that calls `send({ type: "insert_text", text: … })`.
- No change to the overlay canvas pointer handlers or the `send()` function body (INPUT-01 unchanged) — grep-confirm the existing `key_down` send block still present.
- Files remain valid JS (no syntax error): `node --check web/dom-client.js && node --check web/client.js` exit 0.
</acceptance_criteria>
</task>

---

## Plan 32-03 — Producer hardening: REL-01 drift oracle + snapshot cadence + heavy-snapshot slimDOM — Wave 1

**Files:** `internal/dom/dom.go`, `internal/dom/bootstrap.go`, new `internal/dom/dom_rel_test.go`. Doc-comment
reframe only in `internal/server/websocket.go:149-156,184-196` (THROWAWAY→production-opt-in wording; no logic).
**Keep** the `Stats`/`StatsFor`/`RegisterStats` plumbing (Wave-2 heavy-snapshot measurement needs it). **No
browser test here** (the drift oracle is unit-tested structurally; heavy-snapshot measured by architect in W2).

<task>
<action>
(A) REL-01 snapshot cadence bound — in `internal/dom/dom.go` `forward`, in the `evtFullSnapshot` branch, add a
min-interval guard so a pathological page (P31 anti-instrument drove 88 full snapshots / 7 s) cannot flood the
binary mailbox: track `lastSnapAt time.Time` under the existing `mu`; if a NON-first FullSnapshot arrives within
a floor (`domSnapshotMinInterval = 500 * time.Millisecond`) of the last, coalesce/skip it (still clear
`pendingMeta`), incrementing a `stats.SnapshotsCoalesced` counter (add the field). The FIRST snapshot and the
REL-01 periodic re-snapshots (≥ floor apart) always pass. Document: this bounds pathological re-snapshot
storms without weakening the ≥1-per-`checkoutEveryNms` self-heal on GO/HYBRID pages.
(B) REL-01 drift oracle — add `func DriftCheck(page *rod.Page) (serverNodes int, err error)` in `dom.go` that
captures the server page's DOM node count via CDP (`proto.DOMSnapshotCaptureSnapshot{ComputedStyles: []string{}}`
then sum `Documents[i].Nodes.NodeName` lengths, or `proto.DOMSnapshotEnable`+`DOMGetDocument` depth -1 node
count — whichever go-rod v0.116.2 exposes cleanly). It is the documented mirror-vs-server-truth oracle
(REL-01): the harness/tests compare it to the client mirror's node count. Keep it OFF the hot path (on-demand
only). Doc-comment it as the REL-01 drift oracle.
(C) Heavy-snapshot slimDOM — in `internal/dom/bootstrap.go` `recordBootstrapFn`, add to the `record({…})`
config: `slimDOMOptions: { comment: true, headWhitespace: true, headMetaDescKeywords: true, headMetaSocial:
true, headMetaRobots: true, headMetaVerification: true, headMetaAuthorship: true, headMetaPinterest: true }`
(drops comment nodes + head metadata noise — safe fidelity-neutral reduction). Keep `inlineStylesheet` at its
default TRUE for this plan (do NOT flip it — cross-origin CSS would break the sandboxed rebuild; the
stylesheet-proxy lever is a Wave-2 measured experiment the architect runs, not a blind flip here). Leave
`recordCanvas:false`, `collectFonts:false`, `checkoutEveryNms` unchanged.
</action>
<read_first>internal/dom/dom.go:96-213 (Start/forward); internal/dom/bootstrap.go (full); internal/dom/dom_test.go; internal/server/websocket.go:149-196</read_first>
<acceptance_criteria>
- `dom.go` `forward` has a `domSnapshotMinInterval` guard + `stats.SnapshotsCoalesced` counter; `Stats` struct gains the field.
- `dom.go` defines `func DriftCheck(page *rod.Page) (int, error)` with a REL-01 doc-comment.
- `bootstrap.go` `record({…})` config contains `slimDOMOptions:` with `comment: true`; `inlineStylesheet` NOT set to false.
- `websocket.go` dom-fork comments reframed (no "THROWAWAY"; keep "EXPERIMENTAL/opt-in/ADDITIVE"); no logic change — grep-confirm `dom.Start(` + `dom.RegisterStats(` still present.
- New `internal/dom/dom_rel_test.go` unit-tests the min-interval coalescing logic (a fast second snapshot is coalesced; one ≥500ms later passes) using a fake/nil-page-safe path or a small extracted helper (do NOT require Chromium).
- `go build ./... && CGO_ENABLED=0 go build ./...` exit 0; `go vet ./internal/dom` clean; `go test ./internal/dom` passes (non-browser).
</acceptance_criteria>
</task>

---

## Wave 2 — Architect integration + verification (serial; owns all Chromium runs)

1. Both build legs green; `gofmt`/`go vet` clean on touched pkgs.
2. `go test -race -p 1 ./internal/server ./internal/dom ./internal/config ./internal/input` (add the pixel
   no-regression transport tests: `./internal/server -run TestCaps|TestTransport|TestSink|TestForcedMode`).
3. Serial Chromium verification: a DOM-transport E2E (proxy cookie fetch + INPUT-02 no-client-nav + IME
   insert_text round-trip) via `requireChromium`; then run `perf/domgate` to measure the HYBRID article-class
   initial-snapshot size vs the P31 3.6 MB baseline (slimDOM effect) and, as a measured experiment, the
   `inlineStylesheet:false`+proxied-CSS lever — keep whichever preserves fidelity with the larger reduction.
4. Author `32-SUMMARY.md` (+ per-criterion evidence) and `32-VERIFICATION.md` (architect verdict; offer a qa
   re-run). Update ROADMAP/STATE.
