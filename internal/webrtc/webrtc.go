// Package webrtc is GlassGate's server-side WebRTC media pipeline (Phase 12,
// RTC-02/RTC-03). It produces a live per-session VP8 video track from the CDP
// screencast source: each screencast JPEG is transcoded JPEG → I420 → VP8 (via
// the cgo libvpx encoder in internal/vp8) and written to a pion
// TrackLocalStaticSample.
//
// The package is pure Go — pion/webrtc/v4 has no cgo — so it compiles on BOTH
// build legs. The only cgo dependency is internal/vp8: under CGO_ENABLED=0 its
// NewEncoder returns vp8.ErrNoCGO, so New here returns that error and WebRTC is
// simply unavailable (the WS/JPEG fallback path is untouched). A CGO_ENABLED=0
// build therefore still compiles and streams over WebSocket.
//
// Design (see .planning/phases/12-.../12-CONTEXT.md D-02..D-05):
//   - The VP8 transcode + WriteSample run in ONE dedicated per-Conn goroutine
//     (encodeLoop), fed a latest-wins single-slot channel by the WebRTCSink, so
//     the ~26 ms p95 encode never blocks the CDP screencast event loop and the
//     idle-keepalive timer has a home.
//   - WriteSample is gated on PeerConnectionStateConnected: pion silently no-ops
//     WriteSample before negotiation completes (research/PITFALLS.md).
//   - A separate goroutine (rtcpLoop) drains RTCP from the RTPSender; a received
//     PLI/FIR forces a keyframe on the next encode. The first frame after
//     Connected is always a keyframe.
package webrtc

import (
	"bytes"
	"image"
	"image/jpeg"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	pwebrtc "github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"

	"github.com/postfix/GlassGate/internal/vp8"
)

// clockRateVP8 is the RTP clock rate for VP8 (SPEC / RFC 7741: 90 kHz).
const clockRateVP8 = 90000

// vp8PayloadType is the dynamic RTP payload type advertised for the VP8 track.
const vp8PayloadType = 96

// vp8Feedback is the RTCP feedback set the MediaEngine advertises for VP8 so a
// receiver can request retransmission (nack) and keyframes (nack pli, ccm fir).
var vp8Feedback = []pwebrtc.RTCPFeedback{
	{Type: "nack", Parameter: ""},
	{Type: "nack", Parameter: "pli"},
	{Type: "ccm", Parameter: "fir"},
}

// Options parameterizes a per-session WebRTC Conn. Width/Height are the encoder
// (and source frame) dimensions; the transcode requires the decoded JPEG to
// match them. Bitrate/FPS/CPUUsed map to the vp8 encoder (the Phase-11 gate
// values). KeyframeInterval bounds how often a keyframe is emitted even without
// a PLI; Keepalive is the re-encode cadence that keeps a static page live.
type Options struct {
	Width            int
	Height           int
	BitrateKbps      int
	FPS              int
	CPUUsed          int
	KeyframeInterval time.Duration
	Keepalive        time.Duration
	Log              *slog.Logger

	// OnConnected fires once (in a fresh goroutine) when the PeerConnection
	// first reaches Connected; OnClosed fires when it reaches Failed/Closed.
	// They let a caller react to negotiation completion/teardown (Phase 13 uses
	// them to swap the session sink to WebRTC on connect and revert on close)
	// WITHOUT overriding the Conn's own OnConnectionStateChange handler (pion
	// allows only one). Both may be nil.
	OnConnected func()
	OnClosed    func()
}

