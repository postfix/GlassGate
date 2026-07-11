---
author: security-engineer
responsible: architect
emitted_at: 2026-07-11T07:00:00.000Z
phase: 41
artifact_kind: summary
milestone: v7.0
subsystem: dom-transport
status: complete
completed: 2026-07-11
tags: [inv-10, security-review, csp, sanitization, ssrf, ui-02, additive-only, inv-11, f-39-fix]
parent_artifacts:
  - .planning/phases/41-reconstruction-security-review/41-CONTEXT.md
  - .planning/phases/41-reconstruction-security-review/41-SECURITY-REVIEW.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-SUMMARY.md
  - .planning/phases/39-hybrid-fallback-coexistence/39-SUMMARY.md
---

# Phase 41 — SUMMARY (Reconstruction Attack-Surface Security Review & Mitigations, INV-10)

**The independent milestone security review v6.0/v6.1 deferred is DONE, with real mitigations landed and
tested. No unmitigated HIGH/CRITICAL survives — the DOM reconstruction tier is safe to expose on `main`.**
The exfil surface (`31-SUMMARY` P7) + the Phase-39 detector's injected probes (red-team F9) were
enumerated, fixtured, and tested against the LIVE reconstruction; every residual is closed by two
always-on boundaries — the no-`allow-scripts` mirror sandbox (UI-02) and a NEW **Content-Security-Policy
on the reconstruction iframe** — backed by producer-side sanitization as defense-in-depth. GO/HYBRID
fidelity is intact, UI-02 re-proven, `/proxy` origin-bounded, both build legs green, pixel smoke PASS
both legs (INV-11). Work is UNCOMMITTED (co-driver drives commits).

## What was built

### M1 — reconstruction-iframe CSP (`web/browser.html`, DOM-transport-only)
A CSP `<meta http-equiv="Content-Security-Policy">`, emitted only under `{{if eq .Transport "dom"}}`,
**inherited + enforced** by rrweb-replay's src-less same-origin `about:blank` mirror iframe (empirically
verified in the E2E). It bounds every mirror subresource to GlassGate's own origin
(`img/style/font/media/connect-src 'self'` + `data:`; `form-action/base-uri/frame-src/object-src 'none'`),
blocking every cross-origin beacon / CSS-exfil / `@import` / preload / cross-origin frame / object /
form-action egress **regardless of markup form** — the catch-all a producer URL-rewrite cannot fully
guarantee. Not emitted for pixel/tile/WebRTC (INV-11).

### M2 — producer sanitization (`internal/dom/dom.go`, defense-in-depth)
`rewriteAssetURLs`/`walkRewrite`/`sanitizeAttrs` now strip `on*` handlers, neutralize
`javascript:`/`vbscript:` (incl. obfuscated), drop `<meta refresh>` + `<base href>`, and route CSS
`url()` + bare `@import "…"` + rrweb `_cssText` through `/proxy`. All fidelity-neutral. Storm-path
short-circuit widened to decode on the sanitize markers.

### M3 — `/proxy` egress origin-bounded (confirmed) + F-39 nil-URL DoS FIXED
`/proxy` re-applies the SSRF boundary independently (scheme allow-list + `HostIsBlocked` + per-hop
redirect re-check + MIME allow-list + caps). Adjudicated **F-39-hijack-nil-url = FIX-NOW**: a minimal
nil guard in `internal/browser/hijack.go` (a security-relevant DoS reachable from any transport); the
sole sanctioned pixel-adjacent change, pixel smoke re-run both legs (INV-11 held).

## Findings (all routed UP, typed)

| id | severity | disposition |
|---|---|---|
| F-41-1 CSS-exfil (conditional-selector data leak) | HIGH | mitigated (CSP img/style/font-src 'self' + producer) |
| F-41-2 `<object data>` / URL-rewrite-gap beacon | HIGH | mitigated (CSP object-src 'none'; baseline FIRED→BLOCKED) |
| F-41-3 auto-fetch beacons + bare `@import` + `_cssText` | MEDIUM | mitigated (CSP + producer) |
| F-41-4 on*/javascript:/meta-refresh/base/form-action | LOW | mitigated (sandbox day-one + producer/CSP DiD) |
| F-41-5 `/proxy` DNS-rebind TOCTOU | LOW | accepted (carried §22 debt, unchanged) |
| F-41-6 Phase-39 detector element-scan evasion | LOW | accepted (fidelity-only; no exfil/isolation breach) |
| F-41-7 obfuscated-scheme short-circuit evasion | LOW | accepted (sandbox authoritative; producer belt) |
| F-41-8 CSP `'unsafe-inline'` (top-doc only) | INFO | accepted (documented; needed for rrweb fidelity) |
| F-39-hijack-nil-url | LOW (DoS) | FIXED-NOW (sole pixel-adjacent change; smoke both legs) |

**No unmitigated HIGH/CRITICAL.**

## Verification

- **Producer unit (both legs):** `internal/dom/sanitize_test.go` — `TestSanitizeEventVectors` (10 vectors),
  `TestDangerousURLScheme`. All PASS cgo + nocgo.
