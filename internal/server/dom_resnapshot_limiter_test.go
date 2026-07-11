package server

import (
	"testing"
	"time"
)

// TestResnapshotLimiterFloodBounded is the DOS-02 core bound: a burst of requests
// at a single instant (a flood — no time for refill) is allowed EXACTLY up to the
// bucket capacity, then dropped. This is the falsifiable "bounded dom.Resync
// invocations" property (red-team F7): an unbounded/absent limiter would allow all.
func TestResnapshotLimiterFloodBounded(t *testing.T) {
	l := newResnapshotLimiter(8, 5*time.Second)
	now := time.Unix(1_700_000_000, 0)
	allowed := 0
	for range 100 {
		if l.allowAt(now) { // same instant: no refill between calls
			allowed++
		}
	}
	if allowed != 8 {
		t.Errorf("flood of 100 at one instant allowed %d, want exactly burst=8", allowed)
	}
}

// TestResnapshotLimiterRefills proves the bucket refills over time so a legit,
// spaced-out drift recovery is never starved: after draining the burst, one token
// returns per refill interval.
func TestResnapshotLimiterRefills(t *testing.T) {
	l := newResnapshotLimiter(4, 5*time.Second)
	now := time.Unix(1_700_000_000, 0)
	for i := range 4 {
		if !l.allowAt(now) {
			t.Fatalf("initial token %d should be allowed", i)
		}
	}
	if l.allowAt(now) {
		t.Fatalf("bucket must be empty after draining the burst")
	}
	// One refill interval later → exactly one token back.
	now = now.Add(5 * time.Second)
	if !l.allowAt(now) {
		t.Errorf("a token must refill after one refill interval")
	}
	if l.allowAt(now) {
		t.Errorf("only ONE token should refill per interval (got a second)")
	}
}

// TestResnapshotLimiterRefillCapped proves a long idle does NOT let tokens
// accumulate past the burst — otherwise an attacker could idle then unleash a
// giant burst (defeating the bound).
func TestResnapshotLimiterRefillCapped(t *testing.T) {
	l := newResnapshotLimiter(4, time.Second)
	now := time.Unix(1_700_000_000, 0)
	// Idle 100 refill intervals — tokens must cap at burst, not 100.
	now = now.Add(100 * time.Second)
	allowed := 0
	for range 100 {
		if l.allowAt(now) {
			allowed++
		}
	}
	if allowed != 4 {
		t.Errorf("after a long idle, allowed %d at one instant, want capped at burst=4", allowed)
	}
}

// TestResnapshotLimiterNonBlocking proves allow() NEVER sleeps/blocks — the whole
// point of DOS-02 (a blocking limiter would stall the readLoop's control+input
// under flood). A tight loop of many real allow() calls must complete far faster
// than any plausible sleep budget.
func TestResnapshotLimiterNonBlocking(t *testing.T) {
	l := newResnapshotLimiter(8, 5*time.Second)
	start := time.Now()
	for range 100_000 {
		l.allow() // most return false (bucket drained) — must NOT sleep
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Errorf("100k allow() calls took %s — a non-blocking limiter must be near-instant (it must never sleep)", elapsed)
	}
}

// TestResnapshotLimiterZeroBurstFloored guards the constructor floor: a nonsensical
// burst < 1 (config validation already rejects it, but defensively) still yields a
// usable bucket rather than one that drops everything.
func TestResnapshotLimiterZeroBurstFloored(t *testing.T) {
	l := newResnapshotLimiter(0, time.Second)
	if !l.allowAt(time.Unix(1_700_000_000, 0)) {
		t.Errorf("burst<1 must be floored to 1 so at least one recovery is allowed")
	}
}