func (o Options) withDefaults() Options {
	if o.FPS <= 0 {
		o.FPS = 15
	}
	if o.BitrateKbps <= 0 {
		o.BitrateKbps = 2000
	}
	if o.Keepalive <= 0 {
		o.Keepalive = time.Second
	}
	if o.KeyframeInterval <= 0 {
		o.KeyframeInterval = 2 * time.Second
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return o
}

// Conn is one session's WebRTC media engine: a pion PeerConnection carrying a
// single VP8 track fed by a dedicated transcode/keepalive goroutine, plus an
// RTCP reader. Not safe for concurrent construction; its methods are safe to
// call concurrently. Close is idempotent and releases the concurrent-session
// slot.
type Conn struct {
	pc     *pwebrtc.PeerConnection
	track  *pwebrtc.TrackLocalStaticSample
	sender *pwebrtc.RTPSender
	enc    *vp8.Encoder
	encW   int // current encoder width; encodeLoop recreates enc on a mismatch
	encH   int // current encoder height
	opts   Options
	log    *slog.Logger

	// frames is the latest-wins single-slot mailbox of raw JPEG payloads the
	// WebRTCSink pushes; encodeLoop drains it. Latest-wins so the screencast
	// producer never blocks (SPEC §14.5).
	frames chan []byte

	connected atomic.Bool // set from OnConnectionStateChange; gates WriteSample
	forceKey  atomic.Bool // set on Connected and on RTCP PLI/FIR

	done      chan struct{} // closed by Close to stop the loops
	wg        sync.WaitGroup
	closeOnce sync.Once
	release   func() // frees the concurrent-session slot; called once on Close
}

// New builds a per-session WebRTC Conn with a VP8 track and starts its transcode
// and RTCP goroutines. release is invoked exactly once when the Conn closes (to
// free a concurrent-session slot); pass a no-op if unmanaged. It returns
// vp8.ErrNoCGO (and closes any partial state) in a CGO_ENABLED=0 build, so the
// caller can fall back to a WS transport.
func New(opts Options, release func()) (*Conn, error) {
	opts = opts.withDefaults()
	if release == nil {
		release = func() {}
	}

	// The VP8 encoder is the cgo dependency; construct it FIRST so a cgo-free
	// build (or missing libvpx) fails fast before any pion resource is created.
	enc, err := vp8.NewEncoder(opts.Width, opts.Height, opts.BitrateKbps, opts.FPS, opts.CPUUsed)
	if err != nil {
		return nil, err
	}

	// Custom MediaEngine so the VP8 track advertises the keyframe/nack feedback.
	me := &pwebrtc.MediaEngine{}
	codec := pwebrtc.RTPCodecParameters{
		RTPCodecCapability: pwebrtc.RTPCodecCapability{
			MimeType:     pwebrtc.MimeTypeVP8,
			ClockRate:    clockRateVP8,
			RTCPFeedback: vp8Feedback,
		},
		PayloadType: vp8PayloadType,
	}
	if err := me.RegisterCodec(codec, pwebrtc.RTPCodecTypeVideo); err != nil {
		enc.Close()
		return nil, err
	}
	ir := &interceptor.Registry{}
	if err := pwebrtc.RegisterDefaultInterceptors(me, ir); err != nil {
		enc.Close()
		return nil, err
	}
	api := pwebrtc.NewAPI(pwebrtc.WithMediaEngine(me), pwebrtc.WithInterceptorRegistry(ir))

	pc, err := api.NewPeerConnection(pwebrtc.Configuration{})
	if err != nil {
		enc.Close()
		return nil, err
	}

	track, err := pwebrtc.NewTrackLocalStaticSample(codec.RTPCodecCapability, "video", "glassgate")
	if err != nil {
		_ = pc.Close()
		enc.Close()
		return nil, err
	}
	sender, err := pc.AddTrack(track)
	if err != nil {
		_ = pc.Close()
		enc.Close()
		return nil, err
	}

	c := &Conn{
		pc:      pc,
		track:   track,
		sender:  sender,
		enc:     enc,
		encW:    opts.Width,
		encH:    opts.Height,
		opts:    opts,
		log:     opts.Log,
		frames:  make(chan []byte, 1),
		done:    make(chan struct{}),
		release: release,
	}

	pc.OnConnectionStateChange(func(s pwebrtc.PeerConnectionState) {
		switch s {
		case pwebrtc.PeerConnectionStateConnected:
			c.forceKey.Store(true) // first frame after negotiation = keyframe
			if !c.connected.Swap(true) && c.opts.OnConnected != nil {
				go c.opts.OnConnected() // fresh goroutine: never block the pion callback
			}
		case pwebrtc.PeerConnectionStateDisconnected:
			// A transient or persistent ICE/network drop. emit() gates on
			// c.connected and silently no-ops (no log, no metric) while this
			// holds — Chromium keeps repainting, the CDP screencast keeps
			// producing/acking frames, PushFrame keeps accepting them, but
			// nothing gets encoded or written to the track until this
			// recovers to Connected or degrades to Failed/Closed. Without
			// this line a real "video looks frozen" report is otherwise
			// invisible in server logs (found chasing
			// docs/UAT-SESSION-2026-07-07.md's unresolved post-navigation
			// scroll bug: the silent gate was the one place in the whole
			// screencast->encode->RTP pipeline that swallowed frames without
			// a trace). Logged at WARN so an operator can correlate a user's
			// "frozen" report with a real PC state flap.
			c.log.Warn("webrtc: peer connection disconnected; video paused until reconnect or teardown")
			c.connected.Store(false)
		case pwebrtc.PeerConnectionStateFailed, pwebrtc.PeerConnectionStateClosed:
			c.connected.Store(false)
			if c.opts.OnClosed != nil {
				go c.opts.OnClosed()
			}
			// Close asynchronously: pion may invoke this callback from a
			// goroutine that Close waits on, so calling Close inline could
			// deadlock. Close is idempotent.
			go c.Close()
		}
	})

	c.wg.Add(2)
	go c.rtcpLoop()
	go c.encodeLoop()
	return c, nil
}

// PC exposes the underlying PeerConnection for SDP/ICE signaling (the loopback
// test drives it directly; Phase 13 wires it to the WS control channel). The
// caller MUST NOT Close it directly — use Conn.Close so the encoder + cap slot
// are released too.
func (c *Conn) PC() *pwebrtc.PeerConnection { return c.pc }

// PushFrame hands a raw JPEG screencast payload to the transcode goroutine,
// latest-wins: it never blocks the caller (the screencast event loop). If the
// single slot is full it drops the stale frame and enqueues the newest.
func (c *Conn) PushFrame(payload []byte) {
	select {
	case c.frames <- payload:
		return
	default:
	}
	// Slot full: drain the stale frame, then enqueue the newest. Both sends are
	// non-blocking so a concurrent drain by encodeLoop can never wedge us.
	select {
	case <-c.frames:
	default:
	}
	select {
	case c.frames <- payload:
	default:
	}
}

// Connected reports whether the PeerConnection has reached the Connected state
// (WriteSample only delivers after that).
func (c *Conn) Connected() bool { return c.connected.Load() }

// ForceKeyframe requests that the next encoded frame be a full VP8 keyframe
// instead of a delta against whatever image was encoded last. Callers use
// this after an event that makes delta-encoding against the previous frame
// pointless — chiefly a real page navigation, where the entire visible
// content changes at once. Without it, emit() keeps delta-encoding the new
// page against the STALE pre-navigation reference until the next periodic
// keyframe (opts.KeyframeInterval, default 2s) or a receiver PLI round-trip:
// a real, live-UAT-found defect (WebRTC navigation looked visibly blockier
// and slower to settle than the WS JPEG-stills fallback, which has no such
// penalty — every JPEG frame is already a complete independent image).
// Safe to call at any time, including pre-Connected (emit's own gate makes
// an early call a harmless no-op) and concurrently with encodeLoop.
func (c *Conn) ForceKeyframe() { c.forceKey.Store(true) }

// Close tears the Conn down idempotently: it stops the transcode + RTCP
// goroutines, closes the PeerConnection and the VP8 encoder, and releases the
// concurrent-session slot. Safe to call from any goroutine and any number of
// times (the OnConnectionStateChange failure path and session teardown both
// call it).
func (c *Conn) Close() {
	c.closeOnce.Do(func() {
		close(c.done)    // stops encodeLoop
		_ = c.pc.Close() // stops pion goroutines; unblocks sender.ReadRTCP -> rtcpLoop exits
		c.wg.Wait()      // both loops fully exited (encoder closed in encodeLoop)
		c.release()      // free the concurrent-session slot
	})
}

// rtcpLoop drains inbound RTCP for the sender. Draining is mandatory even if we
// ignore most packets, or the interceptor's receive buffer fills. A PLI or FIR
// requests a keyframe, which we honor on the next encode. It exits when the
// PeerConnection closes (ReadRTCP returns an error).
func (c *Conn) rtcpLoop() {
	defer c.wg.Done()
	for {
		pkts, _, err := c.sender.ReadRTCP()
		if err != nil {
			return
		}
		for _, p := range pkts {
			switch p.(type) {
			case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
				c.forceKey.Store(true)
			}
		}
	}
}

// encodeLoop owns the VP8 encoder and the keepalive ticker (the only goroutine
// that touches the encoder — it is not concurrency-safe). It transcodes each
// pushed JPEG to VP8 and writes a sample; on a keepalive tick with no new frame
// it re-encodes the last frame so a static page keeps the RTP flow alive.
func (c *Conn) encodeLoop() {
	defer c.wg.Done()
	defer func() {
		if c.enc != nil {
			c.enc.Close()
		}
	}()

	ticker := time.NewTicker(c.opts.Keepalive)
	defer ticker.Stop()

	var last image.Image // most recent decoded frame (for keepalive re-encode)
	var freshSinceTick bool
	var lastKey time.Time
	var lastSample time.Time

	for {
		select {
		case <-c.done:
			return
		case payload := <-c.frames:
			img, err := jpeg.Decode(bytes.NewReader(payload))
			if err != nil {
				c.log.Warn("webrtc: jpeg decode failed", slog.Any("err", err))
				continue
			}
			// The screencast frame size follows the client viewport (resize/DPR)
			// and may differ from the Options default; libvpx encoders are
			// fixed-size, so recreate the encoder when the dimensions change.
			if err := c.ensureEncoder(img); err != nil {
				c.log.Warn("webrtc: encoder (re)create failed", slog.Any("err", err))
				continue
			}
			last = img
			freshSinceTick = true
			c.emit(img, &lastKey, &lastSample)
		case <-ticker.C:
			// Keepalive: only re-encode when the source went idle since the last
			// tick (a live page already emitted a fresh frame this interval). The
			// cached frame already matches the current encoder dimensions.
			if last != nil && !freshSinceTick {
				c.emit(last, &lastKey, &lastSample)
			}
			freshSinceTick = false
		}
	}
}

// ensureEncoder recreates the VP8 encoder when img's dimensions differ from the
// current encoder's (the client viewport/DPR changed, or the first real frame
// differs from the Options default — e.g. 1365 vs 1366). libvpx encoders are
// fixed-size, so a size change needs a fresh encoder and a keyframe. Called only
// from encodeLoop, which owns the (non-concurrency-safe) encoder.
func (c *Conn) ensureEncoder(img image.Image) error {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if c.enc != nil && w == c.encW && h == c.encH {
		return nil
	}
	enc, err := vp8.NewEncoder(w, h, c.opts.BitrateKbps, c.opts.FPS, c.opts.CPUUsed)
	if err != nil {
		return err
	}
	if c.enc != nil {
		c.enc.Close()
	}
	c.enc = enc
	c.encW, c.encH = w, h
	c.forceKey.Store(true) // a fresh encoder must start with a keyframe
	return nil
}

// emit transcodes one image to VP8 and writes it as a media sample. It is a
// no-op before the connection is Connected (WriteSample would silently no-op
// anyway). A keyframe is forced on the first post-connect frame, on an RTCP
// PLI/FIR, and at least every KeyframeInterval. Sample.Duration is the wall
// time since the previous delivered sample (pion derives RTP timestamps from
// it).
func (c *Conn) emit(img image.Image, lastKey, lastSample *time.Time) {
	if !c.connected.Load() {
		return
	}
	now := time.Now()
	key := c.forceKey.Swap(false)
	if !key && (lastKey.IsZero() || now.Sub(*lastKey) >= c.opts.KeyframeInterval) {
		key = true
	}
	data, err := c.enc.Encode(img, key)
	if err != nil {
		c.log.Warn("webrtc: vp8 encode failed", slog.Any("err", err))
		return
	}
	if key {
		*lastKey = now
	}
	dur := time.Second / time.Duration(c.opts.FPS) // nominal for the first sample
	if !lastSample.IsZero() {
		dur = now.Sub(*lastSample)
	}
	if dur <= 0 {
		dur = time.Millisecond
	}
	*lastSample = now
	if err := c.track.WriteSample(media.Sample{Data: data, Duration: dur}); err != nil {
		c.log.Warn("webrtc: write sample failed", slog.Any("err", err))
	}
}
