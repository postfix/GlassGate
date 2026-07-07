package server

import (
	"testing"
	"time"
)

// Phase 24 (ADAPT-01) — the anti-flap core. These tests drive the pure hysteresis
// state machine (videoModeController) on synthetic (fps, area) sequences with an
// explicit clock and stub callbacks — no WebRTC, no session — so the enter/exit
// semantics are proven in isolation, both build legs.

// testThresholds are the config defaults (enter 10fps/0.5 area, exit 4fps/0.15
// area, 1s enter dwell, 2s exit dwell).
func testThresholds() videoModeThresholds {
	return videoModeThresholds{
		EnterFPS:   10,
		ExitFPS:    4,
		EnterArea:  0.5,
		ExitArea:   0.15,
		EnterDwell: 1 * time.Second,
		ExitDwell:  2 * time.Second,
	}
}

// counters records enter/exit callback invocations for assertions. available
// controls what onEnter reports (true = video available, false = ErrAtCapacity-like).
type counters struct {
	enters, exits int
	available     bool
}

func newTestController(c *counters) *videoModeController {
	return newVideoModeController(testThresholds(),
		func() bool { c.enters++; return c.available },
		func() { c.exits++ },
	)
}

// feed drives the controller with a constant (fps, area) sample every step for
// dur, starting at t0; it returns the time just after the last sample.
func feed(ctrl *videoModeController, t0 time.Time, dur, step time.Duration, fps, area float64) time.Time {
	end := t0.Add(dur)
	for t := t0; !t.After(end); t = t.Add(step) {
		ctrl.observe(t, fps, area)
	}
	return end.Add(step)
}

const step = 200 * time.Millisecond

// TestVideoModeBlipNoChange: a bounded motion blip shorter than the enter dwell
// never switches to video (the anti-flap invariant).
func TestVideoModeBlipNoChange(t *testing.T) {
	c := &counters{available: true}
	ctrl := newTestController(c)
	base := time.Unix(1_000_000, 0)

	// 0.6s of clearly-video motion — below the 1s enter dwell — then it stops.
	next := feed(ctrl, base, 600*time.Millisecond, step, 15, 0.9)
	feed(ctrl, next, 2*time.Second, step, 0, 0) // idle after the blip

	if c.enters != 0 {
		t.Fatalf("blip: enters = %d, want 0 (bounded blip must not switch)", c.enters)
	}
	if ctrl.currentState() != modeTile {
		t.Fatalf("blip: state = %v, want tile", ctrl.currentState())
	}
}

// TestVideoModeSustainedEntersOnce: sustained video enters exactly once and does
// not re-enter while it continues.
func TestVideoModeSustainedEntersOnce(t *testing.T) {
	c := &counters{available: true}
	ctrl := newTestController(c)
	base := time.Unix(1_000_000, 0)

	feed(ctrl, base, 3*time.Second, step, 15, 0.9) // well past the 1s enter dwell

	if c.enters != 1 {
		t.Fatalf("sustained: enters = %d, want exactly 1", c.enters)
	}
	if c.exits != 0 {
		t.Fatalf("sustained: exits = %d, want 0", c.exits)
	}
	if ctrl.currentState() != modeVideo {
		t.Fatalf("sustained: state = %v, want video", ctrl.currentState())
	}
}

// TestVideoModeSettleExitsOnce: after entering video, motion settling exits
// exactly once (and does not re-exit / re-enter while idle).
func TestVideoModeSettleExitsOnce(t *testing.T) {
	c := &counters{available: true}
	ctrl := newTestController(c)
	base := time.Unix(1_000_000, 0)

	next := feed(ctrl, base, 3*time.Second, step, 15, 0.9) // enter
	if ctrl.currentState() != modeVideo {
		t.Fatalf("precondition: state = %v, want video", ctrl.currentState())
	}
	feed(ctrl, next, 4*time.Second, step, 1, 0.0) // settle past the 2s exit dwell

	if c.enters != 1 {
		t.Fatalf("settle: enters = %d, want 1", c.enters)
	}
	if c.exits != 1 {
		t.Fatalf("settle: exits = %d, want exactly 1", c.exits)
	}
	if ctrl.currentState() != modeTile {
		t.Fatalf("settle: state = %v, want tile", ctrl.currentState())
	}
}

// TestVideoModeOscillationNoFlap: an input oscillating INSIDE the hysteresis band
// (below enter, above exit) never switches — neither from tile nor once in video.
func TestVideoModeOscillationNoFlap(t *testing.T) {
	c := &counters{available: true}
	ctrl := newTestController(c)
	base := time.Unix(1_000_000, 0)

	// In tile: oscillate fps 5↔9 (both < enterFPS 10, > exitFPS 4) and area
	// 0.2↔0.4 (both < enterArea 0.5, > exitArea 0.15) for several seconds.
	t0 := base
	for i := range 40 {
		fps, area := 5.0, 0.2
		if i%2 == 0 {
			fps, area = 9.0, 0.4
		}
		ctrl.observe(t0, fps, area)
		t0 = t0.Add(step)
	}
	if c.enters != 0 {
		t.Fatalf("band oscillation from tile: enters = %d, want 0 (no flap)", c.enters)
	}

	// Now force it into video, then oscillate in-band again: it must not exit.
	next := feed(ctrl, t0, 2*time.Second, step, 15, 0.9) // enter
	if ctrl.currentState() != modeVideo {
		t.Fatalf("precondition: state = %v, want video", ctrl.currentState())
	}
	t0 = next
	for i := range 40 {
		fps, area := 5.0, 0.2
		if i%2 == 0 {
			fps, area = 9.0, 0.4
		}
		ctrl.observe(t0, fps, area)
		t0 = t0.Add(step)
	}
	if c.exits != 0 {
		t.Fatalf("band oscillation from video: exits = %d, want 0 (no flap)", c.exits)
	}
	if ctrl.currentState() != modeVideo {
		t.Fatalf("band oscillation: state = %v, want still video", ctrl.currentState())
	}
}

