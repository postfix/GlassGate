package server

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	applog "github.com/postfix/GlassGate/internal/log"
	"github.com/postfix/GlassGate/internal/session"
)

// videoModeMsg is the SPEC §11 / ADAPT-01 (D-07) server→client mode-switch
// control message, sent over the existing single-writer WS. It names the surface
// the server has made live for the current motion episode so the client toggles
// its display: Active=true (Surface "video") tells a tile client to accept the
// server-initiated WebRTC offer and show the <video>; Active=false (Surface
// "canvas") tells it to revert to the tile canvas. It is authoritative for the
// display switch — the client never initiates the video path itself (D-02).
type videoModeMsg struct {
	Type    string `json:"type"`    // "video_mode"
	Active  bool   `json:"active"`  // true = video episode, false = reverted to tile
	Surface string `json:"surface"` // "video" | "canvas" — the live display surface
}

// videoModeState is the adaptive detector's two-state mode (ADAPT-01, D-05).
type videoModeState int

const (
	modeTile  videoModeState = iota // streaming over the dirty-tile transport
	modeVideo                       // handed off to the WebRTC/VP8 transport
)

// videoModeThresholds is the hysteresis configuration: separate enter/exit
// thresholds and dwell times so a bounded motion blip never switches and motion
// oscillating around a single threshold never flaps (ADAPT-01, D-05). The
// contract (enforced at config.Load): EnterFPS > ExitFPS, EnterArea > ExitArea,
// and both dwells > 0.
type videoModeThresholds struct {
	EnterFPS   float64
	ExitFPS    float64
	EnterArea  float64
	ExitArea   float64
	EnterDwell time.Duration
	ExitDwell  time.Duration
}

// videoModeThresholdsFromConfig builds the thresholds from streaming config.
func videoModeThresholdsFromConfig(c config.StreamingConfig) videoModeThresholds {
	return videoModeThresholds{
		EnterFPS:   c.VideoModeEnterFPS,
		ExitFPS:    c.VideoModeExitFPS,
		EnterArea:  c.VideoModeEnterArea,
		ExitArea:   c.VideoModeExitArea,
		EnterDwell: time.Duration(c.VideoModeEnterDwell),
		ExitDwell:  time.Duration(c.VideoModeExitDwell),
	}
}

// videoModeController is the per-session hysteresis state machine at the heart of
// the adaptive video-mode switch (ADAPT-01, the anti-flap core). It consumes a
// stream of (recent produced-FPS, recent changed-area) observations and drives
// exactly two effects through injected callbacks:
//
//   - onEnter: attempt the tile→WebRTC hand-off. Returns true if a negotiation
//     began (video available) or false if WebRTC is unavailable (ErrAtCapacity /
//     disabled / cgo-free build). On false the controller latches "unavailable"
//     and STAYS on tile with no retry storm (ADAPT-01 #2) until the motion episode
//     settles, then may re-attempt on a fresh episode.
//   - onExit: revert to tile (close the WebRTC Conn; the signaler restores the
//     tile sink + forces a keyframe).
//
// Enter requires BOTH (fps ≥ EnterFPS) AND (area ≥ EnterArea) held continuously
// for EnterDwell; exit fires when EITHER (fps < ExitFPS) OR (area < ExitArea)
// holds for ExitDwell. The type is pure Go and has no WebRTC dependency — the
// callbacks are the only seam — so its hysteresis is unit-tested standalone on
// synthetic (fps, area) sequences with an injected clock.
//
// Concurrency: observe runs on the single detector-ticker goroutine; notifyClosed
// runs on the WebRTC teardown goroutine. mu serializes the state; callbacks are
// invoked WITHOUT the lock held so a callback that synchronously tears the Conn
// down (firing notifyClosed) never deadlocks.
type videoModeController struct {
	th      videoModeThresholds
	onEnter func() bool
	onExit  func()

	mu          sync.Mutex
	state       videoModeState
	enterSince  time.Time // when the enter condition first held continuously (zero = not held)
	exitSince   time.Time // when the exit condition first held continuously (zero = not held)
	unavailable bool      // video was attempted this episode and is unavailable: stay tile, no storm
}

