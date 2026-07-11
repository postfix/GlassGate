# rrweb vendored bundles — provenance

**Phase 31 (v6.0 DOM-transport feasibility gate) — THROWAWAY spike vendor.**
Pinned browser (UMD) bundles of rrweb 2.1.0, the DOM-transport anchor
(STACK.md, ARCHITECTURE.md). MIT-licensed. Vendored (not npm-installed) because
GlassGate ships a single static Go binary via `//go:embed` — these files are
embedded into the binary by `web/embed.go` and served under `/static/vendor/rrweb/`.

## Version

- **rrweb release:** 2.1.0
- **License:** MIT (see `LICENSE`; https://github.com/rrweb-io/rrweb)
- **Packages:** the split packages `@rrweb/record` (server-side inject) and
  `@rrweb/replay` (client-side rebuild) at 2.1.0. The umbrella `rrweb` package is
  deprecated per rrweb guide.md; the split UMD builds are the current browser bundles.

## Files (source URL + SHA-256, verified 2026-07-09)

| File | Source | SHA-256 |
|---|---|---|
| `record.min.js` | https://cdn.jsdelivr.net/npm/@rrweb/record@2.1.0/umd/record.min.js | `f163cc18876b6eabad0dab53ffdb988dc6cd3597494df83b651531eda3604f17` |
| `replay.min.js` | https://cdn.jsdelivr.net/npm/@rrweb/replay@2.1.0/umd/replay.min.js | `224fc36d219975f925455250766df8dfdebefea8793661a291e0b44fa6604698` |
| `replay.min.css` | https://cdn.jsdelivr.net/npm/@rrweb/replay@2.1.0/dist/style.min.css | `334d222824ebab92111f7db3231829847443a86ae26326cf4f68d5c5fdee40f9` |
| `LICENSE` | https://raw.githubusercontent.com/rrweb-io/rrweb/master/LICENSE | `e49e62397b603438476e0d6b5ca3b6e6d4f23a80594e596aff29ac04fa3e1b1c` |

## Exposed globals (verified against the downloaded bundles)

- `record.min.js` → UMD global **`rrwebRecord`**, with `rrwebRecord.record({emit})`
  the recorder entry point. Injected into the server-side page (`internal/dom`),
  mirroring the v5.0 clipboard-hook `EvalOnNewDocument` precedent.
- `replay.min.js` → UMD global **`rrwebReplay`**, with `rrwebReplay.Replayer`.
  The client (`web/dom-client.js`) drives it in **live mode**
  (`new Replayer([snapshot], {liveMode:true})` + `startLive()` + `addEvent()`),
  the StACK.md-sanctioned live-mirror entry point.

## Isolation posture (UI-02, day-one mandatory)

The `Replayer` rebuilds the DOM into an iframe it creates with
`sandbox="allow-same-origin"` — **no `allow-scripts`** (verified in the bundle).
That IS the `rebuildIntoSandboxedIframe` posture rrweb's README requires for
untrusted replay data: target-site JS never executes on the client. The
`allow-scripts` sandbox only appears on rrweb's `UNSAFE_replayCanvas` path, which
this spike does NOT enable. Full sanitization/CSP hardening is a deferred milestone
(enumerated in 31-SUMMARY.md), not built here.

## Throwaway note

This vendor exists to MEASURE the DOM transport at the Phase-31 gate. On a NO-GO
decision the whole spike branch (`anvil/phase-31-dom-transport-feasibility-gate`)
is dropped/parked; these bundles never reach `main`.
