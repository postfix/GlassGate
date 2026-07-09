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
// page's window.__ggConfig by html/template's JS-context escaping (JSON), and
// Transport tells the client which wire format the operator selected so a
// tile-configured client selects the tile transport on the caps handshake
// (WIRE-03).
type browserPageData struct {
	UI        config.UIConfig
	Transport string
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
	// EXPERIMENTAL Phase-31 DOM-transport asset proxy (ASSET-01): reconstructed-
	// DOM subresource URLs are rewritten server-side to /proxy/{sid}?u=<abs-url>
	// so the sandboxed-iframe client fetches images/fonts THROUGH GlassGate and
	// never contacts the target origin directly. Additive route; inert unless the
	// dom transport rewrote URLs to it. Registered unconditionally (harmless on a
	// pixel session — no client ever requests it) to keep the spike self-contained.
	s.mux.HandleFunc("GET /proxy/{session_id}", s.handleProxyAsset)
	s.mux.HandleFunc("GET /debug/sessions", s.handleDebugSessions)
	s.mux.HandleFunc("POST /debug/kill/{session_id}", s.handleDebugKill)
	// Performance metrics endpoint (Phase 8, D-02). Registered ONLY when the
	// config toggle is on; when off it is never registered, so a request to
	// /debug/metrics 404s and the default hot path is untouched.
	if s.cfg.Metrics.Enabled {
		s.mux.HandleFunc("GET /debug/metrics", s.handleDebugMetrics)
	}
	// Session-debug panel (raw persisted cookies/localStorage per session).
	// Registered ONLY when explicitly enabled (config.DebugConfig, --debug),
	// and ONLY under the random s.debugToken path segment minted once at
	// startup (New) — this exposes exactly what
	// internal/browserstate.BrowserState's own doc comment says MUST NOT be
	// exposed to the client, so unlike /debug/metrics above it does not even
	// get a well-known path: with debug off there is no route at all (404);
	// with debug on, the path itself is an unguessable 192-bit token, not
	// just a flag gate.
	if s.cfg.Debug.Enabled {
		s.mux.HandleFunc("GET /debug/"+s.debugToken+"/persistence", s.handleDebugPersistence)
		s.mux.HandleFunc("GET /debug/"+s.debugToken+"/", s.handleDebugPanel)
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
	if err := browserTmpl.Execute(w, browserPageData{UI: s.cfg.UI, Transport: s.cfg.Streaming.Transport}); err != nil {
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

// debugCookie is one cookie in the GET /debug/persistence response, mapped
// from proto.NetworkCookieParam (internal/browserstate.BrowserState.Cookies).
// Includes the raw Value — see handleDebugPersistence's doc comment for why
// that is a deliberate, gated trade-off rather than an oversight.
type debugCookie struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
	Secure   bool   `json:"secure"`
	HTTPOnly bool   `json:"http_only"`
	// Expires is a Unix-epoch-seconds float (proto.TimeSinceEpoch); 0 means a
	// session cookie (no expiry set at capture time).
	Expires float64 `json:"expires,omitempty"`
}

// debugPersistenceSession is one session's persisted state in the GET
// /debug/persistence response.
type debugPersistenceSession struct {
	SessionID    string                       `json:"session_id"`
	HasToken     bool                         `json:"has_token"`
	Persisted    bool                         `json:"persisted"`
	Cookies      []debugCookie                `json:"cookies,omitempty"`
	LocalStorage map[string]map[string]string `json:"local_storage,omitempty"`
}

// handleDebugPersistence lists every live session's CURRENTLY PERSISTED
// state (cookies + localStorage, raw values included) as JSON — the
// debug-panel counterpart to handleDebugSessions. Registered ONLY when
// config.DebugConfig.Enabled, under the random s.debugToken path (routes(),
// --debug), which is OFF by default.
//
// This is a deliberate, operator-opt-in exception to a real invariant:
// internal/browserstate.BrowserState's own doc comment says this data
// "MUST be encrypted at rest ... and never exposed to the client or logged"
// — a guarantee phases 18/19 built and adversarially tested
// (TestAdversarialNoClientLogCredentialLeak). Enabling --debug knowingly
// weakens that guarantee for local UAT (e.g. visually confirming a save/
// restore cycle actually captured real cookies) and must never be the
// default posture or reachable without the explicit flag.
//
// It reads via Manager.PersistedState (a plain Store.Load, no mutation) for
// every session that has a restore token, regardless of whether that
// session's Store happens to be the same one currently installed on the
// Manager (it always is in this single-process server, but the accessor
// itself doesn't assume that).
func (s *Server) handleDebugPersistence(w http.ResponseWriter, _ *http.Request) {
	sessions := s.mgr.List()
	out := make([]debugPersistenceSession, 0, len(sessions))
	for _, sess := range sessions {
		token := sess.RestoreToken()
		entry := debugPersistenceSession{
			SessionID: sess.ID,
			HasToken:  token != "",
		}
		if state := s.mgr.PersistedState(token); state != nil {
			entry.Persisted = true
			entry.Cookies = make([]debugCookie, 0, len(state.Cookies))
			for _, c := range state.Cookies {
				entry.Cookies = append(entry.Cookies, debugCookie{
					Name:     c.Name,
					Value:    c.Value,
					Domain:   c.Domain,
					Path:     c.Path,
					Secure:   c.Secure,
					HTTPOnly: c.HTTPOnly,
					Expires:  float64(c.Expires),
				})
			}
			entry.LocalStorage = state.LocalStorage
		}
		out = append(out, entry)
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		s.log.Error("encode debug persistence failed", "err", err)
	}
}

// handleDebugPanel serves the debug.html asset: a small client-side page that
// fetches /debug/sessions + this handler's own path's "persistence" sibling
// (relative, so it inherits the same random token prefix — see debug.html)
// and renders them as a table. Registered ONLY when config.DebugConfig.Enabled,
// under the random s.debugToken path (routes(), --debug).
func (s *Server) handleDebugPanel(w http.ResponseWriter, _ *http.Request) {
	s.serveAsset(w, "debug.html", "text/html; charset=utf-8")
}
