package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
	ts := httptest.NewServer(http.FileServer(http.Dir(abs)))
	return &fixtureServer{ts: ts}, nil
}

func (f *fixtureServer) url(file string) string { return f.ts.URL + "/" + file }
func (f *fixtureServer) Close()                 { f.ts.Close() }
