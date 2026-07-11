// Package config loads GlassGate's typed configuration from built-in defaults,
// an optional YAML file, and explicitly-set CLI flags (SPEC §17).
//
// Precedence (lowest to highest): built-in defaults -> YAML file (if it exists)
// -> flags that were explicitly set on the command line. A missing config file
// is not an error; the server runs on defaults alone.
package config

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/postfix/GlassGate/internal/codec"

	"gopkg.in/yaml.v3"
)

// Duration is a time.Duration that decodes from a YAML string such as "10m" or
// "30s" via time.ParseDuration. The zero value is a zero duration.
type Duration time.Duration

// UnmarshalYAML parses a duration string ("10m", "60m", "30s") into d.
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var s string
	if err := node.Decode(&s); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

// String renders the duration in Go's canonical form.
func (d Duration) String() string { return time.Duration(d).String() }

// Config mirrors the SPEC §17 config file, one nested struct per top-level key.
type Config struct {
	Server      ServerConfig      `yaml:"server"`
	Browser     BrowserConfig     `yaml:"browser"`
	Sessions    SessionsConfig    `yaml:"sessions"`
	Streaming   StreamingConfig   `yaml:"streaming"`
	Downloads   DownloadsConfig   `yaml:"downloads"`
	Security    SecurityConfig    `yaml:"security"`
	Metrics     MetricsConfig     `yaml:"metrics"`
	AssetProxy  AssetProxyConfig  `yaml:"asset_proxy"`
	UI          UIConfig          `yaml:"ui"`
	WebRTC      WebRTCConfig      `yaml:"webrtc"`
	Persistence PersistenceConfig `yaml:"persistence"`
	Debug       DebugConfig       `yaml:"debug"`
	Clipboard   ClipboardConfig   `yaml:"clipboard"`
	// Insecure activates the DOM-ONLY KIOSK PROFILE (a deliberately reduced
	// posture, named to WARN the operator). When true it forces
	// streaming.transport="dom" and DISABLES all pixel fallback: the HYBRID-03
	// content-class DOM→pixel swap AND the DOS-01 over-cap swap are both off (an
	// over-cap DOM is DROPPED — the 8 MiB heap bound still holds — never
	// rendered), and the pixel-transport caps (binary/base64/tile/webrtc) are
	// NOT advertised, so no non-DOM mode exists for this session. Intended for a
	// trusted/non-hostile thin-client kiosk where ~all content is DOM-friendly
	// and Chromium memory matters: the DOM tier runs no CDP screencast, so the
	// session is lighter, and the default "shared" isolation keeps one ephemeral
	// per-session incognito context (still fully isolated — INV-07). The trade
	// the name warns about: NO-GO content (canvas/WebGL/<video>/closed-shadow)
	// renders degraded instead of failing safe to pixels, and the DOM
	// reconstruction attack surface is engaged for ALL content with no pixel
	// escape hatch. Off by default (the hardened fail-safe posture). Resolved at
	// Load (forces transport=dom; a conflicting explicit --transport is an error).
	Insecure bool `yaml:"insecure"`
}

// PersistenceConfig configures v3.0 session persistence (Phase 18). Persistence
// is OFF unless a key is resolvable (env GLASSGATE_PERSIST_KEY or KeyFile) — the
// default ephemeral posture (SPEC §4/§8). DBPath/TTL/MaxStates apply only when on.
type PersistenceConfig struct {
	DBPath    string   `yaml:"db_path"`
	KeyFile   string   `yaml:"key_file"`
	TTL       Duration `yaml:"ttl"` // 0 = no DB purge; but the ggrt cookie MaxAge=0 becomes a session cookie (browser-close-scoped), so set TTL>0 for a persistent cookie.
	MaxStates int      `yaml:"max_states"`
	// CookieSecure sets the Secure flag on the restore-token (ggrt) cookie. Off
	// by default for the http-localhost POC (a Secure cookie is dropped over
	// plain HTTP); production behind TLS MUST enable it so the bearer token is
	// never sent in cleartext (M4 / Phase-19 threat model).
	CookieSecure bool `yaml:"cookie_secure"`
}

// ServerConfig is the HTTP listener configuration + the kiosk start URL (SPEC §2:
// "kiosk mode that opens the defined by cmd flag site").
type ServerConfig struct {
	ListenAddr string `yaml:"listen_addr"`
	StartURL   string `yaml:"start_url"`
}

// BrowserConfig describes the per-session Chromium (consumed from Phase 2).
type BrowserConfig struct {
	ChromiumPath       string  `yaml:"chromium_path"`
	DefaultWidth       int     `yaml:"default_width"`
	DefaultHeight      int     `yaml:"default_height"`
	DefaultDeviceScale float64 `yaml:"default_device_scale"`
	Headless           bool    `yaml:"headless"`
	// NoSandbox disables the Chromium sandbox. Off by default (SPEC §8: keep the
	// sandbox on); enable only via the --no-sandbox dev flag on locked-down hosts.
	NoSandbox bool `yaml:"no_sandbox"`
	// Isolation selects the per-session browser isolation mechanism (ISO-01):
	// "shared" (default) — one long-lived Chromium process, one incognito
	// BrowserContext per session (resource-efficient); "process" — one dedicated
	// Chromium process per session with its own ephemeral --user-data-dir (the
	// v1.0/v2.0 model, stronger crash isolation). Validated at Load.
	Isolation string `yaml:"isolation"`
}

