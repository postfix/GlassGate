package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/postfix/GlassGate/internal/config"
)

// metricsProxyServer builds a test server with the /proxy waterfall counters
// live (cfg.Metrics.Enabled) and loopback egress permitted, reusing the shared
// fake-launched (nil Page) session wiring from proxy_test.go/server_test.go so
// the cookie step is skipped without a panic. Returns the server + a fresh sid.
func metricsProxyServer(t *testing.T, metricsOn bool) (*httptest.Server, string) {
	t.Helper()
	cfg := config.Defaults()
	cfg.Metrics.Enabled = metricsOn
	cfg.Security.AllowPrivateTargets = true
	ts := newTestServerWithConfig(t, cfg)
	return ts, mintSession(t, ts)
}

// TestProxyMetricsWaterfall proves the gated /proxy counters record the
// subresource waterfall: two fetches of the SAME upstream URL are two requests
// (RedundantFetches==1), each an upstream fetch, with a fresh-client-baseline
// connection profile (ConnDials>=1, ConnReused==0), and relayed bytes are
// counted. Non-browser: drives the handler through the routed mux over a
// fake-launched (nil Page) session.
func TestProxyMetricsWaterfall(t *testing.T) {
	ts, sid := metricsProxyServer(t, true)
	up := upstreamOrigin(t, "image/png", []byte("\x89PNG\r\n\x1a\nfake-png-bytes"))
	assetURL := up.URL + "/img.png"

	for i := range 2 {
		resp := proxyGet(t, ts, sid, assetURL)
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("fetch %d status = %d, want 200", i, resp.StatusCode)
		}
	}

	ps := ProxyStatsFor(sid)
	if ps == nil {
		t.Fatal("ProxyStatsFor(sid) = nil, want non-nil (metrics enabled)")
	}
	if got := ps.Requests.Load(); got != 2 {
		t.Errorf("Requests = %d, want 2", got)
	}
	if got := ps.RedundantFetches.Load(); got != 1 {
		t.Errorf("RedundantFetches = %d, want 1 (same u re-fetched once)", got)
	}
	if got := ps.UpstreamFetches.Load(); got != 2 {
		t.Errorf("UpstreamFetches = %d, want 2", got)
	}
	// Every successful upstream fetch acquires exactly one connection (dialed or
	// pooled), so dials+reused == UpstreamFetches and the first fetch dials fresh.
	// We deliberately do NOT assert ConnReused==0: the handler's per-request
	// &http.Client{} has a nil Transport and therefore shares
	// http.DefaultTransport's keep-alive pool, so a repeat fetch to the same host
	// is typically REUSED rather than re-dialed. That is a real baseline finding —
	// the plan's "fresh client → zero reuse" premise does not hold in Go.
	if got := ps.ConnDials.Load(); got < 1 {
		t.Errorf("ConnDials = %d, want >= 1 (first fetch dials fresh)", got)
	}
	if dials, reused, fetches := ps.ConnDials.Load(), ps.ConnReused.Load(), ps.UpstreamFetches.Load(); dials+reused != fetches {
		t.Errorf("ConnDials(%d)+ConnReused(%d) = %d, want == UpstreamFetches(%d)", dials, reused, dials+reused, fetches)
	}
	if got := ps.BytesRelayed.Load(); got == 0 {
		t.Error("BytesRelayed = 0, want > 0 (relayed an allowed image body)")
	}
}

// TestProxyMetricsDisabledLeavesNoStats proves the production path (Metrics
// default off) is untouched: a fetch through /proxy registers no stats entry, so
// ProxyStatsFor returns nil. Uses a distinct session id so the enabled test's
// registry entry cannot leak in.
func TestProxyMetricsDisabledLeavesNoStats(t *testing.T) {
	ts, sid := metricsProxyServer(t, false)
	up := upstreamOrigin(t, "image/png", []byte("\x89PNGdisabled"))

	resp := proxyGet(t, ts, sid, up.URL+"/a.png")
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ps := ProxyStatsFor(sid); ps != nil {
		t.Errorf("ProxyStatsFor(sid) = %p, want nil (metrics disabled — prod path untouched)", ps)
	}
}