// TestVideoModeEnterNeedsBothSignals: high FPS alone (small area) and large area
// alone (low FPS) each stay on tile — enter requires BOTH, so a scroll-like
// high-FPS-small-area or a slow-large-repaint never trips video on its own.
func TestVideoModeEnterNeedsBothSignals(t *testing.T) {
	base := time.Unix(1_000_000, 0)

	// High FPS, tiny area (e.g. a cursor blink at high rate).
	c1 := &counters{available: true}
	ctrl1 := newTestController(c1)
	feed(ctrl1, base, 3*time.Second, step, 15, 0.1)
	if c1.enters != 0 {
		t.Fatalf("high-fps low-area: enters = %d, want 0 (needs area too)", c1.enters)
	}

	// Large area, low FPS (a slow full-page change).
	c2 := &counters{available: true}
	ctrl2 := newTestController(c2)
	feed(ctrl2, base, 3*time.Second, step, 3, 0.9)
	if c2.enters != 0 {
		t.Fatalf("low-fps high-area: enters = %d, want 0 (needs fps too)", c2.enters)
	}

	// Both high → enters.
	c3 := &counters{available: true}
	ctrl3 := newTestController(c3)
	feed(ctrl3, base, 3*time.Second, step, 15, 0.9)
	if c3.enters != 1 {
		t.Fatalf("both high: enters = %d, want 1", c3.enters)
	}
}

// TestVideoModeUnavailableStaysTileNoStorm: when the hand-off is unavailable
// (onEnter returns false — ErrAtCapacity/disabled/no-cgo), the controller stays
// on tile and does NOT re-attempt every tick (no negotiation storm). It re-arms
// only after the motion episode settles, so a NEW episode may retry (ADAPT-01 #2).
func TestVideoModeUnavailableStaysTileNoStorm(t *testing.T) {
	c := &counters{available: false} // video unavailable
	ctrl := newTestController(c)
	base := time.Unix(1_000_000, 0)

	// Sustained video motion for 5s while WebRTC is unavailable.
	next := feed(ctrl, base, 5*time.Second, step, 15, 0.9)
	if c.enters != 1 {
		t.Fatalf("unavailable + sustained motion: enters = %d, want exactly 1 (no retry storm)", c.enters)
	}
	if ctrl.currentState() != modeTile {
		t.Fatalf("unavailable: state = %v, want tile (stays on tile)", ctrl.currentState())
	}
	if c.exits != 0 {
		t.Fatalf("unavailable: exits = %d, want 0 (never entered video)", c.exits)
	}

	// Settle, then a fresh motion episode: the detector re-arms and re-attempts.
	next = feed(ctrl, next, 3*time.Second, step, 0, 0.0) // settle clears the latch
	feed(ctrl, next, 3*time.Second, step, 15, 0.9)       // new episode
	if c.enters != 2 {
		t.Fatalf("after settle + new episode: enters = %d, want 2 (re-attempt on new episode)", c.enters)
	}
}

// TestVideoModeExitOnAreaOrFps proves the exit condition is an OR: dropping AREA
// alone (FPS still high, e.g. a video paused on a busy still that stops changing)
// exits, and dropping FPS alone exits — matching "fps < exit OR area < exit".
func TestVideoModeExitOnAreaAlone(t *testing.T) {
	c := &counters{available: true}
	ctrl := newTestController(c)
	base := time.Unix(1_000_000, 0)

	next := feed(ctrl, base, 3*time.Second, step, 15, 0.9) // enter
	if ctrl.currentState() != modeVideo {
		t.Fatalf("precondition: state = %v, want video", ctrl.currentState())
	}
	// Area collapses (< exitArea 0.15) while FPS stays high (15 > exitFPS 4).
	feed(ctrl, next, 3*time.Second, step, 15, 0.05)
	if c.exits != 1 {
		t.Fatalf("area-only collapse: exits = %d, want 1 (exit is fps<exit OR area<exit)", c.exits)
	}
	if ctrl.currentState() != modeTile {
		t.Fatalf("area-only collapse: state = %v, want tile", ctrl.currentState())
	}
}

// TestVideoModeNotifyClosedReturnsToTile proves an UNEXPECTED WebRTC teardown
// (ICE failure) while in video mode returns the controller to tile so it can
// re-detect, and is idempotent in tile state.
func TestVideoModeNotifyClosedReturnsToTile(t *testing.T) {
	c := &counters{available: true}
	ctrl := newTestController(c)
	base := time.Unix(1_000_000, 0)

	feed(ctrl, base, 3*time.Second, step, 15, 0.9) // enter → video
	if ctrl.currentState() != modeVideo {
		t.Fatalf("precondition: state = %v, want video", ctrl.currentState())
	}
	ctrl.notifyClosed() // simulate an ICE-failure teardown
	if ctrl.currentState() != modeTile {
		t.Fatalf("after notifyClosed: state = %v, want tile", ctrl.currentState())
	}
	ctrl.notifyClosed() // idempotent in tile state
	if ctrl.currentState() != modeTile {
		t.Fatalf("notifyClosed idempotency: state = %v, want tile", ctrl.currentState())
	}
	// onExit must NOT have been called (this is an unexpected close, not a
	// detector-driven revert).
	if c.exits != 0 {
		t.Fatalf("notifyClosed: exits = %d, want 0 (not a detector revert)", c.exits)
	}
}