// newVideoModeController builds a controller in the tile state.
func newVideoModeController(th videoModeThresholds, onEnter func() bool, onExit func()) *videoModeController {
	return &videoModeController{th: th, onEnter: onEnter, onExit: onExit}
}

// videoModeAction is the decision observe reaches under the lock, then acts on
// after releasing it.
type videoModeAction int

const (
	actNone videoModeAction = iota
	actEnter
	actExit
)

// observe feeds one (fps, area) sample observed at now and performs any resulting
// hand-off/revert. It advances the dwell timers under the lock, releases the
// lock, then invokes the callback and commits the state transition.
func (c *videoModeController) observe(now time.Time, fps, area float64) {
	c.mu.Lock()
	act := actNone
	switch c.state {
	case modeTile:
		below := fps < c.th.ExitFPS || area < c.th.ExitArea
		if c.unavailable {
			// A prior attempt this episode found WebRTC unavailable. Stay on tile
			// and do NOT re-attempt (no negotiation storm) until the motion settles
			// below the exit band, which re-arms a fresh episode.
			if below {
				c.unavailable = false
				c.enterSince = time.Time{}
			}
			c.mu.Unlock()
			return
		}
		if fps >= c.th.EnterFPS && area >= c.th.EnterArea {
			if c.enterSince.IsZero() {
				c.enterSince = now
			}
			if now.Sub(c.enterSince) >= c.th.EnterDwell {
				act = actEnter
			}
		} else {
			c.enterSince = time.Time{} // condition broke: restart the dwell
		}
	case modeVideo:
		if fps < c.th.ExitFPS || area < c.th.ExitArea {
			if c.exitSince.IsZero() {
				c.exitSince = now
			}
			if now.Sub(c.exitSince) >= c.th.ExitDwell {
				act = actExit
			}
		} else {
			c.exitSince = time.Time{} // motion resumed: restart the exit dwell
		}
	}
	c.mu.Unlock()

	switch act {
	case actEnter:
		started := true
		if c.onEnter != nil {
			started = c.onEnter()
		}
		c.mu.Lock()
		if c.state == modeTile { // still tile (no concurrent transition can leave tile here)
			c.enterSince = time.Time{}
			if started {
				c.state = modeVideo
				c.exitSince = time.Time{}
			} else {
				c.unavailable = true // stay-on-tile latch (ADAPT-01 #2)
			}
		}
		c.mu.Unlock()
	case actExit:
		c.mu.Lock()
		c.state = modeTile
		c.enterSince = time.Time{}
		c.exitSince = time.Time{}
		c.mu.Unlock()
		if c.onExit != nil {
			c.onExit()
		}
	}
}

// notifyClosed handles an UNEXPECTED WebRTC teardown while in video mode (an ICE
// failure, not a detector-driven revert): it returns to tile state and re-arms
// the enter dwell so a fresh sustained-motion interval is required before
// re-attempting the hand-off (no per-frame flap). Idempotent — a no-op unless
// currently in video mode, so the detector-driven exit path (which sets tile
// state before closing the Conn) does not double-handle it.
func (c *videoModeController) notifyClosed() {
	c.mu.Lock()
	if c.state == modeVideo {
		c.state = modeTile
		c.enterSince = time.Time{}
		c.exitSince = time.Time{}
	}
	c.mu.Unlock()
}

// currentState reports the controller's state (test/observability only).
func (c *videoModeController) currentState() videoModeState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// videoModeTickInterval is the detector's sampling cadence. It bounds the
// granularity of the dwell checks (dwells are wall-clock, so the interval only
// sets how promptly a crossed dwell is noticed); 200 ms is well below the ≥1 s
// dwells and cheap (a few atomic reads per tick).
const videoModeTickInterval = 200 * time.Millisecond

