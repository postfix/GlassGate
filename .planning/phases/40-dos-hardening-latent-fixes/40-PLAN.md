---
author: engineer
responsible: architect
emitted_at: 2026-07-11T06:10:00.000Z
phase: 40
artifact_kind: plan
milestone: v7.0
subsystem: dom-transport
status: active
requirements: [DOS-01, DOS-02, FIX-01, FIX-02, FIX-03]
parent_artifacts:
  - .planning/phases/40-dos-hardening-latent-fixes/40-CONTEXT.md
---

# Phase 40 — PLAN (DoS Hardening & Latent Fixes)

Steps are ordered so each build leg stays green between them. Browser tests are serial + `requireChromium`;
`pgrep -fc chromium == 0` after. gofmt+vet clean on touched files. Work UNCOMMITTED.

## Step 1 — DOS-01 server cap + over-cap → pixel fallback (`internal/dom/dom.go`, `internal/dom/detect.go`)
- `dom.go`: add `const domSnapshotMaxBytes = 8 << 20` (8 MiB; ≥ Wikipedia 3.6 MB + margin; mirrors the client
  constant). Add pure predicate `snapshotOverCap(payload []byte) bool`. Add `Stats.SnapshotsOverCap`.
- Per-session over-cap flag via the established sync.Map pattern (mirrors `domDeflateNegotiated`):
  `domSnapshotOverCap sync.Map`, `overCapFlag(sid)`, exported `SnapshotOverCap(sid) bool` +
  `ForgetSnapshotOverCap(sid)`; the producer sets it, the detector reads it, `stop` deletes it.
- In `forward`, after `json.Marshal(group)`: if `snapshotOverCap(payload)` → set the flag, bump the stat,
  `log.Debug`, and `continue` (DROP — never deflate/send an over-cap snapshot; the marshaled bytes fall out of
  scope). Do NOT advance the REL-01 dedup hash.
- `detect.go`: add `NoGoSnapshotTooLarge NoGoClass = "snapshot-too-large"`.
- **Acceptance:** `internal/dom` unit test — `snapshotOverCap(3.6 MB)==false` / `snapshotOverCap(8 MiB+1)==true`
  (Wikipedia passes, bomb rejected); over-cap flag set/read/forget + per-session isolation.

## Step 2 — DOS-01 detector union (`internal/server/hybrid_fallback.go`)
- In `runHybridDetector`'s tick, BEFORE the (heavy) CDP `ClassifyNoGo`: if `dom.SnapshotOverCap(sess.ID)` →
  `reason = dom.NoGoSnapshotTooLarge`, `gate.observe(now, true)`, `continue`. Over-cap thus routes through the
  existing `contentGate` dwell/latch → `swapDomToPixel` (single F2-safe swap path).
- **Acceptance:** browser E2E — a self-contained fixture whose serialized DOM exceeds 8 MiB (one huge text node)
  falls back to pixel (`transport_fallback` reason `snapshot-too-large`, `dom.FellBackToPixel==true`,
  `!dom.HasLiveProducer`); a normal fixture does NOT fall back.

