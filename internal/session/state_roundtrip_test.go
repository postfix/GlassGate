package session

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/browser"
)

// TestSessionStateRoundTrip is the STATE-04 falsifiable acceptance gate: against
// a real Chromium it proves a captured BrowserState round-trips BOTH the cookie
// jar AND per-origin localStorage into a FRESH incognito context (a second
// session's distinct BrowserContext), end to end through the production seams —
// Manager.Create (isolation) → browser.Capture (STATE-01) → a clean context →
// browser.Restore (STATE-03) → an observable, cookie-bearing re-navigation.
//
// A single loopback fixture is both the seeder and the oracle:
//   - No auth cookie on the request (first visit): it plants Set-Cookie auth=alice
//     and returns HTML whose inline script always seeds localStorage theme=dark.
//   - An auth cookie present (a returning visit): it echoes "authed:<value>", so a
//     rendered "authed:alice" is *proof the request carried the restored cookie*.
//
// Assertions are exact (alice / dark): a failure to round-trip either the cookie
// or localStorage fails the test rather than degrading to a weaker check.
func TestSessionStateRoundTrip(t *testing.T) {
	cfg := integrationConfig(t)             // default: shared isolation
	cfg.Security.AllowPrivateTargets = true // permit loopback fixtures + capture/restore navigations
	requireChromium(t, cfg)                 // skip cleanly when Chromium is absent

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	m := New(cfg, logger)
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	// Fixture: cookie+localStorage seeder on the first visit, cookie echo on any
	// visit that already carries the auth cookie. httptest's URL is scheme://host
	// with no path, so it equals the origin recorded by VisitedOrigins (ISO-04).
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("auth"); err == nil {
			// Returning visit: echo the cookie value so the client can prove the
			// request carried it. Plain body; the browser renders it as text.
			_, _ = io.WriteString(w, "authed:"+c.Value)
			return
		}
		// First visit: plant the auth cookie and seed localStorage via an inline
		// script that ALWAYS runs on load (idempotent). WaitLoad in browser.Navigate
		// fires after the body script executes, so the seed is present on return.
		http.SetCookie(w, &http.Cookie{Name: "auth", Value: "alice", Path: "/"})
		_, _ = io.WriteString(w, `<!DOCTYPE html><html><head><title>first</title></head>`+
			`<body>first-visit<script>localStorage.setItem('theme','dark')</script></body></html>`)
	}))
	t.Cleanup(fixture.Close)
	origin := fixture.URL

	// --- Session A: seed the auth cookie + localStorage theme=dark. ---
	a, err := m.Create()
	if err != nil {
		t.Fatalf("create session A: %v", err)
	}
	a.Navigate(fixture.URL) // synchronous: waits for load (cookie set, script ran)

	visited := a.VisitedOrigins()
	if !containsOrigin(visited, origin) {
		t.Fatalf("A VisitedOrigins() = %v, want it to contain %q (ISO-04 precondition for capture)", visited, origin)
	}

	// --- Capture: this alone proves STATE-01 (cookie jar + per-origin localStorage). ---
	state, err := browser.Capture(a.Browser, a.Page, true, visited, logger)
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}
	if got, ok := cookieParamValue(state.Cookies, "auth"); !ok || got != "alice" {
		t.Fatalf("captured auth cookie = %q (found=%v), want \"alice\" — cookie capture failed", got, ok)
	}
	if got := state.LocalStorage[origin]["theme"]; got != "dark" {
		t.Fatalf("captured LocalStorage[%q][theme] = %q, want \"dark\" — localStorage capture failed; full=%v",
			origin, got, state.LocalStorage)
	}

	// --- Session B: a FRESH incognito context. ---
	b, err := m.Create()
	if err != nil {
		t.Fatalf("create session B: %v", err)
	}
	// B must start clean: no auth cookie may leak from A's context.
	bCookies, err := b.Browser.GetCookies()
	if err != nil {
		t.Fatalf("B GetCookies (pre-restore): %v", err)
	}
	for _, c := range bCookies {
		if c.Name == "auth" {
			t.Fatalf("B started with an auth cookie (%q) — fresh context is not clean, round-trip would be meaningless", c.Value)
		}
	}

	// --- Restore the captured state into B (STATE-03). ---
	if err := browser.Restore(b.Browser, b.Page, true, state, logger); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	// --- Prove the COOKIE round-tripped: B's request now carries auth=alice, so
	// the fixture echoes "authed:alice". A missing/wrong cookie yields "first-visit". ---
	b.Navigate(fixture.URL)
	bodyRes, err := b.Page.Eval(`() => document.body.innerText`)
	if err != nil {
		t.Fatalf("B eval body innerText: %v", err)
	}
	if txt := bodyRes.Value.Str(); !strings.Contains(txt, "authed:alice") {
		t.Fatalf("B rendered body = %q, want it to contain \"authed:alice\" — cookie did NOT round-trip into the fresh context", txt)
	}

	// --- Prove LOCALSTORAGE round-tripped: theme=dark is readable on B's page. ---
	lsRes, err := b.Page.Eval(`() => localStorage.getItem('theme')`)
	if err != nil {
		t.Fatalf("B eval localStorage.getItem('theme'): %v", err)
	}
	if got := lsRes.Value.Str(); got != "dark" {
		t.Fatalf("B localStorage theme = %q, want \"dark\" — localStorage did NOT round-trip into the fresh context", got)
	}
}

// containsOrigin reports whether origins contains want.
func containsOrigin(origins []string, want string) bool {
	for _, o := range origins {
		if o == want {
			return true
		}
	}
	return false
}

// cookieParamValue returns the value of the first captured cookie param named
// name, and whether one was found.
func cookieParamValue(params []*proto.NetworkCookieParam, name string) (string, bool) {
	for _, c := range params {
		if c != nil && c.Name == name {
			return c.Value, true
		}
	}
	return "", false
}
