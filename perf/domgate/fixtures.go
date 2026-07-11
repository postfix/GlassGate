package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
)

// fixtureServer serves the local corpus over an ephemeral loopback port. The
// GlassGate session navigates to these as its kiosk start URL (loopback allowed
// via AllowPrivateTargets), so the whole corpus run is hermetic and deterministic
// — the honest, network-noise-free ground for the localhost-valid metrics.
type fixtureServer struct {
	ts *httptest.Server
}

func startFixtureServer(dir string) (*fixtureServer, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	fs := http.FileServer(http.Dir(abs))
	// article.html carries the literal placeholder %ASSET_BASE%, substituted at
	// request time with this server's own absolute loopback authority so the
	// referenced subresources are ABSOLUTE http URLs — the only kind the DOM
	// producer rewrites to /proxy (internal/dom.rewriteAssetURLs). Every other
	// path is served verbatim by the FileServer.
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimPrefix(r.URL.Path, "/") == "article.html" {
			raw, err := os.ReadFile(filepath.Join(abs, "article.html"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			out := strings.ReplaceAll(string(raw), "%ASSET_BASE%", "http://"+r.Host)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(out))
			return
		}
		// Phase 35 (D-35-7): the article's proxied subresources (/assets/*) carry a
		// max-age so they are FRESH-cacheable — modeling a real CDN asset. This lets
		// the warm-cache probe show the ASSET-04 win as a fresh cross-session hit (0
		// upstream) rather than a revalidation round-trip.
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=300")
		}
		fs.ServeHTTP(w, r)
	})
	ts := httptest.NewServer(handler)
	return &fixtureServer{ts: ts}, nil
}

func (f *fixtureServer) url(file string) string { return f.ts.URL + "/" + file }
func (f *fixtureServer) Close()                 { f.ts.Close() }
