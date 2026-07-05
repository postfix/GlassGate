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

	// launched is the browser teardown handle (kills the process tree). timer is
	// the absolute-timeout auto-close (Phase 2's only timer; the full idle/grace
	// suite is Phase 7). Both are written once by Manager.Create before the session
	// is published to the registry and read only under the Manager's lock.
	launched *browser.Launched
	timer    *time.Timer
}

// newSession allocates a Session with its outbound mailbox. Only the Manager
// constructs sessions.
func newSession() *Session {
	return &Session{out: make(chan []byte, outBufferSize)}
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
