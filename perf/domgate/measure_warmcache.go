package main

import (
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"time"

	"github.com/go-rod/rod"
	"github.com/postfix/GlassGate/internal/server"
	"github.com/postfix/GlassGate/internal/session"
)

// measure_warmcache.go — the Phase-35 ASSET-04 cross-session warm-cache probe
// (D-35-7). It loads the SAME article fixture in two sequential sessions on the
// SAME in-process server (so the process-wide asset cache is shared), once with
// the cache OFF (baseline) and once ON (after). The headline signal is the
// deterministic, loopback-valid COUNT session-2 makes upstream: with the cache
// off session 2 re-fetches all 5 subresources; with it on the cross-session
// redundant-upstream count drops to 0 (fresh cache hits) and the per-origin
// cookie-CDP round-trip is amortized. Not a latency/wall-clock measurement
// (D-v6.1-measure-first-loopback-valid).

// expectedArticleAssets is the article fixture's /proxy subresource count
// (34-BASELINE §1: 5 PNGs; the stylesheet is rrweb-inlined, not proxied).
const expectedArticleAssets = 5

// startRigCache is startRig with the ASSET-04 asset-cache/cookie-amortization
// toggle set (the D-35-7 baseline-vs-after arm). Everything else matches
// harnessConfig (shared isolation, metrics on, loopback allowed). Grace stays 0
// so a finished session's browser is reaped promptly across the serial arms.
func startRigCache(chromium, transport, startURL string, cacheEnabled bool) (*serverRig, error) {
	rootDir, err := os.MkdirTemp("", "domgate-warmcache-*")
	if err != nil {
		return nil, err
	}
	cfg := harnessConfig(chromium, transport, startURL, rootDir)
	cfg.AssetProxy.CacheEnabled = cacheEnabled
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	mgr := session.New(cfg, logger)
	srv := server.New(cfg, mgr, logger)
	ts := httptest.NewServer(srv.Handler())
	return &serverRig{cfg: cfg, mgr: mgr, ts: ts, rootDir: rootDir}, nil
}

// warmCacheStats is one session's /proxy waterfall snapshot after its subresource
// load has settled.
type warmCacheStats struct {
	requests  uint64
	upstream  uint64
	redundant uint64
	cacheHits uint64
	cookieCDP uint64
	err       error
}

// loadWarmCacheSession creates a session on rig, opens its client tab, waits for
// the article's /proxy subresource waterfall to complete, and returns the
// per-session counters. The tab is closed before returning (the asset cache lives
// on the server, so it survives the session for the next arm's warm session).
func loadWarmCacheSession(rig *serverRig, br *rod.Browser) warmCacheStats {
	sess, err := rig.mgr.Create()
	if err != nil {
		return warmCacheStats{err: fmt.Errorf("create: %w", err)}
	}
	page, err := clientTab(br, rig.ts.URL+"/browser/"+sess.ID)
	if err != nil {
		return warmCacheStats{err: fmt.Errorf("clientTab: %w", err)}
	}
	defer page.Close()
	if !waitClientRendered(page, sess, "dom", 30*time.Second) {
		return warmCacheStats{err: fmt.Errorf("client did not render within 30s")}
	}
	// Wait for the subresource waterfall to reach the expected count, then a short
	// settle for any in-flight relay.
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ps := server.ProxyStatsFor(sess.ID); ps != nil && ps.Requests.Load() >= expectedArticleAssets {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(750 * time.Millisecond)
	ps := server.ProxyStatsFor(sess.ID)
	if ps == nil {
		return warmCacheStats{err: fmt.Errorf("no /proxy waterfall stats (no absolute subresources routed through /proxy)")}
	}
	return warmCacheStats{
		requests:  ps.Requests.Load(),
		upstream:  ps.UpstreamFetches.Load(),
		redundant: ps.RedundantFetches.Load(),
		cacheHits: ps.CacheHits.Load(),
		cookieCDP: ps.CookieCDPCalls.Load(),
	}
}

// measureWarmCache runs both arms (cache off = baseline, cache on = after)
// SERIALLY, each with a cold session-1 (fills the cache) then a warm session-2
// (loads the same fixture cross-session).
func measureWarmCache(chromium string, br *rod.Browser, url string) []WarmCacheResult {
	var out []WarmCacheResult
	for _, on := range []bool{false, true} {
		wr := WarmCacheResult{Class: "article", CacheEnabled: on}
		rig, err := startRigCache(chromium, "dom", url, on)
		if err != nil {
			wr.Notes = append(wr.Notes, "startRig: "+err.Error())
			out = append(out, wr)
			continue
		}
		s1 := loadWarmCacheSession(rig, br) // cold: populates the cache
		s2 := loadWarmCacheSession(rig, br) // warm: cross-session
		rig.close()
		if s1.err != nil {
			wr.Notes = append(wr.Notes, "session1: "+s1.err.Error())
		}
		if s2.err != nil {
			wr.Notes = append(wr.Notes, "session2: "+s2.err.Error())
		}
		wr.Session1Requests = s1.requests
		wr.Session1UpstreamFetches = s1.upstream
		wr.Session1CookieCDPCalls = s1.cookieCDP
		wr.Session2Requests = s2.requests
		wr.Session2UpstreamFetches = s2.upstream // the cross-session redundant-upstream count (-> 0 when cache on)
		wr.Session2CacheHits = s2.cacheHits
		wr.Session2CookieCDPCalls = s2.cookieCDP
		out = append(out, wr)
	}
	return out
}