// SessionsConfig holds the session root directory and lifecycle timeouts.
type SessionsConfig struct {
	RootDir         string   `yaml:"root_dir"`
	IdleTimeout     Duration `yaml:"idle_timeout"`
	AbsoluteTimeout Duration `yaml:"absolute_timeout"`
	DisconnectGrace Duration `yaml:"disconnect_grace"`
	// SnapshotInterval is the cadence of the per-session periodic state snapshot
	// (v3.0 persistence, STATE-02) when a persistence Store is configured. It
	// bounds crash loss (last-snapshot-wins). Ignored when persistence is off.
	SnapshotInterval Duration `yaml:"snapshot_interval"`
}

// StreamingConfig describes the screencast parameters (consumed from Phase 4).
type StreamingConfig struct {
	Format             string `yaml:"format"`
	Quality            int    `yaml:"quality"`
	MaxFPS             int    `yaml:"max_fps"`
	DropFramesWhenSlow bool   `yaml:"drop_frames_when_slow"`
	// Transport selects the screencast wire format (XPORT-05). "tile" is the
	// shipped DEFAULT (v4.0/PERF-07): the dirty-tile transport, forced from
	// connect, coupling capture to near-lossless via CAP-01, with the Phase-24
	// adaptive detector handing sustained video off to WebRTC/VP8 and reverting
	// on settle. The WS family stays available via explicit config (the operator
	// escape hatch): "auto" (start on ws-base64, upgrade to ws-binary when the
	// client selects it), "ws-binary" (forced Option B from connect), or
	// "ws-base64" (forced Option A / the working fallback). Validated at Load; an
	// unknown value is a load error.
	Transport string `yaml:"transport"`
	// TileCaptureFormat is the CDP screencast capture format WHEN Transport is
	// "tile" (CAP-01): "png" (near-lossless, the Phase-21 validated default) or
	// "jpeg" (near-lossless jpeg at TileCaptureQuality, the acceptable fallback).
	// The <=256-colour classifier + lossless PNG tile path are meaningless on the
	// q70-precompressed WS capture, so the tile transport captures near-lossless;
	// WS-base64/WS-binary/WebRTC capture is UNCHANGED (q70 jpeg). Ignored unless
	// Transport is "tile". Validated at Load.
	TileCaptureFormat string `yaml:"tile_capture_format"`
	// TileCaptureQuality is the JPEG quality (1..100) used when TileCaptureFormat
	// is "jpeg" (near-lossless ~95). Ignored for png capture. Validated at Load.
	TileCaptureQuality int `yaml:"tile_capture_quality"`
	// TileLossyFormat is the per-tile lossy encoder for >256-colour (photo) tiles
	// (TILE-04): "jpeg" (stdlib q70, the pure-Go both-legs default) or "webp"
	// (optional cgo libwebp; a CGO_ENABLED=0 build silently falls back to jpeg).
	// The <=256-colour lossless path is always stdlib PNG. Validated at Load.
	TileLossyFormat string `yaml:"tile_lossy_format"`
	// TileRefreshFrames emits a full-tile refresh every N produced frames on the
	// tile transport (WIRE-05): it resets the diff baseline so any invisible
	// latest-wins mailbox drop self-heals within N frames (no single keyframe
	// whose loss stalls the stream). 0 disables the frame-count trigger. Ignored
	// unless Transport is "tile". Validated at Load (>= 0).
	TileRefreshFrames int `yaml:"tile_refresh_frames"`
	// TileRefreshInterval emits a full-tile refresh at least every T since the
	// last full frame on the tile transport (WIRE-05), the time-based counterpart
	// of TileRefreshFrames. 0 disables the time trigger. When both are 0 the tile
	// Sink emits full frames only on connect/navigation/resize. Ignored unless
	// Transport is "tile". Validated at Load (>= 0).
	TileRefreshInterval Duration `yaml:"tile_refresh_interval"`

	// DomResnapshotInterval forces a periodic full rrweb re-snapshot every T on
	// the "dom" transport (REL-01 self-heal): because the
	// control mailbox is lossy, a silently-dropped mutation permanently desyncs
	// the reconstructed mirror, so a full re-snapshot re-syncs the client within
	// one interval (the tile WIRE-05 self-heal discipline applied to DOM). 0 uses
	// the producer default (5s). Ignored unless Transport is "dom" — the opt-in
	// DOM transport (shipped v7.0 as a coexisting tier; ws-binary stays default).
	DomResnapshotInterval Duration `yaml:"dom_resnapshot_interval"`

	// DomDeflate gates payload-only raw-DEFLATE compression of the initial
	// dom_snapshot on the "dom" transport (LOAD-01, Phase 36):
	// when true the server advertises caps.domDeflate and — for a client that acks
	// support — the DOM producer compresses the dom_snapshot PAYLOAD (only, before
	// SendFrameEnvelope) so the client inflates it via DecompressionStream. It is
	// payload-only inside the producer: the shared FrameEnvelope + writePump are
	// NEVER touched, so every pixel path stays byte-for-byte unchanged (INV-11 /
	// D-v6.1-compress-payload-only). false disables the advertisement (the A/B
	// baseline + an operator escape hatch). Default true. Ignored unless Transport
	// is "dom"; an old client that never acks always receives uncompressed.
	DomDeflate bool `yaml:"dom_deflate"`

	// DomFallbackDwell is the HYBRID-03 (v7.0) hysteresis ENTER-dwell for the
	// automatic DOM→pixel fallback: how long the server-side NO-GO detector must
	// observe a NO-GO content class (canvas/WebGL, <video>, a viewport-dominating
	// cross-origin iframe, or a serializer-blind closed shadow subtree) CONTINUOUSLY
	// before the session swaps to the pixel transport. It is the boolean content-gate
	// dwell — deliberately SEPARATE from the video_mode_* (fps,area) dwells (red-team
	// F8): overloading those would couple a motion-typed, unconditionally-validated
	// knob to a content-class signal. The dwell + latch mean a borderline page never
	// flaps; NO-GO content is sticky (a <canvas> does not leave the page) so revert is
	// nav-only. Default 1.5s. Ignored unless Transport is "dom". Validated at Load
	// (> 0), same fail-loud discipline.
	DomFallbackDwell Duration `yaml:"dom_fallback_dwell"`

	// DomResnapshotBurst is the DOS-02 (SEC-v6.1-2) per-connection token-bucket
	// capacity for the client-driven dom_resnapshot -> dom.Resync recovery path on
	// the "dom" transport: the max Resync invocations a burst may drive
	// before the NON-BLOCKING limiter starts DROPPING (never sleeping/blocking) the
	// readLoop, which also serves select_transport/input/resize/webrtc-signaling (a
	// blocking limiter would stall all control+input under a resnapshot flood = a
	// self-inflicted DoS, red-team F7). Tokens refill one per DomResnapshotInterval
	// (or the 5s producer default). The legit REL-05 bounded/debounced drift
	// recovery (<=4 requests / 30s) stays well under the default 8, so a real client
	// is never limited; an adversarial flood is bounded to ~burst + elapsed/refill.
	// Default 8. Ignored unless Transport is "dom". Validated at Load (>= 1).
	DomResnapshotBurst int `yaml:"dom_resnapshot_burst"`

	// DomFallback gates the HYBRID-03 automatic CONTENT-CLASS DOM→pixel fallback on
	// the "dom" transport: when true (default) the server-side NO-GO detector
	// (internal/dom.ClassifyNoGo — canvas/WebGL, <video>, a viewport-dominating
	// cross-origin iframe, or a serializer-blind closed shadow subtree) transparently
	// swaps a DOM session to the pixel transport rather than serve a broken mirror.
	// Set false to KEEP a --transport dom session on the DOM tier even on such content
	// (degraded fidelity is then accepted by the operator — a canvas/video renders as a
	// blank/static box, a cross-origin embed as its inert placeholder). The DOS-01
	// over-cap snapshot memory guard is NOT gated by this flag: an >8 MiB serialized DOM
	// still swaps to pixel regardless, because that is a heap/DoS bound, not a fidelity
	// choice. Default true (preserves the v7.0 fail-safe posture). Ignored unless
	// Transport is "dom".
	DomFallback bool `yaml:"dom_fallback"`

	// --- Adaptive video-mode switch (ADAPT-01, Phase 24) ------------------------
	// When Transport is "tile" AND WebRTC is enabled, a per-session detector hands
	// the session off from the tile transport to WebRTC/VP8 on detected video
	// (sustained near-cap produced-FPS over a large changed-tile area) and reverts
	// on settle. Separate ENTER/EXIT thresholds + dwell times give hysteresis so a
	// bounded motion blip never switches and motion oscillating around a threshold
	// never flaps (KasmVNC enter/exit_video_encoding_mode). Inert on any other
	// transport, or when WebRTC is disabled. All validated at Load.
	//
	// VideoModeEnterFPS/ExitFPS are recent-window produced-FPS thresholds; the
	// defaults (10 enter / 4 exit) are tuned for the default 15 fps cap ("enter
	// near two-thirds of cap, exit once clearly settled") — adjust them if MaxFPS
	// changes. Enter MUST exceed exit (the hysteresis gap).
	VideoModeEnterFPS float64 `yaml:"video_mode_enter_fps"`
	VideoModeExitFPS  float64 `yaml:"video_mode_exit_fps"`
	// VideoModeEnterArea/ExitArea are changed-tile-area fractions in [0,1]
	// (changed tiles / total tiles). Defaults 0.5 enter / 0.15 exit derive from the
	// Phase-21 regime change-rates (idle 0%, partial-repaint ~8%, scroll ~87%,
	// navigate ~94%): a partial repaint stays on tile; only large sustained area
	// (real full-viewport video, or sustained scrolling) crosses enter. Enter MUST
	// exceed exit.
	VideoModeEnterArea float64 `yaml:"video_mode_enter_area"`
	VideoModeExitArea  float64 `yaml:"video_mode_exit_area"`
	// VideoModeEnterDwell is how long BOTH enter conditions must hold continuously
	// before handing off (default 1s — absorbs a transient spike / a scroll blip).
	// VideoModeExitDwell is how long an exit condition must hold before reverting
	// (default 2s — a momentary settle inside a video does not bounce back to tile;
	// mirrors the WIRE-05 refresh / WebRTC keyframe cadence).
	VideoModeEnterDwell Duration `yaml:"video_mode_enter_dwell"`
	VideoModeExitDwell  Duration `yaml:"video_mode_exit_dwell"`
}

