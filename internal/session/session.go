// Package session owns the in-memory registry of browser sessions. A Session is
// the per-session unit of resource ownership (SPEC §14.2): identity, lifecycle
// timestamps, viewport geometry, a once-only Closed flag, the outbound WebSocket
// mailbox that the single write-pump drains, and — from Phase 2 — the ephemeral
// profile/download dirs and the live Rod browser it owns.
package session

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/metrics"
)

// outBufferSize bounds the per-session outbound mailbox. Control-message volume
// is low this phase; the buffer only smooths brief writer stalls.
const outBufferSize = 16

// FrameEnvelope is one screencast frame as it travels the single-writer mailbox
// (SPEC §11). Meta is the JSON control message written as WebSocket text; Payload
// is the optional raw binary body written immediately after as MessageBinary. A
// nil Payload means the frame is fully inline in Meta (Option A / base64), so the
// writer emits only the text message; a non-nil Payload is the Option B binary
// path (frame_meta text + JPEG binary). The pair is delivered — and dropped —
// atomically (XPORT-04): a client never sees a Meta without its Payload.
type FrameEnvelope struct {
	Meta    []byte
	Payload []byte
}

// FrameSink is the screencast frame consumer the stream source drives: one call
// per produced frame that marshals the wire form and hands the resulting
// FrameEnvelope to SendFrameEnvelope. The concrete implementations (WSBase64Sink,
// WSBinarySink) live in internal/stream; the session stores the active one behind
// this session-local interface because internal/stream imports internal/session,
// so session must not name a stream type (no import cycle). Its method set is
// self-contained (primitives + []byte), so the seam needs nothing from stream.
type FrameSink interface {
	// SendFrame marshals one produced frame's wire form and enqueues it. payload
	// is the encoded frame bytes in `format` (jpeg passthrough or a webp
	// transcode — Phase 10); encodeNS is the codec transform CPU (ns) the sink
	// folds into the encode-CPU metric alongside its own marshal time, so the
	// metric stays honest when the webp path pays real transcode cost.
	SendFrame(seq uint64, ts int64, format string, w, h int, payload []byte, encodeNS int64)
}

// frameCache is the most recent frame handed to a Sink, retained so a Sink
// installed LATER (a transport swap — e.g. WebRTC connecting a few seconds into
// a page that has already stopped repainting) can be seeded with it immediately.
// Without this, a static page delivers no frame to the newly-installed sink and
// the WebRTC keepalive has nothing to re-encode, so the stream stays blank
// (Phase 13). payload is not mutated after delivery, so retaining it is safe.
type frameCache struct {
	seq      uint64
	ts       int64
	format   string
	w, h     int
	payload  []byte
	encodeNS int64
}

