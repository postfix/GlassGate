---
author: qa
responsible: qa
emitted_at: 2026-07-11T09:10:00.000Z
phase: 41
artifact_kind: verification
milestone: v7.0
phase_type: security-review
hard_bar: true
security_relevant: true
gates_milestone_close: false
status: complete
verdict: pass
parent_artifacts:
  - .planning/phases/41-reconstruction-security-review/41-CONTEXT.md
  - .planning/phases/41-reconstruction-security-review/41-SECURITY-REVIEW.md
  - .planning/phases/41-reconstruction-security-review/41-SUMMARY.md
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
---

# Phase 41 — VERIFICATION (Reconstruction Attack-Surface Security Review & Mitigations, INV-10)

**Independent QA gate.** Verdict re-derived from CODE REALITY + fresh authoritative re-runs of BOTH build legs
and an INDEPENDENT clean-room browser experiment — NOT from the security span's self-report. I did NOT build the
DOM tier or these mitigations. Branch `anvil/phase-31-dom-transport-feasibility-gate`, HEAD `354f089`, all work
UNCOMMITTED (co-driver drives commits). No source/test edits made — QA is read-only on source; the sole write is
this file. Every Phase-41-attributable production/test file was read and every claimed test was re-run to a real
(non-skipped) PASS on this Chromium-equipped host (`/usr/bin/chromium` present → `requireChromium` does NOT skip).

## VERDICT: **PASS**

Both HIGH residuals (F-41-1 CSS-exfil, F-41-2 `<object data>`/rewrite-gap beacon) are MITIGATED and
non-vacuously tested; the MEDIUM (F-41-3 auto-fetch beacons + bare `@import` + `_cssText`) is mitigated; the
four LOW + one INFO are ACCEPTED with correctly-scoped typed dispositions; the F-39 nil-URL DoS is a minimal,
justified, INV-11-clean fix. The reconstruction CSP is **empirically proven LOAD-BEARING (1→0)** — I
independently reproduced the CSP-off baseline (beacons fire) vs CSP-on (blocked) in a clean-room, so the
committed `clientHits==0` E2E is genuinely non-vacuous, not a tautology. GO/HYBRID fidelity is intact, UI-02 is
re-proven (no target JS in either realm), the fail-safe is structurally sound, and INV-11 holds byte-for-byte on
the pixel transport (pixel smoke PASS both legs). Both build legs are GREEN with 0 FAIL / 0 SKIP.

`no_unmitigated_high_or_critical: true` · `csp_load_bearing: true` · `inv11: held` · `both_legs: green` ·
`pixel_smoke: pass`.

One NON-BLOCKING robustness recommendation is routed up (§7): the CSP-off `clientHits==1` baseline is not itself
a committed regression test — the non-vacuity is structurally guaranteed and I proved it empirically here, but a
committed CSP-off toggle would regression-lock the load-bearing property. Advisory only; does not gate.

---

## 1. Authoritative re-runs (serial, both legs, `pgrep -fc chromium` reaped to 0 after each browser run)

Pre-run baseline `pgrep -fc chromium == 0`. Command exactly per the hard bar — `-p 1` NEVER dropped, `-count=1`
to defeat the test cache.

### Leg 1 — cgo `-race`: `go test -race -p 1 -count=1 ./...` → **EXIT 0, ALL packages `ok`**, chromium reaped 0.
```
internal/browser 17.669s   internal/dom 1.045s      internal/server 184.537s
internal/session 63.927s   internal/stream 10.032s  internal/tile 77.181s
internal/codec/config/input/metrics/persistence/security/vp8/webrtc + perf/* all ok
```
### Leg 2 — nocgo: `CGO_ENABLED=0 go test -p 1 -count=1 ./...` → **EXIT 0, ALL packages `ok`**, chromium reaped 0.
```
internal/browser 16.626s   internal/dom 0.007s      internal/server 178.228s
internal/session 60.599s   internal/stream 4.759s   internal/tile 5.087s   (+ all others ok)
```
Both leg logs scanned: **0 `FAIL`, 0 `SKIP`** (excluding `[no test files]`). `internal/server` at 184s/178s is the
full DOM/Hybrid browser E2E suite genuinely running.

