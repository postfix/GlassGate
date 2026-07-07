package metrics

import (
	"testing"
	"time"
)

// TestProducedWindowRateAndDecay proves the recent-window produced-FPS signal
// (ADAPT-01, D-03): frames recorded within the window count toward the rate, and
// the rate decays to zero once frames stop arriving (the settle signal). Driven
// with an explicit clock so it is deterministic.
func TestProducedWindowRateAndDecay(t *testing.T) {
	var w producedWindow
	base := time.Unix(1_000_000, 0)

	// 12 frames spread across the 1 s window (every ~80 ms) → 12 fps.
	for i := range 12 {
		w.record(base.Add(time.Duration(i) * 80 * time.Millisecond))
	}
	// Read at the end of the burst.
	at := base.Add(11 * 80 * time.Millisecond)
	if got := w.fps(at); got < 11.9 || got > 12.1 {
		t.Fatalf("fps at end of a 12-frame/1s burst = %v, want ~12", got)
	}

	// Two seconds later, with no further frames, every bucket has aged out of the
	// window: the rate must be exactly 0 (the exit/settle signal).
	if got := w.fps(base.Add(2 * time.Second)); got != 0 {
		t.Fatalf("fps 2s after frames stopped = %v, want 0", got)
	}
}

// TestProducedWindowSlidesForward proves the window only counts the RECENT
// frames: old frames outside the trailing window are dropped as time advances.
func TestProducedWindowSlidesForward(t *testing.T) {
	var w producedWindow
	base := time.Unix(2_000_000, 0)

	// 10 frames in the first 500 ms.
	for i := range 10 {
		w.record(base.Add(time.Duration(i) * 50 * time.Millisecond))
	}
	// At +900 ms all 10 are still within the 1 s window.
	if got := w.fps(base.Add(900 * time.Millisecond)); got < 9.9 || got > 10.1 {
		t.Fatalf("fps at +900ms = %v, want ~10 (all still in window)", got)
	}
	// At +1600 ms the earliest frames (t=0..~100ms) have slid out; the rate must
	// have dropped below the full count.
	if got := w.fps(base.Add(1600 * time.Millisecond)); got >= 10 {
		t.Fatalf("fps at +1600ms = %v, want < 10 (oldest frames slid out)", got)
	}
}

// TestRecorderRecentProducedFPS proves the live recorder exposes a non-zero
// recent FPS after recording frames, while the no-op recorder always reports 0
// (so a metrics-disabled session's detector would never fire — the reason the
// server forces a live recorder on the adaptive path, see manager.go).
func TestRecorderRecentProducedFPS(t *testing.T) {
	live := New(true)
	for range 8 {
		live.RecordProduced()
	}
	if got := live.RecentProducedFPS(); got <= 0 {
		t.Fatalf("live RecentProducedFPS after 8 frames = %v, want > 0", got)
	}

	nop := New(false)
	nop.RecordProduced()
	if got := nop.RecentProducedFPS(); got != 0 {
		t.Fatalf("nop RecentProducedFPS = %v, want 0", got)
	}
}