// DownloadsConfig describes the download policy (consumed from a later phase).
type DownloadsConfig struct {
	Mode          string `yaml:"mode"`
	MaxFileSizeMB int    `yaml:"max_file_size_mb"`
}

// SecurityConfig holds the SSRF/scheme policy (consumed from a later phase).
type SecurityConfig struct {
	AllowPrivateTargets bool     `yaml:"allow_private_targets"`
	AllowedSchemes      []string `yaml:"allowed_schemes"`
}

// MetricsConfig toggles per-session performance instrumentation (Phase 8,
// PERF-01/02). Default OFF: with Enabled false the /debug/metrics endpoint is
// not registered and every session uses a no-op recorder, so the render hot
// path is untouched.
type MetricsConfig struct {
	Enabled bool `yaml:"enabled"`
}

// AssetProxyConfig tunes the DOM-transport subresource proxy (/proxy) server-side
// performance optimizations (ASSET-04). CacheEnabled gates BOTH the process-wide
// LRU asset cache AND the per-origin cookie-header amortization — the two
// ASSET-04 levers perf/domgate measures baseline->after. Default ON (an always-on
// sane default for the DOM /proxy path). The ASSET-03 security hardening (shared
// keep-alive client, per-hop redirect SSRF re-check, sniff-and-restrict empty
// Content-Type) is UNCONDITIONAL and is NOT gated by this flag. CacheMaxBytes is
// the LRU byte cap (default 64 MiB); a single subresource is at most
// proxyMaxBytes (1 MiB), so the cap bounds total cached-asset memory. Inert on
// every pixel transport (/proxy is DOM-transport-only).
type AssetProxyConfig struct {
	CacheEnabled  bool  `yaml:"cache_enabled"`
	CacheMaxBytes int64 `yaml:"cache_max_bytes"`
}

