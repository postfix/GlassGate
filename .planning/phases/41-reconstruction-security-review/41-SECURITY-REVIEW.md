---
author: security-engineer
responsible: architect
emitted_at: 2026-07-11T06:45:00.000Z
phase: 41
artifact_kind: security-review
milestone: v7.0
subsystem: dom-transport
status: complete
gate: G-41-review
verdict: passed
parent_artifacts:
  - .planning/phases/41-reconstruction-security-review/41-CONTEXT.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-SUMMARY.md
  - .planning/phases/39-hybrid-fallback-coexistence/39-SUMMARY.md
tags: [inv-10, security-review, csp, sanitization, ssrf, ui-02, no-unmitigated-high]
---

# Phase 41 — SECURITY REVIEW (Reconstruction Attack Surface, INV-10)

**Verdict: `passed` — NO unmitigated HIGH/CRITICAL survives.** The DOM reconstruction attack surface
enumerated in `31-SUMMARY.md` P7 (plus the Phase-39 detector's injected probes, red-team F9) was
tested against the LIVE reconstruction and mitigated by TWO always-on boundaries — the no-`allow-scripts`
mirror sandbox (UI-02, day-one) and a NEW **Content-Security-Policy on the reconstruction iframe**
(`web/browser.html`, DOM-transport-only, inherited by rrweb's `about:blank` mirror) — backed by
producer-side sanitization in `internal/dom` as defense-in-depth. GO/HYBRID fidelity is intact, UI-02
is re-proven, the `/proxy` egress is origin-bounded, both build legs are green, the pixel smoke passes
both legs (INV-11), and the one sanctioned pixel-adjacent change (the F-39 nil-URL DoS guard) is
re-verified.

## 1. The mitigations that landed

### M1 — Reconstruction-iframe CSP (PRIMARY network-egress boundary) — `web/browser.html`
A CSP `<meta http-equiv="Content-Security-Policy">` is served **only for the opt-in DOM transport**
(`{{if eq .Transport "dom"}}`) and is **inherited by rrweb-replay's src-less, same-origin `about:blank`
mirror iframe** (created via `createElement`, never navigated — so its policy container is initialized
from the parent). It bounds every subresource the reconstructed passive DOM can fetch to GlassGate's
own origin, **regardless of how the URL is expressed in the markup** — the property a producer URL-rewrite
alone cannot guarantee:

```
default-src 'none';
script-src 'self' 'unsafe-inline';   style-src 'self' 'unsafe-inline';
img-src 'self' data:;  font-src 'self' data:;  media-src 'self' data:;
connect-src 'self';  form-action 'none';  base-uri 'none';
frame-src 'none';  object-src 'none';  frame-ancestors 'none'
```

- Subresources are producer-rewritten to same-origin `/proxy` (`'self'`); `data:` is allowed for
  rrweb-inlined self-contained images/fonts (no network egress). Every cross-origin beacon / CSS-exfil
  / `@import` / preload / cross-origin `<iframe>` / `<object>` / `<form action>` to an attacker origin
  is BLOCKED at the network layer.
- **Empirically verified inherited + enforced** in the rrweb mirror (E2E below). `frame-src 'none'`
  does NOT block the `about:blank` mirror iframe itself (initial-about:blank is exempt) but DOES block
  nested http(s) frames inside the mirror. rrweb-replay builds under the CSP **without** `'unsafe-eval'`.
- **INV-11:** the CSP is emitted ONLY for `transport == "dom"`; pixel/tile/ws-base64/auto/WebRTC
  render the SAME `browser.html` with NO CSP header — the pixel path is byte-for-byte unaffected
  (`TestDOMReconstructionCSPAbsentForPixelTransports`).

### M2 — Producer-side sanitization (DEFENSE-IN-DEPTH) — `internal/dom/dom.go`
`rewriteAssetURLs` → `walkRewrite`/`sanitizeAttrs` now, in addition to the ASSET-01 `/proxy` URL rewrite:
strip `on*` inline event-handler attributes; neutralize `javascript:`/`vbscript:` schemes (→ inert
`"#"`, incl. whitespace/control-obfuscated variants via `dangerousURLScheme`); drop `<meta http-equiv=refresh>`
and `<base href>`; and route CSS `url()` **and** the previously-missed bare `@import "…"` form and
rrweb's inlined-stylesheet `_cssText` attribute through `/proxy`. All are **fidelity-neutral** (these
never contribute to a faithful passive reconstruction). The storm-path short-circuit was widened to
trigger a decode on the sanitize markers (`"on`, `script:`, `@import`, `_cssText`) so a handler/scheme
in a small mutation is not skipped.

### M3 — `/proxy` egress is origin-bounded (CONFIRMED, existing) — `internal/server/proxy.go`
The bare-Go asset proxy INDEPENDENTLY re-applies the SSRF boundary (it bypasses the browser hijack
guard): scheme allow-list + `security.HostIsBlocked` (private/loopback/metadata block + DNS resolution)
on egress, a response MIME allow-list (passive media only — no html/js/markup), `proxyMaxBytes` +
`proxyFetchTimeout` caps, and a shared-client `CheckRedirect` that re-checks scheme + `HostIsBlocked`
on **every** redirect hop (Phase 35). smtc forward taint-trace on `handleProxyAsset`: MEDIUM, **no
proven witness, 0 defense gaps** (structural). The deliberate non-scoping to `VisitedOrigins()` is
correct (subresources legitimately load from third-party asset origins) and documented in-code.

## 2. Enumeration → classification → mitigation → test result

Legend: **SB** = neutralized by the no-`allow-scripts` mirror sandbox (UI-02, day-one).
**Test**: `U`=producer unit test (`internal/dom/sanitize_test.go`), `E`=live browser E2E
(`internal/server/dom_security_test.go`, `TestDOMReconstructionSanitizationE2E`), `A`=analysis/code-grounded,
`B`=baseline (CSP-off) run.

| # | Vector (31-SUMMARY P7) | SB? | Residual (passive)? | Mitigation | Test result |
|---|---|---|---|---|---|
| 1 | CSS-exfil: `background:url()` beacon (incl. `input[value^=x]{…url()}` conditional data-leak) | no | **YES (HIGH — leaks reconstructed page secrets)** | producer rewrites `url()` in style/`<style>`/`_cssText` → `/proxy`; CSP `img-src 'self'` | E, U: FIRED→BLOCKED (clientHits 0; secret input present) |
| 2 | CSS-exfil: `@import` (bare-string form) | no | **YES** (bare form NOT rewritten pre-41) | producer `rewriteCSSImports` + CSP `style-src 'self'` | U: bare `@import "…"`→`/proxy`; E: clientHits 0 |
| 3 | CSS-exfil: `@import url(…)` / `@font-face src:url()` | no | YES | producer `url()` rewrite + CSP `style-src`/`font-src 'self'` | U, E: clientHits 0 |
| 4 | Auto-fetch beacon: `<img src>` / `poster` / `data-src` / `srcset` | no | YES | producer rewrites → `/proxy`; CSP `img-src 'self'` | E: `evilimg` src=`/proxy`; U: srcset; clientHits 0 |
| 5 | Auto-fetch beacon: `<link rel=preload/prefetch href>` | no | YES | producer rewrites `href`→`/proxy`; CSP `img-src`/`connect-src 'self'` | E: clientHits 0 |
| 6 | Auto-fetch beacon: nested `<iframe src>` | no | YES | CSP `frame-src 'none'` (producer also rewrites `src`) | E: clientHits 0 (frame-src blocks even /proxy frame) |
| 7 | Auto-fetch beacon: `<object data>` / `<embed src>` | no | **YES (producer does NOT rewrite `data`)** | CSP `object-src 'none'` | **B→E: FIRED (clientHits 1, direct attacker hit) → BLOCKED (0)** |
| 8 | Inline handlers `on*` (onerror/onload/onclick) | **SB** | belt | producer strips `on*` attrs | U, E: `onerror` attr absent in mirror |
| 9 | `javascript:` / `vbscript:` URLs | **SB** | belt | producer neutralizes → `"#"` (incl. obfuscated); overlay blocks clicks | U, E: `jslink` href not `javascript:` |
| 10 | `data:text/html` in a frame/nav | **SB** | belt | CSP `frame-src 'none'` + sandbox blocks nav; `data:` img allowed (no egress) | E: data-img preserved; frames blocked |
| 11 | `<meta http-equiv=refresh>` auto-nav | **SB** (sandboxed automatic-features flag) | belt | producer neutralizes `http-equiv=refresh` | U: neutralized |
| 12 | `<base href>` relative-URL hijack | partial (no script, affects relative refs) | YES (relative) | CSP `base-uri 'none'` + producer drops `<base href>` | U: base href dropped |
| 13 | `<form action>` exfil POST | **SB** (no `allow-forms`; overlay blocks interaction) | belt | CSP `form-action 'none'` | A + CSP present |
| 14 | SVG active content: `<script>`, event attrs, `<use href>` external | **SB** (script/handlers) | `<use href>` external = a fetch | producer strips `on*`; `href`/`xlink:href` rewritten; CSP `default-src 'none'` | A, U (xlink:href in urlAttrs) |
| 15 | mXSS / DOM-clobber on client re-parse | **SB** (injected script inert; rrweb DOM-builds, not raw innerHTML) | new-element beacons → CSP | sandbox + CSP catch-all (`img-src`/`frame-src`/`object-src`) | A + E (UI-02 `__evil` unset) |
| 16 | `/proxy` egress (client-supplied URL) | n/a (server-side) | bounded, not a new HIGH | scheme allow-list + `HostIsBlocked` + per-hop redirect re-check + MIME allow-list + caps | A (proxy.go), smtc (no witness, 0 gaps) |
| 17 | **F9** — detector EVADE (hide canvas → force-stay-DOM) | n/a | LOW (fidelity only) | divergence signal is CDP-ground-truth; worst case = blank-canvas mirror, still sandboxed+CSP-bounded (no exfil/isolation breach) | A |
| 18 | **F9** — detector WEAPONIZE (force-flap) | n/a | none (structurally prevented) | `contentGate` is a one-way latch (NO-GO sticky, nav-only rearm) — no mid-page flap | A + `TestContentGate*` (Phase 39) |
| 19 | **F9** — detector subvert closed-shadow probe | n/a | none | CDP `DOMSnapshot` flattened count is renderer ground truth (un-tamperable by page JS); F3 divergence 200 vs GO 0 | A + Phase-39 E2E |

## 3. UI-02 re-proven (no client-side target JS executes)

The E2E fixture carries `<a href="javascript:window.__evil=1">` and `<img onerror="window.__evil=1">`.
After the live reconstruction, `window.__evil` is **undefined in BOTH the mirror-iframe realm AND the
top client realm** — no target JS ran client-side. The mirror is built inside rrweb-replay's iframe
with `sandbox="allow-same-origin"` and **no `allow-scripts`** (`UNSAFE_replayCanvas:false`), unchanged.
The CSP additionally denies `script-src` beyond `'self' 'unsafe-inline'` (the mirror has no scripts to
run regardless). ✓

## 4. GO/HYBRID fidelity NOT regressed

- E2E: a legit proxied `<img>` (`legitimg`) LOADS in the mirror (`complete && naturalWidth>0`) under
  the CSP + sanitization — a real asset still renders through `/proxy`.
- The full DOM E2E suite (`-run 'Hybrid|DOM'`, 74s, cgo) is GREEN with all mitigations in place:
  hybrid canvas/video/closed-shadow fallback, reconnect/iframe-heavy/storm/drift robustness,
  clipboard copy-out/paste-in, IME, DOS bounds, deflate — all pass. The `perf/domgate` corpus
  reconstructs faithfully; the sanitization is fidelity-neutral (only script/nav/exfil controls are
  removed) and the CSP allows `'self'`/`data:` (proxied assets + inlined media).
- `TestDOMReconstructionSanitizationE2E` also passes on the nocgo leg.

## 5. Findings (routed UP by severity, typed disposition)

- **F-41-1 (HIGH → MITIGATED):** CSS-exfil (conditional attribute-selector `url()` beacon) leaks the
  reconstructed page's own confidential state to an attacker origin. Mitigated by CSP
  `img-src/style-src/font-src 'self'` + producer `url()`/`@import`/`_cssText` rewrite. Disposition: **mitigated**.
- **F-41-2 (HIGH → MITIGATED):** `<object data>` (and any producer-URL-rewrite gap) egresses directly
  to the attacker — **baseline-proven FIRED** (CSP-off run: 1 direct client→attacker hit) →
  **BLOCKED** by CSP `object-src 'none'`. Demonstrates the CSP is the load-bearing catch-all, not an
  exhaustive producer enumeration. Disposition: **mitigated**.
- **F-41-3 (MEDIUM → MITIGATED):** auto-fetch beacons (`<img>`/`<link preload>`/`<iframe>`/`srcset`)
  + bare `@import` + rrweb `_cssText` — attacker learns the client rendered the page / pulls content.
  Mitigated by CSP + producer rewrite. Disposition: **mitigated**.
- **F-41-4 (LOW → MITIGATED, defense-in-depth):** `on*` / `javascript:` / `<meta refresh>` / `<base>` /
  `<form action>` — already neutralized day-one by the no-`allow-scripts` sandbox; now additionally
  producer/CSP-neutralized. Disposition: **mitigated (was sandbox-covered)**.
- **F-41-5 (LOW → ACCEPTED, §22 debt):** `/proxy` DNS-rebind TOCTOU (resolve-then-fetch window) — a
  pre-existing carried SPEC §22 item, UNCHANGED by this phase; the egress is otherwise origin-bounded
  (scheme + `HostIsBlocked` + per-hop redirect + MIME + caps). Disposition: **accepted (tracked §22)**.
- **F-41-6 (LOW → ACCEPTED, fidelity-only):** Phase-39 detector element-scan EVASION — target JS runs
  server-side and could spoof the `domScanJS` canvas/video count to force-stay-DOM. Worst case is a
  BLANK-CANVAS (degraded fidelity) mirror, NOT an exfil/isolation breach: UI-02 + the CSP hold
  regardless, and the closed-shadow divergence signal uses the un-tamperable CDP `DOMSnapshot`. The
  flap vector is structurally prevented by the one-way `contentGate` latch. Disposition: **accepted
  (no security impact; rich-media boundary is already pixel-fallback by design)**.
- **F-41-7 (LOW → ACCEPTED, belt-only):** the producer scheme short-circuit can be evaded by a
  whitespace-INSIDE-"script" obfuscated `javascript:` URL (e.g. `javascrip\tt:`); the authoritative
  boundary is the no-`allow-scripts` sandbox which neutralizes ALL `javascript:` execution regardless
  of obfuscation, so there is no security impact. Disposition: **accepted (sandbox is authoritative;
  producer strip is best-effort belt)**.
- **F-41-8 (INFO → ACCEPTED):** the reconstruction CSP uses `script-src/style-src 'unsafe-inline'`.
  This applies to the TOP-LEVEL trusted GlassGate chrome only (the `__ggConfig` inline scripts,
  dom-client.js's injected `<style>`, rrweb inline styles); the mirror has no `allow-scripts` so
  `script-src` is moot there, and `'unsafe-inline'` does NOT weaken the egress bounds
  (`img/style/font/connect/frame/object-src` remain `'self'`/`'none'`). Disposition: **accepted
  (documented tradeoff; required for rrweb inline-style fidelity)**.
- **F-39-hijack-nil-url (LOW DoS → FIXED-NOW):** see §6.

**No unmitigated HIGH or CRITICAL finding survives.** All HIGH residuals (F-41-1, F-41-2) are closed
and regression-tested; all remaining items are LOW/INFO with an explicit typed disposition.

## 6. F-39-hijack-nil-url adjudication → FIX-NOW

`internal/browser/hijack.go` `installGuard`: `ctx.Request.URL()` can be nil; `check(nil)` correctly
blocks it (`"nil request url"`) but the block branch then called `onBlock(u.String(), …)`, dereferencing
nil → a panic in the hijack router goroutine. It is a **security-relevant DoS reachable from ANY
transport** (the SSRF guard runs for pixel + DOM sessions), triggerable by a crafted/edge subresource
(the Phase-39 SUMMARY observed it via `article.html`). Decision: **FIX-NOW** — a minimal nil guard
(`reqURL := ""; if u != nil { reqURL = u.String() }`), no behavior change on the non-nil path. This is
the **sole sanctioned pixel-ADJACENT change** this phase; the pixel smoke
`TestTileBrowserPixelCorrectVsWSBinary` was re-run and PASSES on both legs (INV-11 held). It is NOT in
the INV-11 pixel-production file list (`internal/stream/*`, `internal/tile/*`, `video_mode.go`,
`FrameEnvelope`/`writePump`).

## 7. Fail-safe posture

Both primary mitigations are STRUCTURALLY always-on for a DOM session (no config path disables them):
the CSP is coupled to the `transport == "dom"` template branch, and the sanitizer runs unconditionally
in the producer `forward` path. An un-sanitizable event degrades to the CSP + sandbox boundaries (never
a hole — the CSP still blocks the un-rewritten egress in the mirror). Where the DOM path cannot serve a
safe/faithful reconstruction it FALLS BACK to pixels via the Phase-39/40 `swapDomToPixel` (an over-cap
snapshot and a serializer-blind NO-GO already route there). The "mitigation present" invariant is
regression-locked by `TestDOMReconstructionCSPPresent` (CSP served for DOM) +
`TestDOMReconstructionCSPAbsentForPixelTransports` (never for pixel — INV-11).

## 8. Evidence

- **Producer unit (both legs):** `internal/dom/sanitize_test.go` — `TestSanitizeEventVectors`
  (on* strip, javascript:/obfuscated neutralize, meta-refresh, base href, bare `@import`, `@import url()`,
  `_cssText`, data:-image + legit-asset fidelity), `TestDangerousURLScheme`.
- **CSP present/absent (both legs):** `TestDOMReconstructionCSPPresent`,
  `TestDOMReconstructionCSPAbsentForPixelTransports`.
- **Live E2E (both legs, requireChromium):** `TestDOMReconstructionSanitizationE2E` — decisive metric
  `clientHits == 0` (zero direct client→attacker egress across all beacon vectors; the discriminating
  collector classifies server-render vs `/proxy` vs client). Baseline (CSP off): `clientHits == 1`
  (`/object-beacon` direct attacker hit) — proving the CSP is load-bearing. Plus: evil `<img>` src
  rewritten to `/proxy`, `on*`/`javascript:` neutralized in the mirror, `window.__evil` unset in both
  realms (UI-02), legit proxied image loads (fidelity).
- **Regression (cgo):** full DOM E2E suite `go test -p 1 ./internal/server -run 'Hybrid|DOM'` — GREEN (74s).
- **INV-11:** `TestTileBrowserPixelCorrectVsWSBinary` PASS both legs (cgo `-race` + nocgo).
- **smtc:** forward taint-trace `handleProxyAsset` — MEDIUM, no proven witness, 0 defense gaps (structural).
- gofmt + `go vet` clean on all touched Go files; both build legs (`go build ./...` + `CGO_ENABLED=0`) green.
