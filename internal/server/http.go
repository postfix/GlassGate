// Package server is the HTTP + WebSocket transport layer. It serves the thin
// client, mints and routes sessions, and upgrades WebSockets — delegating all
// session ownership to internal/session. It holds no browser handle directly.
package server

import (
	"crypto/rand"
	"encoding/base64"
	"log/slog"
	"net/http"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/internal/webrtc"
)

// Default WebSocket timing. Liveness is detected by the keepalive ping (a pong
// must arrive within pingTimeout); the read loop otherwise blocks on the
// connection context so an idle-but-alive client is never dropped.
const (
	defaultPingInterval = 30 * time.Second
	defaultWriteTimeout = 10 * time.Second
	defaultPingTimeout  = 10 * time.Second
	// defaultNavigateOverrunGrace is slack added on top of browser.NavTimeout
	// before navigateWithWatchdog logs a connect-time navigate as apparently
	// stuck (websocket.go). A field (not a bare const) so tests can shorten it,
	// matching the WebSocket timing fields below.
	defaultNavigateOverrunGrace = 15 * time.Second
)

// Server owns the route table and its collaborators.
type Server struct {
	mux *http.ServeMux
	mgr *session.Manager
	cfg config.Config
	log *slog.Logger

	// rtc mints per-session WebRTC engines and enforces the concurrent-session
	// cap (Phase 12/13). One per server; nil-safe callers shed to WS when a
	// session cannot start WebRTC (over cap, disabled, or cgo-free build).
	rtc *webrtc.Manager

	// DOM asset-proxy collaborators (ASSET-03/04, Phase 35). All three are built
	// once here and are DOM-transport-only (/proxy is inert on pixel sessions), so
	// they never touch the pixel path (INV-11). proxyClient is the shared
	// keep-alive client whose CheckRedirect re-applies the SSRF boundary per hop;
	// assetCache is the process-wide cookie-safe LRU; cookieCache amortizes the
	// per-asset page.Cookies() CDP round-trip.
	proxyClient *http.Client
	assetCache  *assetCache
	cookieCache *cookieCache

	// WebSocket timing (fields so tests can shorten them).
	pingInterval time.Duration
	writeTimeout time.Duration
	pingTimeout  time.Duration
	// navigateOverrunGrace is navigateWithWatchdog's slack past
	// browser.NavTimeout (websocket.go); a field for the same reason as the
	// WebSocket timing fields above.
	navigateOverrunGrace time.Duration

	// debugToken is an unguessable path segment gating the session-debug
	// panel (routes.go: /debug/{debugToken}/persistence, /debug/{debugToken}/).
	// Generated fresh every process start when config.DebugConfig.Enabled;
	// empty (and thus unreachable — no fixed "/debug/persistence" route ever
	// exists) when debug mode is off. This is NOT authentication — it is a
	// belt-and-suspenders raise from "reachable by anyone who can guess a
	// well-known path" to "reachable by anyone who can guess a 192-bit
	// value" for a credential-bearing endpoint (raw persisted cookies /
	// localStorage). Logged once at startup so the operator can copy the URL.
	debugToken string
}

// New constructs a Server and registers its routes.
func New(cfg config.Config, mgr *session.Manager, logger *slog.Logger) *Server {
	s := &Server{
		mux:                  http.NewServeMux(),
		mgr:                  mgr,
		cfg:                  cfg,
		log:                  logger,
		rtc:                  webrtc.NewManager(cfg.WebRTC.MaxSessions),
		pingInterval:         defaultPingInterval,
		writeTimeout:         defaultWriteTimeout,
		pingTimeout:          defaultPingTimeout,
		navigateOverrunGrace: defaultNavigateOverrunGrace,
		proxyClient:          newProxyClient(cfg),
		assetCache:           newAssetCache(cfg.AssetProxy.CacheMaxBytes),
		cookieCache:          newCookieCache(),
	}
	if cfg.Debug.Enabled {
		s.debugToken = newDebugToken()
		logger.Warn("debug panel enabled: exposes RAW persisted cookies/localStorage — treat this URL as a bearer credential, do not share it",
			slog.String("url", "http://"+cfg.Server.ListenAddr+"/debug/"+s.debugToken+"/"))
	}
	// One-time operator notice (CLIP-03 / D-27-clip04-fork Option 1): the operator
	// turned clipboard on, but the process-mode clipboard BRIDGE is INERT unless
	// isolation is "process" — under the default shared isolation the Chromium
	// process has a single process-global clipboard buffer, so seeding a paste would
	// leak across sessions (INV-07); copy-echo + the real-Ctrl+V paste are advertised
	// as unavailable (caps.clipboard=false). EXCEPTION: on the DOM transport paste-in
	// still works under shared (typed via insert_text, no clipboard buffer), so only
	// the copy-echo bridge is affected — downgrade the notice to Info there.
	if cfg.Clipboard.Enabled && !cfg.ClipboardEffective() {
		if cfg.Streaming.Transport == "dom" {
			logger.Info("clipboard bridge inert under shared isolation (copy-echo + process-mode real-Ctrl+V paste off, caps.clipboard=false); DOM-transport paste-in still WORKS (typed via insert_text). Use browser.isolation: process for the full bridge.",
				slog.String("isolation", cfg.Browser.Isolation))
		} else {
			logger.Warn("clipboard enabled but INERT under this isolation mode: the process-global clipboard buffer would leak a seeded paste across sessions (INV-07), so clipboard is advertised as unavailable (caps.clipboard=false) and no paste is dispatched — enable it with browser.isolation: process",
				slog.String("isolation", cfg.Browser.Isolation))
		}
	}
	s.routes()
	return s
}

// newDebugToken generates a fresh, unguessable path segment for the
// session-debug panel (24 bytes crypto/rand, base64url — 192 bits, the same
// generosity as session.newRestoreToken's 256-bit token). A new value every
// process start, never persisted, never logged anywhere but the one startup
// line in New.
func newDebugToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // crypto/rand never fails on Linux; ignore per stdlib guidance
	return base64.RawURLEncoding.EncodeToString(b)
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.mux
}
