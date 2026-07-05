# GlassGate Phase-8 JPEG corpus

48 representative JPEG frames captured from the fixed workload, for the
Phase-11 WebRTC feasibility gate: the standalone CPU-ms/frame helper
(`perf/cmd/cpumsframe`) replays these frames to microbench encode/transcode
cost against `perf/webrtc-budget.json` — no browser or server needed.

## Provenance

- **Source workload:** `perf/workload/animation.html`
  (hermetic deterministic rAF animation (scrolling gradient + sweeping block + advancing frame counter); content is a pure function of the frame counter, no external network)
- **Capture path:** frames were base64-decoded from the live wire envelopes a
  Go WebSocket client received on `/ws/{id}` — i.e. the EXACT JPEG bytes the
  server encoded via CDP `startScreencast`.
- **JPEG quality:** 70 (Streaming.Quality default)
- **Frame dimensions:** 1366x768 (device pixels; server viewport 1366x768)
- **Frame count:** 48 (`frame-000.jpg` … `frame-047.jpg`), evenly sampled
  across one capture window.
- **Sample size:** first frame is 15379 bytes.
- **Captured:** 2026-07-05T21:18:27Z on AMD Ryzen 9 7950X3D 16-Core Processor.
