package session

import (
	"bytes"
	"sync"
	"testing"
)

// recordedFrame captures one FrameSink.SendFrame invocation so the frame-cache
// tests can assert exactly which frame a newly-installed sink was seeded with.
type recordedFrame struct {
	seq      uint64
	ts       int64
	format   string
	w, h     int
	payload  []byte
	encodeNS int64
}

// recordingSink is a fake FrameSink that records every SendFrame call. SetSink
// invokes SendFrame synchronously (the seed replay), but the mutex keeps it
// -race clean regardless of caller goroutine.
type recordingSink struct {
	mu     sync.Mutex
	frames []recordedFrame
}

func (r *recordingSink) SendFrame(seq uint64, ts int64, format string, w, h int, payload []byte, encodeNS int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Copy the payload: the seed replay hands us the cached slice, and a later
	// mutation by the caller must not corrupt what the test asserts against.
	r.frames = append(r.frames, recordedFrame{
		seq: seq, ts: ts, format: format, w: w, h: h,
		payload: append([]byte(nil), payload...), encodeNS: encodeNS,
	})
}

func (r *recordingSink) snapshot() []recordedFrame {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]recordedFrame(nil), r.frames...)
}

// TestSetSinkReplaysCachedFrame proves the Phase-13 seed replay (session.go
// D-frameCache): installing a sink AFTER a frame was cached immediately delivers
// that exact frame to the new sink, so a WebRTC swap onto a static page (which
// has stopped repainting) gets a frame to encode instead of a blank stream. It
// also proves the replay is skipped when nothing was cached (a connect-time swap
// must not fabricate a phantom frame).
func TestSetSinkReplaysCachedFrame(t *testing.T) {
	t.Run("replays the cached frame", func(t *testing.T) {
		s := newSession()
		s.CacheFrame(7, 123, "jpeg", 100, 50, []byte{1, 2, 3}, 0)

		sink := &recordingSink{}
		s.SetSink(sink)

		got := sink.snapshot()
		if len(got) != 1 {
			t.Fatalf("SendFrame call count = %d, want 1 (exactly the seed replay)", len(got))
		}
		want := recordedFrame{seq: 7, ts: 123, format: "jpeg", w: 100, h: 50, payload: []byte{1, 2, 3}, encodeNS: 0}
		if got[0].seq != want.seq || got[0].ts != want.ts || got[0].format != want.format ||
			got[0].w != want.w || got[0].h != want.h || got[0].encodeNS != want.encodeNS ||
			!bytes.Equal(got[0].payload, want.payload) {
			t.Errorf("seeded frame = %+v, want %+v", got[0], want)
		}
	})

	t.Run("no replay without a cached frame", func(t *testing.T) {
		s := newSession()
		sink := &recordingSink{}
		s.SetSink(sink)

		if got := sink.snapshot(); len(got) != 0 {
			t.Errorf("SendFrame call count = %d, want 0 (no frame cached => no seed)", len(got))
		}
	})
}

// TestCacheFrameKeepsLatest proves CacheFrame retains only the newest frame:
// two caches then a SetSink replays the SECOND frame, so a sink installed after
// several paints is seeded with the current screen, not a stale one.
func TestCacheFrameKeepsLatest(t *testing.T) {
	s := newSession()
	s.CacheFrame(1, 10, "jpeg", 10, 20, []byte{9}, 100)
	s.CacheFrame(2, 20, "webp", 30, 40, []byte{8, 8}, 200)

	sink := &recordingSink{}
	s.SetSink(sink)

	got := sink.snapshot()
	if len(got) != 1 {
		t.Fatalf("SendFrame call count = %d, want 1 (single seed of the latest frame)", len(got))
	}
	want := recordedFrame{seq: 2, ts: 20, format: "webp", w: 30, h: 40, payload: []byte{8, 8}, encodeNS: 200}
	if got[0].seq != want.seq || got[0].ts != want.ts || got[0].format != want.format ||
		got[0].w != want.w || got[0].h != want.h || got[0].encodeNS != want.encodeNS ||
		!bytes.Equal(got[0].payload, want.payload) {
		t.Errorf("seeded frame = %+v, want the latest %+v", got[0], want)
	}
}
