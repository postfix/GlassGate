package server

import (
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/postfix/GlassGate/internal/session"
)

// proxy_cookies.go — the per-(session, origin) cookie-header amortization cache
// for the DOM asset proxy (ASSET-04, D-35-4). One page's subresource load fires
// a BURST of identical origin-scoped sess.Page.Cookies() CDP round-trips (one per
// asset); a short TTL cache collapses that burst to one call per origin while
// keeping staleness near-zero.
//
// Invalidation (D-35-4): (1) TTL — proxyCookieTTL, ~2 s; (2) navigation — a new
// origin bumps len(sess.VisitedOrigins()) (a navigation-generation proxy — INV-11
// forbids touching internal/session for a precise counter), so a new-origin nav
// invalidates immediately and a same-origin re-nav is bounded by the TTL; (3)
// Set-Cookie — a proxied response that Set-Cookies for an origin invalidates that
// origin's entry immediately (invalidateCookies, called from the handler). The
// cache is scoped per session, so it can never mix one session's cookies into
// another's request (which, combined with the asset cache's cookie-hashed key, is
// the no-cross-user-leak guarantee).

// proxyCookieTTL bounds cookie-header staleness. ~2 s (D-35-4) collapses a page's
// subresource burst while a mid-session auth change is picked up within a couple
// seconds (or immediately on nav / a seen Set-Cookie).
const proxyCookieTTL = 2 * time.Second

type cookieCacheEntry struct {
	header    string
	fetchedAt time.Time
	navGen    int
}

// cookieFetch coalesces concurrent CDP cookie fetches for one key: the leader
// does the round-trip, waiters block on done and reuse its header. A page loads
// its subresources CONCURRENTLY, so without this the whole burst would each do a
// redundant page.Cookies() round-trip before any populated the TTL cache.
type cookieFetch struct {
	done   chan struct{}
	header string
}

// cookieCache is a per-(session, origin) cookie-header cache, one per *Server,
// with concurrent-fetch coalescing (singleflight) on top of the TTL cache.
type cookieCache struct {
	mu       sync.Mutex
	entries  map[string]cookieCacheEntry // key = sessionID \x00 origin
	inflight map[string]*cookieFetch
}

func newCookieCache() *cookieCache {
	return &cookieCache{
		entries:  make(map[string]cookieCacheEntry),
		inflight: make(map[string]*cookieFetch),
	}
}

func cookieCacheKey(sessionID, origin string) string { return sessionID + "\x00" + origin }

// fresh reports whether the entry is usable at navGen and within the TTL.
func (e cookieCacheEntry) fresh(navGen int, now time.Time) bool {
	return e.navGen == navGen && now.Sub(e.fetchedAt) < proxyCookieTTL
}

// lookup returns the cached header only when it is fresh (within the TTL AND at
// the current navigation generation), else ("", false).
func (c *cookieCache) lookup(key string, navGen int, now time.Time) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[key]; ok && e.fresh(navGen, now) {
		return e.header, true
	}
	return "", false
}

func (c *cookieCache) store(key, header string, navGen int, now time.Time) {
	c.mu.Lock()
	c.entries[key] = cookieCacheEntry{header: header, fetchedAt: now, navGen: navGen}
	c.mu.Unlock()
}

func (c *cookieCache) invalidate(key string) {
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

// getOrFetch returns the cookie header for key, doing at most ONE fetch across
// concurrent callers: a fresh cached entry returns cdpCall=false; a miss elects
// one leader to call fetch() (cdpCall=true) while concurrent callers block on the
// leader and reuse its result (cdpCall=false). This collapses a page's concurrent
// subresource cookie fetches to a single page.Cookies() round-trip.
func (c *cookieCache) getOrFetch(key string, navGen int, now time.Time, fetch func() string) (string, bool) {
	c.mu.Lock()
	if e, ok := c.entries[key]; ok && e.fresh(navGen, now) {
		c.mu.Unlock()
		return e.header, false
	}
	if f, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		<-f.done
		return f.header, false
	}
	f := &cookieFetch{done: make(chan struct{})}
	c.inflight[key] = f
	c.mu.Unlock()

	header := fetch()

	c.mu.Lock()
	c.entries[key] = cookieCacheEntry{header: header, fetchedAt: time.Now(), navGen: navGen}
	delete(c.inflight, key)
	c.mu.Unlock()
	f.header = header
	close(f.done)
	return header, true
}

// originOf returns scheme://host(:port) for a URL — the cookie-cache +
// Set-Cookie-invalidation scope.
func originOf(u *url.URL) string { return u.Scheme + "://" + u.Host }

// proxyCookieHeader returns the Cookie header to send for target on sess's
// browser, amortizing the per-asset page.Cookies() CDP round-trip via the
// per-(session, origin) TTL cache PLUS concurrent-fetch coalescing. It reports
// whether it made a real CDP call (for the CookieCDPCalls metric). A nil
// sess.Page (fake-launched session) returns ("", false) without a panic.
// Amortization is gated by cfg.AssetProxy.CacheEnabled; when off, every call is a
// fresh CDP round-trip (the perf/domgate baseline arm).
func (s *Server) proxyCookieHeader(sess *session.Session, target *url.URL) (header string, cdpCall bool) {
	if sess.Page == nil {
		return "", false
	}
	if !s.cfg.AssetProxy.CacheEnabled {
		return s.fetchCookieHeader(sess, target), true
	}
	key := cookieCacheKey(sess.ID, originOf(target))
	navGen := len(sess.VisitedOrigins())
	return s.cookieCache.getOrFetch(key, navGen, time.Now(), func() string {
		return s.fetchCookieHeader(sess, target)
	})
}

// fetchCookieHeader does the origin-scoped page.Cookies() CDP round-trip and
// builds the Cookie header. Chromium scopes the call to the target URL, so only
// the target origin's cookies are attached — no cross-site leak (the v6.0
// property, re-checked).
func (s *Server) fetchCookieHeader(sess *session.Session, target *url.URL) string {
	cookies, _ := sess.Page.Cookies([]string{target.String()})
	if len(cookies) == 0 {
		return ""
	}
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
	return b.String()
}

// invalidateCookies drops the cached cookie header for (sessionID, origin) — the
// Set-Cookie invalidation hook: a proxied response that Set-Cookies for an origin
// means the jar changed, so the next asset re-fetches cookies.
func (s *Server) invalidateCookies(sessionID, origin string) {
	s.cookieCache.invalidate(cookieCacheKey(sessionID, origin))
}
