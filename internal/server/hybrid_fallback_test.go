package server

// HYBRID-02/03 (v7.0) unit tests — no browser, both build legs.
//
//   - contentGate: the signal-agnostic hysteresis CORE on synthetic BOOLEAN
//     detection sequences (enter-dwell + latch + no-flap + nav-only-revert), the
//     SC3 proof. Mirrors the video_mode_test.go injected-clock discipline.
//   - runHybridSwap: the F2 teardown-order + composed-teardown proof (the OUTGOING
//     producer stop runs BEFORE the incoming start and is NEVER dropped by the
//     single-slot overwrite hazard).

import (
	"testing"
	"time"
)

// gateStep is the detector's synthetic sampling cadence for these tests.
const gateStep = 100 * time.Millisecond

// gateCounter records latch-callback invocations.
type gateCounter struct{ latches int }

func newTestGate(dwell time.Duration, c *gateCounter) *contentGate {
	return newContentGate(dwell, func() { c.latches++ })
}

// feedGate drives the gate with a constant boolean sample every gateStep for dur,
// starting at t0; returns the time just after the last sample.
func feedGate(g *contentGate, t0 time.Time, dur time.Duration, noGo bool) time.Time {
	end := t0.Add(dur)
	for t := t0; !t.After(end); t = t.Add(gateStep) {
		g.observe(t, noGo)
	}
	return end.Add(gateStep)
}

// TestContentGateSustainedLatchesOnce: a NO-GO signal held past the dwell latches
// exactly once and stays latched (no re-fire while it continues).
func TestContentGateSustainedLatchesOnce(t *testing.T) {
	c := &gateCounter{}
	g := newTestGate(1*time.Second, c)
	base := time.Unix(1_000_000, 0)

	feedGate(g, base, 3*time.Second, true) // well past the 1s dwell

	if c.latches != 1 {
		t.Fatalf("sustained NO-GO: latches = %d, want exactly 1", c.latches)
	}
	if !g.isLatched() {
		t.Fatalf("sustained NO-GO: gate not latched")
	}
}

// TestContentGateTransientBlipNoLatch: a NO-GO blip shorter than the dwell, then GO,
// never latches (the anti-flap enter-dwell invariant — a borderline page's momentary
// canvas/transition blip must not demote it).
func TestContentGateTransientBlipNoLatch(t *testing.T) {
	c := &gateCounter{}
	g := newTestGate(1*time.Second, c)
	base := time.Unix(1_000_000, 0)

	next := feedGate(g, base, 600*time.Millisecond, true) // 0.6s NO-GO < 1s dwell
	feedGate(g, next, 2*time.Second, false)               // then GO

	if c.latches != 0 {
		t.Fatalf("transient blip: latches = %d, want 0 (bounded blip must not latch)", c.latches)
	}
	if g.isLatched() {
		t.Fatalf("transient blip: gate latched, want not latched")
	}
}

// TestContentGateGoNeverLatches: a sustained GO page (the Wikipedia baseline / a text
// article) NEVER latches — no false-positive demotion, ever.
func TestContentGateGoNeverLatches(t *testing.T) {
	c := &gateCounter{}
	g := newTestGate(1*time.Second, c)
	base := time.Unix(1_000_000, 0)

	feedGate(g, base, 10*time.Second, false)

	if c.latches != 0 || g.isLatched() {
		t.Fatalf("GO page: latches = %d latched = %v, want 0 / false", c.latches, g.isLatched())
	}
}

// TestContentGateFlickerBelowDwellNoLatch: a signal that oscillates NO-GO/GO, never
// holding NO-GO continuously for the full dwell, never latches (each GO sample
// re-arms the dwell) — no flap.
func TestContentGateFlickerBelowDwellNoLatch(t *testing.T) {
	c := &gateCounter{}
	g := newTestGate(1*time.Second, c)
	base := time.Unix(1_000_000, 0)

	next := base
	for range 6 {
		next = feedGate(g, next, 700*time.Millisecond, true)  // 0.7s NO-GO (< 1s)
		next = feedGate(g, next, 300*time.Millisecond, false) // GO re-arms the dwell
	}
	if c.latches != 0 || g.isLatched() {
		t.Fatalf("sub-dwell flicker: latches = %d latched = %v, want 0 / false", c.latches, g.isLatched())
	}
}

