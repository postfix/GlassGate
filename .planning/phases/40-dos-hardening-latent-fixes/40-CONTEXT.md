---
author: engineer
responsible: architect
emitted_at: 2026-07-11T06:00:00.000Z
phase: 40
artifact_kind: context
milestone: v7.0
subsystem: dom-transport
status: active
requirements: [DOS-01, DOS-02, FIX-01, FIX-02, FIX-03]
parent_artifacts:
  - .planning/REQUIREMENTS.md
  - .planning/ROADMAP.md
  - .planning/phases/39-hybrid-fallback-coexistence/39-SUMMARY.md
  - .planning/phases/36-dom-loading-ux-first-paint/36-SUMMARY.md
  - .planning/phases/35-asset-proxy-speed/35-SUMMARY.md
---

# Phase 40 — CONTEXT (DoS Hardening & Latent Fixes)

## Goal

Close the two v6.1 merge-gate MEDIUM DoS levers (SEC-v6.1-1/2) and the small latent DOM-tier debts
(D6.0-3/4/5) so the reconstruction surface the Phase-41 INV-10 security review audits is FINAL:

- **DOS-01** *(=SEC-v6.1-1)* — a CONCRETE 8 MiB cap on the DOM snapshot decompression path, BOTH the server
  snapshot build AND the client `DecompressionStream` inflate OUTPUT. A legit large snapshot (Wikipedia
  ~3.6 MB) passes; a compression-bomb DOM (inflates ≫ cap) is rejected WITHOUT unbounded heap and DEGRADES to
  the Phase-39 pixel fallback (reuse `swapDomToPixel`), not a bare error/OOM.
- **DOS-02** *(=SEC-v6.1-2)* — a per-session NON-BLOCKING rate-limiter on the `dom_resnapshot`→`dom.Resync`
  readLoop path (`websocket.go` ~L641). Over-budget → SKIP/drop the Resync + debug-log; NEVER block/sleep the
  readLoop (which also serves `select_transport`/input/resize/webrtc-signaling — a blocking limiter self-DoSes).
- **FIX-01** *(=D6.0-4)* — `cmd/ssbp/main.go` closes live sessions on exit (around `mgr.Shutdown()`); no
  orphaned per-session Chromium under `--isolation process`.
- **FIX-02** *(=D6.0-3)* — a synthetic composition-event browser UAT proving IME `compositionend`→`insert_text`
  round-trips in DOM mode (currently code-verified only).
- **FIX-03** *(=D6.0-5)* — a TYPED decision (adopt/reject) on Service-Worker `/proxy` subresource interception
  vs the current `rewriteAssetURLs`, grounded against the INV-10 control-plane-origin concern + the ASSET-05
  precedent. Decision + record, NOT a build.

## Contract (Hoare frame)

**P (assume):**
- Phase 39 (Hybrid Fallback) is DONE + qa-verified on disk (`G-39-verify: passed`): the server-side NO-GO
  detector (`internal/dom/detect.go` `ClassifyNoGo`), the F2-safe mid-session swap (`internal/server/
  hybrid_fallback.go` `swapDomToPixel`/`runHybridSwap`), and the signal-agnostic `contentGate` hysteresis
  (own `DomFallbackDwell`, latch, nav-only rearm) all exist and are green on both legs.
- The DOM producer (`internal/dom/dom.go` `Start`/`forward`) compresses the `dom_snapshot` PAYLOAD ONLY
  (Phase 36, `buildSnapshotFrame`/`deflateRaw`, gated on the negotiated `caps.domDeflate`); the client inflates
  via `DecompressionStream('deflate-raw')` (`web/dom-client.js` `inflateRaw`/`applySnapshot`) with NO output bound.
- Both size-unbounded DoS levers are live: server snapshot build (`json.Marshal(group)`) + client inflate.
  `dom_resnapshot` runs `dom.Resync` inline in the readLoop with NO server-side rate-limit.
- `cmd/ssbp/main.go` calls `mgr.Shutdown()` (stops the sweeper) but does NOT close live sessions.
- IME `compositionend`→`insert_text` (`web/client.js`) + `window.__ggIme` counter exist, code-verified only.
- ASSET-05 Service-Worker `/proxy` interception is REJECTED (v6.1 `D-35-5`/`G-35-asset05-fork`): a
  control-plane-origin SW is a persistent, origin-wide interceptor of `/ws`/`/browser`/`/static`/`/proxy` that
  outlives the session → widens the client attack surface = deferred INV-10 territory.
- Pixel path is byte-for-byte identical (INV-11); pixel smoke `TestTileBrowserPixelCorrectVsWSBinary` PASS.

**Q (ensure):**
- Server snapshot build AND client inflate output are bounded by 8 MiB (≥ Wikipedia 3.6 MB + margin);
  Wikipedia passes, a bomb is rejected without unbounded heap; over-cap degrades to `swapDomToPixel`
  (reason `snapshot-too-large`).
- `dom_resnapshot`→`dom.Resync` is guarded by a per-connection NON-BLOCKING token-bucket limiter (drop+debug-log,
  never sleep); a flood yields bounded Resyncs, input/control latency unaffected.
- `cmd/ssbp/main.go` closes every live session on exit (`Manager.CloseAll`) before `mgr.Shutdown()`; no orphaned
  Chromium under `--isolation process`.