// Session is the per-session unit of resource ownership (SPEC §14.2). It owns an
// isolated Chromium (its own ephemeral profile) and the dirs deleted on Close.
type Session struct {
	ID             string
	CreatedAt      time.Time
	LastActivityAt time.Time
	ExpiresAt      time.Time

	// mu guards LastActivityAt and graceDeadline, which navigation-command
	// goroutines and the WS connect/disconnect path update concurrently (SPEC
	// §14.2 last-activity tracking; Phase 7 disconnect-grace).
	mu sync.Mutex

	Width       int
	Height      int
	DeviceScale float64

	// Browser resources (Phase 2). ProfileDir/DownloadDir are the ephemeral
	// per-session dirs (deleted on Close); Browser/Page are the live Rod handles.
	// All are zero on a session whose construction failed before launch — Manager
	// never registers such a session, and Close guards the nil handle regardless.
	ProfileDir  string
	DownloadDir string
	Browser     *rod.Browser
	Page        *rod.Page

	// AllowPrivateTargets mirrors cfg.Security.AllowPrivateTargets so the
	// session's navigation pre-check matches the hijack guard's policy (SPEC §15).
	AllowPrivateTargets bool

	// Closed guards idempotent teardown: exactly one caller flips it false->true
	// via CompareAndSwap and performs cleanup (SPEC §6.3, §14.2).
	Closed atomic.Bool

	// out is the single-writer mailbox. Every outbound WS message is enqueued
	// here and drained by exactly one write-pump goroutine — the Pitfall 3
	// single-writer discipline and the §14.5 backpressure seam. It is never
	// closed; the pump exits on context cancellation.
	out chan []byte

	// frames is the 1-slot latest-wins screencast mailbox (Pitfall 2 / SPEC
	// §14.5). Its capacity is 1: the screencast producer (internal/stream) never
	// blocks on a slow socket — a new frame envelope overwrites any undelivered
	// one via SendFrameEnvelope, so only the newest is ever kept. The same write
	// pump that drains out also selects on this channel, preserving the single-
	// writer discipline while frames never starve or drop control messages. The
	// {meta,payload} pair is dropped atomically. It is never closed; the pump
	// exits on context cancellation.
	frames chan FrameEnvelope

	// sink is the active screencast Sink the stream source drives (Phase 9). An
	// atomic pointer so the write-side default (WSBase64Sink) and any later per-
	// connection swap (09-02 negotiation → WSBinarySink) are race-safe against
	// the CDP screencast goroutine that loads it per frame. Nil until stream or
	// server sets it; internal/stream defaults it to WSBase64Sink on Start.
	sink atomic.Pointer[FrameSink]

	// lastFrame retains the most recent frame delivered to a sink so SetSink can
	// seed a newly-installed sink (a transport swap on a static page) — see
	// frameCache. Atomic: the screencast producer stores it while the connect /
	// WebRTC-onConnected path reads it via SetSink. Nil until the first frame.
	lastFrame atomic.Pointer[frameCache]

	// streamStop stops this session's CDP screencast (PageStopScreencast +
	// unsubscribe). The server stores it via SetStreamStop when the screencast
	// starts on WS connect; Manager.Close invokes it (before killing the browser)
	// so no frame arrives after the page is torn down. streamMu guards the field
	// against the SetStreamStop / teardown race. Nil until a screencast starts.
	streamStop func()
	streamMu   sync.Mutex

	// webrtcStop stops this session's WebRTC engine (PeerConnection + VP8
	// encoder + RTCP reader) and releases its concurrent-session slot (Phase 12).
	// The server stores it via SetWebRTCStop when a WebRTC session negotiates
	// (Phase 13); Manager.Close invokes it between the context cancel and the
	// browser kill so the pion goroutines stop before teardown — covering every
	// teardown trigger including the crash path. webrtcMu guards the field
	// against the SetWebRTCStop / teardown race. Nil until WebRTC is wired.
	webrtcStop func()
	webrtcMu   sync.Mutex

	// downloadStop stops this session's Browser-domain download event
	// subscription (Phase 6). The browser layer stores it via SetDownloadStop at
	// Launch; Manager.Close invokes it before killing the browser so no download
	// event is dispatched into a closing session. downloadMu guards the field
	// against the SetDownloadStop / teardown race. Nil until Launch wires it.
	downloadStop func()
	downloadMu   sync.Mutex

	// copyHookStop removes this session's COPY-01 copy/cut+writeText observation
	// hook: the page.Expose binding, the injected new-document script, and go-rod's
	// Runtime.bindingCalled pump goroutine. The Manager stores it via SetCopyHookStop
	// at session create (only when clipboard is effective — process isolation) and
	// invokes it via stopCopyHook before killing the browser so the copy-hook
	// goroutine is reaped at teardown across all six triggers (INV-07 names it).
	// copyHookMu guards the field against the SetCopyHookStop / teardown race. Nil
	// until Create installs the hook (never, under shared isolation).
	copyHookStop func() error
	copyHookMu   sync.Mutex

	// graceDeadline is the disconnect-grace expiry (Phase 7). Zero means the
	// session is not in a grace window. Set by the WS disconnect path to
	// now+DisconnectGrace; cleared on reconnect. The sweeper closes sessions
	// whose grace has expired. Guarded by mu.
	graceDeadline time.Time

	// ctx is the per-session lifecycle context (Phase 7). Every per-session
	// goroutine (WS read loop, write pump, screencast EachEvent, download
	// EachEvent, guard router) is bound to it so a single cancel from Close
	// stops them all. cancel is nil-safe/idempotent. Both are set once in
	// newSession before the session is published.
	ctx    context.Context
	cancel context.CancelFunc

	// launched is the browser teardown handle (kills the process tree). Written
	// once by Manager.Create before the session is published to the registry and
	// read only under the Manager's lock.
	launched *browser.Launched

	// metrics is the per-session performance recorder (Phase 8, PERF-01/02). It
	// is set at creation from the config toggle: a live recorder when metrics
	// are enabled, else a cost-free no-op. It is never nil (newSession seeds a
	// no-op) and is written once by Manager.Create before the session is
	// published, then only read via Metrics(), so it needs no lock.
	metrics metrics.Recorder

	// restoreToken is the opaque key under which this session's BrowserState is
	// persisted (v3.0). Zero unless a persistence Store is configured; set once
	// by Manager.Create (minted for a new session, or adopted from a presented
	// token on restore) before the session is published. Read by the snapshot
	// goroutine + teardown capture. Credential-adjacent: never logged.
	restoreToken string
}