// videoModeDriver samples the two motion signals on a ticker and feeds them to
// the controller. It owns no state beyond the signal sources and the controller;
// it runs one goroutine bound to the WS connection context (Phase 24). fps and
// area are the recent-window produced-FPS (metrics, sink-independent) and the
// recent changed-tile-area fraction (tile sink) respectively.
type videoModeDriver struct {
	ctrl     *videoModeController
	fps      func() float64
	area     func() float64
	interval time.Duration
	log      *slog.Logger
	sessID   string
}

// run drives the controller until ctx is cancelled (the WS connection ends).
func (d *videoModeDriver) run(ctx context.Context) {
	interval := d.interval
	if interval <= 0 {
		interval = videoModeTickInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			d.ctrl.observe(now, d.fps(), d.area())
		}
	}
}

// newSessionVideoController builds the per-session hysteresis controller wired to
// the SERVER-INITIATED hand-off for a tile session (ADAPT-01, D-01/D-02): onEnter
// triggers sig.start() directly (never a client select_transport — readLoop
// rejects that on a forced-tile session) and tells the client to show video;
// onExit closes the Conn (the signaler reverts the tile sink + forces a keyframe)
// and tells the client to revert to the canvas. It also registers the signaler's
// onClosedHook so an unexpected teardown returns the detector to tile state. It
// does NOT start the sampling goroutine — startVideoModeDetector does; the split
// lets the integration tests drive observe() deterministically.
func (s *Server) newSessionVideoController(sess *session.Session, sig *webrtcSignaler) *videoModeController {
	th := videoModeThresholdsFromConfig(s.cfg.Streaming)
	ctrl := newVideoModeController(th,
		func() bool { // onEnter: server-initiated hand-off
			started := sig.start()
			if started {
				// Authoritative display switch (D-07): tell the client to accept
				// the incoming server offer and show <video>.
				sess.Send(videoModeMsg{Type: "video_mode", Active: true, Surface: "video"})
				applog.Event(s.log, "video_mode_enter", slog.String("session_id", sess.ID))
			} else {
				// WebRTC unavailable (ErrAtCapacity / disabled / cgo-free): stay on
				// tile, no error, no storm (ADAPT-01 #2).
				applog.Event(s.log, "video_mode_unavailable", slog.String("session_id", sess.ID))
			}
			return started
		},
		func() { // onExit: revert to tile
			sess.StopWebRTC() // closes the Conn → onClosed reverts the tile sink + ForceKeyframe
			sess.Send(videoModeMsg{Type: "video_mode", Active: false, Surface: "canvas"})
			applog.Event(s.log, "video_mode_exit", slog.String("session_id", sess.ID))
		},
	)
	// An unexpected WebRTC teardown (ICE failure mid-video) returns the detector
	// to tile state so it can re-detect instead of being stranded in video mode.
	sig.onClosedHook = ctrl.notifyClosed
	return ctrl
}

// startVideoModeDetector wires (via newSessionVideoController) and starts the
// per-session adaptive video-mode detector for a forced-tile session with WebRTC
// enabled (ADAPT-01, D-01/D-02). It returns immediately; the detector samples the
// motion signals on its own goroutine bound to ctx (so it stops when the
// connection ends). Called from handleWS only when tile is forced and WebRTC is on.
func (s *Server) startVideoModeDetector(ctx context.Context, sess *session.Session, sig *webrtcSignaler, area func() float64) {
	ctrl := s.newSessionVideoController(sess, sig)
	d := &videoModeDriver{
		ctrl:     ctrl,
		fps:      sess.Metrics().RecentProducedFPS,
		area:     area,
		interval: videoModeTickInterval,
		log:      s.log,
		sessID:   sess.ID,
	}
	go d.run(ctx)
}