### Targeted `-v` proof the decisive tests RAN (not skipped) — cgo `-race`, chromium reaped 0 after:
```
--- PASS: TestDOMReconstructionCSPPresent (0.00s)
--- PASS: TestDOMReconstructionCSPAbsentForPixelTransports (0.00s)
--- PASS: TestDOMReconstructionSanitizationE2E (5.76s)
      dom_security_test.go:200: collector: clientHits=0 proxyHits=4 serverHits=6
--- PASS: TestTileBrowserPixelCorrectVsWSBinary (1.97s)
```
Producer unit (`internal/dom`): `TestSanitizeEventVectors` (all 10 subtests) + `TestDangerousURLScheme` PASS.
gofmt -l on the four touched Go files = empty (clean); `go vet ./internal/dom/... ./internal/browser/...
./internal/server/...` = exit 0.

---

## 2. Mitigation efficacy — the CSP is EMPIRICALLY LOAD-BEARING (the crux)

### 2a. The committed E2E is a real, discriminating test
`internal/server/dom_security_test.go` stands up an attacker collector that classifies every hit 3 ways:
`proxyHits` (UA `GlassGate-DOM-proxy` = server-side `/proxy`), `serverHits` (Referer = fixture host =
server-side Chromium render), else **`clientHits` = direct client→attacker egress** (the exfil INV-10 must
prevent). The live-rrweb fixture packs every residual vector (CSS `background:url()`, attribute-selector
`input[value^=s]{…url()}` secret-leak, bare `@import "…"`, `@import url()`, `@font-face`, `<img>`, `<link
rel=preload>`, `<iframe src>`, **`<object data>`**, `javascript:` href, `onerror`). Decisive result:
**`clientHits=0 proxyHits=4 serverHits=6`** — beacons DID fire server-side and through `/proxy`, but the client
made ZERO direct requests to the attacker. Matches the SUMMARY claim exactly.

### 2b. Non-vacuity is STRUCTURALLY guaranteed (code-grounded)
`urlAttrs = {src, href, xlink:href, poster, data-src}` (dom.go:549) — the `<object data>` attribute is
**deliberately NOT producer-rewritten**. So for the object-beacon the CSP `object-src 'none'` is the *sole*
boundary. If the CSP were removed/weakened, the object-beacon would egress directly → `clientHits ≥ 1` → the
committed test FAILS. The test therefore cannot be a tautology. (The producer's `//protocol-relative` and any
other markup form the enumeration misses are the same F-41-2 class — the CSP `default-src 'none'` catch-all is
the authoritative network boundary; producer sanitization is defense-in-depth. This is the correct architecture.)

### 2c. INDEPENDENT clean-room proof of the 1→0 baseline (touches no repo source)
Because the security span's `clientHits==1` CSP-off baseline is a manual observation (not a committed test), I
reproduced it myself: a local attacker server + a parent page carrying the **exact** `web/browser.html` CSP,
building a mirror the rrweb way — `createElement`/`appendChild` of `<style background:url>`, `<img>`, and
`<object data>` into a **src-less `about:blank` child iframe** (`sandbox="allow-same-origin"`, NO `allow-scripts`
= the real UI-02 posture). Matrix (attacker hits):

| Variant | css-bg | img-beacon | object-beacon |
|---|---|---|---|
| A) no-CSP, no-sandbox (control: vectors live?) | **fired** | **fired** | **fired** |
| B) no-CSP, **sandbox allow-same-origin** (exact rrweb posture) | **fired** | **fired** | **fired** |
| C) **CSP-ON** + sandbox allow-same-origin (real mitigation) | blocked | blocked | blocked (imgW=0) |

- **B proves the no-`allow-scripts` sandbox ALONE does NOT block passive beacons** — all three fire with the CSP
  off. The security span's `clientHits==1` baseline is real; the sandbox is not silently masking the CSP.
- **C proves the `<meta>` CSP is INHERITED into the src-less `about:blank` child and enforced** — all three
  blocked; the ONLY difference from B is the CSP. This is the load-bearing mechanism the SUMMARY relies on.
- Therefore the `1→0` is genuine: `csp_load_bearing: true`.

### 2d. CSP present + DOM-only, producer non-vacuous
`TestDOMReconstructionCSPPresent` asserts the `<meta http-equiv=CSP>` + all 10 bounding directives are served for
`transport==dom`; `TestDOMReconstructionCSPAbsentForPixelTransports` asserts NO CSP for `ws-binary/ws-base64/
tile/auto` (INV-11). Both PASS. `web/browser.html:6-23` gates the CSP behind `{{if eq .Transport "dom"}}`.
Producer unit tests each assert BOTH payload-gone AND neutralized-form-present (+ fidelity: `data:` preserved,
benign attrs kept, legit asset proxied) — they would fail if `walkRewrite`/`sanitizeAttrs` were removed.

