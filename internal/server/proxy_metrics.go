package server

import (
	"sync"
	"sync/atomic"
)

// proxy_metrics.go — measurement-only /proxy subresource-waterfall counters
// (MEAS-03). These are active ONLY under cfg.Metrics.Enabled (prod default
// false), so the production /proxy egress path is byte-for-byte unchanged and
// the instrumentation adds no egress behavior. Mirrors internal/dom's per-sid
// statsRegistry pattern (dom.go:323).
//
// TLS-handshake count is a real dial/handshake count: on the loopback http
// corpus it is 0 (no TLS), so there it is a dial-count PROXY — the honest TLS
// evidence is the qualitative bbc.com run.

// proxyStats holds the per-session /proxy waterfall counters. The counters are
// atomic because a session's subresource fetches may run concurrently; seen
// (guarded by mu) tracks the set of distinct upstream URLs so a repeat fetch of
// the same asset is scored as a redundant re-fetch.
type proxyStats struct {
	Requests         atomic.Uint64
	UpstreamFetches  atomic.Uint64
	RedundantFetches atomic.Uint64
	ConnDials        atomic.Uint64
	ConnReused       atomic.Uint64
	TLSHandshakes    atomic.Uint64
	BytesRelayed     atomic.Uint64

	// ASSET-04 (Phase 35, D-35-7): cookie-CDP-call amortization + asset-cache
	// hit/miss counters. CookieCDPCalls counts real sess.Page.Cookies() round-
	// trips (the amortized code makes far fewer than one-per-request); CacheHits /
	// CacheMisses count global asset-cache outcomes attributed to the requesting
	// session (a warm cross-session hit drives the redundant-upstream count -> 0).
	CookieCDPCalls atomic.Uint64
	CacheHits      atomic.Uint64
	CacheMisses    atomic.Uint64

	mu   sync.Mutex
	seen map[string]bool
}

// proxyStatsRegistry maps session id -> *proxyStats (harness plumbing),
// mirroring dom.statsRegistry.
var proxyStatsRegistry sync.Map // map[string]*proxyStats

// RegisterProxyStats records stats for sid (harness plumbing). Overwrites any
// prior entry.
func RegisterProxyStats(sid string, s *proxyStats) { proxyStatsRegistry.Store(sid, s) }

// ProxyStatsFor returns the /proxy waterfall stats for sid, or nil if none
// (harness plumbing; the perf/domgate harness reads it as server.ProxyStatsFor).
func ProxyStatsFor(sid string) *proxyStats {
	if v, ok := proxyStatsRegistry.Load(sid); ok {
		return v.(*proxyStats)
	}
	return nil
}

// proxyStatsGetOrCreate returns the existing stats for sid, or lazily stores a
// fresh one so the first metrics-on request for a session starts counting.
func proxyStatsGetOrCreate(sid string) *proxyStats {
	if v, ok := proxyStatsRegistry.Load(sid); ok {
		return v.(*proxyStats)
	}
	v, _ := proxyStatsRegistry.LoadOrStore(sid, &proxyStats{})
	return v.(*proxyStats)
}

// markURL records an upstream URL fetch and reports whether it is redundant (the
// same upstream URL was already fetched for this session). A URL already present
// is NOT re-inserted, so seen holds the set of distinct upstream URLs.
func (p *proxyStats) markURL(u string) (redundant bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seen == nil {
		p.seen = make(map[string]bool)
	}
	if p.seen[u] {
		return true
	}
	p.seen[u] = true
	return false
}