## Step 3 — DOS-01 client inflate bound (`web/dom-client.js`)
- Add `var DOM_SNAPSHOT_MAX_BYTES = 8 * 1024 * 1024;` (comment ties it to `internal/dom.domSnapshotMaxBytes`).
- Add `stats.snapshotOverCapAborts` (distinct falsifiable signal). Rewrite `inflateRaw` to pull from the
  `DecompressionStream` reader in a loop, accumulate cumulative bytes, and on `total > cap` bump
  `snapshotOverCapAborts`, `reader.cancel()`, and reject (→ `applySnapshot`'s `.catch` → `snapshotDecodeErrors`).
- **Acceptance:** browser E2E — a streamed bomb (compress-stream N≫cap zeros so the BUILDER stays tiny) fed to
  `applySnapshot(bomb,{enc:"deflate-raw"})` bumps `snapshotOverCapAborts`, does NOT apply the snapshot; a
  sub-cap payload does NOT bump `snapshotOverCapAborts` (no false abort below cap). `node --check`.

## Step 4 — DOS-02 non-blocking resnapshot limiter (`internal/server/dom_resnapshot_limiter.go`, `websocket.go`, `internal/config/config.go`)
- New `resnapshotLimiter` (lock-free token bucket): `newResnapshotLimiter(burst int, refill time.Duration)`,
  `allow() bool` = `allowAt(time.Now())`; `allowAt` refills for elapsed time (capped at burst), consumes a
  token if `>= 1`, else returns false immediately (NON-BLOCKING — no sleep/channel).
- `config.go`: add `Streaming.DomResnapshotBurst int` (default 8), validated `>= 1` fail-loud.
- `websocket.go`: create the per-connection limiter at `readLoop` top (`burst = cfg...Burst`, refill =
  `DomResnapshotInterval` or the 5s default). In the `dom_resnapshot` case, gate `dom.Resync` on
  `limiter.allow()`; over-budget → `s.log.Debug` drop, continue reading.
- **Acceptance:** (a) `internal/server` unit — flood → exactly `burst` allows then drops; refill after the
  window; cap (long idle ≤ burst, not unbounded); non-blocking (10⁴ `allow()` calls return ≪ any sleep budget).
  (b) extend `TestDOMResnapshotControlNoProducer` — a raw flood of `dom_resnapshot` does NOT wedge the readLoop
  (a following `select_transport` is still applied), proving non-blocking in the WIRED path.

## Step 5 — FIX-01 session-close on exit (`internal/session/manager.go`, `cmd/ssbp/main.go`)
- `manager.go`: add `func (m *Manager) CloseAll() int` — snapshot ids under the lock, `Close(id)` each outside
  the lock (Close takes the lock + is idempotent/nil-safe), return the count.
- `main.go`: in the shutdown branch, `if n := mgr.CloseAll(); n > 0 { logger.Info(...) }` BEFORE `mgr.Shutdown()`.
- **Acceptance:** (a) `internal/session` unit (fake launcher) — 3 sessions, `CloseAll()==3`, all deregistered +
  `Closed`. (b) real-browser (`requireChromium`, process isolation) — 2 sessions' Chromium pids alive, `CloseAll`,
  both pids dead + `countProcsUnder==0` + `List()` empty (the literal process-count check).

## Step 6 — FIX-02 IME composition UAT (`internal/server/dom_ime_test.go`)
- Browser E2E (`requireChromium`, DOM transport, self-contained `<input>` fixture): focus the SERVER input,
  dispatch a synthetic `compositionstart`→`compositionend` (data = `café 中文 🚀`) on the client document,
  assert `window.__ggIme.inserted` advanced AND `sess.Page` input value contains the composed text (round-trip).
- **Acceptance:** the UAT passes; `pgrep -fc chromium == 0` after.

## Step 7 — FIX-03 typed decision (SUMMARY record only)
- No code. Record a `decision` YAML block in `40-SUMMARY.md`: Service-Worker `/proxy` interception = REJECT
  (not INV-10-cleared: control-plane-origin surface expansion; no measured win: Phase-36 rewrite/compress CPU
  below tick resolution). Reaffirms `D-35-5`. Self-derived (pre-registered), NOT a `design_fork`.

## Step 8 — verify + handoff
- gofmt+vet clean on touched files; `node --check web/dom-client.js web/client.js`.
- `go test -race -p 1 ./...` (cgo) AND `CGO_ENABLED=0 go test -p 1 ./...` (nocgo) — both green; pixel smoke
  `TestTileBrowserPixelCorrectVsWSBinary` PASS both legs; `git diff --stat` shows NO pixel-transport file
  (main.go entrypoint excepted). Serial browser; `pgrep -fc chromium == 0` after.
- Author `40-SUMMARY.md`. Leave UNCOMMITTED.