---

## 3. Per-finding verdicts (independently re-adjudicated)

| id | sev | disposition | QA verdict |
|---|---|---|---|
| F-41-1 CSS-exfil (conditional-selector secret leak) | HIGH | mitigated | **mitigated-and-non-vacuously-tested** — CSP img/style/font-src 'self' (variant C blocks css-bg) + producer `url()`/`@import`/`_cssText`→/proxy (unit); E2E clientHits=0 |
| F-41-2 `<object data>` / URL-rewrite-gap beacon | HIGH | mitigated | **mitigated-and-non-vacuously-tested** — `object data` unrewritten by design → CSP `object-src 'none'` sole boundary; independent 1→0 (variant B fires, C blocks) |
| F-41-3 auto-fetch beacons + bare `@import` + `_cssText` | MED | mitigated | **mitigated-and-non-vacuously-tested** — CSP catch-all + producer rewrite; unit + E2E |
| F-41-4 on*/javascript:/meta-refresh/base/form-action | LOW | mitigated | **mitigated** — sandbox day-one (UI-02) + producer strip/neutralize/drop + CSP form-action/base-uri 'none'; unit + E2E (onerror/js: absent in mirror) |
| F-41-5 `/proxy` DNS-rebind TOCTOU | LOW | accepted (§22) | **accepted-correctly-scoped** — pre-existing carried SPEC §22, UNCHANGED this phase; egress otherwise origin-bounded (scheme+HostIsBlocked+per-hop redirect+MIME+caps) |
| F-41-6 Phase-39 detector element-scan evasion | LOW | accepted (fidelity-only) | **accepted-correctly-scoped** — worst case blank-canvas mirror; UI-02 + CSP hold regardless (variant C independent of detector state); flap prevented by one-way contentGate latch. NOT an exfil/isolation bypass |
| F-41-7 obfuscated-scheme short-circuit evasion | LOW | accepted (belt-only) | **accepted-correctly-scoped** — `javascrip\tt:` evades the `script:` short-circuit trigger (dom.go:531) but the no-`allow-scripts` sandbox neutralizes ALL javascript: execution; a `javascript:` URL is not a passive-fetch vector. No security impact |
| F-41-8 CSP `'unsafe-inline'` (top-doc only) | INFO | accepted | **accepted-correctly-scoped** — applies to trusted top-level chrome; the mirror has no allow-scripts so script-src is moot there; egress bounds (img/style/font/connect/frame/object-src) stay 'self'/'none' |
| F-39-hijack-nil-url | LOW(DoS) | fixed-now | **fixed, minimal, INV-11-clean** — see §5 |

**No unmitigated HIGH or CRITICAL survives.** `no_unmitigated_high_or_critical: true`.

_Honorable-mention (not a finding, no verdict change):_ `<link rel=dns-prefetch href>` is producer-rewritten
(`href ∈ urlAttrs`) for http(s); a `//protocol-relative` dns-prefetch could still emit a DNS lookup (CSP does not
govern resource hints) — but that leaks only a hostname resolution, never page CONTENT, and is LOW-signal. Not in
the 31-SUMMARY P7 scope; correctly not treated as a content-exfil residual.

---

## 4. Fail-safe posture (D-v7.0-fail-safe-fallback) — HELD

- **Structurally always-on, no config hole.** The CSP is coupled to the `transport=="dom"` template branch
  (`web/browser.html:6`); there is no DOM-session-without-CSP state. The sanitizer runs UNCONDITIONALLY in the
  producer forward path (`dom.go:162` — `ev = rewriteAssetURLs(ev, sid)` for every event); the only
  short-circuit returns an event unchanged when it carries NONE of the sanitize triggers (nothing to sanitize).
- **Degraded reconstruction → pixel, never an unsanitized/unbounded mirror.** An over-cap snapshot raises the
  per-session flag (`dom.go:190-199`) → `dom.SnapshotOverCap` → `contentGate` → **`swapDomToPixel`**
  (`hybrid_fallback.go:243-245`, reason `NoGoSnapshotTooLarge`); a serializer-blind NO-GO routes the same one
  F2-safe swap path. A sanitizer decode-failure returns the event unchanged (`dom.go:537-544`) — which still
  renders under the mirror CSP+sandbox (my variant C proved raw cross-origin beacons are CSP-blocked), so it
  degrades to fidelity loss, NEVER a security hole.