// TestContentGateStickyNoMidPageReeval: once latched, a subsequent GO reading does
// NOT un-latch (NO-GO is sticky within a page; mid-page re-evaluation never reverts).
func TestContentGateStickyNoMidPageReeval(t *testing.T) {
	c := &gateCounter{}
	g := newTestGate(1*time.Second, c)
	base := time.Unix(1_000_000, 0)

	next := feedGate(g, base, 2*time.Second, true) // latch
	if !g.isLatched() {
		t.Fatalf("expected latch after sustained NO-GO")
	}
	feedGate(g, next, 5*time.Second, false) // GO mid-page: must NOT revert

	if !g.isLatched() {
		t.Fatalf("mid-page GO un-latched the gate — NO-GO must be sticky (no mid-page revert)")
	}
	if c.latches != 1 {
		t.Fatalf("latches = %d, want 1 (no re-fire)", c.latches)
	}
}

// TestContentGateRearmOnNavigation: rearm() (the NAVIGATION hook — pixel→DOM
// re-evaluation is nav-only) resets the latch AND the dwell, so the freshly navigated
// page is classified from scratch: a subsequent GO sequence stays un-latched, and a
// subsequent NO-GO sequence re-latches. This is the SC3 "revert re-evaluated on
// navigation only" proof.
func TestContentGateRearmOnNavigation(t *testing.T) {
	c := &gateCounter{}
	g := newTestGate(1*time.Second, c)
	base := time.Unix(1_000_000, 0)

	// Page 1: NO-GO → latch.
	next := feedGate(g, base, 2*time.Second, true)
	if !g.isLatched() || c.latches != 1 {
		t.Fatalf("page 1: latched=%v latches=%d, want true / 1", g.isLatched(), c.latches)
	}

	// Navigate to page 2 (GO). rearm() re-evaluates from scratch → stays un-latched.
	g.rearm()
	if g.isLatched() {
		t.Fatalf("after rearm: still latched, want un-latched (nav re-evaluation)")
	}
	next = feedGate(g, next, 3*time.Second, false)
	if g.isLatched() || c.latches != 1 {
		t.Fatalf("page 2 (GO): latched=%v latches=%d, want false / 1 (no re-latch on a GO page)", g.isLatched(), c.latches)
	}

	// Navigate to page 3 (NO-GO). rearm() then sustained NO-GO → re-latches.
	g.rearm()
	feedGate(g, next, 2*time.Second, true)
	if !g.isLatched() || c.latches != 2 {
		t.Fatalf("page 3 (NO-GO): latched=%v latches=%d, want true / 2 (re-latch after nav)", g.isLatched(), c.latches)
	}
}

// TestRunHybridSwapTeardownOrder is the red-team F2 proof: the OUTGOING (DOM)
// producer stop is invoked BEFORE the incoming (pixel) producer starts, and the
// teardown recorded via setStop composes BOTH stops — so the DOM producer's teardown
// is NEVER dropped by the single-slot SetStreamStop overwrite that would leak the
// rrweb binding/script/ticker and leave two producers on one mailbox.
func TestRunHybridSwapTeardownOrder(t *testing.T) {
	var order []string
	outgoingStops := 0
	incomingStops := 0
	incomingStarted := false
	var recordedStop func()
	notified := false

	runHybridSwap(
		func() { order = append(order, "stopOutgoing"); outgoingStops++ },
		func() func() {
			order = append(order, "startIncoming")
			incomingStarted = true
			return func() { incomingStops++ }
		},
		func(stop func()) { order = append(order, "setStop"); recordedStop = stop },
		func() { order = append(order, "notify"); notified = true },
	)

	// 1. Exact orchestration order.
	want := []string{"stopOutgoing", "startIncoming", "setStop", "notify"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}

	// 2. OUTGOING stop ran before the incoming producer started (F2 core).
	if !incomingStarted || outgoingStops != 1 {
		t.Fatalf("outgoing stop must run before incoming start: outgoingStops=%d incomingStarted=%v", outgoingStops, incomingStarted)
	}
	if !notified {
		t.Fatalf("client was not notified of the surface switch")
	}

	// 3. The recorded teardown composes BOTH stops (the DOM stop is not dropped).
	if recordedStop == nil {
		t.Fatalf("no teardown recorded via setStop")
	}
	recordedStop()
	if incomingStops != 1 {
		t.Fatalf("composed teardown did not stop the incoming producer (incomingStops=%d)", incomingStops)
	}
	if outgoingStops != 2 {
		t.Fatalf("composed teardown DROPPED the outgoing (DOM) producer stop — the F2 leak (outgoingStops=%d, want 2: one eager + one in the composed teardown)", outgoingStops)
	}
}
