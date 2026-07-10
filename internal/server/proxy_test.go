package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/postfix/GlassGate/internal/config"
)

// proxyTestServer builds a GlassGate test server whose sessions are fake-launched
// (nil Page — the proxy's cookie step is skipped) with the given SSRF policy.
func proxyTestServer(t *testing.T, allowPrivate bool) *httptest.Server {
	t.Helper()
	cfg := config.Defaults()
	cfg.Security.AllowPrivateTargets = allowPrivate
	return newTestServerWithConfig(t, cfg)
}

// upstreamOrigin stands in for a target origin's asset endpoint. It binds an
// ephemeral loopback port (never :8080) and serves one fixed body/Content-Type.
func upstreamOrigin(t *testing.T, contentType string, body []byte) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		} else {
			// Suppress net/http's automatic content sniffing so the response is
			// genuinely header-less (some CDNs omit Content-Type) — exercises the
			// proxy's "missing/empty Content-Type → allow" branch.
			w.Header()["Content-Type"] = nil
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	t.Cleanup(up.Close)
	return up
}

// proxyGet fetches raw through the DOM asset proxy for session sid on ts.
func proxyGet(t *testing.T, ts *httptest.Server, sid, raw string) *http.Response {
	t.Helper()
	u := ts.URL + "/proxy/" + sid + "?u=" + url.QueryEscape(raw)
	resp, err := http.Get(u)
	if err != nil {
		t.Fatalf("GET proxy: %v", err)
	}
	return resp
}

// TestProxyAssetPassesAllowedMedia proves the response MIME allow-list relays
// passive subresource media (image/font/css/octet-stream) and a missing
// Content-Type, streaming the upstream body through 200. The fake-launched
// session has a nil Page, so this also exercises the cookie-skip path without a
// panic (a panic in the handler would surface as a client-side connection error,
// not a clean 200 + matching body).
func TestProxyAssetPassesAllowedMedia(t *testing.T) {
	ts := proxyTestServer(t, true) // loopback upstream requires private targets
	sid := mintSession(t, ts)

	cases := []struct {
		name        string
		contentType string
	}{
		{"png", "image/png"},
		{"css", "text/css"},
		{"css_charset", "text/css; charset=utf-8"},
		{"woff2", "font/woff2"},
		{"octet_stream", "application/octet-stream"},
		{"font_woff", "application/font-woff"},
		{"missing_ct", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte("asset-body-" + tc.name)
			up := upstreamOrigin(t, tc.contentType, body)
			resp := proxyGet(t, ts, sid, up.URL+"/a")
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			got, _ := io.ReadAll(resp.Body)
			if string(got) != string(body) {
				t.Errorf("body = %q, want %q", got, body)
			}
			if tc.contentType != "" && resp.Header.Get("Content-Type") != tc.contentType {
				t.Errorf("Content-Type = %q, want %q", resp.Header.Get("Content-Type"), tc.contentType)
			}
			if cc := resp.Header.Get("Cache-Control"); cc != "private, max-age=60" {
				t.Errorf("Cache-Control = %q, want private, max-age=60", cc)
			}
		})
	}
}

// TestProxyAssetRejectsActiveContent proves active/markup content is rejected
// with 415 before any body is copied — a reconstructed page must never pull
// executable or document content back through the proxy.
func TestProxyAssetRejectsActiveContent(t *testing.T) {
	ts := proxyTestServer(t, true)
	sid := mintSession(t, ts)

	for _, ct := range []string{
		"text/html",
		"text/html; charset=utf-8",
		"application/javascript",
		"text/javascript",
		"application/xhtml+xml",
	} {
		t.Run(ct, func(t *testing.T) {
			up := upstreamOrigin(t, ct, []byte("<html>nope</html>"))
			resp := proxyGet(t, ts, sid, up.URL+"/x")
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusUnsupportedMediaType {
				t.Fatalf("status = %d, want 415", resp.StatusCode)
			}
		})
	}
}

// TestProxyAssetBlocksPrivateTarget proves the independent SSRF boundary rejects
// a private/metadata target with 403 when AllowPrivateTargets is off, before any
// fetch is attempted.
func TestProxyAssetBlocksPrivateTarget(t *testing.T) {
	ts := proxyTestServer(t, false)
	sid := mintSession(t, ts)

	for _, raw := range []string{
		"http://169.254.169.254/latest/meta-data/", // cloud metadata IP
		"http://127.0.0.1/secret",                  // loopback
		"http://10.0.0.5/internal",                 // private range
	} {
		t.Run(raw, func(t *testing.T) {
			resp := proxyGet(t, ts, sid, raw)
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", resp.StatusCode)
			}
		})
	}
}

// TestProxyAssetMissingURL proves an empty u parameter yields 400 before any
// scheme/SSRF/fetch work.
func TestProxyAssetMissingURL(t *testing.T) {
	ts := proxyTestServer(t, true)
	sid := mintSession(t, ts)

	resp, err := http.Get(ts.URL + "/proxy/" + sid + "?u=")
	if err != nil {
		t.Fatalf("GET proxy: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

// TestProxyAssetUnknownSessionIs404 pins that an unknown session id is a 404
// (the mgr.Get miss path) — the session capture must not regress this.
func TestProxyAssetUnknownSessionIs404(t *testing.T) {
	ts := proxyTestServer(t, true)
	resp := proxyGet(t, ts, "no-such-session", "https://example.com/a.png")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}
