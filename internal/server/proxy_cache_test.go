package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// proxy_cache_test.go — deterministic (-p 1-safe, no browser) tests for the
// ASSET-04 asset cache + ASSET-03 sniff-and-restrict. The cookie-KEYED
// no-cross-user-leak property is proven two ways: purely at the key level here
// (different Cookie header => different key) and end-to-end with real cookie jars
// in proxy_cookie_browser_test.go (requireChromium).

// pngBytes is a minimal valid PNG header http.DetectContentType sniffs as
// image/png (the 8-byte signature is sufficient).
var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRfake")

// TestProxyAssetCacheKeyCookieHash proves the cache key includes a hash of the
// exact Cookie header — the structural no-cross-user-leak guard (D-35-2): two
// users' different cookies can never collide onto one cached-asset key.
func TestProxyAssetCacheKeyCookieHash(t *testing.T) {
	u := "https://cdn.example.com/a.png"
	if assetCacheKey(u, "sid=A") == assetCacheKey(u, "sid=B") {
		t.Fatal("different Cookie headers -> SAME cache key: a cross-user leak")
	}
	if assetCacheKey(u, "") != assetCacheKey(u, "") {
		t.Fatal("empty Cookie header key not stable")
	}
	if assetCacheKey(u, "sid=A") == assetCacheKey("https://cdn.example.com/b.png", "sid=A") {
		t.Fatal("different URLs -> SAME key")
	}
}

// TestAssetCacheLRUEvictsOverCap proves the byte-cap evicts the oldest entry and
// never exceeds the cap (a bounded cache, D-35-2).
func TestAssetCacheLRUEvictsOverCap(t *testing.T) {
	mk := func(n int) *assetEntry {
		return &assetEntry{body: make([]byte, n), expiresAt: time.Now().Add(time.Hour)}
	}
	c := newAssetCache(2500) // one 1000+512 entry fits; two (3024) do not
	c.put("k1", mk(1000))
	c.put("k2", mk(1000))
	if _, ok := c.get("k1"); ok {
		t.Error("k1 not evicted after the cap was exceeded")
	}
	if _, ok := c.get("k2"); !ok {
		t.Error("k2 (newest) evicted but should remain")
	}
	if c.bytes() > c.maxBytes {
		t.Errorf("curBytes %d exceeds cap %d", c.bytes(), c.maxBytes)
	}
}

// TestAssetCacheLRURecency proves eviction follows recency, not insertion order:
// a get() promotes an entry so a later put evicts the least-recently-used one.
func TestAssetCacheLRURecency(t *testing.T) {
	mk := func(n int) *assetEntry {
		return &assetEntry{body: make([]byte, n), expiresAt: time.Now().Add(time.Hour)}
	}
	c := newAssetCache(3200) // fits two 1512-byte entries (3024), not three
	c.put("k1", mk(1000))
	c.put("k2", mk(1000))
	c.get("k1")           // k1 becomes most-recently-used
	c.put("k3", mk(1000)) // over cap -> evict LRU (k2)
	if _, ok := c.get("k2"); ok {
		t.Error("k2 (least-recently-used) not evicted")
	}
	if _, ok := c.get("k1"); !ok {
		t.Error("k1 (recently used) wrongly evicted")
	}
	if _, ok := c.get("k3"); !ok {
		t.Error("k3 (newest) wrongly evicted")
	}
}

// TestAssetCacheDecision covers the D-35-2 bypass floor + the store heuristic
// (store only if fresh via max-age OR revalidatable via a validator).
func TestAssetCacheDecision(t *testing.T) {
	resp := func(status int, kv ...string) *http.Response {
		h := http.Header{}
		for i := 0; i+1 < len(kv); i += 2 {
			h.Add(kv[i], kv[i+1])
		}
		return &http.Response{StatusCode: status, Header: h}
	}
	cases := []struct {
		name       string
		r          *http.Response
		redirected bool
		wantStore  bool
	}{
		{"maxage", resp(200, "Cache-Control", "max-age=300"), false, true},
		{"etag_only", resp(200, "ETag", "v1"), false, true},
		{"lastmod_only", resp(200, "Last-Modified", "Wed, 21 Oct 2026 07:28:00 GMT"), false, true},
		{"no_signals", resp(200), false, false},
		{"set_cookie", resp(200, "Set-Cookie", "x=1", "Cache-Control", "max-age=300"), false, false},
		{"private", resp(200, "Cache-Control", "private, max-age=300"), false, false},
		{"no_store", resp(200, "Cache-Control", "no-store"), false, false},
		{"vary", resp(200, "Vary", "Accept", "Cache-Control", "max-age=300"), false, false},
		{"redirected", resp(200, "Cache-Control", "max-age=300"), true, false},
		{"not_200", resp(206, "Cache-Control", "max-age=300"), false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, exp := assetCacheDecision(tc.r, tc.redirected)
			if store != tc.wantStore {
				t.Fatalf("store = %v, want %v", store, tc.wantStore)
			}
			if store && tc.name == "maxage" && !exp.After(time.Now().Add(4*time.Minute)) {
				t.Errorf("max-age=300 expiry = %v, want ~5m out", exp)
			}
		})
	}
}

