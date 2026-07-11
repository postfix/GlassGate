package server

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// asset_cache.go — the process-wide, cookie-safe, bounded LRU asset cache for the
// DOM asset proxy (ASSET-04, D-35-2). It dedups redundant upstream re-fetches
// ACROSS sessions (the 34-BASELINE §6 cross-session warm-cache lever) for the
// cases the client's Cache-Control does NOT cover (cross-session, cold/expired,
// uncacheable-by-client).
//
// Correctness is load-bearing (cache-correctness-over-hit-rate): a wrong hit is a
// cross-user leak or a stale authed asset, not a perf miss. Two guards make that
// structural: (1) the key includes a hash of the EXACT Cookie header sent, so a
// cookie-bearing asset for user A is a different key than user B's (no cross-user
// leak); (2) the store decision BYPASSES anything that could leak or go stale
// (Set-Cookie, Cache-Control private|no-store, Vary, cross-boundary redirect) and
// only stores a response that is fresh (max-age) or revalidatable (ETag/
// Last-Modified). On a stale hit the handler revalidates conditionally.

// assetCacheKey derives the cache key: the upstream URL plus a SHA-256 hash of the
// EXACT Cookie header sent. Public/no-cookie assets hash the empty string to one
// shared key (the cross-session win); cookie-bearing assets key per exact cookie
// set, so one user's authenticated bytes can never be served to another. The
// cookie header is hashed (never stored), so the key holds no secret.
func assetCacheKey(url, cookieHeader string) string {
	sum := sha256.Sum256([]byte(cookieHeader))
	return url + "\x00" + hex.EncodeToString(sum[:])
}

// assetEntry is one cached upstream response: the buffered body (<= proxyMaxBytes)
// plus the headers needed to relay + revalidate it. expiresAt drives freshness;
// etag/lastModified drive conditional revalidation on a stale hit.
type assetEntry struct {
	body         []byte
	contentType  string
	etag         string
	lastModified string
	expiresAt    time.Time // fresh while now < expiresAt; == storedAt when no max-age (always stale)
}

func (e *assetEntry) fresh(now time.Time) bool { return now.Before(e.expiresAt) }
func (e *assetEntry) revalidatable() bool      { return e.etag != "" || e.lastModified != "" }

// assetCache is a bounded LRU keyed by assetCacheKey, process-wide (one per
// *Server). Access is mutex-guarded — a session's subresources fetch
// concurrently, and the cache is shared across sessions.
type assetCache struct {
	mu       sync.Mutex
	maxBytes int64
	curBytes int64
	ll       *list.List               // front = most-recently-used
	items    map[string]*list.Element // key -> element(*lruItem)
}

type lruItem struct {
	key   string
	entry *assetEntry
	size  int64
}

func newAssetCache(maxBytes int64) *assetCache {
	if maxBytes <= 0 {
		maxBytes = 64 << 20
	}
	return &assetCache{maxBytes: maxBytes, ll: list.New(), items: make(map[string]*list.Element)}
}

// entrySize estimates the bytes an entry occupies (body + a fixed header/overhead
// allowance) so the LRU cap bounds real memory, not just body bytes.
func entrySize(e *assetEntry) int64 { return int64(len(e.body)) + 512 }

// get returns a COPY of the entry for key (moving it to the front) or (nil,false).
// The copy is made under c.mu and is goroutine-local thereafter, so every field a
// caller reads (freshness via expiresAt, the body, the validators) is read from
// its own snapshot — never from the shared *assetEntry that a concurrent 304
// refreshExpiry may be writing. The body slice HEADER is copied; its backing array
// is immutable after store, so sharing it read-only across the copy is safe.
func (c *assetCache) get(key string) (*assetEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.ll.MoveToFront(el)
	cp := *el.Value.(*lruItem).entry
	return &cp, true
}

// put inserts or replaces key's entry and evicts the oldest until within the byte
// cap. A single entry larger than the whole cap is evicted right back out (it can
// never be served without blowing the cap), so the cache never exceeds maxBytes.
func (c *assetCache) put(key string, e *assetEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	sz := entrySize(e)
	if el, ok := c.items[key]; ok {
		it := el.Value.(*lruItem)
		c.curBytes += sz - it.size
		it.entry, it.size = e, sz
		c.ll.MoveToFront(el)
	} else {
		el := c.ll.PushFront(&lruItem{key: key, entry: e, size: sz})
		c.items[key] = el
		c.curBytes += sz
	}
	for c.curBytes > c.maxBytes && c.ll.Len() > 0 {
		c.evictOldestLocked()
	}
}

