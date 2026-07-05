# STACK — GlassGate Go Library Stack

> Concrete, version-verified library stack for GlassGate, the server-side browser gateway (`github.com/postfix/GlassGate`, Go 1.26.0).
> Scope: the libraries and tools that implement `SPEC.md` §8 (Chromium flags), §9 (rendering), §11–13 (WebSocket protocol), §14 (components), §16 (logging), §17 (config).
> All versions and API names below were verified against the Go module proxy and each library's tagged source on **2026-07-05** — not from memory.

**Confidence: HIGH.** Every recommended version is proxy-confirmed and every CDP/`proto` symbol GlassGate needs was confirmed present in the pinned `go-rod/rod v0.116.2` source tree. The one MEDIUM-confidence area is operational (headful Chromium display handling on a truly headless host — see Development Tools), not a library-selection risk.

---

## Recommended Stack

| Technology | Version | Purpose | Why |
|---|---|---|---|
| **Go** | `1.26.0` | Language / toolchain | Prescribed. Ships `log/slog`, `net/http` ServeMux with method+wildcard routing (Go 1.22+), `min`/`max`/`clear`, mature generics — enough that the POC needs almost no framework. |
| **github.com/go-rod/rod** | `v0.116.2` | Chromium control via CDP | Spec-prescribed. Pure-Go, CGO-free CDP client with a complete generated `proto` package (full DevTools protocol surface), an ergonomic chainable high-level API, and built-in `leakless` process supervision so orphaned Chromium PIDs get reaped. Directly exposes every CDP call GlassGate needs (screencast, input, download behavior, device-metrics). |
| **github.com/coder/websocket** | `v1.8.15` | WebSocket transport (`/ws/{session_id}`) | Recommended over gorilla/stdlib. Context-first API (every read/write takes a `context.Context`, so timeouts/cancellation compose with session lifecycle), **zero external dependencies**, and a `Conn.Write`/`Conn.Writer` that *serializes internally* ("only one writer can be open at a time, multiple calls block until the previous is closed") instead of panicking. Ideal for one goroutine pushing binary JPEG frames while another emits JSON control messages. |
| **gopkg.in/yaml.v3** | `v3.0.1` | Parse `configs/ssbp.yaml` (§17) | The canonical Go YAML parser. Struct-tag decoding of the exact nested config in §17 (`server`/`browser`/`sessions`/`streaming`/`downloads`/`security`) with no extra machinery. |
| **stdlib `flag`** | (Go 1.26 stdlib) | CLI overrides (`--listen`, `--chromium`, `--headless`, `--allow-private-targets`) | Spec §17 wants "YAML file + a handful of CLI overrides." `flag` covers every documented override; parse YAML first, then let explicitly-set flags win. No dependency, no config framework. |
| **stdlib `log/slog`** | (Go 1.21+, in 1.26) | Structured event logging (§16) | The §16 events (`session_created`, `navigate_requested`, …) are attribute-bearing structured records — `slog.JSONHandler` with `slog.String("event", …)`, `slog.String("session_id", …)` produces exactly the `{"event":..,"session_id":..,"url":..,"ts":..}` shape shown in §16 with no third-party logger. |
| **github.com/oklog/ulid/v2** | `v2.1.1` | Session & download IDs (`s_01J…`, `dl_01J…`) | The spec IDs are ULIDs (Crockford base32, lexicographically sortable, timestamp-prefixed → the `01J…` prefix). This is the reference Go ULID library; prefix the encoded ULID with `s_`/`dl_` for the spec format. |

Module path (already fixed by the assignment): `module github.com/postfix/GlassGate`.

---

## Supporting Libraries

- **github.com/go-rod/rod/lib/launcher** (bundled with rod `v0.116.2`) — per-session Chromium launch. Verified builder methods:
  - `launcher.New()` → `*Launcher`
  - `.Bin(path string)` — point at `/usr/bin/chromium` (or `/usr/bin/google-chrome` via config).
  - `.UserDataDir(dir string)` — the **required** per-session `--user-data-dir=/tmp/ssbp/sessions/{id}/profile` (§8). Fresh dir per session ⇒ no shared cookies/localStorage/cache.
  - `.Headless(enable bool)` — spec default is `headless: false`; pass `false` for headful, `true` for `--headless=new`.
  - `.NoSandbox(enable bool)` — leave **off** by default (§8: "avoid disabling the sandbox unless required"); expose behind a dev flag for locked-down containers.
  - `.Leakless(enable bool)` — keep **on**; guarantees Chromium is killed if the Go process dies (backs §6.3 cleanup guarantees).
  - `.Set(flag flags.Flag, values ...string)` — arbitrary flags for the rest of §8 (`--no-first-run`, `--no-default-browser-check`, `--disable-dev-shm-usage`, `--window-size=1366,768`).
  - `.Launch()` / `.MustLaunch()` → control-URL string, then `rod.New().ControlURL(u).MustConnect()`.
