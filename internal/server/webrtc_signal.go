package server

import (
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	pwebrtc "github.com/pion/webrtc/v4"

	applog "github.com/postfix/GlassGate/internal/log"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/internal/webrtc"
)

// webrtcOfferMsg is the SPEC §11 / RTC-04 server→client SDP offer control
// message, sent over the existing single-writer WS (no second socket). The
// client answers with a webrtc_answer.
type webrtcOfferMsg struct {
	Type string `json:"type"`
	SDP  string `json:"sdp"`
}

// webrtcICEMsg carries one trickle ICE candidate in either direction over the WS.
// Candidate is the standard RTCIceCandidateInit (candidate/sdpMid/sdpMLineIndex).
type webrtcICEMsg struct {
	Type      string                   `json:"type"`
	Candidate pwebrtc.ICECandidateInit `json:"candidate"`
}

// webrtcSignaler drives the server half of WebRTC negotiation for one WS
// connection (Phase 13, RTC-04/RTC-05). It is server-offer: on the client's
// select_transport{mode:"webrtc"} it mints a webrtc.Conn (subject to the
// concurrent cap), creates the SDP offer, and relays trickle ICE — all over the
// existing WS control channel via sess.Send (single-writer preserved). When the
// Conn reaches Connected it swaps the session's active sink to the WebRTC sink
// (screencast frames then transcode to VP8); on close it reverts to the WS sink,
// so WebRTC coexists with and falls back to the WS transport. All teardown is
// owned by the session lifecycle (Manager.Close → stopWebRTC → conn.Close,
// Phase 12).
type webrtcSignaler struct {
	srv  *Server
	sess *session.Session

	mu         sync.Mutex
	started    bool
	conn       *webrtc.Conn
	prevSink   session.FrameSink          // WS sink to revert to on WebRTC close
	remoteSet  bool                       // remote (answer) description applied
	pendingICE []pwebrtc.ICECandidateInit // remote candidates arrived pre-answer
}

// newWebRTCSignaler binds a signaler to a WS connection's session.
func newWebRTCSignaler(srv *Server, sess *session.Session) *webrtcSignaler {
	return &webrtcSignaler{srv: srv, sess: sess}
}

// start mints the WebRTC engine and sends the SDP offer. It is idempotent (one
// negotiation per connection) and degrades to the WS transport on any failure:
// disabled, at capacity (ErrAtCapacity), or a cgo-free build (vp8.ErrNoCGO).
func (w *webrtcSignaler) start() {
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		return
	}
	w.started = true
	w.mu.Unlock()

	if !w.srv.cfg.WebRTC.Enabled {
		w.srv.log.Debug("webrtc opt-in ignored (disabled)", slog.String("session_id", w.sess.ID))
		return
	}

	// Defensively close any WebRTC Conn still attached to this session (e.g. a
	// prior connection's) before minting a new one, so a re-negotiation never
	// orphans a Conn or accumulates a concurrent-session slot. Normally a no-op —
	// a disconnect already closed it. (Security F-2.)
	w.sess.StopWebRTC()

	opts := webrtc.Options{
		Width:            w.sess.Width,
		Height:           w.sess.Height,
		BitrateKbps:      w.srv.cfg.WebRTC.BitrateKbps,
		FPS:              w.srv.cfg.Streaming.MaxFPS,
		KeyframeInterval: time.Duration(w.srv.cfg.WebRTC.KeyframeIntervalSec) * time.Second,
		Keepalive:        time.Duration(w.srv.cfg.WebRTC.KeepaliveInterval),
		Log:              w.srv.log.With(slog.String("session_id", w.sess.ID)),
		OnConnected:      w.onConnected,
		OnClosed:         w.onClosed,
	}
	conn, err := w.srv.rtc.TryStart(opts)
	if err != nil {
		// At capacity, disabled, or cgo-free build: stay on WS (the always-
		// available fallback). Never surfaced as an error to the client.
		w.srv.log.Info("webrtc not started; client stays on WS",
			slog.String("session_id", w.sess.ID), slog.String("reason", err.Error()))
		return
	}

	w.mu.Lock()
	w.conn = conn
	w.mu.Unlock()

	// Session lifecycle owns teardown (Phase 12): Manager.Close → stopWebRTC.
	w.sess.SetWebRTCStop(conn.Close)

	// Relay locally-gathered ICE candidates to the client (trickle) over the WS.
	conn.PC().OnICECandidate(func(cand *pwebrtc.ICECandidate) {
		if cand == nil {
			return // gathering complete
		}
		w.sess.Send(webrtcICEMsg{Type: "webrtc_ice", Candidate: cand.ToJSON()})
	})

	offer, err := conn.PC().CreateOffer(nil)
	if err != nil {
		w.srv.log.Error("webrtc create offer failed", slog.String("session_id", w.sess.ID), slog.String("err", err.Error()))
		conn.Close()
		return
	}
	if err := conn.PC().SetLocalDescription(offer); err != nil {
		w.srv.log.Error("webrtc set local offer failed", slog.String("session_id", w.sess.ID), slog.String("err", err.Error()))
		conn.Close()
		return
	}
	w.sess.Send(webrtcOfferMsg{Type: "webrtc_offer", SDP: offer.SDP})
	applog.Event(w.srv.log, "webrtc_offered", slog.String("session_id", w.sess.ID))
}

