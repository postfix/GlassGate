package session

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestSharedCookieIsolationAcrossContexts proves ISO-01 against a real Chromium:
// two shared-mode sessions are distinct incognito BrowserContexts of ONE process
// and do NOT share a cookie jar. Each session navigates a DIFFERENT loopback
// origin that sets a `sess` cookie with the SAME name but a DIFFERENT value; a
// leak would surface as the wrong value (or an extra cookie) in the other
// session's jar, not merely an absent name. Browser.GetCookies() is
// BrowserContextID-scoped (proto.StorageGetCookies{BrowserContextID: ...}), so
// this exercises the per-context cookie-jar isolation the shared mode relies on.
func TestSharedCookieIsolationAcrossContexts(t *testing.T) {
	cfg := integrationConfig(t)             // default: shared isolation
	cfg.Security.AllowPrivateTargets = true // permit loopback fixtures
	if cfg.Browser.Isolation != "shared" {
		t.Fatalf("expected default isolation shared, got %q", cfg.Browser.Isolation)
	}

	// newSessionForNav calls requireChromium (skips cleanly when Chromium is
	// absent) and boots the shared process on the first Create.
	m, s1 := newSessionForNav(t, cfg)
	s2, err := m.Create()
	if err != nil {
		t.Fatalf("create second session: %v", err)
	}

	// Two distinct loopback origins, each setting `sess` with a distinct value.
	cookieServer := func(value string) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "sess", Value: value, Path: "/"})
			_, _ = io.WriteString(w, "<html><head><title>cookie</title></head><body>ok</body></html>")
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	srvA := cookieServer("alpha")
	srvB := cookieServer("beta")

	// Navigate is synchronous (waits for load); the Set-Cookie is committed
	// during the document response, so the cookie is present once it returns.
	s1.Navigate(srvA.URL)
	s2.Navigate(srvB.URL)

	// sessValues returns every value of a cookie named "sess" visible in a
	// session's context-scoped jar.
	sessValues := func(t *testing.T, s *Session) []string {
		t.Helper()
		cookies, err := s.Browser.GetCookies()
		if err != nil {
			t.Fatalf("GetCookies: %v", err)
		}
		var vals []string
		for _, c := range cookies {
			if c.Name == "sess" {
				vals = append(vals, c.Value)
			}
		}
		return vals
	}

	// s1's jar must hold exactly its own cookie: present ("alpha") AND free of
	// session B's "beta" — a leak would add a second entry or the wrong value.
	if v1 := sessValues(t, s1); len(v1) != 1 || v1[0] != "alpha" {
		t.Fatalf("s1 sess cookies = %v, want [alpha] (own cookie present, session B's must not appear)", v1)
	}

	// s2's jar must hold exactly its own cookie: session A's "alpha" must NEVER
	// appear in session B's incognito context.
	if v2 := sessValues(t, s2); len(v2) != 1 || v2[0] != "beta" {
		t.Fatalf("ISO-01 VIOLATION: s2 sess cookies = %v, want [beta] — session A's cookie leaked across incognito contexts", v2)
	}
}