- **github.com/go-rod/rod/lib/proto** (bundled) — the raw CDP surface. **Confirmed present** in `v0.116.2`:
  - *Screencast (rendering, §9/§14.5):* `PageStartScreencast{Format, Quality, MaxWidth, MaxHeight, EveryNthFrame}`, event `PageScreencastFrame{Data, Metadata, SessionID}` (+ `PageScreencastFrameMetadata`), `PageScreencastFrameAck{SessionID}`, `PageStopScreencast{}`. There is **no** high-level rod wrapper for screencast — subscribe with `page.EachEvent(func(e *proto.PageScreencastFrame){…})` and you **must** ack every frame (`proto.PageScreencastFrameAck{SessionID: e.SessionID}.Call(page)`) or Chromium stops emitting.
  - *Input (§12/§14.4):* `InputDispatchMouseEvent`, `InputDispatchKeyEvent`, `InputInsertText`, plus `InputDispatchWheelEvent` for §12.5 wheel. Use these raw calls (not `page.Mouse`/`page.Keyboard`) when you need exact client-canvas→viewport 1:1 coordinates (§14.4 coordinate rule).
  - *Download (§5/§14.6):* `BrowserSetDownloadBehavior{Behavior, DownloadPath, BrowserContextID}` with enum `BrowserSetDownloadBehaviorBehaviorAllowAndName` = `"allowAndName"` (also `Deny`/`Allow`/`Default`). Events `BrowserDownloadWillBegin{GUID, URL, SuggestedFilename, FrameID}` and `BrowserDownloadProgress{GUID, TotalBytes, ReceivedBytes, State}` where `State ∈ {inProgress, completed, canceled}`. These are on the **Browser** domain (`browser.EachEvent`), *not* the Page domain (Page-level download events are absent in this CDP rev). With `allowAndName`, Chromium saves each file named by its GUID into `DownloadPath` — the Download Manager maps GUID→final path and derives §5 metadata (filename from `SuggestedFilename`, size from `ReceivedBytes`, URL from the event). For `BLOCK_ALL_DOWNLOADS` set `Behavior: "deny"`.
  - *Viewport / resize (§9/§12.9):* `EmulationSetDeviceMetricsOverride{Width, Height, DeviceScaleFactor, Mobile}` — driven via the high-level helper `page.SetViewport(*proto.EmulationSetDeviceMetricsOverride)`.
- **rod high-level `*rod.Page` helpers** (bundled) — confirmed: `Navigate(url)`, `NavigateBack()`, `NavigateForward()`, `Reload()` (§12.10 back/forward/reload), `SetViewport(...)`, `InsertText(text)` (§12.8), and `page.Mouse` (`MoveTo`/`Down`/`Up`/`Scroll`/`Click`) / `page.Keyboard` (`Press`/`Release`/`Type`). Use these for convenience where 1:1 coordinate fidelity is not required; drop to `proto` for input where it is.
- **github.com/coder/websocket/wsjson** (bundled with coder/websocket) — `wsjson.Read`/`wsjson.Write` for the JSON control messages (§11 Option A, §12/§13). Binary JPEG frames go through `Conn.Write(ctx, websocket.MessageBinary, jpeg)` (§11 Option B).
- **github.com/ysmood/leakless** `v0.9.0` — transitive via rod; the process-cleanup engine behind `.Leakless(true)`. No direct import needed; called out because it is load-bearing for §6.3/§9-step-9 cleanup reliability.
- **stdlib only** for the rest of the components: `net/http` (§14.1 routing + WS upgrade handoff), `os`/`os.RemoveAll` (§8 profile dir create/delete), `net`/`net/netip` (§15 private-IP/CIDR blocking — parse target host, test against the §15 CIDR set with `netip.Prefix.Contains`), `crypto/rand` (ULID entropy source), `context`, `sync/atomic` (the `Session.Closed atomic.Bool` in §14.2), `time` (§7 timeouts).