// onAnswer applies the client's SDP answer and flushes any ICE candidates that
// arrived before it (AddICECandidate errors before the remote description).
func (w *webrtcSignaler) onAnswer(sdp string) {
	w.mu.Lock()
	conn := w.conn
	w.mu.Unlock()
	if conn == nil {
		return
	}
	if err := conn.PC().SetRemoteDescription(pwebrtc.SessionDescription{Type: pwebrtc.SDPTypeAnswer, SDP: sdp}); err != nil {
		w.srv.log.Error("webrtc set answer failed", slog.String("session_id", w.sess.ID), slog.String("err", err.Error()))
		return
	}
	w.mu.Lock()
	w.remoteSet = true
	pending := w.pendingICE
	w.pendingICE = nil
	w.mu.Unlock()
	for _, c := range pending {
		if err := conn.PC().AddICECandidate(c); err != nil {
			w.srv.log.Debug("webrtc add buffered ice failed", slog.String("session_id", w.sess.ID), slog.String("err", err.Error()))
		}
	}
}

// maxPendingICE bounds the pre-answer remote ICE candidate buffer so a client
// that opts into WebRTC (minting a Conn) then floods webrtc_ice without ever
// sending an answer cannot grow per-session memory without bound. A well-behaved
// client sends the answer before its handful of host candidates. (Security F-1.)
const maxPendingICE = 64

// onRemoteICE adds a client trickle ICE candidate, buffering it until the answer
// (remote description) has been applied.
func (w *webrtcSignaler) onRemoteICE(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var cand pwebrtc.ICECandidateInit
	if err := json.Unmarshal(raw, &cand); err != nil {
		w.srv.log.Debug("webrtc ice decode failed", slog.String("session_id", w.sess.ID), slog.String("err", err.Error()))
		return
	}
	w.mu.Lock()
	conn := w.conn
	if conn == nil {
		w.mu.Unlock()
		return
	}
	if !w.remoteSet {
		if len(w.pendingICE) < maxPendingICE {
			w.pendingICE = append(w.pendingICE, cand)
		} else {
			w.srv.log.Debug("webrtc ice buffer full; dropping candidate", slog.String("session_id", w.sess.ID))
		}
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()
	if err := conn.PC().AddICECandidate(cand); err != nil {
		w.srv.log.Debug("webrtc add ice failed", slog.String("session_id", w.sess.ID), slog.String("err", err.Error()))
	}
}

// onConnected swaps the session's active sink to the WebRTC sink once the
// PeerConnection is up, remembering the prior WS sink to revert to. Runs in the
// Conn's OnConnected goroutine.
func (w *webrtcSignaler) onConnected() {
	w.mu.Lock()
	conn := w.conn
	w.mu.Unlock()
	if conn == nil {
		return
	}
	prev := w.sess.Sink()
	w.mu.Lock()
	w.prevSink = prev
	w.mu.Unlock()
	w.sess.SetSink(webrtc.NewSink(conn))
	applog.Event(w.srv.log, "webrtc_connected", slog.String("session_id", w.sess.ID))
}

// onClosed reverts the session sink to the WS fallback when the PeerConnection
// closes/fails, so streaming continues over WS with no gap.
func (w *webrtcSignaler) onClosed() {
	w.mu.Lock()
	prev := w.prevSink
	w.mu.Unlock()
	if prev != nil {
		w.sess.SetSink(prev)
	}
	applog.Event(w.srv.log, "webrtc_closed", slog.String("session_id", w.sess.ID))
}
