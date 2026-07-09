package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// newTileVideoServer builds a fake-launcher (no Chromium) *Server pinned to the
// tile transport with WebRTC enabled — the adaptive-video-mode configuration —
// plus one created session, returning both so the Phase-24 integration tests can
// drive newSessionVideoController + read the concurrent-session cap. sess.Page is
// nil so nothing else touches the WebRTC engine or the sink.
func newTileVideoServer(t *testing.T) (*Server, *session.Session) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Streaming.Transport = "tile" // v4.1 default is ws-binary; pin tile for the handoff path
	cfg.WebRTC.Enabled = true        // v4.1 default is OFF; the video-mode handoff needs WebRTC on
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(fakeLaunch)
	t.Cleanup(mgr.Shutdown)
	srv := New(cfg, mgr, logger)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("mgr.Create: %v", err)
	}
	t.Cleanup(func() {
		sess.StopWebRTC()
		mgr.Close(sess.ID)
	})
	return srv, sess
}

// drainVideoModeMsgs non-blockingly drains the session's outbound mailbox and
// returns any video_mode control messages it finds.
func drainVideoModeMsgs(sess *session.Session) []videoModeMsg {
	var out []videoModeMsg
	for {
		select {
		case raw := <-sess.Outbound():
			var m videoModeMsg
			if json.Unmarshal(raw, &m) == nil && m.Type == "video_mode" {
				out = append(out, m)
			}
		default:
			return out
		}
	}
}

// observeFor drives the controller with a constant (fps, area) sample every 200ms
// for dur starting at t0, returning the next time.
func observeFor(ctrl *videoModeController, t0 time.Time, dur time.Duration, fps, area float64) time.Time {
	end := t0.Add(dur)
	for t := t0; !t.After(end); t = t.Add(200 * time.Millisecond) {
		ctrl.observe(t, fps, area)
	}
	return end.Add(200 * time.Millisecond)
}

// TestVideoModeErrAtCapacityStaysTile is ROADMAP Phase-24 criterion 2 (both legs):
// with the concurrent-WebRTC cap FULL, a detected-video session's hand-off attempt
// hits webrtc.ErrAtCapacity and the session STAYS on tile — no error, no flap, no
// negotiation storm, no new Conn minted. It exercises the REAL signaler.start()
// (its capacity check runs before any cgo VP8 build), so it holds on both legs.
func TestVideoModeErrAtCapacityStaysTile(t *testing.T) {
	srv, sess := newTileVideoServer(t)

	// Fill the WebRTC concurrent-session gate to capacity.
	gate := srv.rtc.Gate()
	for gate.Live() < gate.Max() {
		if !gate.TryAcquire() {
			t.Fatalf("failed to fill gate at Live()=%d", gate.Live())
		}
	}
	t.Cleanup(func() {
		for range gate.Max() {
			gate.Release()
		}
	})
	full := gate.Live()

	sig := newWebRTCSignaler(srv, sess)
	ctrl := srv.newSessionVideoController(sess, sig)

	// Sustained clearly-video motion for 5s while the cap is full.
	base := time.Unix(1_000_000, 0)
	observeFor(ctrl, base, 5*time.Second, 15, 0.9)

	if ctrl.currentState() != modeTile {
		t.Fatalf("ErrAtCapacity: controller state = %v, want tile (stays on tile)", ctrl.currentState())
	}
	if got := gate.Live(); got != full {
		t.Fatalf("ErrAtCapacity: gate Live() = %d, want %d (no new Conn minted)", got, full)
	}
	// No video_mode:active was sent — the session never switched, no error surfaced.
	for _, m := range drainVideoModeMsgs(sess) {
		if m.Active {
			t.Fatalf("ErrAtCapacity: a video_mode{active:true} was sent; want none (stay on tile silently)")
		}
	}
}
