package webrtc

import (
	"log/slog"
	"sync/atomic"

	"github.com/postfix/GlassGate/internal/session"
)

// Sink is the WebRTC screencast Sink (Phase 12): it plugs into the Phase-9
// FrameSink seam so the screencast source drives it exactly like the WS sinks,
// but instead of enqueuing onto the WS mailbox it forwards the raw JPEG frame to
// the Conn's transcode goroutine (JPEG → I420 → VP8 → WriteSample). The server
// installs it (Phase 13) once the PeerConnection negotiates; until then the WS
// sink stays active, so WebRTC coexists with the WS fallback.
//
// It intentionally consumes only the "jpeg" format: the CDP screencast always
// emits JPEG, and the VP8 transcode decodes JPEG. A non-jpeg payload (a WS-only
// webp tuning) is dropped with a one-shot warning rather than fed to the decoder.
type Sink struct {
	conn   *Conn
	log    *slog.Logger
	warned atomic.Bool
}

// NewSink returns a WebRTC FrameSink bound to conn.
func NewSink(conn *Conn) *Sink {
	return &Sink{conn: conn, log: conn.log}
}

// SendFrame forwards the encoded frame to the transcode goroutine. It handles
// only JPEG (the CDP/default format); any other format is dropped (warned once)
// because the VP8 transcode path decodes JPEG. It never blocks the caller (the
// CDP screencast event loop): PushFrame is latest-wins.
func (s *Sink) SendFrame(seq uint64, ts int64, format string, w, h int, payload []byte, encodeNS int64) {
	if format != "jpeg" {
		if s.warned.CompareAndSwap(false, true) {
			s.log.Warn("webrtc: dropping non-jpeg frame (VP8 transcode needs jpeg source)",
				slog.String("format", format))
		}
		return
	}
	s.conn.PushFrame(payload)
}

// ForceKeyframe implements internal/session's optional keyframeForcer seam:
// Session.ForceKeyframe type-asserts the active Sink against this method and
// calls it after a real navigation/back/forward/reload completes, so the
// VP8 encoder starts the new page with a full keyframe instead of several
// delta frames rebuilt against unrelated pre-navigation content.
func (s *Sink) ForceKeyframe() {
	s.conn.ForceKeyframe()
}

// Compile-time proof the WebRTC sink satisfies the Phase-9 seam.
var _ session.FrameSink = (*Sink)(nil)
