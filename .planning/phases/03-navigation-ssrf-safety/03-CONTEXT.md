---
phase: "03"
name: "Navigation & SSRF Safety"
created: 2026-07-05
author: architect
responsible: architect
artifact_kind: context
status: locked
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: true
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/research/ARCHITECTURE.md
  - .planning/research/PITFALLS.md
  - SPEC.md
---

# Phase 3: Navigation & SSRF Safety - Context

**Goal:** The user can navigate the remote browser by URL (and back/forward/reload/
stop) with server-side URL normalization, scheme allow-listing, and **SSRF
enforcement in the browser request path** — landing before streaming/input widen the
attack surface.

**Contract (Hoare):**
`{P: session owns a live browser (Phase 2)}` →
`{Q: a navigate command normalizes the URL (adds https, trims, rejects control chars/
empty), rejects non-http/https schemes, and navigates the page; the client receives
url/title/status/navigation_error events; every request the browser makes — top-level,
sub-resource, and redirect target — is intercepted and BLOCKED if its host resolves to
a private/loopback/link-local/metadata IP, unless --allow-private-targets; back/forward/
reload/stop drive the page.}`

**Requirements delivered:** NAV-01, NAV-02, NAV-03, NAV-04, SEC-01.

## Decisions

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D3-ssrf
  subject_ref: SEC-01 SSRF enforcement mechanism
  statement: enforce SSRF in the browser request path via Rod HijackRequests (Fetch domain), not a Go net.Dialer guard
  author: architect
  chosen: "Rod HijackRequests router that intercepts every browser request (top-level + sub-resource + redirect), resolves the host, and fails the request if any resolved IP is private/loopback/link-local/metadata; plus a pre-navigation scheme+host check"
  why: "The BROWSER makes the network requests, not the Go process, so a net.Dialer guard never sees them (PITFALLS Pitfall 6). In-process hijack covers the full request surface (sub-resources + redirects) with no external proxy or netns, appropriate for a POC."
  status: locked
  dependency_scope: cross_role
  rejected_alternatives:
    - alternative: "--proxy-server pointing at a Go forward proxy that filters"
      reason: "adds an external proxy process + lifecycle for a single-server POC; more moving parts than hijack buys us here"
    - alternative: "network namespace / egress firewall per session"
      reason: "root-required, heavy; out of scope for a localhost POC (future hardening per SPEC §22)"
  required_postcondition:
    - "private/loopback/link-local/metadata targets blocked by default (incl. via hostname resolution, redirect, and sub-resource)"
    - "--allow-private-targets overrides"
```

- **URL normalization + scheme allow-list (`internal/security/urlcheck.go`):** trim whitespace; reject empty + control chars; if no scheme, prepend `https://`; parse with `net/url`; allow ONLY `http`/`https`; reject `file/ftp/data/javascript/chrome/chrome-extension/devtools/about` (except `about:blank`). Pure, table-testable.
- **Private-IP blocking (`internal/security/privateip.go`):** a `netip.Prefix` set for the SPEC §15 ranges (`127.0.0.0/8`, `10/8`, `172.16/12`, `192.168/16`, `169.254/16`, `::1/128`, `fc00::/7`, `fe80::/10`) + a helper `IsBlocked(host string) (bool, reason)` that resolves the host (`net.LookupIP`) and returns blocked if ANY resolved IP is in the set (defeats hostname→private and metadata `169.254.169.254`). Pure/table-testable for literal IPs; resolution path integration-tested.
- **Hijack wiring (`internal/browser/hijack.go` or in navigation):** on page setup, install a `HijackRequests` router matching `*` that, per request, extracts the URL host, runs the scheme + `IsBlocked` checks, and on block **fails** the request (`ctx.Response.Fail(...)` / abort) + surfaces a blocked event; otherwise `LoadResponse`/continue. Redirects re-enter the router (re-checked); sub-resources are all matched by `*`. Honors `cfg.Security.AllowPrivateTargets`.
- **Navigation (`internal/browser/navigation.go`):** `Navigate(url)` (pre-checks via security, then `page.Navigate` + wait for load with `cfg.Browser`/nav timeout), `Back`/`Forward`/`Reload`/`Stop` (rod `page.NavigateBack/Forward/Reload` / stop). Emits `status` (navigating/ready/error), `url`, `title`, `navigation_error` events through the session's write mailbox.
- **WS control messages:** extend the read-loop switch to handle `navigate`, `back`, `forward`, `reload`, `stop` (SPEC §12.1/§12.10). Server→client `url`/`title`/`navigation_error` (§13.2–13.4).
- **Known POC limitation (documented, accepted):** a DNS-rebinding TOCTOU remains — the browser may resolve a host to a different IP than our check between check and connect. Full closure needs a resolve-and-dial proxy or netns (SPEC §22 future). The hijack check blocks the common vectors (direct private IP, hostname→private, metadata IP, redirect-to-private, private sub-resource). SPEC §7: POC is not a production security boundary.

## Discretion Areas
- Exact Rod hijack API shape (`HijackRequests`, `router.MustAdd("*", ...)` vs `Add`), and how a blocked request surfaces to the client (a `navigation_error`/`status:error` with reason).
- Nav timeout wiring (`cfg` navigation timeout; rod `page.Timeout`/context).
- Whether pre-nav check + hijack both run (belt-and-suspenders) — yes.

## Deferred Ideas
- Production SSRF closure (resolve-and-dial proxy / netns) → SPEC §22 future.

## Verification (QA) — HARD BAR, adversarial
- Unit (table): urlcheck normalization + scheme allow/deny; privateip literal-IP classification for every SPEC §15 range + public IPs pass.
- **Adversarial integration (real Chromium, headless):** with defaults (`allow_private_targets:false`), navigation/sub-resource/redirect to each of these is BLOCKED: a literal private IP (e.g. `http://10.0.0.1`), `http://169.254.169.254/` (metadata), a hostname that resolves to a private IP, an HTTP redirect to a private target, and an in-page sub-resource fetch to a private target. A normal public navigation (or a local test server bound to a NON-private-looking addr, or a stubbed allow) succeeds. Bad schemes rejected. `--allow-private-targets` flips the private cases to allowed.
- `go build/vet/test -race` clean. Time-bounded tests.