// TestProxyAssetSniffAndRestrict proves D-35-3: an empty upstream Content-Type is
// sniffed and relayed ONLY if it resolves to a passive image type; html/js/text/
// unknown-binary are 415'd before any body copy, and a relayed image gets the
// sniffed Content-Type with a byte-intact body.
func TestProxyAssetSniffAndRestrict(t *testing.T) {
	ts := proxyTestServer(t, true)
	sid := mintSession(t, ts)
	cases := []struct {
		name   string
		body   []byte
		want   int
		wantCT string
	}{
		{"png", pngBytes, http.StatusOK, "image/png"},
		{"gif", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00"), http.StatusOK, "image/gif"},
		{"jpeg", []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00"), http.StatusOK, "image/jpeg"},
		{"html", []byte("<!doctype html><html><body>hi</body></html>"), http.StatusUnsupportedMediaType, ""},
		{"js", []byte("function pwn(){return 1}"), http.StatusUnsupportedMediaType, ""},
		{"text", []byte("just some plain text content here"), http.StatusUnsupportedMediaType, ""},
		{"unknown_binary", []byte{0x1f, 0x2e, 0x3d, 0x4c, 0x5b, 0x00, 0x99, 0xab, 0xcd}, http.StatusUnsupportedMediaType, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			up := upstreamOrigin(t, "", tc.body) // empty CT (sniff suppressed by helper)
			resp := proxyGet(t, ts, sid, up.URL+"/a")
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
			if tc.want == http.StatusOK {
				got, _ := io.ReadAll(resp.Body)
				if string(got) != string(tc.body) {
					t.Errorf("body = %q, want %q (MultiReader must preserve the sniff prefix)", got, tc.body)
				}
				if ct := resp.Header.Get("Content-Type"); ct != tc.wantCT {
					t.Errorf("Content-Type = %q, want %q (sniffed)", ct, tc.wantCT)
				}
			}
		})
	}
}

// TestProxyAssetCacheServesFreshHit proves the ASSET-04 win: a second fetch of a
// max-age asset (same URL, same empty cookie) is served from the cache WITHOUT a
// second upstream round-trip.
func TestProxyAssetCacheServesFreshHit(t *testing.T) {
	var hits atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=300")
		_, _ = w.Write(pngBytes)
	}))
	t.Cleanup(up.Close)
	ts := proxyTestServer(t, true)
	sid := mintSession(t, ts)
	for i := range 2 {
		resp := proxyGet(t, ts, sid, up.URL+"/a.png")
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("fetch %d: status %d, want 200", i, resp.StatusCode)
		}
		if string(body) != string(pngBytes) {
			t.Fatalf("fetch %d: body mismatch", i)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("upstream hit %d times, want 1 (2nd fetch must be a fresh cache hit)", hits.Load())
	}
}

// TestProxyAssetCacheBypassOnSetCookie proves a Set-Cookie response is NEVER
// cached (D-35-2 bypass floor): the second fetch re-hits the upstream.
func TestProxyAssetCacheBypassOnSetCookie(t *testing.T) {
	var hits atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=300")
		w.Header().Set("Set-Cookie", "sess=abc; Path=/")
		_, _ = w.Write(pngBytes)
	}))
	t.Cleanup(up.Close)
	ts := proxyTestServer(t, true)
	sid := mintSession(t, ts)
	for i := range 2 {
		resp := proxyGet(t, ts, sid, up.URL+"/a.png")
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("fetch %d: status %d, want 200", i, resp.StatusCode)
		}
	}
	if hits.Load() != 2 {
		t.Errorf("upstream hit %d times, want 2 (Set-Cookie response must bypass the cache)", hits.Load())
	}
}

// TestProxyAssetCacheRevalidates proves a stale entry with a validator is served
// via a conditional GET that resolves to 304 (no body re-transfer), not a fresh
// full download.
func TestProxyAssetCacheRevalidates(t *testing.T) {
	var full, notmod atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == "v1" {
			notmod.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		full.Add(1)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("ETag", "v1") // no max-age -> stored stale, revalidate on next hit
		_, _ = w.Write(pngBytes)
	}))
	t.Cleanup(up.Close)
	ts := proxyTestServer(t, true)
	sid := mintSession(t, ts)
	for i := range 2 {
		resp := proxyGet(t, ts, sid, up.URL+"/a.png")
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("fetch %d: status %d, want 200", i, resp.StatusCode)
		}
		if string(body) != string(pngBytes) {
			t.Fatalf("fetch %d: body mismatch (revalidated body must be the stored bytes)", i)
		}
	}
	if full.Load() != 1 || notmod.Load() != 1 {
		t.Errorf("full=%d notmod=%d, want full=1 notmod=1 (2nd fetch revalidates to 304)", full.Load(), notmod.Load())
	}
}