// newSession allocates a Session with its outbound mailbox, 1-slot screencast
// frame mailbox, and per-session lifecycle context. Only the Manager constructs
// sessions. The context is canceled by Manager.Close to stop every per-session
// goroutine (WS read/write, screencast, download, guard router) at teardown.
func newSession() *Session {
	ctx, cancel := context.WithCancel(context.Background())
	return &Session{
		out:     make(chan []byte, outBufferSize),
		frames:  make(chan FrameEnvelope, 1),
		ctx:     ctx,
		cancel:  cancel,
		metrics: metrics.New(false), // no-op until Manager.Create sets it from config
	}
}

// Outbound returns the receive-only outbound mailbox. Exactly one goroutine —
// the write pump in internal/server — may range over it.
func (s *Session) Outbound() <-chan []byte {
	return s.out
}

// Metrics returns the per-session performance recorder (Phase 8). It is never
// nil — a session with metrics disabled holds a cost-free no-op recorder — so
// callers on the hot path (screencast callback, write pump, SendFrameEnvelope)
// record unconditionally without a nil check.
func (s *Session) Metrics() metrics.Recorder { return s.metrics }

// Send marshals v to JSON and enqueues it for the write pump. It is
// non-blocking: if the mailbox is full it drops the oldest queued message to
// make room for the newest ("prefer responsiveness over perfect delivery",
// SPEC §14.5). Enqueuing never touches the socket, so it cannot race the pump.
func (s *Session) Send(v any) {
	if s.Closed.Load() {
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	select {
	case s.out <- data:
	default:
		// Mailbox full: discard the oldest queued message, then retry once.
		select {
		case <-s.out:
		default:
		}
		select {
		case s.out <- data:
		default:
		}
	}
}

// SendFrameEnvelope enqueues a screencast frame envelope for the write pump. It
// is the latest-wins counterpart of Send on the capacity-1 frames channel: it
// never blocks the screencast producer and never keeps a stale frame. If the
// slot is full it drains the undelivered envelope and enqueues the newest, so
// the channel length stays ≤1 ("prefer responsiveness over perfect delivery",
// SPEC §14.5). The {meta,payload} pair is dropped atomically (XPORT-04): a
// dropped envelope is one PERF-02 drop and a client never sees a meta without
// its payload. It is a no-op after Close. Enqueuing never touches the socket.
func (s *Session) SendFrameEnvelope(env FrameEnvelope) {
	if s.Closed.Load() {
		return
	}
	select {
	case s.frames <- env:
	default:
		// Slot full: drop the stale undelivered envelope, then enqueue the newest.
		select {
		case <-s.frames:
			// A stale, undelivered frame was discarded — the PERF-02 drop.
			s.metrics.RecordDropped()
		default:
		}
		select {
		case s.frames <- env:
		default:
		}
	}
}

// Frames returns the receive-only screencast frame mailbox. Exactly one
// goroutine — the write pump in internal/server — may receive from it.
func (s *Session) Frames() <-chan FrameEnvelope { return s.frames }

// Sink returns the active screencast Sink, or nil if none is set yet. The CDP
// screencast goroutine loads it per frame; internal/stream defaults it to a
// WSBase64Sink on Start, and 09-02 may swap in a WSBinarySink at connect. The
// atomic load makes that swap race-safe against the producer.
func (s *Session) Sink() FrameSink {
	if p := s.sink.Load(); p != nil {
		return *p
	}
	return nil
}

// SetSink installs the active screencast Sink (Phase 9). internal/stream sets
// the WSBase64Sink default on Start; the server (09-02) may set a WSBinarySink
// per negotiated transport mode. The atomic store is race-safe against the
// producer's per-frame Sink load.
func (s *Session) SetSink(sink FrameSink) {
	s.sink.Store(&sink)
	// Seed the newly-installed sink with the most recent frame so a transport
	// swap on a static page (which has stopped repainting) delivers a frame
	// immediately — the WebRTC keepalive then keeps re-encoding it. Nil-safe: no
	// frame cached yet (connect-time swaps) skips the replay.
	if sink != nil {
		if f := s.lastFrame.Load(); f != nil {
			sink.SendFrame(f.seq, f.ts, f.format, f.w, f.h, f.payload, f.encodeNS)
		}
	}
}

// keyframeForcer is a narrow optional interface a FrameSink MAY implement to
// receive a "the visible content just changed completely, don't bother
// delta-encoding against the old frame" hint. Only the WebRTC sink cares (WS
// JPEG sinks send a complete independent still every frame regardless, so
// there is no stale-reference-frame problem for them to fix) — defined here,
// not on FrameSink itself, so WSBase64Sink/WSBinarySink need no no-op method
// and internal/session still never imports internal/webrtc (no cycle risk).
type keyframeForcer interface {
	ForceKeyframe()
}

// ForceKeyframe asks the active Sink for a fresh keyframe on its next
// produced frame, if the Sink supports it. Nil-safe; a no-op for any Sink
// that doesn't implement keyframeForcer (WS sinks, or no sink installed yet).
//
// Callers use this right after a real navigation/back/forward/reload
// completes: without it, the WebRTC path keeps delta-encoding against the
// PRE-navigation reference frame until the next periodic keyframe (up to
// KeyframeInterval, default 2s) or a receiver-side PLI round-trip — a real,
// live-UAT-confirmed defect (WebRTC navigation looked visibly blockier/
// slower-to-settle than the WS JPEG-stills fallback, which has no such
// penalty since every frame is already a complete independent image).
func (s *Session) ForceKeyframe() {
	if kf, ok := s.Sink().(keyframeForcer); ok {
		kf.ForceKeyframe()
	}
}

// CacheFrame retains the latest delivered frame (frameCache) so a sink installed
// later via SetSink can be seeded with it. The screencast source calls it per
// frame alongside SendFrame. Non-blocking (a single atomic store).
func (s *Session) CacheFrame(seq uint64, ts int64, format string, w, h int, payload []byte, encodeNS int64) {
	s.lastFrame.Store(&frameCache{seq: seq, ts: ts, format: format, w: w, h: h, payload: payload, encodeNS: encodeNS})
}

// SetStreamStop records the screencast stop function so teardown can halt the
// CDP stream before the browser is killed. The server calls it once when the
// screencast starts on WS connect; passing nil clears it. It is mutex-guarded
// against the Manager.Close teardown that reads it.
func (s *Session) SetStreamStop(stop func()) {
	s.streamMu.Lock()
	s.streamStop = stop
	s.streamMu.Unlock()
}

// stopStream invokes and clears the recorded screencast stop function. It is
// nil-safe (no screencast started) and idempotent (a subsequent call is a
// no-op). Manager.Close calls it before killing the browser process tree so no
// frame arrives after the page is torn down (Pitfall 2).
func (s *Session) stopStream() {
	s.streamMu.Lock()
	stop := s.streamStop
	s.streamStop = nil
	s.streamMu.Unlock()
	if stop != nil {
		stop()
	}
}

// SetWebRTCStop records the WebRTC engine stop function so teardown can halt the
// PeerConnection + encoder + RTCP reader (and free the concurrent-session slot)
// before the browser is killed (Phase 12). The server calls it once when a
// WebRTC session negotiates; passing nil clears it. Mutex-guarded against the
// Manager.Close teardown that reads it. Mirrors SetStreamStop.
func (s *Session) SetWebRTCStop(stop func()) {
	s.webrtcMu.Lock()
	s.webrtcStop = stop
	s.webrtcMu.Unlock()
}

// StopWebRTC invokes and clears the recorded WebRTC stop function (closing the
// PeerConnection + encoder + RTCP reader and releasing the concurrent-session
// slot). It is nil-safe (no WebRTC negotiated) and idempotent (a subsequent call
// is a no-op). Called by the server on WS disconnect (so a reconnect re-negotiates
// a fresh Conn instead of orphaning this one) and by Manager.Close at teardown —
// between the context cancel and the browser kill, so the pion goroutines are gone
// before the process is killed.
func (s *Session) StopWebRTC() {
	s.webrtcMu.Lock()
	stop := s.webrtcStop
	s.webrtcStop = nil
	s.webrtcMu.Unlock()
	if stop != nil {
		stop()
	}
}

// SetDownloadStop records the Browser-domain download event subscription stop
// function (Phase 6) so teardown can halt it before the browser is killed. The
// browser layer calls it once in Launch; passing nil clears it. It is
// mutex-guarded against the Manager.Close teardown that reads it. Mirrors
// SetStreamStop.
func (s *Session) SetDownloadStop(stop func()) {
	s.downloadMu.Lock()
	s.downloadStop = stop
	s.downloadMu.Unlock()
}

// stopDownloads invokes and clears the recorded download subscription stop
// function. It is nil-safe (no download subscription wired) and idempotent.
// Manager.Close calls it before killing the browser so no download event is
// dispatched into a closing session.
func (s *Session) stopDownloads() {
	s.downloadMu.Lock()
	stop := s.downloadStop
	s.downloadStop = nil
	s.downloadMu.Unlock()
	if stop != nil {
		stop()
	}
}

// SetCopyHookStop records the COPY-01 copy-hook teardown function so Manager.Close
// can remove the binding + injected script + bindingCalled pump goroutine before
// the browser is killed. The Manager calls it once at Create when clipboard is
// effective (process isolation); passing nil clears it. Mutex-guarded against the
// teardown that reads it. Mirrors SetDownloadStop.
func (s *Session) SetCopyHookStop(stop func() error) {
	s.copyHookMu.Lock()
	s.copyHookStop = stop
	s.copyHookMu.Unlock()
}

// stopCopyHook invokes and clears the recorded copy-hook teardown function. It is
// nil-safe (no copy hook installed — always so under shared isolation) and
// idempotent. Manager.Close calls it before killing the browser so the copy-hook
// EachEvent(bindingCalled) goroutine is reaped and no binding call is dispatched
// into a closing session (INV-07 leak matrix).
func (s *Session) stopCopyHook() {
	s.copyHookMu.Lock()
	stop := s.copyHookStop
	s.copyHookStop = nil
	s.copyHookMu.Unlock()
	if stop != nil {
		_ = stop()
	}
}

// Context returns the per-session lifecycle context (Phase 7). Every per-session
// goroutine (WS read loop, write pump, screencast EachEvent, download EachEvent,
// guard router) must be bound to this context so a single cancel from Close
// stops them all. It is never nil.
func (s *Session) Context() context.Context { return s.ctx }

// VisitedOrigins returns the ordered, de-duplicated set of origins whose
// documents this session loaded (ISO-04), recorded by the SSRF guard's
// navigation hook (internal/browser). It is the precondition for the per-origin
// capture/restore of Phase 16. Nil for a session with no browser handle (a
// fake-launched test session).
func (s *Session) VisitedOrigins() []string {
	if s.launched == nil || s.launched.Origins == nil {
		return nil
	}
	return s.launched.Origins.List()
}

// RestoreToken returns the opaque persistence key for this session (v3.0), or ""
// when persistence is off. Set by Manager.Create; exposed so the server (Phase
// 18) can surface it to the client for a later restore.
func (s *Session) RestoreToken() string { return s.restoreToken }

// GraceDeadline returns the disconnect-grace expiry (Phase 7). A zero time
// means the session is not in a grace window (no client has disconnected, or a
// reconnect cleared it). The sweeper closes sessions whose grace has expired.
func (s *Session) GraceDeadline() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.graceDeadline
}

// SetGraceDeadline arms the disconnect-grace expiry to d (Phase 7). The WS
// disconnect path calls it with now+DisconnectGrace; the sweeper closes the
// session once now > d. A zero d clears the grace window (use ClearGraceDeadline
// for clarity).
func (s *Session) SetGraceDeadline(d time.Time) {
	s.mu.Lock()
	s.graceDeadline = d
	s.mu.Unlock()
}

// ClearGraceDeadline clears the disconnect-grace window (Phase 7). The WS
// reconnect path calls it to resume a session whose client reconnected within
// the grace window, so the sweeper no longer closes it.
func (s *Session) ClearGraceDeadline() {
	s.mu.Lock()
	s.graceDeadline = time.Time{}
	s.mu.Unlock()
}

// LastActivity reports the last client activity timestamp (SPEC §14.2 idle
// accounting). The sweeper uses it to detect idle expiry.
func (s *Session) LastActivity() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.LastActivityAt
}
