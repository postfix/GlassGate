package server

import (
	"crypto/tls"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/postfix/GlassGate/internal/security"
)

// proxyMaxBytes is the per-asset size cap on the DOM-transport asset proxy
// (ASSET-01/ASSET-02), matching the 1 MiB-class budget used elsewhere (the WS
// uplink SetReadLimit). Enough that real page images/fonts render without
// letting a crafted URL stream an unbounded body into the server.
const proxyMaxBytes = 1 << 20 // 1 MiB

// proxyFetchTimeout bounds one subresource fetch so a slow/hostile origin
// never wedges a proxy request goroutine.
const proxyFetchTimeout = 10 * time.Second

// proxyAllowedMediaTypes is the exact-match half of the response MIME allow-list
// (ASSET-02): passive subresource media that the DOM asset proxy may relay back
// to the sandboxed iframe. Fonts served under legacy application/* types and the
// CDN-generic application/octet-stream are included; everything not in this set
// (and not matching proxyAllowedMediaPrefixes) is rejected with 415.
var proxyAllowedMediaTypes = map[string]bool{
	"text/css":                      true,
	"application/font-woff":         true,
	"application/font-woff2":        true,
	"application/octet-stream":      true,
	"application/vnd.ms-fontobject": true,
}

// proxyAllowedMediaPrefixes is the prefix half of the response MIME allow-list:
// whole media families that are always passive subresources.
var proxyAllowedMediaPrefixes = []string{"image/", "font/", "video/", "audio/"}

// mediaTypeAllowed reports whether mediaType (lower-cased, parameters already
// stripped by mime.ParseMediaType) is a passive subresource media type the DOM
// asset proxy may relay. Active/markup content — text/html, application/xhtml+xml,
// application/javascript, text/javascript — is NOT in the set and is rejected: a
// reconstructed page must never pull executable or document content back through
// the proxy.
func mediaTypeAllowed(mediaType string) bool {
	if proxyAllowedMediaTypes[mediaType] {
		return true
	}
	for _, prefix := range proxyAllowedMediaPrefixes {
		if strings.HasPrefix(mediaType, prefix) {
			return true
		}
	}
	return false
}