---

## Development Tools

- **`go test`** (stdlib) — unit tests for URL normalization (§15), CIDR blocking, config precedence (YAML vs flag), ULID formatting. No test framework needed; table tests suffice for a POC.
- **`go vet`** (stdlib) — baseline correctness (struct-tag typos in the YAML config decode, printf mistakes in slog).
- **golangci-lint** `v2.12.2` — meta-linter (latest release as of 2026-07-05; note the **v2 config schema**, which differs from v1 `.golangci.yml`). Recommended enabled set for this POC: `govet`, `staticcheck`, `errcheck`, `ineffassign`, `unused`. Run manually — per the batch's no-overhead rule, not wired into every build.
- **Chromium** `149.0.7827.196` — already installed at `/usr/bin/chromium` (and `/usr/bin/google-chrome`). CDP surface at this rev matches the `proto` calls above (confirmed against the pinned rod tag).
- **Headful display on a headless host (MEDIUM confidence — operational):** SPEC §17 defaults `headless: false`. A headful Chromium needs an X display. This host currently reports `DISPLAY=:0` and has `Xvfb`/`xvfb-run` installed (`/usr/bin/Xvfb`, `/usr/bin/xvfb-run`), so headful works here today. For a portable/CI/truly-headless deployment, either (a) launch under `xvfb-run -a` (a real X server, keeps Chromium behaviorally "headful"), or (b) set `headless: true` so rod's launcher passes `--headless=new` (Chromium 149 supports the new headless mode, which does drive CDP screencast). **Recommendation:** default to `--headless=new` for the POC on servers (simplest, no X dependency) and keep `xvfb-run` documented as the fallback when a page misbehaves only in headless. Do not rely on `DISPLAY=:0` being present in other environments.
- **No CGO** — rod, coder/websocket, yaml.v3, and ulid are all pure Go; `CGO_ENABLED=0` static builds work, easing later containerization (§22).

---

## Alternatives Considered

| Choice | Alternative | Verdict |
|---|---|---|
| CDP client | **chromedp** `v0.15.1` (actively maintained, 2026-03) | Rejected only because spec prescribes rod, and rod fits better here: chainable API, `EachEvent` streaming that maps cleanly onto screencast, and bundled leakless supervision. chromedp uses a context/Action-list model and separate `cdproto` bindings — equally capable, but a larger adaptation for the streaming/input loop. Not deprecated; a legitimate second choice. |
| WebSocket | **gorilla/websocket** `v1.5.3` | Rejected as default. Mature and popular, but it **panics on concurrent writes** (`"concurrent write to websocket connection"` — confirmed in `conn.go`), forcing you to hand-build a single-writer mutex/goroutine. Its API is deadline-based rather than context-based, so it composes less cleanly with session-scoped `context`. Fine if you already funnel all writes through one goroutine (which GlassGate should anyway for frame backpressure), but coder/websocket gives that safety for free. |
| WebSocket | **stdlib `golang.org/x/net/websocket` / `net/http` alone** | Rejected. `x/net/websocket` is effectively frozen and lacks a good binary-message + context API; Go stdlib has no first-class WebSocket server. Not worth hand-rolling RFC 6455 for a POC. |
| Config | **spf13/viper** `v1.21.0` | Rejected for the POC. Viper is powerful (env, remote, live-reload, many formats) but pulls a large dependency tree and solves problems §17 does not have. `yaml.v3` + `flag` is ~40 lines and matches the exact "file + a few overrides" requirement. Revisit viper (or **knadh/koanf/v2** `v2.3.5`, a lighter modular alternative) only if config grows env/remote sources. |
| ID generation | **google/uuid (UUIDv7)** or **rs/xid** | Rejected. Both are reasonable sortable-ID libraries, but the spec literally shows ULIDs (`s_01J…`/`dl_01J…` — the `01J` is a ULID/UUIDv7-era Crockford-base32 timestamp prefix). `oklog/ulid/v2` yields exactly that textual form; UUIDv7 would render as hex-dashed, not `01J…`. |
| Logging | **rs/zerolog / uber/zap** | Rejected for the POC. Faster, but §16's handful of events don't need max-throughput logging; `log/slog` (stdlib) already emits the required JSON records. Keeps the dependency list minimal. |

