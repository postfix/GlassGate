//go:build cgo

package server

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	pwebrtc "github.com/pion/webrtc/v4"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/internal/tile"
	"github.com/postfix/GlassGate/internal/webrtc"
)

// TestVideoModeHandoffAndRevert is the browser-free, server-side proof of ROADMAP
// Phase-24 criterion 1 (cgo): the hysteresis controller's ENTER decision triggers
// a REAL server-initiated WebRTC negotiation over the session mailbox, the
// PeerConnection connects, and the server swaps the active sink tile→webrtc.Sink;
// then the controller's EXIT decision closes the Conn and the server reverts the
// sink webrtc→tile.Sink (with a video_mode message in each direction). It drives
// the controller directly with synthetic (fps, area) so the hysteresis is
// deterministic, while a pion answerer + an in-process mailbox relay complete the
// real negotiation — the Phase-13 loopback precedent, minus the browser (the full
// VP8-displayed-in-browser path is environment-limited; see the tile E2E caveat).
func TestVideoModeHandoffAndRevert(t *testing.T) {
	srv, sess := newTileVideoServer(t)

	// Install the tile sink as the active sink (as handleWS does at connect), so
	// onConnected records it as the revert target and onClosed restores it.
	tileSink := srv.newTileSink(sess)
	sess.SetSink(tileSink)

	sig := newWebRTCSignaler(srv, sess)
	ctrl := srv.newSessionVideoController(sess, sig)

	// pion answerer.
	pc, err := pwebrtc.NewPeerConnection(pwebrtc.Configuration{})
	if err != nil {
		t.Fatalf("pion NewPeerConnection: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })

	connected := make(chan struct{})
	var once sync.Once
	pc.OnConnectionStateChange(func(st pwebrtc.PeerConnectionState) {
		if st == pwebrtc.PeerConnectionStateConnected {
			once.Do(func() { close(connected) })
		}
	})
	pc.OnICECandidate(func(cand *pwebrtc.ICECandidate) {
		if cand == nil {
			return
		}
		raw, _ := json.Marshal(cand.ToJSON())
		sig.onRemoteICE(raw) // client→server trickle (readLoop's path)
	})

	// Mailbox relay: drain the session's outbound control messages and dispatch
	// the server's offer + trickle ICE to the pion answerer, exactly as the WS
	// readLoop would, and collect the video_mode messages the server sends.
	stop := make(chan struct{})
	var mu sync.Mutex
	var videoModes []videoModeMsg
	var relayWG sync.WaitGroup
	relayWG.Add(1)
	go func() {
		defer relayWG.Done()
		for {
			select {
			case <-stop:
				return
			case raw := <-sess.Outbound():
				var env struct {
					Type      string          `json:"type"`
					SDP       string          `json:"sdp"`
					Candidate json.RawMessage `json:"candidate"`
					Active    bool            `json:"active"`
					Surface   string          `json:"surface"`
				}
				if json.Unmarshal(raw, &env) != nil {
					continue
				}
				switch env.Type {
				case "webrtc_offer":
					if e := pc.SetRemoteDescription(pwebrtc.SessionDescription{Type: pwebrtc.SDPTypeOffer, SDP: env.SDP}); e != nil {
						t.Errorf("answerer SetRemoteDescription: %v", e)
						continue
					}
					ans, e := pc.CreateAnswer(nil)
					if e != nil {
						t.Errorf("answerer CreateAnswer: %v", e)
						continue
					}
					if e := pc.SetLocalDescription(ans); e != nil {
						t.Errorf("answerer SetLocalDescription: %v", e)
						continue
					}
					sig.onAnswer(ans.SDP)
				case "webrtc_ice":
					if len(env.Candidate) == 0 {
						continue
					}
					var init pwebrtc.ICECandidateInit
					if json.Unmarshal(env.Candidate, &init) == nil {
						_ = pc.AddICECandidate(init)
					}
				case "video_mode":
					mu.Lock()
					videoModes = append(videoModes, videoModeMsg{Type: env.Type, Active: env.Active, Surface: env.Surface})
					mu.Unlock()
				}
			}
		}
	}()
	t.Cleanup(func() { close(stop); relayWG.Wait() })

	// --- ENTER: drive sustained video motion; the controller hands off. --------
	base := time.Unix(1_000_000, 0)
	observeFor(ctrl, base, 3*time.Second, 15, 0.9)
	if ctrl.currentState() != modeVideo {
		t.Fatalf("after sustained motion: controller state = %v, want video", ctrl.currentState())
	}

	// The negotiation completes in real time (async); wait for Connected.
	select {
	case <-connected:
	case <-time.After(15 * time.Second):
		t.Fatal("server-initiated WebRTC PeerConnection did not reach Connected within 15s")
	}

	// On Connected the server swaps the active sink tile→webrtc.Sink.
	if !waitSinkType[*webrtc.Sink](sess, 5*time.Second) {
		t.Fatalf("sink did not swap to *webrtc.Sink after Connected; got %T", sess.Sink())
	}

	// --- EXIT: motion settles; the controller reverts to tile. -----------------
	next := base.Add(3*time.Second + 200*time.Millisecond)
	observeFor(ctrl, next, 4*time.Second, 0, 0.0)
	if ctrl.currentState() != modeTile {
		t.Fatalf("after settle: controller state = %v, want tile", ctrl.currentState())
	}
	// onExit closed the Conn → onClosed reverts the active sink to the tile sink.
	if !waitSinkType[*tile.Sink](sess, 5*time.Second) {
		t.Fatalf("sink did not revert to *tile.Sink after exit; got %T", sess.Sink())
	}

	// A video_mode{active:true} (enter) and a video_mode{active:false} (exit) were
	// sent to the client — the authoritative display-switch signals (D-07). The
	// relay drains the mailbox asynchronously, so poll (the false message is
	// enqueued right as the sink reverts).
	hasMode := func(active bool, surface string) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, m := range videoModes {
			if m.Active == active && m.Surface == surface {
				return true
			}
		}
		return false
	}
	waitMode := func(active bool, surface string) bool {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if hasMode(active, surface) {
				return true
			}
			time.Sleep(10 * time.Millisecond)
		}
		return hasMode(active, surface)
	}
	if !waitMode(true, "video") {
		t.Errorf("no video_mode{active:true,surface:video} sent on enter")
	}
	if !waitMode(false, "canvas") {
		t.Errorf("no video_mode{active:false,surface:canvas} sent on revert")
	}
}

// waitSinkType polls sess.Sink() until it is of type T or the deadline elapses.
func waitSinkType[T session.FrameSink](sess *session.Session, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if _, ok := sess.Sink().(T); ok {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, ok := sess.Sink().(T)
	return ok
}
