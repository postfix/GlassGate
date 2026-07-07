package tile

import "testing"

// TestDedupCacheLRUBounded is the rigorous memory-bound proof (TILE-03, D-08):
// inserting more distinct entries than the cap keeps the cache at exactly the
// cap via LRU eviction, evicting the least-recently-used entry and retaining the
// most recent. A long session provably cannot grow it without limit.
func TestDedupCacheLRUBounded(t *testing.T) {
	const cap = 4
	c := newDedupCache(cap)

	for i := range uint64(cap) {
		c.put(i, cacheEntry{format: "png", data: []byte{byte(i)}})
	}
	if c.len() != cap {
		t.Fatalf("after %d puts: len=%d, want %d", cap, c.len(), cap)
	}

	// Touch key 0 so it becomes most-recently-used; key 1 is now the LRU.
	if _, ok := c.get(0); !ok {
		t.Fatal("key 0 should be present")
	}
	// Insert a new key -> evicts the LRU (key 1), stays at cap.
	c.put(99, cacheEntry{format: "png", data: []byte{99}})
	if c.len() != cap {
		t.Fatalf("post-eviction len=%d, want %d", c.len(), cap)
	}
	if _, ok := c.get(1); ok {
		t.Fatal("key 1 (LRU) should have been evicted")
	}
	if _, ok := c.get(0); !ok {
		t.Fatal("key 0 (recently used) should survive")
	}
	if _, ok := c.get(99); !ok {
		t.Fatal("newest key 99 should be present")
	}

	// Overflow hard: 10x the cap distinct keys -> never exceeds cap.
	for i := range uint64(10 * cap) {
		c.put(1000+i, cacheEntry{format: "png", data: []byte{byte(i)}})
		if c.len() > cap {
			t.Fatalf("cache grew to %d, exceeds cap %d", c.len(), cap)
		}
	}
	if c.len() != cap {
		t.Fatalf("final len=%d, want %d", c.len(), cap)
	}
}

// TestDedupCacheRefreshInPlace: re-putting an existing key updates its value
// without growing the cache.
func TestDedupCacheRefreshInPlace(t *testing.T) {
	c := newDedupCache(2)
	c.put(7, cacheEntry{format: "png", data: []byte{1}})
	c.put(7, cacheEntry{format: "jpeg", data: []byte{2, 2}})
	if c.len() != 1 {
		t.Fatalf("refresh should not grow: len=%d, want 1", c.len())
	}
	got, ok := c.get(7)
	if !ok || got.format != "jpeg" || len(got.data) != 2 {
		t.Fatalf("refresh did not update value: %+v ok=%v", got, ok)
	}
}
