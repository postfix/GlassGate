package stream

import (
	"encoding/json"
	"time"

	"github.com/postfix/GlassGate/internal/session"
)

// Sink is the screencast frame consumer the source drives — the Phase-9 seam
// (XPORT-05). The screencast pipeline hands each produced frame to the active
// Sink instead of marshaling + enqueuing directly, so the WS wire format is
// decoupled from the transport family: the same seam Phases 12-13 reuse (a
// WebRTCSink slots in without a protocol change). Implementations here:
// WSBase64Sink (Option A / default) and WSBinarySink (Option B).
//
// It is a type alias of session.FrameSink, not an independent interface, on
// purpose: the session must store the active Sink in a field, but
// internal/session cannot name a stream type (internal/stream imports
// internal/session — the reverse would be an import cycle). Defining the
// canonical method set in session and aliasing it here keeps a single interface
// while honoring the dependency direction.
type Sink = session.FrameSink

// frameMessage is the SPEC §11 Option A frame envelope sent as WebSocket text
// (the base64 path). Data is typed []byte deliberately: rod already base64-
// DECODES the CDP wire string into raw JPEG bytes when it unmarshals
// PageScreencastFrame, so encoding this []byte field back to JSON re-emits it as
// the base64 the client expects — no manual (double) encoding. The client
// renders it via "data:image/jpeg;base64," + data. Seq/TS are the
// transport-agnostic PERF-04 latency-hook metadata.
type frameMessage struct {
	Type   string `json:"type"`
	Seq    uint64 `json:"seq"`
	TS     int64  `json:"ts"`
	Format string `json:"format"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Data   []byte `json:"data"`
}

// frameMetaMessage is the SPEC §11 Option B control message sent as WebSocket
// text immediately before the raw-JPEG MessageBinary payload (XPORT-01). It
// carries no image data — the binary body follows back-to-back on the single-
// writer pump — so it stays tiny and marshals without the base64-encode CPU the
// Option-A path pays. Seq/TS are the same transport-agnostic PERF-04 metadata,
// unchanged across the wire-format switch.
type frameMetaMessage struct {
	Type   string `json:"type"`
	Seq    uint64 `json:"seq"`
	TS     int64  `json:"ts"`
	Format string `json:"format"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// WSBase64Sink is the Option A / default Sink: it marshals the whole frame —
// base64 JPEG inline — into a single "frame" text message and enqueues it with a
// nil payload, so the write pump emits exactly one MessageText. This is
// byte-identical to the pre-Phase-9 path, so the existing browser client renders
// unchanged until later plans switch the wire format.
type WSBase64Sink struct{ sess *session.Session }

// NewWSBase64Sink returns the default base64 Sink bound to sess.
func NewWSBase64Sink(sess *session.Session) *WSBase64Sink { return &WSBase64Sink{sess: sess} }

// SendFrame marshals the Option-A "frame" message (data = base64 of the encoded
// payload) and enqueues it as a meta-only envelope (Payload nil). RecordEncoded
// gets the encoded payload size, the base64-inflated wire size (len(meta)), and
// the total encode CPU = the codec transform (encodeNS, ~0 for jpeg passthrough,
// real for the webp transcode) + this base64/json.Marshal (PERF-01).
func (s *WSBase64Sink) SendFrame(seq uint64, ts int64, format string, w, h int, payload []byte, encodeNS int64) {
	msg := frameMessage{
		Type:   "frame",
		Seq:    seq,
		TS:     ts,
		Format: format,
		Width:  w,
		Height: h,
		Data:   payload,
	}
	start := time.Now()
	meta, err := json.Marshal(msg)
	marshalNS := time.Since(start).Nanoseconds()
	if err != nil {
		return
	}
	// wire = meta only (payload nil); len(meta) exposes base64's ~33% inflation.
	s.sess.Metrics().RecordEncoded(len(payload), len(meta), encodeNS+marshalNS)
	s.sess.SendFrameEnvelope(session.FrameEnvelope{Meta: meta})
}

// WSBinarySink is the Option B Sink: it marshals a tiny frame_meta text message
// (no image data) and carries the raw JPEG as the envelope Payload, so the write
// pump emits frame_meta (MessageText) then the JPEG (MessageBinary) back-to-back
// in one select case (XPORT-04). It removes base64's ~33% wire overhead and the
// base64-encode CPU.
type WSBinarySink struct{ sess *session.Session }

// NewWSBinarySink returns the Option B binary Sink bound to sess.
func NewWSBinarySink(sess *session.Session) *WSBinarySink { return &WSBinarySink{sess: sess} }

// SendFrame marshals the frame_meta control message and enqueues it paired with
// the raw payload. RecordEncoded gets the encoded payload size, the true wire
// size (meta + payload), and the total encode CPU = the codec transform (encodeNS,
// ~0 for jpeg passthrough, real for the webp transcode) + this json.Marshal; the
// base64 CPU the Option-A path spends is gone here.
func (s *WSBinarySink) SendFrame(seq uint64, ts int64, format string, w, h int, payload []byte, encodeNS int64) {
	msg := frameMetaMessage{
		Type:   "frame_meta",
		Seq:    seq,
		TS:     ts,
		Format: format,
		Width:  w,
		Height: h,
	}
	start := time.Now()
	meta, err := json.Marshal(msg)
	marshalNS := time.Since(start).Nanoseconds()
	if err != nil {
		return
	}
	// wire = meta + payload (both writes); no base64 inflation on the payload.
	s.sess.Metrics().RecordEncoded(len(payload), len(meta)+len(payload), encodeNS+marshalNS)
	s.sess.SendFrameEnvelope(session.FrameEnvelope{Meta: meta, Payload: payload})
}

// Compile-time proof both sinks satisfy the seam.
var (
	_ Sink = (*WSBase64Sink)(nil)
	_ Sink = (*WSBinarySink)(nil)
)