// ClipboardConfig toggles the transparent clipboard bridge (v5.0, CLIP-03).
// Enabled is the operator knob, default true. It is GATED by the isolation mode:
// clipboard is EFFECTIVE only under browser.isolation="process" (dedicated
// per-process clipboard buffers, proven ISOLATED by the CLIP-04 probe). Under the
// default "shared" isolation the incognito BrowserContexts share ONE process-
// global clipboard buffer (CLIP-04 gate result → design fork, resolved Option 1),
// so seeding a paste there would leak across sessions (INV-07). See
// Config.ClipboardEffective.
type ClipboardConfig struct {
	Enabled bool `yaml:"enabled"`
}

// ClipboardEffective reports whether the clipboard bridge is actually active
// (the effective-clipboard rule, D-27-clip04-fork Option 1): the operator knob
// is on AND the isolation mode gives independent per-session clipboard buffers.
// Only "process" isolation qualifies; under the default "shared" isolation the
// process-global clipboard buffer would leak a seed across sessions, so clipboard
// is inert (caps.clipboard=false, no grant, no seed, no paste dispatch),
// provably preserving INV-07. This is the single predicate the caps advertise,
// the readLoop paste gate, and the startup notice all read.
func (c Config) ClipboardEffective() bool {
	return c.Clipboard.Enabled && c.Browser.Isolation == "process"
}

// DebugConfig gates the credential-bearing session-debug surface
// (/debug/persistence + the /debug/ HTML panel, internal/server/routes.go):
// a raw view of each session's persisted BrowserState (cookies +
// localStorage), added for UAT so an operator can visually confirm
// persistence captured/restored real state. Off by default and requires
// explicit opt-in (--debug or debug.enabled: true) — unlike /debug/sessions
// and /debug/kill (which carry no credentials), this endpoint exposes exactly
// what internal/browserstate.BrowserState's own doc comment says MUST be
// encrypted at rest and MUST NOT be exposed to the client: enabling it is a
// deliberate, logged trade against that invariant for local debugging, never
// a default posture.
type DebugConfig struct {
	Enabled bool `yaml:"enabled"`
}

// UIConfig toggles thin-client display elements the server injects into the
// browser page (window.__ggConfig). ShowConnectionIndicator controls the
// top-left connection-status overlay (#status): on by default because it is
// genuinely useful (connecting/connected/disconnected feedback); set false to
// hide it for a chromeless kiosk.
type UIConfig struct {
	ShowConnectionIndicator bool `yaml:"show_connection_indicator" json:"showConnectionIndicator"`
}

// WebRTCConfig configures the server-side WebRTC media pipeline (Phase 12,
// RTC-02/RTC-03). Enabled turns the negotiated WebRTC path on (it coexists with
// the WS transport as the always-available fallback). BitrateKbps and
// KeyframeIntervalSec drive the per-session VP8 encoder; MaxSessions is the
// enforced concurrent-session cap (the Phase-11 gate value = 4);
// KeepaliveInterval is the static-page re-encode cadence that keeps a still
// page's RTP flow alive. CLI knobs (--webrtc, bitrate) land in Phase 13 (RTC-04).
type WebRTCConfig struct {
	Enabled             bool     `yaml:"enabled"`
	BitrateKbps         int      `yaml:"bitrate_kbps"`
	KeyframeIntervalSec int      `yaml:"keyframe_interval_sec"`
	MaxSessions         int      `yaml:"max_sessions"`
	KeepaliveInterval   Duration `yaml:"keepalive_interval"`
}