- A synthetic composition-event browser UAT proves the DOM-mode IME round-trip.
- A typed FIX-03 decision is recorded (pre-registered REJECT, self-derived — no co-driver fork needed).
- Both build legs green (`-race` cgo + `CGO_ENABLED=0`); gofmt+vet clean on touched files; browser tests serial,
  `pgrep -fc chromium == 0` after.

**Frame (MUST stay unchanged — INV-11 / ADDITIVE-ONLY):**
- The pixel TRANSPORT path — `internal/stream/*`, `internal/tile/*`, `internal/server/video_mode.go`, the shared
  `session.FrameEnvelope` + `writePump` — is byte-for-byte unchanged; pixel smoke PASS both legs.
- The Phase-39 hybrid-fallback code is REUSED (over-cap routes through the existing `contentGate` + `swapDomToPixel`),
  NOT re-implemented or regressed.
- `cmd/ssbp/main.go` (FIX-01) is the CLI ENTRYPOINT, not a pixel-transport production file — editing it for
  graceful session-close is allowed and changes no pixel bytes (explicit INV-11 exception, noted).
- `F-39-hijack-nil-url` (pre-existing pixel-path nil-deref in `internal/browser/hijack.go`) is NOT fixed here
  (routed to Phase 41). Tests use self-contained fixtures (the `static-doc`/inline-HTML pattern) to avoid it.

## Folded decisions (plan-of-record)

- **D-40-1 (DOS-01 cap = a concrete CONSTANT, both tiers).** 8 MiB (`8 << 20`), hardcoded as
  `internal/dom.domSnapshotMaxBytes` AND `web/dom-client.js` `DOM_SNAPSHOT_MAX_BYTES`. A constant (not a config
  knob) is maximally concrete (red-team F6) and avoids a server/client divergence footgun (an operator raising
  a server knob above a hardcoded client bound would false-abort legit at-cap snapshots). 8 MiB ≥ Wikipedia
  3.6 MB + margin. The SERVER bounds the UNCOMPRESSED payload (`len(json.Marshal(group))`) BEFORE deflate/send
  → drops it + sets a per-session over-cap flag; the flag unions into the Phase-39 detector as
  `NoGoSnapshotTooLarge` → `contentGate` dwell/latch → `swapDomToPixel`. The CLIENT tracks cumulative inflated
  bytes as it pulls from `DecompressionStream` and ABORTS (cancels the reader) the instant it exceeds the cap —
  defense-in-depth on the client heap (at most ~cap+one-chunk buffered). Since the server never ships an
  over-cap UNCOMPRESSED snapshot, a legit at-cap snapshot never trips the client bound.
- **D-40-2 (DOS-02 limiter = per-connection non-blocking token bucket).** `resnapshotLimiter` (burst +
  time-refill), created as a local in `readLoop` (per WS connection = per session's single live connection),
  guarding ONLY the `dom_resnapshot` case. `allow()` refills tokens for elapsed time (capped at burst), consumes
  one if available, else returns false IMMEDIATELY (drop + `s.log.Debug`) — it NEVER sleeps/blocks (red-team F7);
  called only from the single readLoop goroutine, so it is lock-free. Burst = `cfg.Streaming.DomResnapshotBurst`
  (new knob, default 8, fail-loud `>= 1`); refill = the resnapshot interval (`DomResnapshotInterval`, or the 5s
  default) — "one event-driven recovery per self-heal interval, with a burst headroom of 8" so the legit
  REL-05 bounded/debounced recovery (≤4 req/30s) is NEVER limited while a flood is bounded to ~burst + elapsed/refill.
  The periodic REL-01 re-snapshot (ticker) and the reconnect resync go through OTHER paths and are unaffected.
- **D-40-3 (FIX-01 = `Manager.CloseAll` wired before `Shutdown`).** New `Manager.CloseAll() int` snapshots the
  live-session ids under the lock and calls the existing idempotent `Manager.Close(id)` on each (which already
  kills the per-session browser process tree — leak-matrix-proven across triggers). Wired in `main.go`'s
  shutdown branch BEFORE `mgr.Shutdown()` (close sessions → dispose contexts, THEN tear down the shared process
  / stop the sweeper). CLI-entrypoint edit only; no pixel bytes change.
- **D-40-4 (FIX-02 = synthetic CompositionEvent UAT).** A `requireChromium` browser E2E dispatches a
  compositionstart→compositionend(data) sequence on the DOM-mode client document, asserts `window.__ggIme.inserted`
  advanced AND the composed text round-trips into the SERVER page's focused input (read via `sess.Page`).
- **D-40-5 (FIX-03 = TYPED REJECT, self-derived).** Service-Worker `/proxy` interception stays REJECTED. It is
  NOT INV-10-cleared (a control-plane-origin SW is a NEW persistent origin-wide fetch-interception surface on
  GlassGate's OWN origin — precisely the surface INV-10 exists to MINIMIZE) and there is NO measured win (Phase
  36: the server-side rewrite/compress CPU is below the 10 ms clock-tick — effectively free). Pre-registered
  outcome per REQUIREMENTS FIX-03 ("else a pre-registered REJECT, as ASSET-05 was"); reaffirms `D-35-5`. No SW
  code. Recorded as a `decision` block in the SUMMARY — NOT a `design_fork` (self-derivable, no co-driver call).