- **CSP present/absent (both legs):** `TestDOMReconstructionCSPPresent` (DOM),
  `TestDOMReconstructionCSPAbsentForPixelTransports` (INV-11). PASS.
- **Live E2E (both legs, requireChromium):** `TestDOMReconstructionSanitizationE2E` — `clientHits == 0`
  (zero direct client→attacker egress across all beacon vectors) with `proxyHits=4`/`serverHits=6`;
  evil `<img>` src rewritten to `/proxy`, `on*`/`javascript:` neutralized, `window.__evil` unset in
  both realms (UI-02), legit proxied image loads (fidelity). Baseline (CSP off): `clientHits == 1`
  (`/object-beacon` direct attacker hit) — CSP proven load-bearing.
- **Regression (cgo, 74s):** `go test -p 1 ./internal/server -run 'Hybrid|DOM'` GREEN — hybrid fallback,
  robustness (reconnect/iframe/storm/drift), clipboard, IME, DOS, deflate all pass with mitigations on.
- **INV-11:** `TestTileBrowserPixelCorrectVsWSBinary` PASS both legs (cgo `-race` + nocgo).
- **Both packages both legs:** `internal/dom` + `internal/browser` green cgo `-race` + nocgo.
- gofmt + `go vet` clean on touched files; `go build ./...` + `CGO_ENABLED=0 go build ./...` green;
  `pgrep -fc chromium == 0` after every browser run.
- **smtc:** forward taint-trace `handleProxyAsset` — MEDIUM, no proven witness, 0 defense gaps (structural).

## ADDITIVE-ONLY / INV-11

Mitigations live only in the DOM tier: `internal/dom/dom.go` (producer sanitization), `web/browser.html`
(DOM-only CSP), + new tests. NO pixel-transport production file touched (`internal/stream/*`,
`internal/tile/*`, `internal/server/video_mode.go`, `FrameEnvelope`/`writePump` untouched). The sole
pixel-ADJACENT change is the F-39 nil-URL guard in `internal/browser/hijack.go` (minimal DoS safety
guard, not in the INV-11 production-file list), pixel smoke re-verified both legs.

## Honest caveats / residuals

- The CSP inheritance to rrweb's `about:blank` mirror is the load-bearing mechanism; it is **empirically
  verified enforced** (E2E: cross-origin object beacon blocked; producer-rewrite gap still contained).
  A future rrweb upgrade that navigates the mirror iframe to a real URL (instead of DOM-building into
  `about:blank`) would change the inheritance basis — locked by the E2E regression.
- F-41-5 (`/proxy` DNS-rebind TOCTOU) and the other SPEC §22 items are carried debt, out of INV-10 scope.
- F-41-6 (detector element-scan evasion) is a fidelity boundary, not a security breach; the rich-media
  pixel-fallback is the accepted answer.
- Did NOT author `41-VERIFICATION.md` — the independent qa verify gate owns it. Work left UNCOMMITTED.

