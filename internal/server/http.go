// Package server is the HTTP + WebSocket transport layer. It serves the thin
// client, mints and routes sessions, and upgrades WebSockets — delegating all
// session ownership to internal/session. It holds no browser handle directly.
package server

import (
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

	// WebSocket timing (fields so tests can shorten them).
	pingInterval time.Duration
	writeTimeout time.Duration
	pingTimeout  time.Duration
}

// New constructs a Server and registers its routes.
func New(cfg config.Config, mgr *session.Manager, logger *slog.Logger) *Server {
	s := &Server{
		mux:          http.NewServeMux(),
		mgr:          mgr,
		cfg:          cfg,
		log:          logger,
		rtc:          webrtc.NewManager(cfg.WebRTC.MaxSessions),
		pingInterval: defaultPingInterval,
		writeTimeout: defaultWriteTimeout,
		pingTimeout:  defaultPingTimeout,
	}
	s.routes()
	return s
}

// Handler returns the root HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.mux
}