---

## What NOT to Use

- **Do NOT use persistent Chrome user profiles / a shared `--user-data-dir`.** Spec §8 mandates an ephemeral per-session profile that is deleted on close. Reusing a profile leaks cookies/localStorage/cache across anonymous sessions and breaks the isolation premise.
- **Do NOT disable the Chromium sandbox by default** (`--no-sandbox` / `.NoSandbox(true)`). §8 says avoid it unless the environment forces it. Gate it behind an explicit dev flag; a disabled sandbox on a server that runs untrusted sites widens the blast radius (§4 already notes the server isn't yet isolated).
- **Do NOT depend on Page-domain download events** (`Page.downloadWillBegin`/`Page.downloadProgress`). They are deprecated/absent in this CDP rev — GlassGate's rod tag exposes only the **Browser**-domain `BrowserDownloadWillBegin`/`BrowserDownloadProgress`. Wiring to Page-level download events would silently never fire.
- **Do NOT skip the screencast frame ack.** Omitting `PageScreencastFrameAck` is the classic CDP screencast stall: Chromium throttles/stops emitting frames until outstanding frames are acknowledged. This is a protocol requirement, not an optimization.
- **Do NOT write to a `gorilla/websocket` connection from multiple goroutines** without your own serialization — it panics. (With coder/websocket the library serializes, but you still want a single writer goroutine for §14.5 frame-drop backpressure.)
- **Do NOT reach for viper/cobra/zap/a web framework** (gin/echo/fiber). The POC's routing (§14.1) is six routes on `net/http.ServeMux`; heavyweight frameworks add dependencies and cognitive load for zero POC benefit.
- **Do NOT block the frame path on WebSocket writes.** Push latest-frame-only through a size-1 channel / drop-if-busy (§14.5 backpressure rule) rather than buffering every screencast frame — "prefer responsiveness over perfect delivery."
- **Do NOT auto-forward downloads to the client.** Enforced by design, not a library choice, but the download stack (`allowAndName` + Browser events) must land files in the §8 quarantine dir and emit metadata only (§5).

---

## Version Compatibility

- **Go 1.26.0 ↔ all deps:** compatible. `go-rod/rod` declares `go 1.21`, `coder/websocket` `go 1.23`, `oklog/ulid/v2` `go 1.15`, `yaml.v3` no floor of concern — all well under 1.26. `log/slog` (needs ≥1.21) and `net/http` method+wildcard routing (needs ≥1.22) are satisfied by 1.26.
- **Dependency weight:** minimal. `coder/websocket v1.8.15` has an **empty require block (zero external deps)**. `oklog/ulid/v2`'s only require (`pborman/getopt`) is used solely by its CLI tool, not the importable library. `go-rod/rod` pulls only the `ysmood/*` support modules (`fetchup`, `goob`, `got`, `gotrace`, `gson`, `leakless`, `gop`). Total third-party footprint for the whole gateway is small.
- **coder/websocket import path:** the package was renamed from `nhooyr.io/websocket` to `github.com/coder/websocket` (at v1.8.11); use the `github.com/coder/websocket` path for all current versions including `v1.8.15`. Old tutorials referencing `nhooyr.io/websocket` describe the same library.
- **golangci-lint v2:** config uses the **v2 schema** (`version: "2"` in `.golangci.yml`); do not copy a v1 config. Tool version is independent of the module graph (installed binary), so it won't affect `go.mod`.
- **Chromium ↔ rod:** rod's `proto` package is generated from a specific CDP revision; the locally installed Chromium `149.0.7827.196` exposes all the calls used here (verified structurally). If you later bump Chromium far ahead of rod, prefer bumping rod in lockstep so `proto` stays in sync.
- **Rod cadence caveat:** `v0.116.2` is the latest tag but dates to 2024-07; rod tags slowly. It is current and stable for this CDP surface — pin it in `go.mod`, and re-run `go list -m -u github.com/go-rod/rod` before a later hardening pass in case a newer tag lands.

---

## Sources

All version lookups: Go module proxy `https://proxy.golang.org/<module>/@latest` and `/@v/list`, retrieved 2026-07-05.

| Claim | Source | Confidence |
|---|---|---|
| go-rod/rod latest = `v0.116.2` (2024-07-12); `@v/list` tail confirms it is the newest tag | `proxy.golang.org/github.com/go-rod/rod/@latest`, `/@v/list`; https://github.com/go-rod/rod | HIGH |
| rod `proto` screencast/input/download/emulation symbols exist as named | source at tag: `raw.githubusercontent.com/go-rod/rod/v0.116.2/lib/proto/{page,input,browser,emulation}.go` (grep-confirmed `PageStartScreencast`, `PageScreencastFrame`, `PageScreencastFrameAck`, `PageStopScreencast`, `InputDispatchMouseEvent`, `InputDispatchKeyEvent`, `InputInsertText`, `BrowserSetDownloadBehavior`+`…AllowAndName`, `BrowserDownloadWillBegin`, `BrowserDownloadProgress`, `EmulationSetDeviceMetricsOverride`) | HIGH |
| download events are on Browser domain (Page-domain absent) | grep of `lib/proto/page.go` at v0.116.2 shows no `PageDownloadWillBegin/Progress`; `lib/proto/browser.go` defines the `Browser*` events with `ProtoEvent()` = `"Browser.downloadWillBegin"`/`"Browser.downloadProgress"` | HIGH |
| launcher builder methods (`New`,`Bin`,`Headless`,`NoSandbox`,`Leakless`,`UserDataDir`,`Set`,`Launch`,`MustLaunch`) | `raw.githubusercontent.com/go-rod/rod/v0.116.2/lib/launcher/launcher.go` (grep-confirmed signatures) | HIGH |
| rod high-level helpers (`Navigate`,`NavigateBack`,`NavigateForward`,`Reload`,`SetViewport`,`InsertText`,`Mouse.*`,`Keyboard.*`) | `raw.githubusercontent.com/go-rod/rod/v0.116.2/{page.go,input.go}` | HIGH |
| coder/websocket latest = `v1.8.15` (2026-06-15); zero external deps | `proxy.golang.org/github.com/coder/websocket/@latest`; `raw.githubusercontent.com/coder/websocket/v1.8.15/go.mod` (empty require) | HIGH |
| coder/websocket serializes writers ("only one writer can be open at a time, multiple calls block") | `raw.githubusercontent.com/coder/websocket/v1.8.15/write.go` (`Writer` doc comment); README "Concurrent writes" | HIGH |
| coder/websocket renamed from nhooyr.io/websocket | https://github.com/coder/websocket README/migration notes | HIGH |
| gorilla/websocket latest = `v1.5.3`; panics on concurrent writes | `proxy.golang.org/github.com/gorilla/websocket/@latest`; `raw.githubusercontent.com/gorilla/websocket/v1.5.3/conn.go` (`panic("concurrent write to websocket connection")`) | HIGH |
| oklog/ulid/v2 latest = `v2.1.1`; declares `go 1.15` | `proxy.golang.org/github.com/oklog/ulid/v2/@latest`, `/@v/list`; `raw.githubusercontent.com/oklog/ulid/v2.1.1/go.mod` | HIGH |
| gopkg.in/yaml.v3 latest = `v3.0.1` | `proxy.golang.org/gopkg.in/yaml.v3/@latest` | HIGH |
| spf13/viper latest = `v1.21.0`; knadh/koanf/v2 = `v2.3.5` | `proxy.golang.org/github.com/spf13/viper/@latest`, `…/knadh/koanf/v2/@latest` | HIGH |
| chromedp latest = `v0.15.1` (actively maintained) | `proxy.golang.org/github.com/chromedp/chromedp/@latest` | HIGH |
| golangci-lint latest = `v2.12.2` | `api.github.com/repos/golangci/golangci-lint/releases/latest` (`tag_name`) | HIGH |
| Chromium installed = `149.0.7827.196`; Xvfb present (`/usr/bin/Xvfb`,`xvfb-run`); `DISPLAY=:0` on this host | local `chromium --version`, `which Xvfb xvfb-run`, `$DISPLAY` | HIGH |
| `log/slog` in stdlib since Go 1.21; `net/http` method+wildcard routing since Go 1.22 | https://pkg.go.dev/log/slog ; Go 1.22 release notes (routing) | HIGH |
| rod go.mod floor `go 1.21`, deps limited to `ysmood/*` | `raw.githubusercontent.com/go-rod/rod/v0.116.2/go.mod` | HIGH |
| Chromium 149 supports `--headless=new` | Chromium new-headless mode (default since ~M132); confirmed rev 149 present locally | MEDIUM |
