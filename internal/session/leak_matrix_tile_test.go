package session

import (
	"io"
	"log/slog"
	"testing"
)

// leak_matrix_tile_test.go is the Phase-26 tile-path extension of the Phase-14/20
// leak matrix (INV-06). The v2/v3 matrices (leak_matrix_test.go,
// leak_matrix_persistence_test.go) already prove the WebRTC engine, the snapshotLoop
// goroutine, and the DB handle are released across all six teardown triggers; the
// tile default (Phase 25) adds one goroutine (the server-side video-mode detector)
// and two per-session tile resources (the bounded dedup cache + the per-attach diff
// baseline). Those are proven where they live:
//
//   - detector goroutine reap: internal/server TestVideoModeDetectorGoroutineReaped
//     (the detector ctx is a child of sess.Context(), so the six-trigger convergence
//     here — triggerCases -> Manager.Close -> sess.Context() cancel — reaps it on
//     every trigger);
//   - dedup cache bounded (<= dedupCap): internal/tile TestDedupCacheBoundedViaSink;
//   - diff baseline nil on fresh attach + reset on ForceKeyframe: internal/tile
//     TestForceKeyframeResetsBaseline / TestSinkPeriodicRefreshCadence.
//
// This file adds the real-browser Chromium-reclamation pass for the tile default.

// TestTileSessionChromiumReclamation (INV-06, Phase 26) is the real-browser
// Chromium-process leak check for the tile default: N create/close cycles of a
// session configured with Streaming.Transport="tile" leave NO Chromium process alive
// (pid dead after Close) and NO procs referencing the session root — Chromium returns
// to baseline. Chromium teardown (Manager.Close -> stopStream -> launched.Stop) is
// transport-INDEPENDENT (the tile Sink is a per-session, GC-eligible producer, not a
// process or goroutine), so this confirms the tile default does not change the
// reclamation path proven by TestBrowserCreateCloseCyclesNoOrphans. requireChromium-
// skipped without the binary; process isolation so each session owns a killable tree.
func TestTileSessionChromiumReclamation(t *testing.T) {
	cfg := integrationConfig(t)
	cfg.Browser.Isolation = "process"
	cfg.Streaming.Transport = "tile"
	requireChromium(t, cfg)
	if cfg.Streaming.Transport != "tile" {
		t.Fatalf("precondition: transport = %q, want tile", cfg.Streaming.Transport)
	}

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	m := New(cfg, logger)
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	baseline := countProcsUnder(t, cfg.Sessions.RootDir)
	const cycles = 4
	for i := range cycles {
		s, err := m.Create()
		if err != nil {
			t.Fatalf("cycle %d Create: %v", i, err)
		}
		pid := s.launched.PID
		if !pidAlive(pid) {
			t.Fatalf("cycle %d: tile session Chromium pid %d not alive after Create", i, pid)
		}
		m.Close(s.ID)
		if pidAlive(pid) {
			t.Errorf("cycle %d: tile session Chromium pid %d still alive after Close (process leak)", i, pid)
		}
		if got := countProcsUnder(t, cfg.Sessions.RootDir); got != baseline {
			t.Errorf("cycle %d: proc count under root = %d, want baseline %d (Chromium not reclaimed)", i, got, baseline)
		}
	}
	if got := len(m.List()); got != 0 {
		t.Errorf("registry not empty after %d tile create/close cycles: %d", cycles, got)
	}
}