// Defaults returns the built-in configuration (the SPEC §17 defaults). The
// server is fully runnable from these values with no config file present.
func Defaults() Config {
	return Config{
		Server: ServerConfig{
			ListenAddr: "127.0.0.1:8080",
			StartURL:   "https://www.bbc.com",
		},
		Browser: BrowserConfig{
			ChromiumPath:       "/usr/bin/chromium",
			DefaultWidth:       1366,
			DefaultHeight:      768,
			DefaultDeviceScale: 1,
			Headless:           false,
			NoSandbox:          false,
			Isolation:          "shared",
		},
		Sessions: SessionsConfig{
			RootDir:          "/tmp/ssbp/sessions",
			IdleTimeout:      Duration(10 * time.Minute),
			AbsoluteTimeout:  Duration(60 * time.Minute),
			DisconnectGrace:  Duration(30 * time.Second),
			SnapshotInterval: Duration(30 * time.Second),
		},
		Streaming: StreamingConfig{
			Format:             "jpeg",
			Quality:            70,
			MaxFPS:             15,
			DropFramesWhenSlow: true,
			// v4.1: default to the ws-binary WS transport (operator UAT 2026-07-09,
			// docs/benches.md) — near-identical quality/bandwidth/jitter to tile for
			// browsing but far lower server CPU (~0.004 vs ~35 ms/frame marshal).
			// tile/auto/ws-base64 remain selectable via --transport. Supersedes
			// D-v4.0-transport-default (tile).
			Transport:          "ws-binary",
			TileCaptureFormat:  "png",
			TileCaptureQuality: 95,
			TileLossyFormat:    "jpeg",
			// Periodic full-tile refresh cadence (WIRE-05): every 60 frames OR 2s,
			// whichever comes first, so a dropped frame's staleness self-heals
			// within ~2s at 15fps. 2s mirrors the WebRTC keyframe interval.
			TileRefreshFrames:   60,
			TileRefreshInterval: Duration(2 * time.Second),
			// DOM transport (--transport dom, opt-in): periodic full
			// rrweb re-snapshot cadence for REL-01 self-heal. Inert on every pixel
			// transport.
			DomResnapshotInterval: Duration(5 * time.Second),
			// LOAD-01 (Phase 36): payload-only dom_snapshot raw-DEFLATE compression
			// on the dom transport, default ON. Inert on every pixel transport.
			DomDeflate: true,
			// HYBRID-03 (v7.0): the DOM→pixel automatic-fallback hysteresis dwell
			// (own knob, NOT the video_mode_* dwells). Inert on every pixel transport.
			DomFallbackDwell: Duration(1500 * time.Millisecond),
			// DOS-02 (v7.0): per-connection token-bucket capacity for the
			// dom_resnapshot recovery path (refill 1 per DomResnapshotInterval).
			// Inert on every pixel transport.
			DomResnapshotBurst: 8,
			// HYBRID-03 automatic content-class DOM→pixel fallback: ON by default
			// (the v7.0 fail-safe). --dom-fallback=false keeps a DOM session on the
			// DOM tier on NO-GO content; the DOS-01 over-cap memory guard still swaps.
			DomFallback: true,
			// Adaptive video-mode switch (ADAPT-01): hysteresis thresholds + dwell.
			// Enter on sustained near-cap FPS AND large changed-area; exit once
			// motion settles. Defaults tuned for the 15fps cap + Phase-21 regimes.
			VideoModeEnterFPS:   10,
			VideoModeExitFPS:    4,
			VideoModeEnterArea:  0.5,
			VideoModeExitArea:   0.15,
			VideoModeEnterDwell: Duration(1 * time.Second),
			VideoModeExitDwell:  Duration(2 * time.Second),
		},
		Downloads: DownloadsConfig{
			Mode:          "quarantine",
			MaxFileSizeMB: 100,
		},
		Security: SecurityConfig{
			AllowPrivateTargets: false,
			AllowedSchemes:      []string{"http", "https"},
		},
		Metrics: MetricsConfig{
			Enabled: false,
		},
		AssetProxy: AssetProxyConfig{
			CacheEnabled:  true,
			CacheMaxBytes: 64 << 20, // 64 MiB LRU byte cap for the DOM /proxy asset cache
		},
		UI: UIConfig{
			ShowConnectionIndicator: true,
		},
		// WebRTC bitrate: 6000kbps (raised from the Phase-11 gate's 2000kbps
		// incumbent — UAT finding, 2026-07-07, docs/benches.md "WebRTC bitrate
		// under sustained motion"). 2000kbps was tuned against a single-keyframe
		// quality sweep and looked optimal there, but never tested SUSTAINED
		// high-motion streaming (e.g. fast scrolling through a dense page):
		// live QP measurement showed 2000kbps quantizing ~39% harder during
		// active scroll than idle (avg QP ~70->~98), visible as real blockiness.
		// 6000kbps keeps scroll-period QP (~21) below the OLD idle-period QP
		// (~70) at ~3x the bandwidth cost during motion (bandwidth at idle is
		// close to unaffected, since the rate controller doesn't spend it when
		// content isn't changing).
		WebRTC: WebRTCConfig{
			// v4.1: WebRTC OFF by default (was true). Required so the ws-binary
			// default actually runs: caps.webrtc is advertised whenever transport
			// != "tile" and the client auto-negotiates it, which would otherwise
			// silently make WebRTC the active transport. Opt in with --webrtc=true
			// (or --transport auto). The VP8 pipeline + bitrate below are unchanged.
			Enabled:             false,
			BitrateKbps:         6000,
			KeyframeIntervalSec: 2,
			MaxSessions:         4,
			KeepaliveInterval:   Duration(time.Second),
		},
		Persistence: PersistenceConfig{
			DBPath:    "/tmp/ssbp/persist.db",
			KeyFile:   "",
			TTL:       Duration(24 * time.Hour),
			MaxStates: 1000,
		},
		Debug: DebugConfig{
			Enabled: false,
		},
		Clipboard: ClipboardConfig{
			Enabled: true,
		},
		Insecure: false,
	}
}

