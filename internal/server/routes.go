package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/postfix/GlassGate/web"
)

// sessionNewResponse is the JSON body returned by GET /session/new when the
// client requests application/json (SPEC §6.1). Field order matches the spec.
type sessionNewResponse struct {
	SessionID  string `json:"session_id"`
	BrowserURL string `json:"browser_url"`
}

// routes registers the Phase 1 route set on the mux using Go 1.22 method +
// wildcard patterns. The /debug/* endpoints arrive in Phase 2 with real
// sessions to list and kill.
func (s *Server) routes() {
	// Static assets (client.js, style.css) from the embedded web FS.
	static := http.FileServer(http.FS(web.FS))
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", static))

	s.mux.HandleFunc("GET /{$}", s.handleIndex)
	s.mux.HandleFunc("GET /session/new", s.handleSessionNew)
	s.mux.HandleFunc("GET /browser/{session_id}", s.handleBrowser)
	s.mux.HandleFunc("GET /ws/{session_id}", s.handleWS)
}

// handleIndex serves the landing page.
func (s *Server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	s.serveAsset(w, "index.html", "text/html; charset=utf-8")
}

// handleSessionNew mints a session and either redirects to /browser/{id} (303)
// or returns JSON when the client accepts application/json.
func (s *Server) handleSessionNew(w http.ResponseWriter, r *http.Request) {
	sess := s.mgr.Create()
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

// handleBrowser serves the thin client for a known session, else 404.
func (s *Server) handleBrowser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("session_id")
	if _, ok := s.mgr.Get(id); !ok {
		http.NotFound(w, r)
		return
	}
	s.serveAsset(w, "browser.html", "text/html; charset=utf-8")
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
