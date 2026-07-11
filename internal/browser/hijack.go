package browser

import (
	"net/url"
	"strings"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/security"
)

// requestCheck decides whether a hijacked browser request must be blocked,
// returning (true, reason) to block it. The production check (securityCheck)
// runs the scheme allow-list + private-IP classification; tests inject a custom
// predicate to exercise redirect/sub-resource re-entry deterministically.
type requestCheck func(u *url.URL) (block bool, reason string)

// InstallGuard installs the SSRF request guard on page and starts its router
// goroutine, returning the router (Stop it at teardown). It hijacks EVERY
// request ("*" pattern) — top-level navigation, sub-resources, AND redirect hops
// (each redirect re-enters the Request-stage router) — and FAILS any whose
// scheme is not http/https or whose host resolves into a SPEC §15 blocked range,
// unless allowPrivate is set. onBlock (may be nil) is invoked with (url, reason)
// for each blocked request.
//
// This is where the SSRF boundary actually lives: the BROWSER makes the network
// requests, so a Go net.Dialer guard would never see them (research/PITFALLS
// Pitfall 6, decision D3-ssrf). Requests are intercepted at the Request stage —
// before Chromium connects — so a block prevents the connection entirely.
func InstallGuard(page *rod.Page, allowPrivate bool, onBlock func(reqURL, reason string), onNavigate func(reqURL string)) *rod.HijackRouter {
	return installGuard(page, securityCheck(allowPrivate), onBlock, onNavigate)
}

// installGuard is the testable core of InstallGuard: the block decision is an
// injectable requestCheck, so tests can drive redirect/sub-resource cases
// without depending on real DNS or the all-or-nothing allowPrivate flag.
// onNavigate (may be nil) is invoked with the request URL for each ALLOWED
// navigation (Document-type) request — the ISO-04 origin-tracking hook. It fires
// only after the SSRF check passes, so a blocked origin is never recorded.
func installGuard(page *rod.Page, check requestCheck, onBlock func(reqURL, reason string), onNavigate func(reqURL string)) *rod.HijackRouter {
	router := page.HijackRequests()
	router.MustAdd("*", func(ctx *rod.Hijack) {
		u := ctx.Request.URL()
		if block, reason := check(u); block {
			if onBlock != nil {
				// F-39 (v7.0): ctx.Request.URL() can be nil (a crafted/edge sub-
				// resource); check(nil) blocks it, so guard the String() deref here
				// to prevent a nil-pointer panic in the hijack router goroutine (a
				// security-relevant DoS reachable from ANY transport). Minimal
				// safety guard — no behavior change on the non-nil path.
				reqURL := ""
				if u != nil {
					reqURL = u.String()
				}
				onBlock(reqURL, reason)
			}
			// Fail (not fulfill) so the browser sees a network error and never
			// connects. A redirect hop issues a fresh request that re-enters here.
			ctx.Response.Fail(proto.NetworkErrorReasonAddressUnreachable)
			return
		}
		// Allowed. Record the origin of navigation (Document) requests for
		// per-origin capture/restore (ISO-04) — top-level navs, redirect
		// landings, and framed documents all re-enter here as Document requests.
		if onNavigate != nil && ctx.Request.IsNavigation() {
			onNavigate(u.String())
		}
		// Let Chromium's own network stack perform the request. Using
		// ContinueRequest (not LoadResponse) keeps the fetch in the browser, so
		// redirects and sub-resources generate NEW Request-stage events that are
		// re-checked here — closing the redirect-to-private and sub-resource
		// vectors.
		ctx.ContinueRequest(&proto.FetchContinueRequest{})
	})
	go router.Run()
	return router
}

// securityCheck is the production request predicate: reject non-http/https
// schemes always, and (unless allowPrivate) reject hosts that resolve into a
// SPEC §15 blocked range.
func securityCheck(allowPrivate bool) requestCheck {
	return func(u *url.URL) (bool, string) {
		if u == nil {
			return true, "nil request url"
		}
		scheme := strings.ToLower(u.Scheme)
		if scheme != "http" && scheme != "https" {
			return true, "scheme not allowed: " + scheme
		}
		if allowPrivate {
			return false, ""
		}
		return security.HostIsBlocked(u.Hostname())
	}
}
