package session

import (
	"io"
	"log/slog"
	"testing"

	"github.com/postfix/GlassGate/internal/config"
)

// metricsManager builds a fake-launcher manager with the metrics toggle set, so
// tests can assert Manager.Create wires the per-session recorder from config.
func metricsManager(t *testing.T, enabled bool) *Manager {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	// Non-tile transport: these tests exercise the Metrics.Enabled toggle → recorder
	// wiring in isolation. Under the tile default (v4.0/PERF-07) Manager.Create
	// force-enables a LIVE recorder whenever transport=="tile" && WebRTC.Enabled
	// (the Phase-24 adaptive detector needs RecentProducedFPS), which would mask
	// the disabled→no-op path. Pin auto so the toggle alone governs the recorder.
	cfg.Streaming.Transport = "auto"
	cfg.Metrics.Enabled = enabled
	cfg.Sessions.RootDir = t.TempDir()
	m := New(cfg, logger)
	m.SetLauncher(fakeLauncher)
	t.Cleanup(m.Shutdown)
	return m
}

// TestCreateWiresLiveRecorderWhenEnabled proves Create installs a live recorder
// when the config toggle is on: records land in the snapshot.
func TestCreateWiresLiveRecorderWhenEnabled(t *testing.T) {
	m := metricsManager(t, true)
	s := mustCreate(t, m)

	rec := s.Metrics()
	if rec == nil {
		t.Fatal("Metrics() = nil, want a recorder")
	}
	rec.RecordProduced()
	rec.RecordProduced()
	rec.RecordSent(1333, 1000)
	snap := rec.Snapshot()
	if snap.Counts.FramesProduced != 2 {
		t.Errorf("FramesProduced = %d, want 2", snap.Counts.FramesProduced)
	}
	if snap.Counts.FramesDelivered != 1 {
		t.Errorf("FramesDelivered = %d, want 1", snap.Counts.FramesDelivered)
	}
	if snap.Counts.BytesSentTotal != 1333 {
		t.Errorf("BytesSentTotal = %d, want 1333", snap.Counts.BytesSentTotal)
	}
}

// TestCreateWiresNopRecorderWhenDisabled proves the default-OFF path installs a
// cost-free no-op recorder: records are swallowed and the snapshot is zero.
func TestCreateWiresNopRecorderWhenDisabled(t *testing.T) {
	m := metricsManager(t, false)
	s := mustCreate(t, m)

	rec := s.Metrics()
	if rec == nil {
		t.Fatal("Metrics() = nil, want a no-op recorder")
	}
	rec.RecordProduced()
	rec.RecordSent(1333, 1000)
	rec.RecordDropped()
	if snap := rec.Snapshot(); snap.Counts.FramesProduced != 0 ||
		snap.Counts.FramesDelivered != 0 || snap.Counts.FramesDropped != 0 {
		t.Errorf("disabled snapshot = %+v, want zero counts", snap.Counts)
	}
}

// TestSendFrameEnvelopeDrainCountsDrop proves the SendFrameEnvelope latest-wins
// drain seam feeds RecordDropped: enqueuing two frames without a consumer
// discards the first.
func TestSendFrameEnvelopeDrainCountsDrop(t *testing.T) {
	m := metricsManager(t, true)
	s := mustCreate(t, m)

	s.SendFrameEnvelope(FrameEnvelope{Meta: []byte("frame-1")}) // slot empty -> enqueued
	s.SendFrameEnvelope(FrameEnvelope{Meta: []byte("frame-2")}) // slot full  -> drains frame-1 (a drop), enqueues frame-2

	if got := len(s.Frames()); got != 1 {
		t.Fatalf("frames len = %d, want 1 (latest-wins)", got)
	}
	if got := s.Metrics().Snapshot().Counts.FramesDropped; got != 1 {
		t.Errorf("FramesDropped = %d, want 1", got)
	}
}

// TestSendFrameEnvelopeNoDropWhenSlotFree proves a drain-free enqueue counts no drop.
func TestSendFrameEnvelopeNoDropWhenSlotFree(t *testing.T) {
	m := metricsManager(t, true)
	s := mustCreate(t, m)

	s.SendFrameEnvelope(FrameEnvelope{Meta: []byte("only")}) // slot empty -> enqueued, nothing drained
	if got := s.Metrics().Snapshot().Counts.FramesDropped; got != 0 {
		t.Errorf("FramesDropped = %d, want 0", got)
	}
}