## Records

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: F-41-1
  subject_ref: reconstructed mirror CSS (background:url / attribute-selector conditional beacon)
  finder: security-engineer
  kind: exfiltration
  severity: high
  statement: >
    A serialized <style>/inline-style/@import/_cssText CSS-exfil beacon (incl. an attribute-selector
    conditional url() that leaks the reconstructed page's own confidential input values) fires on style
    application in the mirror WITHOUT any script, exfiltrating to an attacker origin.
  disposition: mitigated (CSP img-src/style-src/font-src 'self' inherited by the mirror iframe + producer
    url()/@import/_cssText -> /proxy rewrite; regression-tested E2E clientHits==0 + unit)
  evidence_refs:
    - web/browser.html
    - internal/dom/dom.go
    - internal/server/dom_security_test.go
    - internal/dom/sanitize_test.go
```

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: F-41-2
  subject_ref: reconstructed mirror <object data> / auto-fetch beacon (producer URL-rewrite gap)
  finder: security-engineer
  kind: exfiltration
  severity: high
  statement: >
    A passive fetching element the producer URL-rewrite does not cover (e.g. <object data=attacker>)
    causes the CLIENT to contact the attacker origin directly. Baseline-proven: with the CSP disabled the
    client made 1 direct request to the attacker (/object-beacon); the producer enumeration is not a
    complete network boundary.
  disposition: mitigated (CSP object-src 'none' + frame-src 'none' + default-src 'none' catch-all;
    baseline FIRED (clientHits 1) -> BLOCKED (clientHits 0))
  evidence_refs:
    - web/browser.html
    - internal/server/dom_security_test.go
```

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: F-41-5
  subject_ref: internal/server/proxy.go handleProxyAsset (DNS rebinding TOCTOU)
  finder: security-engineer
  kind: ssrf
  severity: low
  statement: >
    The /proxy egress resolves+checks the host then fetches; a DNS-rebind between the HostIsBlocked check
    and the connect could reach a private target. Pre-existing carried SPEC §22 item, UNCHANGED by this
    phase; the egress is otherwise origin-bounded (scheme + HostIsBlocked + per-hop redirect re-check +
    MIME allow-list + caps). smtc forward taint-trace: MEDIUM, no proven witness, 0 defense gaps.
  disposition: accepted (tracked SPEC §22; out of INV-10 scope)
  evidence_refs:
    - internal/server/proxy.go
```

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: F-41-6
  subject_ref: internal/dom/detect.go domScanJS element scan (Phase-39 detector, red-team F9)
  finder: security-engineer
  kind: detector_evasion
  severity: low
  statement: >
    Target JS runs server-side and could spoof the in-page canvas/video element scan to hide rich media
    and force-stay-DOM. Worst case is a BLANK-CANVAS (degraded fidelity) mirror, NOT an exfil/isolation
    breach: UI-02 (no allow-scripts) + the reconstruction CSP hold regardless, and the closed-shadow
    divergence signal uses the un-tamperable CDP DOMSnapshot flattened count. The force-flap vector is
    structurally prevented by the one-way contentGate latch (NO-GO sticky, nav-only rearm).
  disposition: accepted (no security impact; rich-media boundary is already pixel-fallback by design)
  evidence_refs:
    - internal/dom/detect.go
    - internal/server/hybrid_fallback.go
```

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: F-39-hijack-nil-url
  subject_ref: internal/browser/hijack.go installGuard router callback
  finder: engineer (Phase 39); adjudicated Phase 41
  kind: latent_defect
  severity: low
  statement: >
    ctx.Request.URL() can be nil; check(nil) blocks it but the block branch then dereferenced
    u.String() -> a nil-pointer panic in the hijack router goroutine (a DoS reachable from ANY transport
    via a crafted/edge subresource).
  disposition: fixed-now (minimal nil guard, no behavior change on the non-nil path; the SOLE sanctioned
    pixel-adjacent change; pixel smoke TestTileBrowserPixelCorrectVsWSBinary re-run PASS both legs, INV-11 held)
  evidence_refs:
    - internal/browser/hijack.go
```

```yaml
gate_result:
  record_author: security-engineer
  accountable_owner: architect
  id: G-41-review
  kind: security_gate
  gates_subject: phase-41-reconstruction-attack-surface-review
  evaluator: security
  verdict: passed
  status: proposed
  method:
    - "Enumerated the 31-SUMMARY P7 exfil surface + the Phase-39 detector's injected probes (F9); classified each vector sandbox-neutralized (UI-02) vs residual; 19-row enumeration table (41-SECURITY-REVIEW.md §2)."
    - "Tested residuals against the LIVE reconstruction: producer unit tests (internal/dom/sanitize_test.go) + a browser E2E with a discriminating collector (internal/server/dom_security_test.go). Decisive metric clientHits==0 (zero direct client->attacker egress); CSP-off baseline clientHits==1 (/object-beacon) proves the CSP is load-bearing."
    - "Landed mitigations: (M1) reconstruction-iframe CSP in web/browser.html (DOM-only, inherited+enforced by the rrweb about:blank mirror; verified) bounding all egress to 'self'/data:; (M2) producer sanitization in internal/dom/dom.go (on* strip, javascript:/vbscript: neutralize, meta-refresh/base drop, url()/@import/_cssText -> /proxy); (M3) confirmed /proxy origin-bounded (scheme+HostIsBlocked+per-hop redirect+MIME+caps)."
    - "Fail-safe: both mitigations structurally always-on for a DOM session (CSP coupled to the transport==dom template branch, sanitizer to the producer); un-sanitizable events degrade to the CSP+sandbox; over-cap/NO-GO route to swapDomToPixel. 'mitigation present' regression-locked (TestDOMReconstructionCSPPresent/Absent)."
    - "Adjudicated F-39-hijack-nil-url = FIX-NOW (minimal nil guard, security-relevant DoS from any transport); the sole sanctioned pixel-adjacent change; pixel smoke re-run PASS both legs."
    - "UI-02 re-proven (window.__evil unset in both realms; no allow-scripts). GO/HYBRID fidelity intact (legit proxied img loads; full DOM E2E suite -run 'Hybrid|DOM' GREEN 74s). Both build legs + pixel smoke green (INV-11); gofmt+vet clean; pgrep chromium==0 after runs."
    - "Findings: 2 HIGH (both MITIGATED + regression-tested), 4 LOW + 1 INFO (typed dispositions), 1 LOW DoS FIXED. NO unmitigated HIGH/CRITICAL survives to merge."
  evidence_refs:
    - .planning/phases/41-reconstruction-security-review/41-SECURITY-REVIEW.md
    - web/browser.html
    - internal/dom/dom.go
    - internal/dom/sanitize_test.go
    - internal/server/dom_security_test.go
    - internal/browser/hijack.go
  remediation_owner: architect
```

*Phase: 41-reconstruction-security-review. Summary authored 2026-07-11 by security-engineer (independent
INV-10 review span). Leave UNCOMMITTED — the co-driver drives commits. The independent qa verify gate
authors 41-VERIFICATION.md.*
