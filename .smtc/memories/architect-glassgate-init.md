---
slug: architect-glassgate-init
created_at: 2026-07-05T09:51:44Z
modified_at: 2026-07-05T09:51:44Z
---
GlassGate (server-side browser gateway POC, Go). v1.0 roadmap = 7 phases, risk-first over SPEC.md §19. Load-bearing invariants for the build:
1. SSRF (SEC-01) CANNOT be stopped by a Go net.Dialer guard — the BROWSER makes the request. Enforce in the browser path (Rod HijackRequests/Fetch or --proxy-server), at connect time, covering DNS-rebinding/TOCTOU, redirects-to-private, and in-page sub-resources. Highest design risk; gated Phase 3, needs a spike.
2. CDP screencast has NO high-level Rod wrapper: subscribe page.EachEvent(PageScreencastFrame) and MUST ack every frame (PageScreencastFrameAck) or Chromium stalls; use a 1-slot latest-wins mailbox + FPS cap (never queue). Phase 4.
3. WebSocket needs a single writer (coder/websocket serializes; gorilla panics). Establish write-pump in Phase 1, verify -race.
4. Downloads are on the CDP BROWSER domain (BrowserDownloadWillBegin/Progress + SetDownloadBehavior allowAndName), NOT Page domain. Phase 6.
5. Naming: binary/dirs/config keep spec codename 'ssbp'; module + user-facing = GlassGate (github.com/postfix/GlassGate).
6. Stack (verified 2026-07-05): Go 1.26, go-rod/rod v0.116.2, coder/websocket v1.8.15, yaml.v3, oklog/ulid/v2, stdlib flag+slog. Headful needs X display -> default --headless=new on servers.
Config: YOLO mode, standard granularity, auto_advance on. STATE.md frontmatter is a disk-derived projection; anvil-cc integrity fail-closes on it.