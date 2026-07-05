// Package session owns the in-memory registry of browser sessions. In Phase 1
// a Session is a transport-only stub: it carries identity, lifecycle timestamps,
// viewport geometry, a once-only Closed flag, and the outbound WebSocket mailbox
// that the single write-pump drains. Browser/profile fields are added in Phase 2.
package session

import (
	"encoding/json"
	"sync/atomic"
	"time"
)

// outBufferSize bounds the per-session outbound mailbox. Control-message volume
// is low this phase; the buffer only smooths brief writer stalls.
const outBufferSize = 16

// Session is the per-session unit of resource ownership (SPEC §14.2). Phase 1
// carries no browser handle — those fields (ProfileDir, RodBrowser, Page, ...)
// arrive in Phase 2.
type Session struct {
	ID             string
	CreatedAt      time.Time
	LastActivityAt time.Time
	ExpiresAt      time.Time

	Width       int
	Height      int
	DeviceScale float64

	// Closed guards idempotent teardown: exactly one caller flips it false->true
	// via CompareAndSwap and performs cleanup (SPEC §6.3, §14.2).
	Closed atomic.Bool

	// out is the single-writer mailbox. Every outbound WS message is enqueued
	// here and drained by exactly one write-pump goroutine — the Pitfall 3
	// single-writer discipline and the §14.5 backpressure seam. It is never
	// closed; the pump exits on context cancellation.
	out chan []byte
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
