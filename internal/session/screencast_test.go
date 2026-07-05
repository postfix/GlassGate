package session

import (
	"strconv"
	"testing"
	"time"
)

// TestSendFrameLatestWinsNeverBlocks proves the §14.5 backpressure contract with
// no browser: a producer hammering SendFrame while nothing drains the channel
// never blocks, the channel length stays ≤1, and the single retained frame is the
// newest one (latest-wins, stale frames dropped).
func TestSendFrameLatestWinsNeverBlocks(t *testing.T) {
	s := newSession()

	const n = 1000
	done := make(chan struct{})
	go func() {
		for i := range n {
			s.SendFrame([]byte("frame-" + strconv.Itoa(i)))
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("SendFrame blocked: %d calls did not complete within 2s with no consumer", n)
	}

	if got := len(s.frames); got > 1 {
		t.Fatalf("frames channel length = %d, want ≤1 (latest-wins is bounded)", got)
	}

	select {
	case f := <-s.frames:
		want := "frame-" + strconv.Itoa(n-1)
		if string(f) != want {
			t.Fatalf("retained frame = %q, want %q (latest-wins keeps the newest)", f, want)
		}
	default:
		t.Fatal("expected exactly one retained frame, got none")
	}
}

// TestSendFrameNoOpAfterClose confirms SendFrame is inert once the session is
// closed, so a late screencast frame cannot enqueue onto a torn-down session.
func TestSendFrameNoOpAfterClose(t *testing.T) {
	s := newSession()
	s.Closed.Store(true)
	s.SendFrame([]byte("x"))
	if got := len(s.frames); got != 0 {
		t.Fatalf("SendFrame enqueued after Close: len=%d, want 0", got)
	}
}

// TestStopStreamNilSafeAndIdempotent confirms the teardown hook is safe when no
// screencast ever started and runs the stored stop exactly once.
func TestStopStreamNilSafeAndIdempotent(t *testing.T) {
	s := newSession()
	s.stopStream() // no stream set: must not panic

	var calls int
	s.SetStreamStop(func() { calls++ })
	s.stopStream()
	s.stopStream() // field cleared: a second call is a no-op
	if calls != 1 {
		t.Fatalf("stored stream stop called %d times, want exactly 1", calls)
	}
}
