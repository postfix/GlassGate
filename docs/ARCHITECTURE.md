# GlassGate — Architecture

GlassGate is a proof-of-concept **server-side browser gateway**: the target website
runs inside server-side Chromium (controlled by Go via [Rod](https://github.com/go-rod/rod)/CDP);
the local user browser is a thin terminal that receives rendered JPEG frames over a
WebSocket and forwards input back. The target site's JavaScript, cookies, storage,
and downloads never touch the client.

> **POC, not a production security boundary** (SPEC §7). One server, localhost/trusted
> network, anonymous ephemeral sessions.

## Components

```
cmd/ssbp/         composition root: config → logger → manager → server → graceful shutdown
internal/
  config/         YAML + CLI flag config (SPEC §17); precedence: defaults → YAML → flags
  log/            slog JSON structured logging (SPEC §16)
  server/         HTTP routes (stdlib ServeMux 1.22) + WebSocket (coder/websocket, single-writer pump)
  session/        session registry + lifecycle: Create (launch), Close (kill+delete), sweeper (idle/absolute/grace), orphan sweep
  browser/        Rod/CDP: launcher (per-session isolated Chromium), navigation, SSRF guard (HijackRequests), download wiring
  stream/         CDP screencast pipeline: frame-ack, FPS cap, latest-wins backpressure
  input/          raw CDP input: mouse, keyboard (insert_text for non-US), resize
  download/       Browser-domain download manager: quarantine/block, metadata-only
  security/       URL normalization + scheme allow-list + private-IP/SSRF classification
web/              thin client (go:embed): index.html, browser.html, client.js, style.css
configs/          default ssbp.yaml (SPEC §17)
```

## Data flow

```
Client → WebSocket → server read-loop → session.Input/Navigate → internal/browser → CDP → Chromium
Chromium → CDP screencast → stream.Start → session.SendFrame → write pump → WebSocket → canvas
Chromium download → Browser-domain event → download.Manager → session.Send → WebSocket → #downloads panel
```

## Key invariants

1. **WebSocket single-writer**: exactly one goroutine (the write pump) writes each connection; frames + control + ping all serialize through it (Pitfall 3).
2. **Screencast frame-ack is mandatory**: every `PageScreencastFrame` is acked first or Chromium stalls (Pitfall 2).
3. **SSRF enforced in the browser path** (not a Go dialer guard): Rod `HijackRequests` intercepts every request — top-level, sub-resource, redirect — and blocks private/metadata IPs (Pitfall 6, decision D3-ssrf).
4. **Downloads never auto-forward**: no HTTP route serves file content; only WS metadata.
5. **Per-session isolation**: ephemeral `--user-data-dir`, deleted on close; no shared cookies/storage/cache.
6. **Idempotent teardown**: `Close` via `Closed.CompareAndSwap`; all six termination triggers route through it.

## Stack

Go 1.26 · `go-rod/rod v0.116.2` · `coder/websocket v1.8.15` · `yaml.v3` · `oklog/ulid/v2` · stdlib `flag`+`slog`+`net/http`. See `.planning/research/STACK.md`.

## Accepted POC limitations

SSRF DNS-rebinding TOCTOU · WS origin check disabled · no audio/WebRTC · no file upload · no clipboard sync · no multi-tab · no crash recovery · no server-compromise isolation. See SPEC §21 and `.planning/MILESTONE-AUDIT.md`.