// handleProxyAsset is the cookie-bearing bare-Go asset proxy for the DOM
// transport (ARCHITECTURE §4.3 option B). The reconstructed DOM's subresource
// URLs are rewritten server-side to /proxy/{session_id}?u=<abs-url>
// (internal/dom), so the sandboxed-iframe client fetches images/fonts/CSS
// THROUGH GlassGate and never contacts the target origin directly.
//
// Because this is a server-side egress path that BYPASSES the browser hijack
// guard (unlike the browser-mediated option A), it INDEPENDENTLY enforces the
// security boundary: the scheme allow-list + security.HostIsBlocked
// (private/loopback/metadata IP block, DNS-resolution check) on the way OUT, a
// response MIME allow-list (passive subresource media only — no html/js/markup)
// on the way BACK, and proxyMaxBytes/proxyFetchTimeout caps throughout. It rides
// the session's browser cookie jar via page.Cookies([url]) so cookie-gated
// subresources load; Chromium scopes that call to the target origin, so there is
// no cross-site cookie leak.
func (s *Server) handleProxyAsset(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("session_id")
	sess, ok := s.mgr.Get(sid)
	if !ok {
		http.NotFound(w, r)
		return
	}
	raw := r.URL.Query().Get("u")
	if raw == "" {
		http.Error(w, "missing u", http.StatusBadRequest)
		return
	}
	target, err := url.Parse(raw)
	if err != nil || !target.IsAbs() {
		http.Error(w, "bad url", http.StatusBadRequest)
		return
	}
	// MEAS-03: measurement-only /proxy waterfall counters, gated on
	// cfg.Metrics.Enabled (prod default false) so the egress path below is
	// byte-for-byte unchanged in production. ps stays nil (and is never touched)
	// when metrics are off.
	var ps *proxyStats
	if s.cfg.Metrics.Enabled {
		ps = proxyStatsGetOrCreate(sid)
		ps.Requests.Add(1)
		if ps.markURL(target.String()) {
			ps.RedundantFetches.Add(1)
		}
	}
	// Scheme allow-list (mirror the hijack guard's policy the browser-mediated
	// path would inherit).
	allowed := s.cfg.Security.AllowedSchemes
	if len(allowed) == 0 {
		allowed = []string{"http", "https"}
	}
	if !slices.Contains(allowed, target.Scheme) {
		http.Error(w, "scheme not allowed", http.StatusForbidden)
		return
	}
	// SSRF boundary: block private/loopback/metadata targets independently of the
	// browser guard (this path never enters the browser). AllowPrivateTargets
	// opens loopback for the localhost fixture corpus, exactly like the pixel
	// path's navigation pre-check.
	if !s.cfg.Security.AllowPrivateTargets {
		if blocked, reason := security.HostIsBlocked(target.Hostname()); blocked {
			s.log.Debug("dom proxy blocked target", slog.String("session_id", sid), slog.String("reason", reason))
			http.Error(w, "target blocked", http.StatusForbidden)
			return
		}
	}
	// NOTE: the enforced target scope is deliberately scheme + HostIsBlocked (SSRF)
	// + the response MIME allow-list + the size cap — NOT the session's
	// VisitedOrigins(). VisitedOrigins records only navigation *documents*, so
	// scoping subresource fetches to it would wrongly block legitimate third-party
	// asset origins (fonts.gstatic.com, image CDNs, ...) that a page references but
	// never navigates to.

	ctx := r.Context()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadGateway)
		return
	}
	req.Header.Set("User-Agent", "GlassGate-DOM-proxy/1.0")
	// Cookie-bearing fetch: relay the session's browser cookies scoped to the
	// target URL so cookie-gated subresources (auth'd CDN assets, etc.) load.
	// page.Cookies([url]) is origin-scoped by Chromium to the target URL, so only
	// the target origin's cookies are attached — no cross-site leak. A nil Page is
	// a fake-launched (no-browser) session and simply skips this step (must not
	// panic).
	if sess.Page != nil {
		if cookies, _ := sess.Page.Cookies([]string{target.String()}); len(cookies) > 0 {
			var b strings.Builder
			for _, c := range cookies {
				if c == nil || c.Name == "" {
					continue
				}
				if b.Len() > 0 {
					b.WriteString("; ")
				}
				b.WriteString(c.Name)
				b.WriteByte('=')
				b.WriteString(c.Value)
			}
			if b.Len() > 0 {
				req.Header.Set("Cookie", b.String())
			}
		}
	}
	client := &http.Client{Timeout: proxyFetchTimeout}
	if s.cfg.Metrics.Enabled {
		trace := &httptrace.ClientTrace{
			GotConn: func(i httptrace.GotConnInfo) {
				if i.Reused {
					ps.ConnReused.Add(1)
				} else {
					ps.ConnDials.Add(1)
				}
			},
			TLSHandshakeDone: func(cs tls.ConnectionState, err error) {
				ps.TLSHandshakes.Add(1)
			},
		}
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
		ps.UpstreamFetches.Add(1)
	}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "fetch failed", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	// Response MIME allow-list (ASSET-02): relay only passive subresource media.
	// Reject active/markup content (text/html, application/javascript, ...) with
	// 415 BEFORE copying any body. A missing/empty Content-Type is allowed (some
	// CDNs omit it) but still rides the size cap below.
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		mediaType, _, perr := mime.ParseMediaType(ct)
		if perr != nil || !mediaTypeAllowed(mediaType) {
			s.log.Debug("dom proxy rejected content-type",
				slog.String("session_id", sid),
				slog.String("content_type", ct))
			http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
			return
		}
		w.Header().Set("Content-Type", ct)
	}
	// Let the reconstructed page cache subresources briefly (keeps the
	// scroll/re-snapshot harness from re-fetching the same asset every rebuild).
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(resp.StatusCode)
	n, err := io.Copy(w, io.LimitReader(resp.Body, proxyMaxBytes))
	if err != nil {
		s.log.Debug("dom proxy copy truncated/failed", slog.String("session_id", sid), slog.String("err", err.Error()))
	}
	if s.cfg.Metrics.Enabled {
		ps.BytesRelayed.Add(uint64(n))
	}
}