func (c *assetCache) evictOldestLocked() {
	el := c.ll.Back()
	if el == nil {
		return
	}
	it := el.Value.(*lruItem)
	c.ll.Remove(el)
	delete(c.items, it.key)
	c.curBytes -= it.size
}

// remove deletes key if present (used when a same-URL response later becomes
// uncacheable, e.g. a Set-Cookie appears on a revalidation).
func (c *assetCache) remove(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		it := el.Value.(*lruItem)
		c.ll.Remove(el)
		delete(c.items, it.key)
		c.curBytes -= it.size
	}
}

// refreshExpiry updates the freshness deadline of key's entry to expiresAt and
// bumps its LRU recency, all under c.mu — the sole post-store write to a cached
// *assetEntry field (the 304 conditional-revalidation refresh). Routing the 304
// path through here (instead of mutating the returned copy) keeps expiresAt from
// ever being written without the lock held, so it never races a concurrent get.
// A no-op if the entry was evicted/removed since the caller looked it up.
func (c *assetCache) refreshExpiry(key string, expiresAt time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return
	}
	el.Value.(*lruItem).entry.expiresAt = expiresAt
	c.ll.MoveToFront(el)
}

// len / bytes expose LRU state for tests.
func (c *assetCache) len() int     { c.mu.Lock(); defer c.mu.Unlock(); return c.ll.Len() }
func (c *assetCache) bytes() int64 { c.mu.Lock(); defer c.mu.Unlock(); return c.curBytes }

// cacheDirectives is the parsed subset of a response's Cache-Control the store
// decision needs. s-maxage (shared-cache lifetime) takes precedence over max-age
// for this shared cache.
type cacheDirectives struct {
	noStore   bool
	private   bool
	noCache   bool
	maxAge    time.Duration
	hasMaxAge bool
	sMaxAge   time.Duration
	hasSMax   bool
}

func parseCacheControl(v string) cacheDirectives {
	var d cacheDirectives
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(strings.ToLower(part))
		switch {
		case part == "no-store":
			d.noStore = true
		case part == "private":
			d.private = true
		case part == "no-cache":
			d.noCache = true
		case strings.HasPrefix(part, "max-age="):
			if secs, err := strconv.Atoi(strings.TrimPrefix(part, "max-age=")); err == nil && secs >= 0 {
				d.maxAge, d.hasMaxAge = time.Duration(secs)*time.Second, true
			}
		case strings.HasPrefix(part, "s-maxage="):
			if secs, err := strconv.Atoi(strings.TrimPrefix(part, "s-maxage=")); err == nil && secs >= 0 {
				d.sMaxAge, d.hasSMax = time.Duration(secs)*time.Second, true
			}
		}
	}
	return d
}

// assetCacheDecision decides whether an upstream 200 response may be stored and
// its freshness expiry. It applies the D-35-2 bypass floor (Set-Cookie / Vary /
// cross-boundary redirect / Cache-Control private|no-store) then the D-35-P3
// store heuristic: store only when the response is fresh (max-age/s-maxage) OR
// revalidatable (ETag/Last-Modified). A response with neither a lifetime nor a
// validator can never be safely reused, so it is not stored (this keeps
// proxy_metrics_test.go's two-identical-fetch waterfall at 2 upstream fetches).
func assetCacheDecision(resp *http.Response, redirected bool) (store bool, expiresAt time.Time) {
	now := time.Now()
	if resp.StatusCode != http.StatusOK {
		return false, time.Time{}
	}
	if len(resp.Header.Values("Set-Cookie")) > 0 {
		return false, time.Time{}
	}
	if resp.Header.Get("Vary") != "" {
		return false, time.Time{}
	}
	if redirected {
		return false, time.Time{}
	}
	d := parseCacheControl(resp.Header.Get("Cache-Control"))
	if d.noStore || d.private {
		return false, time.Time{}
	}
	revalidatable := resp.Header.Get("ETag") != "" || resp.Header.Get("Last-Modified") != ""
	life := time.Duration(0)
	if !d.noCache { // no-cache => store but always revalidate => life 0
		switch {
		case d.hasSMax:
			life = d.sMaxAge
		case d.hasMaxAge:
			life = d.maxAge
		}
	}
	if life <= 0 && !revalidatable {
		return false, time.Time{}
	}
	return true, now.Add(life)
}