// Load resolves the configuration from args (typically os.Args[1:]). It starts
// from Defaults(), overlays the YAML file at --config when that file exists, and
// finally applies any flags that were explicitly set on the command line.
//
// Flags: --config, --listen, --chromium, --headless, --no-sandbox, --allow-private-targets, --start-url, --metrics, --transport, --debug.
func Load(args []string) (Config, error) {
	cfg := Defaults()

	fs := flag.NewFlagSet("ssbp", flag.ContinueOnError)
	configPath := fs.String("config", "configs/ssbp.yaml", "path to the YAML config file")
	listen := fs.String("listen", "", "HTTP listen address (host:port)")
	chromium := fs.String("chromium", "", "path to the Chromium binary")
	headless := fs.Bool("headless", false, "run Chromium headless")
	startURL := fs.String("start-url", "", "URL to open on session start (kiosk mode, default https://www.bbc.com)")
	allowPrivate := fs.Bool("allow-private-targets", false, "allow navigation to private/loopback IP ranges")
	noSandbox := fs.Bool("no-sandbox", false, "disable the Chromium sandbox (dev only; reduces isolation)")
	metricsEnabled := fs.Bool("metrics", false, "enable per-session performance metrics (/debug/metrics endpoint + session-end summary log)")
	transport := fs.String("transport", "", `screencast transport mode: "auto", "ws-binary", "ws-base64", "tile", or "dom" (dom = opt-in DOM transport, graduated v7.0; auto-falls back to pixels on rich-media/closed-shadow content; known gaps: docs/ARCHITECTURE.md "DOM Transport")`)
	codecFlag := fs.String("codec", "", `frame codec: "jpeg" or "webp" (webp requires a cgo build)`)
	quality := fs.Int("quality", 0, "encoder quality 1..100 (drives both CDP JPEG and WebP)")
	maxFPS := fs.Int("max-fps", 0, "max delivered frames per second (0 = no cap)")
	webrtcEnabled := fs.Bool("webrtc", false, "enable the negotiated WebRTC VP8 path (OFF by default; pass --webrtc to enable, --webrtc=false to force off — coexists with the WS fallback)")
	webrtcBitrate := fs.Int("webrtc-bitrate", 0, "WebRTC VP8 target bitrate in kbps")
	webrtcKeyframe := fs.Int("webrtc-keyframe-sec", 0, "WebRTC max seconds between keyframes")
	tileCaptureFormat := fs.String("tile-capture-format", "", `tile transport near-lossless capture format: "png" or "jpeg" (CAP-01)`)
	tileCaptureQuality := fs.Int("tile-capture-quality", 0, "tile transport near-lossless JPEG capture quality 1..100 (only when tile-capture-format is jpeg)")
	tileLossyFormat := fs.String("tile-lossy-format", "", `tile transport per-tile lossy encoder: "jpeg" or "webp" (webp needs cgo; falls back to jpeg in a cgo-free build)`)
	tileRefreshFrames := fs.Int("tile-refresh-frames", 0, "tile transport: emit a full-tile refresh every N frames (WIRE-05; 0 = off)")
	tileRefreshInterval := fs.Duration("tile-refresh-interval", 0, "tile transport: emit a full-tile refresh at least every T (WIRE-05; 0 = off)")
	videoModeEnterFPS := fs.Float64("video-mode-enter-fps", 0, "adaptive video-mode: recent-window produced-FPS to ENTER video (ADAPT-01; tile+webrtc only)")
	videoModeExitFPS := fs.Float64("video-mode-exit-fps", 0, "adaptive video-mode: recent-window produced-FPS below which to EXIT video (ADAPT-01)")
	videoModeEnterArea := fs.Float64("video-mode-enter-area", 0, "adaptive video-mode: changed-tile-area fraction 0..1 to ENTER video (ADAPT-01)")
	videoModeExitArea := fs.Float64("video-mode-exit-area", 0, "adaptive video-mode: changed-tile-area fraction below which to EXIT video (ADAPT-01)")
	videoModeEnterDwell := fs.Duration("video-mode-enter-dwell", 0, "adaptive video-mode: how long enter conditions must hold before hand-off (ADAPT-01)")
	videoModeExitDwell := fs.Duration("video-mode-exit-dwell", 0, "adaptive video-mode: how long an exit condition must hold before revert (ADAPT-01)")

	isolation := fs.String("isolation", "", `per-session browser isolation: "shared" (default) or "process"`)
	debugEnabled := fs.Bool("debug", false, "enable the credential-bearing session-debug panel (/debug/persistence, /debug/) — OFF by default, local debugging only")
	clipboardEnabled := fs.Bool("clipboard", true, "enable the transparent clipboard bridge (default on; EFFECTIVE only under browser.isolation=process — CLIP-03/CLIP-04)")
	domFallback := fs.Bool("dom-fallback", true, "dom transport: automatically fall back to the pixel transport on NO-GO content (canvas/video/cross-origin/closed-shadow); default on. Pass --dom-fallback=false to keep the DOM tier engaged on such content (the DOS-01 over-cap memory guard still swaps)")
	insecure := fs.Bool("insecure", false, "DOM-ONLY KIOSK PROFILE (reduced posture — the name warns the admin): force --transport dom and DISABLE all pixel fallback (content-class AND the DOS-01 over-cap swap — an over-cap DOM is dropped, never rendered); advertise no non-DOM transport. For a trusted/non-hostile low-memory thin-client kiosk only. Off by default (the hardened fail-safe). A conflicting explicit --transport (non-dom) is a load error")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	// Overlay YAML if the file exists. Absent file is not an error.
	if data, err := os.ReadFile(*configPath); err == nil {
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("parse config %s: %w", *configPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("read config %s: %w", *configPath, err)
	}

	// Explicitly-set flags win over defaults and YAML. flag.Visit only iterates
	// flags that were actually present on the command line.
	// Track whether --transport was explicitly set on the CLI so --insecure can
	// distinguish "force the dom profile" from a contradictory operator request.
	transportExplicit := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "listen":
			cfg.Server.ListenAddr = *listen
		case "chromium":
			cfg.Browser.ChromiumPath = *chromium
		case "headless":
			cfg.Browser.Headless = *headless
		case "allow-private-targets":
			cfg.Security.AllowPrivateTargets = *allowPrivate
		case "no-sandbox":
			cfg.Browser.NoSandbox = *noSandbox
		case "start-url":
			cfg.Server.StartURL = *startURL
		case "metrics":
			cfg.Metrics.Enabled = *metricsEnabled
		case "transport":
			cfg.Streaming.Transport = *transport
			transportExplicit = true
		case "codec":
			cfg.Streaming.Format = *codecFlag
		case "quality":
			cfg.Streaming.Quality = *quality
		case "max-fps":
			cfg.Streaming.MaxFPS = *maxFPS
		case "tile-capture-format":
			cfg.Streaming.TileCaptureFormat = *tileCaptureFormat
		case "tile-capture-quality":
			cfg.Streaming.TileCaptureQuality = *tileCaptureQuality
		case "tile-lossy-format":
			cfg.Streaming.TileLossyFormat = *tileLossyFormat
		case "tile-refresh-frames":
			cfg.Streaming.TileRefreshFrames = *tileRefreshFrames
		case "tile-refresh-interval":
			cfg.Streaming.TileRefreshInterval = Duration(*tileRefreshInterval)
		case "video-mode-enter-fps":
			cfg.Streaming.VideoModeEnterFPS = *videoModeEnterFPS
		case "video-mode-exit-fps":
			cfg.Streaming.VideoModeExitFPS = *videoModeExitFPS
		case "video-mode-enter-area":
			cfg.Streaming.VideoModeEnterArea = *videoModeEnterArea
		case "video-mode-exit-area":
			cfg.Streaming.VideoModeExitArea = *videoModeExitArea
		case "video-mode-enter-dwell":
			cfg.Streaming.VideoModeEnterDwell = Duration(*videoModeEnterDwell)
		case "video-mode-exit-dwell":
			cfg.Streaming.VideoModeExitDwell = Duration(*videoModeExitDwell)
		case "webrtc":
			cfg.WebRTC.Enabled = *webrtcEnabled
		case "webrtc-bitrate":
			cfg.WebRTC.BitrateKbps = *webrtcBitrate
		case "webrtc-keyframe-sec":
			cfg.WebRTC.KeyframeIntervalSec = *webrtcKeyframe
		case "isolation":
			cfg.Browser.Isolation = *isolation
		case "debug":
			cfg.Debug.Enabled = *debugEnabled
		case "clipboard":
			cfg.Clipboard.Enabled = *clipboardEnabled
		case "dom-fallback":
			cfg.Streaming.DomFallback = *domFallback
		case "insecure":
			cfg.Insecure = *insecure
		}
	})

	// --insecure selects the DOM-ONLY kiosk profile, which IS the dom transport:
	// force transport=dom. A conflicting EXPLICIT --transport (non-dom) is a load
	// error (fail loud — the operator gave two contradictory instructions);
	// otherwise (unset, YAML, or the default) --insecure wins and forces dom,
	// consistent with CLI-over-YAML precedence. The reduced-posture consequences
	// (no pixel fallback, no non-DOM caps) are applied at their consumption sites
	// (server.handleWS caps, startHybridDetector), gated on cfg.Insecure.
	if cfg.Insecure && cfg.Streaming.Transport != "dom" {
		if transportExplicit {
			return Config{}, fmt.Errorf("--insecure is the DOM-only profile and requires the dom transport, but --transport %q was set: drop one", cfg.Streaming.Transport)
		}
		cfg.Streaming.Transport = "dom"
	}

	// Validate the transport mode after all overlays (default->YAML->flag).
	// Unlike the wire-level caps handshake (deliberately liberal / forward-
	// compatible), this operator-facing config surface fails loud on a typo
	// rather than silently degrading — a mistyped --transport should not
	// quietly fall back to auto.
	switch cfg.Streaming.Transport {
	case "auto", "ws-binary", "ws-base64", "tile", "dom":
	default:
		return Config{}, fmt.Errorf("invalid streaming.transport %q: want auto, ws-binary, ws-base64, tile, or dom", cfg.Streaming.Transport)
	}

	// Validate the tile transport knobs after all overlays, same fail-loud
	// discipline. These are inert unless Transport is "tile" (like the WebRTC
	// knobs when WebRTC is off), but a typo is still an operator error. Unlike
	// the frame codec, "webp" is accepted in a cgo-free build here: the tile
	// lossy path silently falls back to stdlib JPEG (encode_nowebp.go), so it is
	// never a hard failure — the tile transport streams in both legs.
	switch cfg.Streaming.TileCaptureFormat {
	case "png", "jpeg":
	default:
		return Config{}, fmt.Errorf("invalid streaming.tile_capture_format %q: want png or jpeg", cfg.Streaming.TileCaptureFormat)
	}
	if cfg.Streaming.TileCaptureQuality < 1 || cfg.Streaming.TileCaptureQuality > 100 {
		return Config{}, fmt.Errorf("invalid streaming.tile_capture_quality %d: want 1..100", cfg.Streaming.TileCaptureQuality)
	}
	switch cfg.Streaming.TileLossyFormat {
	case "jpeg", "webp":
	default:
		return Config{}, fmt.Errorf("invalid streaming.tile_lossy_format %q: want jpeg or webp", cfg.Streaming.TileLossyFormat)
	}
	// Refresh cadence knobs: 0 means the trigger is off (both off = full frames
	// only on connect/nav/resize), so only a NEGATIVE value is an operator error.
	if cfg.Streaming.TileRefreshFrames < 0 {
		return Config{}, fmt.Errorf("invalid streaming.tile_refresh_frames %d: want >= 0 (0 = off)", cfg.Streaming.TileRefreshFrames)
	}
	if cfg.Streaming.TileRefreshInterval < 0 {
		return Config{}, fmt.Errorf("invalid streaming.tile_refresh_interval %s: want >= 0 (0 = off)", time.Duration(cfg.Streaming.TileRefreshInterval))
	}

	// Validate the adaptive video-mode thresholds, same fail-loud discipline. The
	// hysteresis contract REQUIRES enter > exit for both FPS and area (a separated
	// enter/exit band is the whole anti-flap mechanism); dwell times must be > 0 so
	// a switch always requires a sustained interval; area fractions live in [0,1].
	// Inert unless Transport is "tile" AND WebRTC is enabled, but a nonsensical
	// value is still an operator error.
	if cfg.Streaming.VideoModeEnterArea < 0 || cfg.Streaming.VideoModeEnterArea > 1 {
		return Config{}, fmt.Errorf("invalid streaming.video_mode_enter_area %v: want 0..1", cfg.Streaming.VideoModeEnterArea)
	}
	if cfg.Streaming.VideoModeExitArea < 0 || cfg.Streaming.VideoModeExitArea > 1 {
		return Config{}, fmt.Errorf("invalid streaming.video_mode_exit_area %v: want 0..1", cfg.Streaming.VideoModeExitArea)
	}
	if cfg.Streaming.VideoModeEnterFPS <= cfg.Streaming.VideoModeExitFPS {
		return Config{}, fmt.Errorf("invalid streaming.video_mode_enter_fps %v: want > video_mode_exit_fps %v (hysteresis gap)", cfg.Streaming.VideoModeEnterFPS, cfg.Streaming.VideoModeExitFPS)
	}
	if cfg.Streaming.VideoModeEnterArea <= cfg.Streaming.VideoModeExitArea {
		return Config{}, fmt.Errorf("invalid streaming.video_mode_enter_area %v: want > video_mode_exit_area %v (hysteresis gap)", cfg.Streaming.VideoModeEnterArea, cfg.Streaming.VideoModeExitArea)
	}
	if cfg.Streaming.VideoModeEnterDwell <= 0 {
		return Config{}, fmt.Errorf("invalid streaming.video_mode_enter_dwell %s: want > 0", time.Duration(cfg.Streaming.VideoModeEnterDwell))
	}
	if cfg.Streaming.VideoModeExitDwell <= 0 {
		return Config{}, fmt.Errorf("invalid streaming.video_mode_exit_dwell %s: want > 0", time.Duration(cfg.Streaming.VideoModeExitDwell))
	}

	// Validate the HYBRID-03 DOM→pixel fallback dwell, same fail-loud discipline.
	// Inert unless Transport is "dom", but a nonsensical (<=0) dwell would disable
	// the anti-flap latch, so it is an operator error.
	if cfg.Streaming.DomFallbackDwell <= 0 {
		return Config{}, fmt.Errorf("invalid streaming.dom_fallback_dwell %s: want > 0", time.Duration(cfg.Streaming.DomFallbackDwell))
	}

	// Validate the DOS-02 dom_resnapshot burst, same fail-loud discipline. Inert
	// unless Transport is "dom", but a nonsensical (< 1) burst would drop EVERY
	// client-driven drift recovery (breaking REL-05 self-heal), so it is an
	// operator error.
	if cfg.Streaming.DomResnapshotBurst < 1 {
		return Config{}, fmt.Errorf("invalid streaming.dom_resnapshot_burst %d: want >= 1", cfg.Streaming.DomResnapshotBurst)
	}

	// Validate the frame codec after all overlays, same fail-loud discipline as
	// transport: an unknown codec, or "webp" in a cgo-free build, is a load error
	// (never a silent fallback). The available set is build-dependent — "webp" is
	// present only when this binary was built with cgo (system libwebp).
	if _, ok := codec.Lookup(cfg.Streaming.Format); !ok {
		if cfg.Streaming.Format == "webp" {
			return Config{}, fmt.Errorf("streaming.format %q requires a cgo build with libwebp (this binary is cgo-free); available codecs are %v", cfg.Streaming.Format, codec.Available())
		}
		return Config{}, fmt.Errorf("invalid streaming.format %q: available codecs are %v", cfg.Streaming.Format, codec.Available())
	}

	// Validate the WebRTC config after all overlays, same fail-loud discipline
	// as transport/codec: these bound the per-session encoder and the enforced
	// concurrent-session cap, so a nonsensical value (0 sessions, 0 bitrate) is
	// an operator error, not a silent default.
	if cfg.WebRTC.MaxSessions < 1 {
		return Config{}, fmt.Errorf("invalid webrtc.max_sessions %d: want >= 1", cfg.WebRTC.MaxSessions)
	}
	if cfg.WebRTC.BitrateKbps < 1 {
		return Config{}, fmt.Errorf("invalid webrtc.bitrate_kbps %d: want >= 1", cfg.WebRTC.BitrateKbps)
	}
	if cfg.WebRTC.KeyframeIntervalSec < 1 {
		return Config{}, fmt.Errorf("invalid webrtc.keyframe_interval_sec %d: want >= 1", cfg.WebRTC.KeyframeIntervalSec)
	}
	if cfg.WebRTC.KeepaliveInterval <= 0 {
		return Config{}, fmt.Errorf("invalid webrtc.keepalive_interval %s: want > 0", time.Duration(cfg.WebRTC.KeepaliveInterval))
	}

	// Validate the isolation mechanism after all overlays, same fail-loud
	// discipline as transport/codec: an unknown value is an operator error, not
	// a silent fallback to the resource-heavy or resource-light default.
	switch cfg.Browser.Isolation {
	case "shared", "process":
	default:
		return Config{}, fmt.Errorf("invalid browser.isolation %q: want shared or process", cfg.Browser.Isolation)
	}

	return cfg, nil
}
