package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// proxy_cookie_browser_test.go — the end-to-end cookie-correctness gate (D-35-6,
// requireChromium): real per-session Chromium cookie jars prove (a) NO cross-user
// leak — user B's request for a cookie-gated asset never returns user A's cached
// bytes, because the exact Cookie header is in the cache key (D-35-2); and (c) the
// per-origin cookie-header CDP round-trip is amortized within the TTL (D-35-4).
// The pure-httptest bypass / sniff / redirect / cache-key coverage lives in
// proxy_cache_test.go and proxy_redirect_test.go.

// newCookieBrowserServer builds a REAL-browser server (metrics on, shared
// isolation) whose kiosk start page is a blank loopback fixture. The fixture's
// /gated endpoint echoes the incoming Cookie's "u" value as a cacheable
// image/png body, so a cross-user leak would surface as one user seeing another's
// value. Returns the server, the live manager, the fixture URL, and a per-request
// upstream hit counter.
func newCookieBrowserServer(t *testing.T) (*httptest.Server, *session.Manager, string, *atomic.Int64) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	var hits atomic.Int64
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gated" {
			hits.Add(1)
			val := "none"
			if c, err := r.Cookie("u"); err == nil {
				val = c.Value
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "max-age=300") // cacheable so A's copy IS stored
			_, _ = io.WriteString(w, "gated-"+val)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<!doctype html><html><body>ok</body></html>")
	}))
	t.Cleanup(fixture.Close)

	cfg := config.Defaults()
	cfg.Browser.Headless = true
	cfg.Browser.Isolation = "shared"
	cfg.Security.AllowPrivateTargets = true // loopback fixture + proxy
	cfg.Server.StartURL = fixture.URL
	cfg.Streaming.Transport = "ws-base64"
	cfg.Metrics.Enabled = true // count CookieCDPCalls / cache hits
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Sessions.AbsoluteTimeout = config.Duration(5 * time.Minute)
	requireChromium(t, cfg)

	mgr := session.New(cfg, logger)
	t.Cleanup(func() {
		for _, s := range mgr.List() {
			mgr.Close(s.ID)
		}
		mgr.Shutdown()
	})
	srv := New(cfg, mgr, logger)
	srv.pingInterval = 2 * time.Second
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr, fixture.URL, &hits
}

// setSessionCookie injects a context-scoped cookie into the session's browser
// jar (no navigation needed) and waits for the kiosk navigation to settle so the
// navigation-generation (VisitedOrigins length) is stable for the amortization
// assertion.
func setSessionCookie(t *testing.T, sess *session.Session, val string) {
	t.Helper()
	if err := sess.Browser.SetCookies([]*proto.NetworkCookieParam{
		{Name: "u", Value: val, Domain: "127.0.0.1", Path: "/"},
	}); err != nil {
		t.Fatalf("SetCookies: %v", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if len(sess.VisitedOrigins()) >= 1 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestProxyCookieBrowserNoCrossUserLeakAndAmortize is the D-35-6 gate.
func TestProxyCookieBrowserNoCrossUserLeakAndAmortize(t *testing.T) {
	ts, mgr, fixtureURL, hits := newCookieBrowserServer(t)
	gated := fixtureURL + "/gated"

	// --- Session A: cookie u=A ---
	sessA, err := mgr.Create()
	if err != nil {
		t.Fatalf("create A: %v", err)
	}
	setSessionCookie(t, sessA, "A")

	// A's first fetch: cookie CDP round-trip + upstream fetch, body carries A's cookie.
	if body := proxyBody(t, ts, sessA.ID, gated); body != "gated-A" {
		t.Fatalf("A fetch 1 body = %q, want gated-A (A's own cookie relayed)", body)
	}
	// A's second fetch (within TTL, same nav-gen): served from the cache (a fresh
	// hit) AND the cookie CDP round-trip is amortized.
	if body := proxyBody(t, ts, sessA.ID, gated); body != "gated-A" {
		t.Fatalf("A fetch 2 body = %q, want gated-A", body)
	}
	if h := hits.Load(); h != 1 {
		t.Errorf("upstream hit %d times for A's 2 fetches, want 1 (2nd is a fresh cache hit)", h)
	}
	if ps := ProxyStatsFor(sessA.ID); ps == nil {
		t.Fatal("ProxyStatsFor(A) = nil, want stats (metrics on)")
	} else {
		if cdp := ps.CookieCDPCalls.Load(); cdp != 1 {
			t.Errorf("A CookieCDPCalls = %d, want 1 (per-origin CDP round-trip amortized over 2 fetches)", cdp)
		}
		if hit := ps.CacheHits.Load(); hit != 1 {
			t.Errorf("A CacheHits = %d, want 1 (2nd fetch a fresh hit)", hit)
		}
	}

	// --- Session B: cookie u=B ---
	sessB, err := mgr.Create()
	if err != nil {
		t.Fatalf("create B: %v", err)
	}
	setSessionCookie(t, sessB, "B")

	// B's fetch of the SAME url: a different Cookie header => a different cache key
	// => a cache MISS => B fetches fresh and gets B's OWN bytes, never A's cached
	// "gated-A". This is the no-cross-user-leak guarantee (D-35-2).
	if body := proxyBody(t, ts, sessB.ID, gated); body != "gated-B" {
		t.Fatalf("B fetch body = %q, want gated-B (NOT gated-A — a cross-user leak)", body)
	}
	if h := hits.Load(); h != 2 {
		t.Errorf("upstream hit %d times total, want 2 (B must miss A's cache entry)", h)
	}
}

// proxyBody fetches through /proxy and returns the relayed body as a string.
func proxyBody(t *testing.T, ts *httptest.Server, sid, raw string) string {
	t.Helper()
	resp := proxyGet(t, ts, sid, raw)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("proxy %s: status %d, want 200 (body %q)", raw, resp.StatusCode, b)
	}
	return string(b)
}
