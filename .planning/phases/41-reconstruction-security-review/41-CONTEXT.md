---
author: security-engineer
responsible: architect
emitted_at: 2026-07-11T06:30:00.000Z
phase: 41
artifact_kind: context
milestone: v7.0
subsystem: dom-transport
status: complete
parent_artifacts:
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
  - .planning/phases/31-dom-transport-feasibility-gate/31-SUMMARY.md
  - .planning/phases/39-hybrid-fallback-coexistence/39-SUMMARY.md
  - .planning/phases/40-dos-hardening-latent-fixes/40-SUMMARY.md
  - internal/dom/dom.go
  - internal/dom/detect.go
  - internal/server/proxy.go
  - web/browser.html
  - web/dom-client.js
  - internal/browser/hijack.go
tags: [inv-10, security-review, reconstruction, csp, sanitization, ssrf, ui-02, additive-only]
---

# Phase 41 — CONTEXT (Reconstruction Attack-Surface Security Review & Mitigations, INV-10)

## Why this phase exists

The DOM transport reconstructs the server-rendered DOM (rrweb snapshot + mutation stream) inside
a **sandboxed, no-`allow-scripts`** iframe on the thin client (UI-02): target-site JavaScript never
runs client-side. v6.0 shipped that one day-one measure and **enumerated but did NOT close** the
residual surface — a *passive* serialized DOM/CSS still carries dangerous content that fetches,
navigates, or exfiltrates **without any script running** (`31-SUMMARY.md` P7 A–J). INV-10 is the
independent milestone gate that must ENUMERATE → TEST → MITIGATE that surface so the DOM tier is
safe to expose on `main`. It reviews the FINAL surface — after Phase 39 (hybrid pixel-fallback +
the NO-GO detector's injected probes, red-team F9) and Phase 40 (DoS bounds) — and lands real
mitigations.

I am independent: I did not build the DOM tier. Fresh context, disk-grounded only.

## Threat model (in scope)

- **Trust boundary.** The server-side Chromium runs the untrusted target site (its JS, cookies,
  storage). The thin client is the asset to protect: in pixel mode it only ever sees JPEG/tile
  frames + sends input. The DOM tier opens a NEW client-side surface — the client now *reconstructs
  and renders* the serialized passive DOM/CSS. The concern is that the serialized DOM itself carries
  content that makes the CLIENT fetch/navigate/leak to an attacker origin, or that mXSS/DOM-clobber
  on client re-parse escapes the sandbox.
- **Attacker.** A hostile (or compromised/malvertised) target page the user opens in `--transport dom`.
  It fully controls the serialized DOM/CSS and its own server-side JS (which drives the mirror and
  the Phase-39 detector's server-side probes).
- **Assets.** (a) The client endpoint (no code exec, no direct attacker network contact, no
  navigation away). (b) The reconstructed page's own confidential state (form values, tokens) — must
  not exfiltrate. (c) Availability (no DoS of the session/host).
- **NOT in scope (carried / other milestones):** real auth, container isolation, the S30-1 clipboard
  pastejacking residual (future DLP milestone), the full v1–v6 invariant re-verify (INV-09 / Phase 42),
  the SPEC §22 carried debts (DNS-rebind TOCTOU, WS Origin, etc.).

## Enumerated surface (from 31-SUMMARY P7 + Phase-39 F9)

1. CSS-based exfiltration (attribute-selector conditional `background:url()` beacons, `@import`,
   `@font-face`, `content` leaks) — fire on style application, no script.
2. Auto-fetch beacons (`<img>`, `<link rel=preload/prefetch>`, `srcset`, `poster`, `<iframe src>`,
   `<object data>`/`<embed src>`, `<video>/<source>`) — fire on parse/render, no script.
3. Inline event-handler attributes (`onerror`/`onload`/`onclick`/`on*`).
4. `javascript:` / `vbscript:` / `data:text/html` URLs.
5. `<meta http-equiv="refresh">` auto-navigation.
6. `<base href>` relative-URL-resolution hijack.
7. `<form action>` posting to an attacker.
8. SVG active content (`<script>`, event attrs, `<use href>` external ref).
9. mXSS / DOM-clobbering on client re-parse.
10. The `/proxy` egress (a server-side fetch keyed by a client-supplied URL).
11. **(F9, new injected surface)** the Phase-39 NO-GO detector's server-side probes: can a hostile
    page EVADE it (hide a canvas to force-stay-DOM → broken mirror) or WEAPONIZE it (force-flap
    DOM↔pixel, subvert the closed-shadow divergence probe)?

## Locked constraints (apply to the mitigations)

- **Two always-on boundaries are the primary mitigation:** the no-`allow-scripts` mirror sandbox
  (UI-02) neutralizes every SCRIPT/handler/navigation vector; a **CSP on the reconstruction iframe**
  bounds every network EGRESS to GlassGate's own origin. Producer-side sanitization is defense-in-depth.
- **FAIL-SAFE.** A mitigation that cannot be applied at session start → refuse DOM, fall back to
  pixel (reuse Phase-39 `swapDomToPixel`). The CSP is coupled to the DOM template branch and the
  sanitizer to the producer, so both are structurally always-on for a DOM session (no config path
  disables them); an un-sanitizable event degrades to those boundaries, never a hole.
- **ADDITIVE-ONLY / INV-11.** Mitigations live only in the DOM tier (`internal/dom`, the
  reconstruction CSP in `web/browser.html`, `/proxy` in `internal/server/proxy.go`). Do NOT touch
  pixel-transport production files (`internal/stream/*`, `internal/tile/*`, `video_mode.go`,
  `FrameEnvelope`/`writePump`). Pixel smoke `TestTileBrowserPixelCorrectVsWSBinary` PASS both legs.
  The sole sanctioned pixel-ADJACENT change is the F-39 nil-URL guard in `internal/browser/hijack.go`
  (a minimal DoS safety guard), re-verified by the pixel smoke both legs.
- **No fidelity regression.** A sanitized page still reconstructs faithfully (GO/HYBRID corpus).
- **Findings route UP by severity; NO unmitigated HIGH/CRITICAL survives to merge; MEDIUM/low tracked
  with a typed disposition.**

## Approach

1. Enumerate + classify each vector (sandbox-neutralized vs residual).
2. Build fixtures per residual vector that ATTEMPT the exfil/beacon; test against the LIVE
   reconstruction (a discriminating collector that distinguishes CLIENT egress from server-render and
   /proxy fetches) + producer-layer unit tests. Capture the pre-mitigation baseline.
3. Land the smallest robust mitigation set: CSP on the reconstruction iframe (primary network-egress
   boundary) + targeted producer sanitization (defense-in-depth) + confirm `/proxy` origin-bounded.
4. Adjudicate F-39-hijack-nil-url.
5. Re-check GO/HYBRID fidelity + re-prove UI-02; both legs + pixel smoke.
