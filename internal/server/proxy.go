package server

import (
	"bytes"
	"context"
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

// sniffAllowed reports whether an http.DetectContentType result may be relayed
// for a MISSING/empty upstream Content-Type (D-35-3, sniff-and-restrict): only a
// positively-identified passive media type. The "application/octet-stream"
// fallback (DetectContentType could not identify the bytes) is REJECTED —
// relaying unknown content is exactly the octet-stream-relay alternative D-35-3
// rejected. A present-but-labeled application/octet-stream (mediaTypeAllowed) is
// still relayed; a SNIFFED octet-stream is not.
func sniffAllowed(sniffed string) bool {
	if sniffed == "application/octet-stream" {
		return false
	}
	return mediaTypeAllowed(sniffed)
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

	// Cookie header (ASSET-04, D-35-4): the session's browser cookies scoped to
	// the target origin, with the per-asset page.Cookies() CDP round-trip
	// amortized by a short per-(session,origin) TTL cache. Computed BEFORE the
	// cache lookup because the EXACT Cookie header is part of the cache key — the
	// structural no-cross-user-leak guarantee (D-35-2). A nil sess.Page (fake
	// session) yields an empty header without a CDP call (no panic).
	cookieHeader, cdpCall := s.proxyCookieHeader(sess, target)
	if ps != nil && cdpCall {
		ps.CookieCDPCalls.Add(1)
	}
	cacheOn := s.cfg.AssetProxy.CacheEnabled
	cacheKey := assetCacheKey(target.String(), cookieHeader)

	// Cache lookup (ASSET-04, D-35-2). A FRESH hit serves with no upstream
	// round-trip (the cross-session warm-cache win, 34-BASELINE §6). A STALE hit
	// with a validator revalidates conditionally below; anything else falls
	// through to a fresh fetch (cache-correctness-over-hit-rate: never a guessed
	// hit).
	var revalidate *assetEntry
	if cacheOn {
		if e, ok := s.assetCache.get(cacheKey); ok {
			if e.fresh(time.Now()) {
				if ps != nil {
					ps.CacheHits.Add(1)
					ps.BytesRelayed.Add(uint64(len(e.body)))
				}
				s.writeCachedAsset(w, e)
				return
			}
			if e.revalidatable() {
				revalidate = e
			}
		}
	}

	// Fetch (fresh or conditional revalidation) through the shared keep-alive
	// client (D-35-1). The per-request budget rides the request context because
	// the shared client has no process-wide Client.Timeout; the client's
	// CheckRedirect re-applies scheme + HostIsBlocked on every redirect hop.
	ctx, cancel := context.WithTimeout(r.Context(), proxyFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadGateway)
		return
	}
	req.Header.Set("User-Agent", "GlassGate-DOM-proxy/1.0")
	if cookieHeader != "" {
		req.Header.Set("Cookie", cookieHeader)
	}
	if revalidate != nil {
		if revalidate.etag != "" {
			req.Header.Set("If-None-Match", revalidate.etag)
		}
		if revalidate.lastModified != "" {
			req.Header.Set("If-Modified-Since", revalidate.lastModified)
		}
	}
	if ps != nil {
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
	resp, err := s.proxyClient.Do(req)
	if err != nil {
		http.Error(w, "fetch failed", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	// Conditional revalidation resolved to 304 Not Modified: the stored bytes are
	// still valid — serve them (refresh freshness from the 304's Cache-Control).
	// No body re-transfer, so it scores as a cache hit. The expiry refresh goes
	// through assetCache.refreshExpiry so the shared entry's expiresAt is written
	// under c.mu (revalidate is only a goroutine-local copy from get); a bare
	// revalidate.expiresAt = ... would race a concurrent get on the same key.
	if revalidate != nil && resp.StatusCode == http.StatusNotModified {
		d := parseCacheControl(resp.Header.Get("Cache-Control"))
		life := time.Duration(0)
		switch {
		case d.hasSMax:
			life = d.sMaxAge
		case d.hasMaxAge:
			life = d.maxAge
		}
		s.assetCache.refreshExpiry(cacheKey, time.Now().Add(life))
		if ps != nil {
			ps.CacheHits.Add(1)
			ps.BytesRelayed.Add(uint64(len(revalidate.body)))
		}
		s.writeCachedAsset(w, revalidate)
		return
	}

	// Response MIME allow-list (ASSET-02) + sniff-and-restrict (D-35-3). A present
	// Content-Type must be an allowed passive media type (active/markup -> 415
	// before any body copy). A MISSING/empty Content-Type is buffered (<=512 B),
	// sniffed with http.DetectContentType, and relayed ONLY if it resolves to a
	// positively-identified passive type (the octet-stream "unknown" fallback is
	// rejected) — else 415; the buffered prefix is prepended back so no bytes are
	// lost, still under the size cap.
	body := io.LimitReader(resp.Body, proxyMaxBytes)
	relayCT := resp.Header.Get("Content-Type")
	if relayCT != "" {
		mediaType, _, perr := mime.ParseMediaType(relayCT)
		if perr != nil || !mediaTypeAllowed(mediaType) {
			s.log.Debug("dom proxy rejected content-type",
				slog.String("session_id", sid),
				slog.String("content_type", relayCT))
			http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
			return
		}
	} else {
		prefix := make([]byte, 512)
		np, _ := io.ReadFull(body, prefix)
		prefix = prefix[:np]
		sniffed := http.DetectContentType(prefix)
		mt, _, _ := mime.ParseMediaType(sniffed)
		if !sniffAllowed(mt) {
			s.log.Debug("dom proxy rejected sniffed content-type",
				slog.String("session_id", sid),
				slog.String("sniffed", sniffed))
			http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
			return
		}
		relayCT = sniffed
		body = io.MultiReader(bytes.NewReader(prefix), body)
	}

	// Read the (size-capped) body into memory so it can be both relayed and
	// cached in one pass. A read error still relays what arrived (matching the
	// prior truncated-copy behavior).
	buf, rerr := io.ReadAll(body)
	if rerr != nil {
		s.log.Debug("dom proxy copy truncated/failed", slog.String("session_id", sid), slog.String("err", rerr.Error()))
	}

	// A Set-Cookie invalidates the per-origin cookie-header cache immediately
	// (D-35-4) — the jar changed, so the next asset re-fetches cookies.
	if len(resp.Header.Values("Set-Cookie")) > 0 {
		s.invalidateCookies(sid, originOf(target))
	}
	// Store in the global cache if cacheable (D-35-2 bypass floor + fresh/
	// revalidatable heuristic). A cross-boundary redirect result is not stored.
	if cacheOn {
		redirected := resp.Request != nil && resp.Request.URL != nil && resp.Request.URL.String() != target.String()
		if store, exp := assetCacheDecision(resp, redirected); store {
			s.assetCache.put(cacheKey, &assetEntry{
				body:         append([]byte(nil), buf...),
				contentType:  relayCT,
				etag:         resp.Header.Get("ETag"),
				lastModified: resp.Header.Get("Last-Modified"),
				expiresAt:    exp,
			})
		}
	}
	if ps != nil {
		ps.CacheMisses.Add(1)
	}

	// Relay to the client. Cache-Control lets the reconstructed page briefly
	// client-cache the asset (keeps a re-snapshot rebuild from re-fetching).
	if relayCT != "" {
		w.Header().Set("Content-Type", relayCT)
	}
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(resp.StatusCode)
	n, _ := w.Write(buf)
	if ps != nil {
		ps.BytesRelayed.Add(uint64(n))
	}
}

// writeCachedAsset relays a cached entry to the client (a 200 with the stored
// Content-Type + body). The client-facing Cache-Control matches the fresh-fetch
// relay path.
func (s *Server) writeCachedAsset(w http.ResponseWriter, e *assetEntry) {
	if e.contentType != "" {
		w.Header().Set("Content-Type", e.contentType)
	}
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(e.body)
}