// TestProxyAssetCacheConcurrentRevalidateRace is the -race regression for
// F-35-QA-revalidate-race. It hammers ONE stale-but-revalidatable cache key with
// many concurrent proxy requests; each takes the get -> stale -> revalidate -> 304
// path that refreshes the entry's expiresAt. Pre-fix, the 304 branch mutated the
// SHARED *assetEntry's expiresAt (revalidate.expiresAt = ...) while sibling
// goroutines read that same field in the freshness check — an unsynchronized field
// write `go test -race` flags. With get() returning a per-call copy under c.mu and
// the refresh routed through assetCache.refreshExpiry (also under c.mu), every
// access is lock-serialized and -race stays clean. Pure httptest, no Chromium,
// deterministic and -p 1-safe.
func TestProxyAssetCacheConcurrentRevalidateRace(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == "v1" {
			w.WriteHeader(http.StatusNotModified) // no max-age -> refreshed expiry stays stale
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("ETag", "v1") // no max-age -> stored stale, revalidatable
		_, _ = w.Write(pngBytes)
	}))
	t.Cleanup(up.Close)

	ts := proxyTestServer(t, true)
	sid := mintSession(t, ts)
	assetURL := up.URL + "/a.png"

	// Prime (sequential): one fetch stores the stale, revalidatable entry so every
	// concurrent request below takes the revalidate -> 304 path that touches
	// expiresAt on the same shared key.
	resp := proxyGet(t, ts, sid, assetURL)
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	// proxyGet calls t.Fatalf, which may only run on the test goroutine, so the
	// concurrent workers fetch raw and report via t.Errorf (goroutine-safe).
	proxyURL := ts.URL + "/proxy/" + sid + "?u=" + url.QueryEscape(assetURL)
	const goroutines, iters = 24, 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start // released together to maximize read/write overlap on expiresAt
			for range iters {
				r, err := http.Get(proxyURL)
				if err != nil {
					t.Errorf("concurrent revalidate GET: %v", err)
					return
				}
				body, _ := io.ReadAll(r.Body)
				_ = r.Body.Close()
				if r.StatusCode != http.StatusOK {
					t.Errorf("concurrent revalidate: status %d, want 200", r.StatusCode)
					return
				}
				if string(body) != string(pngBytes) {
					t.Errorf("concurrent revalidate: body mismatch, want the stored bytes")
					return
				}
			}
		}()
	}
	close(start)
	wg.Wait()
}

// TestProxyCookieCacheLogic proves the cookie-header cache's TTL, navGen, and
// explicit-invalidate freshness rules (D-35-4) in isolation from any browser.
func TestProxyCookieCacheLogic(t *testing.T) {
	c := newCookieCache()
	key := cookieCacheKey("s1", "https://x.example")
	now := time.Now()
	c.store(key, "a=1", 0, now)
	if h, ok := c.lookup(key, 0, now.Add(time.Second)); !ok || h != "a=1" {
		t.Errorf("fresh same-gen lookup = (%q,%v), want (a=1,true)", h, ok)
	}
	if _, ok := c.lookup(key, 0, now.Add(3*time.Second)); ok {
		t.Error("stale (past TTL) lookup returned a hit")
	}
	if _, ok := c.lookup(key, 1, now.Add(time.Second)); ok {
		t.Error("navGen change did not invalidate the entry")
	}
	c.store(key, "a=1", 0, now)
	c.invalidate(key)
	if _, ok := c.lookup(key, 0, now); ok {
		t.Error("invalidate did not remove the entry")
	}
}

// TestProxyCookieCacheCoalesces proves the singleflight coalescing (D-35-4): a
// page's concurrent subresource cookie fetches for one (session,origin) collapse
// to a SINGLE CDP round-trip, not one per asset.
func TestProxyCookieCacheCoalesces(t *testing.T) {
	c := newCookieCache()
	key := cookieCacheKey("s1", "https://x.example")
	var calls atomic.Int64
	fetch := func() string {
		calls.Add(1)
		time.Sleep(30 * time.Millisecond) // hold the leader so waiters overlap
		return "a=1"
	}
	var wg sync.WaitGroup
	now := time.Now()
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if h, _ := c.getOrFetch(key, 0, now, fetch); h != "a=1" {
				t.Errorf("coalesced header = %q, want a=1", h)
			}
		}()
	}
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Errorf("fetch called %d times for 10 concurrent identical lookups, want 1 (coalesced)", got)
	}
}
