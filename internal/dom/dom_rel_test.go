package dom

import (
	"hash/fnv"
	"testing"
)

func hashPayload(b []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(b)
	return h.Sum64()
}

// TestSnapshotCoalesce locks the REL-01 snapshot dedup: the pure
// shouldCoalesceSnapshot decision dom.go's forward uses to drop a pathological
// IDENTICAL re-snapshot storm (the P31 anti-instrument drove 88 near-identical
// multi-MB snapshots) without ever dropping a content-changing snapshot.
// Chromium-free by construction — it is a hash comparison.
func TestSnapshotCoalesce(t *testing.T) {
	const hA, hB uint64 = 0x1111, 0x2222
	cases := []struct {
		name              string
		newHash, lastHash uint64
		want              bool // true == coalesce (drop)
	}{
		{"first snapshot (lastHash zero) always passes", hA, 0, false},
		{"identical consecutive snapshot is coalesced", hA, hA, true},
		{"content-changing snapshot passes", hB, hA, false},
		{"zero newHash with zero last still passes (no prior send)", 0, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldCoalesceSnapshot(tc.newHash, tc.lastHash); got != tc.want {
				t.Fatalf("shouldCoalesceSnapshot(new=%#x, last=%#x) = %v, want %v",
					tc.newHash, tc.lastHash, got, tc.want)
			}
		})
	}
}

// TestSnapshotCoalesceEmptyThenContent is the regression guard for the Phase-32
// blank-mirror bug: the kiosk flow emits an empty about:blank FullSnapshot, then
// (~200ms later) the real post-navigation snapshot. A time-based floor dropped
// the second (real) one, leaving an empty mirror + failed clicks + empty IME.
// Content-hash dedup MUST let the distinct real snapshot through while still
// coalescing a byte-identical repeat.
func TestSnapshotCoalesceEmptyThenContent(t *testing.T) {
	empty := hashPayload([]byte(`[{"type":4,"data":{"href":"about:blank"}},{"type":2,"data":{"node":{"id":1}}}]`))
	loaded := hashPayload([]byte(`[{"type":4,"data":{"href":"http://x/"}},{"type":2,"data":{"node":{"id":1,"childNodes":[{"id":2}]}}}]`))

	// First (empty about:blank) snapshot always passes — no prior send.
	if shouldCoalesceSnapshot(empty, 0) {
		t.Fatal("first (empty about:blank) snapshot must pass")
	}
	// The real post-nav snapshot differs from the empty one -> MUST pass (the bug).
	if shouldCoalesceSnapshot(loaded, empty) {
		t.Fatal("real post-navigation snapshot must NOT be coalesced against the empty about:blank snapshot (blank-mirror regression)")
	}
	// A byte-identical repeat of the loaded snapshot IS coalesced (storm bound).
	if !shouldCoalesceSnapshot(loaded, loaded) {
		t.Fatal("an identical repeated snapshot must be coalesced")
	}
}
