package dom

import (
	"testing"
)

// TestSnapshotOverCapBoundary is the DOS-01 falsifiable boundary (red-team F6):
// a legit large snapshot (the Wikipedia 3.6 MB baseline — the one live public
// HYBRID proof) MUST pass, while a compression-bomb-sized snapshot (>> cap) is
// rejected. It pins the cap ordering against the concrete measured baseline: a
// too-small cap (e.g. a 1 MiB-class proxyMaxBytes) would reject Wikipedia = a
// forbidden false-positive fallback and fail this test.
func TestSnapshotOverCapBoundary(t *testing.T) {
	cases := []struct {
		name    string
		size    int
		overCap bool
	}{
		{"tiny", 512, false},
		{"wikipedia-baseline-3.6MB", 3_600_000, false},
		{"just-under-cap", domSnapshotMaxBytes, false},
		{"just-over-cap", domSnapshotMaxBytes + 1, true},
		{"bomb-64MB", 64 << 20, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// A byte slice of the given length stands in for the serialized payload;
			// snapshotOverCap decides purely on len (content-agnostic).
			payload := make([]byte, c.size)
			if got := snapshotOverCap(payload); got != c.overCap {
				t.Errorf("snapshotOverCap(%d bytes) = %v, want %v (cap=%d)", c.size, got, c.overCap, domSnapshotMaxBytes)
			}
		})
	}
	// Sanity: the cap must exceed the measured Wikipedia baseline with margin, or a
	// legit HYBRID page would be falsely demoted (locked NO-FALSE-POSITIVE).
	if domSnapshotMaxBytes < 3_600_000 {
		t.Fatalf("domSnapshotMaxBytes=%d < Wikipedia 3.6 MB baseline: a legit large snapshot would be falsely rejected", domSnapshotMaxBytes)
	}
}

// TestSnapshotOverCapFlag proves the per-session over-cap flag plumbing the hybrid
// detector reads to degrade an over-cap session to the pixel fallback: default
// false, set/read, per-session isolation, and forget (producer-stop cleanup).
func TestSnapshotOverCapFlag(t *testing.T) {
	const a, b = "s_over_cap_a", "s_over_cap_b"
	t.Cleanup(func() { ForgetSnapshotOverCap(a); ForgetSnapshotOverCap(b) })

	if SnapshotOverCap(a) {
		t.Fatalf("fresh session must default to not-over-cap")
	}
	overCapFlag(a).Store(true)
	if !SnapshotOverCap(a) {
		t.Errorf("SnapshotOverCap(a) = false after set, want true")
	}
	if SnapshotOverCap(b) {
		t.Errorf("SnapshotOverCap(b) = true, want false (per-session isolation — b never set)")
	}
	ForgetSnapshotOverCap(a)
	if SnapshotOverCap(a) {
		t.Errorf("SnapshotOverCap(a) = true after ForgetSnapshotOverCap, want false")
	}
}

// TestSnapshotOverCapStatShape is a cheap guard that the DOS-01 stat is a distinct,
// atomically-bumpable counter (the harness/leak-check reads it out-of-band).
func TestSnapshotOverCapStatShape(t *testing.T) {
	var s Stats
	s.SnapshotsOverCap.Add(1)
	s.SnapshotsOverCap.Add(1)
	if got := s.SnapshotsOverCap.Load(); got != 2 {
		t.Errorf("SnapshotsOverCap = %d, want 2", got)
	}
}
