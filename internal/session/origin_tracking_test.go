package session

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestVisitedOriginsRecordedAcrossNavigations proves ISO-04: the session records
// every top-level origin it navigates to — via the per-page SSRF guard's
// navigation hook — de-duplicated and in first-seen order. This is the
// precondition for the per-origin capture/restore of Phase 16. It runs in the
// default (shared) isolation mode; the guard is page-scoped, so the behavior is
// identical in process mode.
func TestVisitedOriginsRecordedAcrossNavigations(t *testing.T) {
	cfg := integrationConfig(t)             // default: shared isolation
	cfg.Security.AllowPrivateTargets = true // permit loopback fixtures
	_, s := newSessionForNav(t, cfg)

	newOrigin := func(title string) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "<html><head><title>"+title+"</title></head><body>hi</body></html>")
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	a := newOrigin("A")
	b := newOrigin("B")
	c := newOrigin("C")

	// Navigate A, A again (must de-dupe), B, C.
	for _, u := range []string{a.URL, a.URL, b.URL, c.URL} {
		s.Navigate(u)
	}

	got := s.VisitedOrigins()
	want := []string{a.URL, b.URL, c.URL} // httptest URLs are scheme://host (no path) == the origin
	if len(got) != len(want) {
		t.Fatalf("visited origins = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("visited origin[%d] = %q, want %q (full: %v)", i, got[i], want[i], got)
		}
	}
}