---

## 5. F-39 nil-URL fix + INV-11 — HELD (both legs)

- **Minimal nil guard.** `internal/browser/hijack.go:44-57`: `reqURL := ""; if u != nil { reqURL = u.String() }`
  then `onBlock(reqURL, reason)`. On the non-nil path `reqURL == u.String()` — **behavior-identical** to the old
  `onBlock(u.String(), reason)`. Behavior changes ONLY when `ctx.Request.URL()` is nil, where the old code
  dereferenced nil and panicked. Strictly a DoS-prevention improvement, not a pixel-behavior change. It is the
  sole sanctioned pixel-ADJACENT change and is NOT in the INV-11 production-file list.
- **No pixel-TRANSPORT file changed.** Across the whole uncommitted tree: `internal/stream/*`, `internal/tile/*`,
  `internal/server/video_mode.go` are absent from `git diff --stat` entirely. `FrameEnvelope` (owned by
  `internal/session`) is untouched — the `session/manager.go` diff only ADDS `CloseAll()`. `writePump`
  (`websocket.go:373`) is unchanged — the only "writePump" token in the websocket.go diff is an ADDED comment
  referencing the invariant; all hunks are additive (caps/handleWS/readLoop). (websocket.go/manager.go changes
  are cumulative from Phases 36–40, already gated; Phase-41's own delta is dom.go + browser.html + hijack.go +
  new tests — fully INV-11-compliant.)
- **Pixel smoke `TestTileBrowserPixelCorrectVsWSBinary` PASS both legs** (cgo `-race` targeted 1.97s; nocgo full
  suite `internal/tile` ok). `inv11: held`, `pixel_smoke: pass`.

---

## 6. Fidelity + UI-02 — NOT regressed / RE-PROVEN

- **UI-02** (no client-side target JS): E2E asserts `window.__evil` UNSET in BOTH the mirror-iframe realm AND the
  top client realm; `onerror` handler absent + `javascript:` href not present in the mirror. All PASS. The mirror
  is rrweb's `sandbox="allow-same-origin"` iframe with `UNSAFE_replayCanvas:false` (no allow-scripts) —
  `web/dom-client.js:250-255`.
- **Fidelity**: the legit proxied `<img>` LOADS in the mirror (`complete && naturalWidth>0`) under the CSP +
  sanitization (E2E §5). The full DOM/Hybrid browser E2E suite is inside the green 184s `internal/server` run.
  Producer sanitization is fidelity-neutral (only script/nav/exfil controls removed; `data:` images preserved;
  legit assets proxied — unit tests). No GO/HYBRID regression.

---

## 7. Observations routed UP (NON-BLOCKING — do not gate)

1. **Regression-lock the CSP-off baseline.** The load-bearing `clientHits: 1 (CSP off) → 0 (CSP on)` is real
   (proven structurally in §2b and empirically in §2c) but the committed suite only asserts the `0` side. A small
   committed CSP-off toggle E2E (or a template-flag test-hook) asserting `clientHits ≥ 1` would regression-lock
   the property so a future CSP weakening cannot pass silently. Advisory; the current test is non-vacuous by
   construction (unrewritten `<object data>`), so this does not block.
2. **CSP inheritance is the load-bearing mechanism** and depends on rrweb continuing to DOM-build into a
   src-less `about:blank` mirror (never navigating it to a real URL). A future rrweb upgrade that navigates the
   mirror iframe would change the inheritance basis — worth a watch-item for Phase 42/43 and the eventual rrweb
   bump. (Already noted honestly in the SUMMARY caveats.)

---

## 8. Gate record

