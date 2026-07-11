package server

import (
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/security"
)

// proxy_client.go — the shared keep-alive HTTP client + the per-hop redirect
// SSRF re-check for the DOM-transport asset proxy (ASSET-03, D-35-1).
//
// The pre-refactor handler built a fresh &http.Client{Timeout:…} per subresource
// and set no CheckRedirect, so client.Do followed redirects UNCHECKED — a
// redirect to a metadata/loopback host bypassed the initial-target SSRF check
// (folded red-team F4, obligation O-v6.1-ssrf-per-hop). This file closes that
// gap: ONE shared client (built once on *Server) over a tuned keep-alive
// Transport, whose CheckRedirect re-applies the scheme allow-list +
// security.HostIsBlocked on EVERY hop and caps redirect depth.
//
// The connection-pooling win is already banked (34-BASELINE §3: the old
// nil-Transport client shared http.DefaultTransport's process-wide pool), so the
// value here is the SSRF closure + no per-request client allocation, NOT a new
// reuse win. The per-request fetch budget (proxyFetchTimeout) moves to the
// request context (context.WithTimeout) because Client.Timeout would be
// process-wide once the client is shared.

// proxyMaxRedirects caps the redirect chain the asset proxy will follow. Passive
// subresources rarely need more than a hop or two (CDN → edge); 5 is generous
// while bounding a redirect-loop / redirect-amplification attempt. The Go default
// is 10; this is deliberately tighter for an egress proxy.
const proxyMaxRedirects = 5

// Redirect-rejection sentinels surfaced by proxyCheckRedirect. They are wrapped
// by net/http into the error client.Do returns, so the handler simply maps any
// Do error to 502 — the point is that the request never reaches a blocked host.
var (
	errProxyTooManyRedirects = errors.New("dom proxy: too many redirects")
	errProxyRedirectScheme   = errors.New("dom proxy: redirect scheme not allowed")
	errProxyRedirectBlocked  = errors.New("dom proxy: redirect target blocked (SSRF)")
)

// proxyCheckRedirect is the shared client's CheckRedirect: it re-applies the SAME
// egress boundary the initial target passes (scheme allow-list +
// security.HostIsBlocked, honoring cfg.Security.AllowPrivateTargets exactly like
// handleProxyAsset) to EVERY redirect hop, and caps the chain depth. via holds
// the requests already made, so len(via) is the number of hops so far. Extracted
// as a named function so it is unit-testable in isolation (the per-hop SSRF
// closure is the security-critical core of D-35-1).
func proxyCheckRedirect(cfg config.Config, req *http.Request, via []*http.Request) error {
	if len(via) >= proxyMaxRedirects {
		return errProxyTooManyRedirects
	}
	allowed := cfg.Security.AllowedSchemes
	if len(allowed) == 0 {
		allowed = []string{"http", "https"}
	}
	if !slices.Contains(allowed, req.URL.Scheme) {
		return errProxyRedirectScheme
	}
	if !cfg.Security.AllowPrivateTargets {
		if blocked, _ := security.HostIsBlocked(req.URL.Hostname()); blocked {
			return errProxyRedirectBlocked
		}
	}
	return nil
}

// newProxyClient builds the single shared keep-alive asset-proxy client. It has
// NO Client.Timeout (a shared client's timeout would be process-wide); the
// per-request budget is applied by handleProxyAsset via context.WithTimeout. The
// Transport clones http.DefaultTransport (preserving its already-banked
// keep-alive pool + HTTP/2) and raises per-host idle conns so a burst of
// same-CDN subresources reuses connections instead of dialing repeatedly.
func newProxyClient(cfg config.Config) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 100
	tr.MaxIdleConnsPerHost = 8 // default 2; a page's assets cluster on a few CDNs
	tr.IdleConnTimeout = 90 * time.Second
	tr.ForceAttemptHTTP2 = true // HTTP/1.1 keep-alive + HTTP/2
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return proxyCheckRedirect(cfg, req, via)
		},
	}
}
