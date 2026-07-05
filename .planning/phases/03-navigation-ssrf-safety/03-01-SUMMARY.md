---
phase: "03"
plan: "01"
name: "Navigation & SSRF Safety"
author: engineer
responsible: engineer
artifact_kind: summary
status: locked
parent_artifacts:
  - .planning/phases/03-navigation-ssrf-safety/03-01-PLAN.md
---

# Phase 3 Summary — Navigation & SSRF Safety

## Delivered

Navigation (URL normalize + scheme allow-list + back/forward/reload/stop) and
**browser-path SSRF enforcement** via Rod `HijackRequests`, proven adversarially
against real headless Chromium.

**New:**
- `internal/security/urlcheck.go` — `Normalize()`: trim, reject empty/control chars, prepend `https://`, allow only http/https, reject `file/ftp/data/javascript/chrome/chrome-extension/devtools/about(≠blank)`; typed errors.
- `internal/security/privateip.go` — 8 SPEC §15 blocked CIDRs; `IsBlockedIP` (v4-in-v6 unmap); `HostIsBlocked` (literal IPs direct; hostnames resolved, blocked if ANY resolved addr blocked); resolver seam; TOCTOU documented.
- `internal/browser/hijack.go` — `InstallGuard`: `page.HijackRequests()` + `router.MustAdd("*")` failing blocked requests (`ctx.Response.Fail`) at the Request stage before connect; `ContinueRequest` for allowed so redirects/sub-resources re-enter and are re-checked. Testable core with injectable predicate.
- `internal/browser/navigation.go` — `Normalize` + belt-and-suspenders pre-check + `page.Navigate`/WaitLoad/Info; Back/Forward/Reload/Stop; nav timeout.
- `internal/session/navigate.go` — session drives the page, emits SPEC §13 `status`/`url`/`title`/`navigation_error`; `Touch()` activity.
- Tests: `security/*_test.go` (tables) + `browser/hijack_integration_test.go` (adversarial, real Chromium) + `session/navigate_integration_test.go` (event emission).

**Modified:** `launcher.go` (install guard on EVERY page after viewport; router.Stop first in teardown), `session.go` (mutex + AllowPrivateTargets), `manager.go` (propagate flag), `server/websocket.go` (read-loop dispatch of navigate/back/forward/reload/stop/close_session, non-blocking).

## Requirements: NAV-01..04, SEC-01 — delivered.

## Adversarial results (real headless Chromium)
loopback blocked-by-default ✓ · loopback allowed-with-flag ✓ (proves guard is real) · metadata `169.254.169.254` blocked ✓ · hostname `localhost`→loopback blocked ✓ · real-302 redirect-to-private hop blocked ✓ · bad schemes rejected ✓.

## Known POC limitation (accepted, documented)
DNS-rebinding TOCTOU: Chromium may re-resolve a host to a different IP than the guard's check between check and connect. Common vectors are blocked; full closure (resolve-and-dial proxy / netns) is SPEC §22 future work. POC is not a production security boundary (SPEC §7).
