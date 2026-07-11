package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/postfix/GlassGate/internal/config"
)

// proxy_redirect_test.go — the per-hop redirect SSRF re-check (ASSET-03, D-35-1,
// obligation O-v6.1-ssrf-per-hop / red-team F4). The pre-refactor handler set no
// CheckRedirect, so a redirect to a metadata/loopback host bypassed the initial
// SSRF check. These tests prove the shared client's CheckRedirect closes that gap
// per hop — at the function level and end-to-end through the real client.

// TestProxyCheckRedirectBlocksSSRF unit-tests the per-hop SSRF re-check: it
// blocks private/loopback/metadata hosts and disallowed schemes, caps depth, and
// honors AllowPrivateTargets exactly like the initial check.
func TestProxyCheckRedirectBlocksSSRF(t *testing.T) {
	cfg := config.Defaults() // AllowPrivateTargets=false, schemes http/https
	req := func(raw string) *http.Request {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
		return &http.Request{URL: u}
	}
	for _, raw := range []string{
		"http://169.254.169.254/latest/meta-data/", // cloud metadata
		"http://127.0.0.1/admin",                   // loopback
		"http://10.0.0.5/internal",                 // private
	} {
		if err := proxyCheckRedirect(cfg, req(raw), nil); err == nil {
			t.Errorf("redirect to %s: err = nil, want SSRF-blocked", raw)
		}
	}
	if err := proxyCheckRedirect(cfg, req("ftp://example.com/x"), nil); err == nil {
		t.Error("ftp redirect: err = nil, want scheme-blocked")
	}
	// A public https target passes (literal IP -> no DNS -> deterministic).
	if err := proxyCheckRedirect(cfg, req("https://1.1.1.1/a.png"), nil); err != nil {
		t.Errorf("public https redirect: err = %v, want nil", err)
	}
	// Depth cap.
	if err := proxyCheckRedirect(cfg, req("https://1.1.1.1/a.png"), make([]*http.Request, proxyMaxRedirects)); err == nil {
		t.Error("over-depth redirect: err = nil, want too-many-redirects")
	}
	// AllowPrivateTargets opens loopback (matching handleProxyAsset's initial check).
	cfg.Security.AllowPrivateTargets = true
	if err := proxyCheckRedirect(cfg, req("http://127.0.0.1/x"), nil); err != nil {
		t.Errorf("loopback redirect with AllowPrivateTargets: err = %v, want nil", err)
	}
}

// TestProxyAssetRedirectSchemeBlocked proves the shared client's CheckRedirect
// actually fires end-to-end: a 302 to a disallowed scheme is rejected (502), the
// blocked target never fetched.
func TestProxyAssetRedirectSchemeBlocked(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "ftp://example.com/evil")
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(up.Close)
	ts := proxyTestServer(t, true)
	sid := mintSession(t, ts)
	resp := proxyGet(t, ts, sid, up.URL+"/r")
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (disallowed-scheme redirect blocked)", resp.StatusCode)
	}
}

// TestProxyAssetRedirectDepthCapped proves an infinite redirect loop is stopped
// by the depth cap (502) rather than followed unbounded.
func TestProxyAssetRedirectDepthCapped(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "/r")
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(up.Close)
	ts := proxyTestServer(t, true)
	sid := mintSession(t, ts)
	resp := proxyGet(t, ts, sid, up.URL+"/r")
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (redirect depth cap)", resp.StatusCode)
	}
}

// TestProxyAssetRedirectAllowedFollows proves a legitimate same-host redirect to
// an allowed image is still followed and relayed (the re-check preserves normal
// asset delivery, not just blocks).
func TestProxyAssetRedirectAllowedFollows(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/img.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
			return
		}
		w.Header().Set("Location", "/img.png")
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(up.Close)
	ts := proxyTestServer(t, true)
	sid := mintSession(t, ts)
	resp := proxyGet(t, ts, sid, up.URL+"/r")
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 (allowed redirect followed)", resp.StatusCode)
	}
	if string(body) != string(pngBytes) {
		t.Errorf("body = %q, want the redirected image", body)
	}
}
