// Package session owns the in-memory registry of browser sessions. A Session is
// the per-session unit of resource ownership (SPEC §14.2): identity, lifecycle
// timestamps, viewport geometry, a once-only Closed flag, the outbound WebSocket
// mailbox that the single write-pump drains, and — from Phase 2 — the ephemeral
// profile/download dirs and the live Rod browser it owns.
package session

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/browser"
)

// outBufferSize bounds the per-session outbound mailbox. Control-message volume
// is low this phase; the buffer only smooths brief writer stalls.
const outBufferSize = 16

// Session is the per-session unit of resource ownership (SPEC §14.2). It owns an
// isolated Chromium (its own ephemeral profile) and the dirs deleted on Close.
type Session struct {
	ID             string
	CreatedAt      time.Time
	LastActivityAt time.Time
	ExpiresAt      time.Time

	// mu guards LastActivityAt, which navigation-command goroutines update
	// concurrently via Touch (SPEC §14.2 last-activity tracking).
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
	// blocks on a slow socket — a new frame overwrites any undelivered one via
	// SendFrame, so only the newest frame is ever kept. The same write pump that
	// drains out also selects on this channel, preserving the single-writer
	// discipline while frames never starve or drop control messages. It is never
	// closed; the pump exits on context cancellation.
	frames chan []byte

	// streamStop stops this session's CDP screencast (PageStopScreencast +
	// unsubscribe). The server stores it via SetStreamStop when the screencast
	// starts on WS connect; Manager.Close invokes it (before killing the browser)
	// so no frame arrives after the page is torn down. streamMu guards the field
	// against the SetStreamStop / teardown race. Nil until a screencast starts.
	streamStop func()
	streamMu   sync.Mutex

	// downloadStop stops this session's Browser-domain download event
	// subscription (Phase 6). The browser layer stores it via SetDownloadStop at
	// Launch; Manager.Close invokes it before killing the browser so no download
	// event is dispatched into a closing session. downloadMu guards the field
	// against the SetDownloadStop / teardown race. Nil until Launch wires it.
	downloadStop func()
	downloadMu   sync.Mutex

	// launched is the browser teardown handle (kills the process tree). timer is
	// the absolute-timeout auto-close (Phase 2's only timer; the full idle/grace
	// suite is Phase 7). Both are written once by Manager.Create before the session
	// is published to the registry and read only under the Manager's lock.
	launched *browser.Launched
	timer    *time.Timer
}

// newSession allocates a Session with its outbound mailbox and 1-slot screencast
// frame mailbox. Only the Manager constructs sessions.
func newSession() *Session {
	return &Session{
		out:    make(chan []byte, outBufferSize),
		frames: make(chan []byte, 1),
	}
}

// Outbound returns the receive-only outbound mailbox. Exactly one goroutine —
// the write pump in internal/server — may range over it.
func (s *Session) Outbound() <-chan []byte {
	return s.out
}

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

// SendFrame enqueues a pre-marshaled screencast frame for the write pump. It is
// the latest-wins counterpart of Send on the capacity-1 frames channel: it never
// blocks the screencast producer and never keeps a stale frame. If the slot is
// full it drains the undelivered frame and enqueues the newest, so the channel
// length stays ≤1 ("prefer responsiveness over perfect delivery", SPEC §14.5).
// It is a no-op after Close. Enqueuing never touches the socket.
func (s *Session) SendFrame(b []byte) {
	if s.Closed.Load() {
		return
	}
	select {
	case s.frames <- b:
	default:
		// Slot full: drop the stale undelivered frame, then enqueue the newest.
		select {
		case <-s.frames:
		default:
		}
		select {
		case s.frames <- b:
		default:
		}
	}
}

// Frames returns the receive-only screencast frame mailbox. Exactly one
// goroutine — the write pump in internal/server — may receive from it.
func (s *Session) Frames() <-chan []byte { return s.frames }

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
