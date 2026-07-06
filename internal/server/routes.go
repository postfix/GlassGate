package server

import (
	"encoding/json"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/metrics"
	"github.com/postfix/GlassGate/web"
)

// browserTmpl is the thin-client page (browser.html) parsed as an html/template
// so the server injects per-deployment UI config as window.__ggConfig. It is an
// embedded asset fixed at build time, so a parse failure is a programmer error
// (template.Must panics, caught by any test that renders it).
var browserTmpl = template.Must(template.ParseFS(web.FS, "browser.html"))

// browserPageData is the browser.html template payload. UI is emitted into the
// page's window.__ggConfig by html/template's JS-context escaping (JSON).
type browserPageData struct {
	UI config.UIConfig
}

// sessionNewResponse is the JSON body returned by GET /session/new when the
// client requests application/json (SPEC §6.1). Field order matches the spec.
type sessionNewResponse struct {
	SessionID  string `json:"session_id"`
	BrowserURL string `json:"browser_url"`
}

// routes registers the route set on the mux using Go 1.22 method + wildcard
// patterns. Phase 2 adds the /debug/* endpoints (SESS-07) backed by real
// sessions.
func (s *Server) routes() {
	// Static assets (client.js, style.css) from the embedded web FS.
	static := http.FileServer(http.FS(web.FS))
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", static))

	s.mux.HandleFunc("GET /{$}", s.handleIndex)
	s.mux.HandleFunc("GET /session/new", s.handleSessionNew)
	s.mux.HandleFunc("GET /browser/{session_id}", s.handleBrowser)
	s.mux.HandleFunc("GET /ws/{session_id}", s.handleWS)
	s.mux.HandleFunc("GET /debug/sessions", s.handleDebugSessions)
	s.mux.HandleFunc("POST /debug/kill/{session_id}", s.handleDebugKill)
	// Performance metrics endpoint (Phase 8, D-02). Registered ONLY when the
	// config toggle is on; when off it is never registered, so a request to
	// /debug/metrics 404s and the default hot path is untouched.
	if s.cfg.Metrics.Enabled {
		s.mux.HandleFunc("GET /debug/metrics", s.handleDebugMetrics)
	}
}

// handleIndex is the kiosk entry point (SPEC §2): GET / creates a new session
// and redirects straight to /browser/{id} — no menu, no landing page. The site
// is fixed by --start-url (default https://www.bbc.com) and opens on launch.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	s.handleSessionNew(w, r)
}

// restoreTokenCookie carries the client-presented restore token (STORE-02): the
// opaque bearer the server issues and the client returns on /session/new to bind
// a new session to prior persisted state. Empty/absent -> a clean new session.
const restoreTokenCookie = "ggrt"

// handleSessionNew mints a session (launching its Chromium) and either redirects
// to /browser/{id} (303) or returns JSON when the client accepts
// application/json. A launch failure returns 500.
func (s *Server) handleSessionNew(w http.ResponseWriter, r *http.Request) {
	// Restore-token transport (STORE-02): the client presents its token via the
	// ggrt cookie; CreateWithToken binds the new session to prior persisted state
	// (unknown/absent -> a clean session with a fresh token). Persistence OFF ->
	// RestoreToken() is "" and no cookie is issued.
	var presented string
	if c, err := r.Cookie(restoreTokenCookie); err == nil {
		presented = c.Value
	}
	sess, err := s.mgr.CreateWithToken(presented)
	if err != nil {
		s.log.Error("session create failed", "err", err)
		http.Error(w, "failed to create session", http.StatusInternalServerError)
		return
	}
	// Issue the (minted-or-adopted) token back so the returning client presents it.
	if tok := sess.RestoreToken(); tok != "" {
		http.SetCookie(w, &http.Cookie{
			Name:     restoreTokenCookie,
			Value:    tok,
			Path:     "/",
			HttpOnly: true,
			Secure:   s.cfg.Persistence.CookieSecure,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(time.Duration(s.cfg.Persistence.TTL).Seconds()),
		})
	}
	browserURL := "/browser/" + sess.ID

	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(sessionNewResponse{
			SessionID:  sess.ID,
			BrowserURL: browserURL,
		}); err != nil {
			s.log.Error("encode session_new response failed", "err", err)
		}
		return
	}

	http.Redirect(w, r, browserURL, http.StatusSeeOther)
}

// handleBrowser serves the thin client for a known session, else 404. The page
// is rendered from browserTmpl so the operator's UI config (window.__ggConfig)
// is injected at load time — e.g. hiding the connection indicator.
func (s *Server) handleBrowser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("session_id")
	if _, ok := s.mgr.Get(id); !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := browserTmpl.Execute(w, browserPageData{UI: s.cfg.UI}); err != nil {
		s.log.Error("render browser page failed", "err", err)
	}
}

// serveAsset writes an embedded asset with the given content type.
func (s *Server) serveAsset(w http.ResponseWriter, name, contentType string) {
	data, err := web.FS.ReadFile(name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", contentType)
	if _, err := w.Write(data); err != nil {
		s.log.Error("write asset failed", "asset", name, "err", err)
	}
}

// debugSession is the JSON shape returned by GET /debug/sessions (SESS-07).
type debugSession struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	ProfileDir string    `json:"profile_dir"`
}

// handleDebugSessions lists the live sessions as JSON (SESS-07): id, timestamps,
// and profile dir for each.
func (s *Server) handleDebugSessions(w http.ResponseWriter, _ *http.Request) {
	sessions := s.mgr.List()
	out := make([]debugSession, 0, len(sessions))
	for _, sess := range sessions {
		out = append(out, debugSession{
			ID:         sess.ID,
			CreatedAt:  sess.CreatedAt,
			ExpiresAt:  sess.ExpiresAt,
			ProfileDir: sess.ProfileDir,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		s.log.Error("encode debug sessions failed", "err", err)
	}
}

// handleDebugKill force-closes one session (SESS-07): 200 {status:"killed"} if it
// existed, else 404. Close is idempotent, so a concurrent teardown is harmless.
func (s *Server) handleDebugKill(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("session_id")
	if _, ok := s.mgr.Get(id); !ok {
		http.NotFound(w, r)
		return
	}
	s.mgr.Close(id)
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{
		"status":     "killed",
		"session_id": id,
	}); err != nil {
		s.log.Error("encode debug kill response failed", "err", err)
	}
}

// debugMetrics is the JSON shape returned by GET /debug/metrics (Phase 8): the
// session id followed by the flattened per-session Snapshot (the embedded field
// is anonymous and untagged, so its fields promote to the top-level object).
type debugMetrics struct {
	SessionID string `json:"session_id"`
	metrics.Snapshot
}

// handleDebugMetrics lists per-session performance snapshots as JSON, mirroring
// handleDebugSessions. Snapshot computes percentiles off the hot path, so this
// scrape never perturbs the render loop. Registered only when metrics are on.
func (s *Server) handleDebugMetrics(w http.ResponseWriter, _ *http.Request) {
	sessions := s.mgr.List()
	out := make([]debugMetrics, 0, len(sessions))
	for _, sess := range sessions {
		out = append(out, debugMetrics{
			SessionID: sess.ID,
			Snapshot:  sess.Metrics().Snapshot(),
		})
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		s.log.Error("encode debug metrics failed", "err", err)
	}
}