```yaml
gate_result:
  record_author: qa
  accountable_owner: architect
  id: G-41-verify
  kind: verification_gate
  gates_subject: phase-41-reconstruction-attack-surface-review
  evaluator: qa
  verdict: passed
  status: accepted
  method:
    - "Both legs re-run from repo root, serial, pgrep -fc chromium reaped to 0 after each browser run: go test -race -p 1 -count=1 ./... (cgo) -> ALL packages ok EXIT 0 (server 184.5s incl. full DOM/Hybrid browser E2E, tile 77.2s, session 63.9s, browser 17.7s, dom 1.0s); CGO_ENABLED=0 go test -p 1 -count=1 ./... (nocgo) -> ALL packages ok EXIT 0 (server 178.2s, tile 5.1s). Both logs: 0 FAIL / 0 SKIP. Targeted -v PROVES the decisive tests RAN not skipped: CSPPresent + CSPAbsentForPixelTransports PASS, SanitizationE2E 5.76s PASS (clientHits=0 proxyHits=4 serverHits=6), TileBrowserPixelCorrectVsWSBinary 1.97s PASS; internal/dom TestSanitizeEventVectors(10 subtests)+TestDangerousURLScheme PASS."
    - "CSP LOAD-BEARING proven non-vacuous, not a tautology. Structural: urlAttrs={src,href,xlink:href,poster,data-src} (dom.go:549) leaves <object data> unrewritten by design, so CSP object-src 'none' is its sole boundary -> removing/weakening the CSP -> clientHits>=1 -> committed E2E fails. Empirical (independent clean-room, no repo source touched): parent carrying the EXACT web/browser.html CSP builds a src-less about:blank mirror (sandbox=allow-same-origin, NO allow-scripts) the rrweb way (createElement/appendChild) with css-bg/img/object beacons -> B) CSP-off sandbox-on = all 3 FIRE (sandbox alone does NOT block passive beacons; the 1 baseline is real); C) CSP-on = all 3 BLOCKED (CSP inherited into about:blank + enforced). The 1->0 is genuine."
    - "Findings re-adjudicated: F-41-1 + F-41-2 (HIGH) mitigated-and-non-vacuously-tested (CSP img/style/font/object-src + producer; E2E clientHits=0 + variant B/C); F-41-3 (MED) mitigated; F-41-4 (LOW) mitigated (sandbox+producer+CSP); F-41-5 (DNS-rebind, accepted SPEC-§22 unchanged), F-41-6 (detector-evasion fidelity-only: UI-02+CSP hold independent of detector; NOT exfil/isolation bypass), F-41-7 (obfuscated-scheme belt-only: sandbox authoritative, javascript: is not a passive-fetch vector), F-41-8 (unsafe-inline top-doc only) all accepted-correctly-scoped. NO unmitigated HIGH/CRITICAL."
    - "Fail-safe HELD: CSP coupled to transport==dom template branch (browser.html:6, no DOM-session-without-CSP state); sanitizer unconditional in producer forward path (dom.go:162); over-cap/serializer-blind NO-GO -> swapDomToPixel one F2-safe path (hybrid_fallback.go:243-245); sanitizer decode-failure returns event unchanged which is still CSP+sandbox-bounded (variant C) -> degrades to fidelity loss, never a hole."
    - "F-39 nil-URL fix + INV-11 HELD both legs: hijack.go:44-57 minimal nil guard (reqURL=u.String() on the non-nil path = behavior-identical; changes only the previously-panicking nil path). NO pixel-transport file changed (stream/*, tile/*, video_mode.go absent from diff; session FrameEnvelope untouched, manager.go only adds CloseAll; websocket.go writePump unchanged, sole 'writePump' token is an added comment). Pixel smoke TestTileBrowserPixelCorrectVsWSBinary PASS both legs (1.97s)."
    - "UI-02 RE-PROVEN (window.__evil unset in BOTH mirror + top realms; onerror/javascript: absent in mirror; rrweb sandbox allow-same-origin no allow-scripts, dom-client.js:250-255). GO/HYBRID fidelity NOT regressed (legit proxied img loads; full DOM/Hybrid suite green in 184s server run; data: preserved + benign attrs kept in unit tests). gofmt -l clean + go vet exit 0 on touched packages."
    - "NON-BLOCKING recommendations routed up: (1) add a committed CSP-off baseline (clientHits>=1) toggle test to regression-lock the load-bearing property; (2) watch rrweb-mirror-navigation as the CSP-inheritance basis for Phase 42/43. Neither gates."
  evidence_refs:
    - .planning/phases/41-reconstruction-security-review/41-VERIFICATION.md
    - .planning/phases/41-reconstruction-security-review/41-SECURITY-REVIEW.md
    - web/browser.html
    - web/dom-client.js
    - internal/dom/dom.go
    - internal/dom/sanitize_test.go
    - internal/server/dom_security_test.go
    - internal/browser/hijack.go
    - internal/server/hybrid_fallback.go
    - internal/session/manager.go
    - internal/server/websocket.go
  remediation_owner: architect
```

*Phase: 41-reconstruction-security-review. VERIFICATION authored 2026-07-11 by qa (independent INV-10 verify
gate). Verdict PASS. Leave UNCOMMITTED — the co-driver drives commits.*
