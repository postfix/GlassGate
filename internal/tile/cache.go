package tile

import "container/list"

// dedupCap bounds the per-session content-addressed dedup cache (TILE-03, D-08).
// A 1366x768 screen is 18 tiles at 256x256 (24 at a wider viewport); 512 entries
// is ~20-28 screens' worth of DISTINCT tile content — enough to reuse recurring
// content across scroll-back and toolbars while staying memory-bounded. A cached
// entry is one tile's encoded bytes (a small PNG for text/UI, a ~5-15 KiB JPEG
// for a photo tile — >256-colour tiles never PNG-bloat), so the whole cache is
// on the order of a few MiB, and a long frame sequence provably cannot grow it
// without limit (LRU eviction, proven by the bounded-growth test).
const dedupCap = 512

// cacheEntry is one dedup-cache value: a tile's encoded bytes and the format
// label that produced them. Keyed by the tile's content hash (the FNV-1a-64 that
// also drives change-detection — the hash does double duty per TILE-03).
type cacheEntry struct {
	format string
	data   []byte
}

// dedupCache is a bounded, content-addressed LRU cache of encoded tile bytes
// (TILE-03). It is distinct from the Sink's per-attach diff baseline: the
// baseline is per-attach frame state (which tile changed), whereas these
// content-addressed encoded bytes are safe to reuse for any recurring tile
// content within the session. It is NOT internally synchronized — the Sink holds
// its mutex across every access — so it needs no lock of its own.
type dedupCache struct {
	cap int
	ll  *list.List               // front = most-recently-used
	m   map[uint64]*list.Element // hash -> element whose Value is entryNode
}

// entryNode is what a list element carries: the key plus its cacheEntry, so
// eviction (which starts from the list) can delete the map key.
type entryNode struct {
	hash  uint64
	entry cacheEntry
}

func newDedupCache(capacity int) *dedupCache {
	if capacity < 1 {
		capacity = 1
	}
	return &dedupCache{cap: capacity, ll: list.New(), m: make(map[uint64]*list.Element, capacity)}
}

// get returns the cached entry for hash, marking it most-recently-used, or
// (zero, false) on a miss.
func (c *dedupCache) get(hash uint64) (cacheEntry, bool) {
	if el, ok := c.m[hash]; ok {
		c.ll.MoveToFront(el)
		return el.Value.(*entryNode).entry, true
	}
	return cacheEntry{}, false
}

// put inserts (or refreshes) the entry for hash as most-recently-used, evicting
// the least-recently-used entry when the cache would exceed its cap.
func (c *dedupCache) put(hash uint64, e cacheEntry) {
	if el, ok := c.m[hash]; ok {
		el.Value.(*entryNode).entry = e
		c.ll.MoveToFront(el)
		return
	}
	c.m[hash] = c.ll.PushFront(&entryNode{hash: hash, entry: e})
	if c.ll.Len() > c.cap {
		if back := c.ll.Back(); back != nil {
			node := back.Value.(*entryNode)
			c.ll.Remove(back)
			delete(c.m, node.hash)
		}
	}
}

// len reports the current number of cached entries (<= cap). Test/introspection
// only.
func (c *dedupCache) len() int { return c.ll.Len() }
