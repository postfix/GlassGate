---
phase: "04"
name: "Rendering Pipeline"
created: 2026-07-05
author: architect
responsible: architect
artifact_kind: context
status: locked
phase_type: implementation
hard_bar: false
security_relevant: false
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/research/ARCHITECTURE.md
  - .planning/research/PITFALLS.md
  - SPEC.md
---

# Phase 4: Rendering Pipeline - Context

**Goal:** The user sees the live remote page in the canvas via CDP screencast, with
**mandatory frame acknowledgement**, an FPS cap, and drop-latest backpressure so the
server stays responsive and bounded under a slow client.

**Contract (Hoare):**
`{P: session owns a live guarded page (Phases 2-3); WS single-writer pump exists}` →
`{Q: on connect the server starts a CDP screencast; every frame is acked so the
stream keeps flowing; frames reach the client as base64 JPEG and render in the canvas,
updating after navigation; a 1-slot latest-wins frame channel + FPS cap keep the
producer non-blocking and memory bounded under a slow client.}`

**Requirements delivered:** STREAM-01, STREAM-02, STREAM-03.

## Decisions

- **Frame source (`internal/stream/screencast.go`):** `proto.PageStartScreencast{Format: Jpeg, Quality: &cfg.Streaming.Quality, EveryNthFrame: &n}` where `n` derives from `cfg.Streaming.MaxFPS` (native ~60fps → skip frames to approximate the cap). Subscribe with `page.EachEvent(func(e *proto.PageScreencastFrame){...})`.
- **MANDATORY ack (Pitfall 2):** for every received `PageScreencastFrame`, call `proto.PageScreencastFrameAck{SessionID: e.SessionID}.Call(page)` — omitting it stalls Chromium after ~1 frame. Ack is the first thing the handler does.
- **Frame transport (Option A, SPEC §11):** the CDP frame `Data` is ALREADY base64; wrap it as JSON text `{"type":"frame","seq":N,"format":"jpeg","width":W,"height":H,"data":<base64>}` (no re-encode). Option B (binary) is v2.
- **Backpressure — separate 1-slot latest-wins frame channel (§14.5):** add `frames chan []byte` (capacity 1) + `SendFrame([]byte)` (latest-wins: on full, drain then enqueue — always keep newest) + `Frames() <-chan []byte` to `Session`. The **write pump selects over BOTH** the control mailbox (`out`, drop-oldest cap 16) AND `frames` — one goroutine, still the single writer. Frames never starve or drop control messages, and a slow socket only ever drops stale frames (never blocks the screencast producer). "Prefer responsiveness over perfect delivery."
- **Lifecycle:** start the screencast when the WS connects (client is watching) using the session's page; store the stop func on the session; `PageStopScreencast` + unsubscribe on Close. Frame `seq` is a per-session counter.
- **Client (`web/client.js`):** on a `frame` message, draw via `new Image(); img.onload = () => ctx.drawImage(img,0,0)` with `img.src = "data:image/jpeg;base64," + data`; size the canvas to the frame width/height. Still NO remote-HTML injection (image only).
- **Headless screencast:** `--headless=new` (Chromium 149) drives CDP screencast; verification launches headless. If headless yields zero frames on this host, fall back to `xvfb-run` headful (documented) — but headless-new is expected to work.

## Discretion Areas
- Exact `EveryNthFrame`/rate-limit math for the FPS cap; whether to add a time-based gate in addition to EveryNthFrame.
- Whether to start screencast on connect vs. after first navigation (connect is fine; about:blank renders).
- `EachEvent` stop mechanism (returned wait func / a done channel).
- Frame-channel drain implementation detail (same drop-oldest idiom as control).

## Deferred Ideas
- Option B binary frame transport → v2.
- Adaptive quality/FPS → out of scope.

## Verification (QA, real Chromium headless)
- `go build/vet/test -race` clean; browser tests skip-if-absent, time-bounded.
- **Ack-keeps-stream-alive (the key test):** start a screencast on a navigated page; assert **≥ N frames** (e.g. ≥5) arrive over ~2s. Without the ack this stalls at ~1 frame, so a sustained frame count proves the ack is wired.
- **Frame updates after navigation:** navigating changes the frames (content differs / frames continue).
- **Slow-consumer backpressure:** with a consumer that never drains, `SendFrame` never blocks and the frame channel stays at capacity 1 (latest-wins) — producer unblocked, memory bounded.
- Client renders frames into the canvas (manual/smoke: a `frame` message draws an image).
