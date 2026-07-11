package server

// DOS-02 (SEC-v6.1-2, v7.0): the per-connection NON-BLOCKING rate limiter for the
// client-driven dom_resnapshot -> dom.Resync recovery path. Without it, a DOM
// client (only the UNTRUSTED client debounces — REL-05) can spam dom_resnapshot to
// force an unbounded stream of expensive full re-snapshots — the DOM analog of the
// SPEC §22 PLI-flood family.
//
// The limiter MUST be NON-BLOCKING (red-team F7): the readLoop that consumes
// dom_resnapshot ALSO serves select_transport/input/resize/webrtc-signaling, so a
// limiter that slept/blocked under a flood would stall ALL control+input = a
// self-inflicted DoS. Over-budget therefore DROPS the Resync (the caller debug-logs
// and keeps reading), never waits.
//
// It is a token bucket: `burst` tokens, refilling one per `refill`. A legit client's
// bounded/debounced drift recovery (REL-05: <= 4 requests / 30s) stays well under
// the default burst (8) so it is never limited; an adversarial flood is bounded to
// ~burst + elapsed/refill Resyncs. It is created per WS connection (a session has a
// single live connection at a time) as a local in readLoop, so it needs no global
// state and no cleanup, and — being touched ONLY by the single readLoop goroutine —
// it is deliberately lock-free.

import "time"

// defaultDomResnapshotRefill is the token-refill cadence when the operator leaves
// Streaming.DomResnapshotInterval unset (0). It mirrors internal/dom's
// defaultResnapshotInterval (5s) — "one event-driven recovery per self-heal
// interval" — kept as a server-local const to avoid importing an unexported dom var.
const defaultDomResnapshotRefill = 5 * time.Second

// resnapshotLimiter is a lock-free token bucket (single-goroutine use only).
type resnapshotLimiter struct {
	burst  float64
	refill time.Duration
	tokens float64
	last   time.Time
}

// newResnapshotLimiter builds a full bucket (burst tokens) with the given refill
// cadence. A non-positive refill disables refilling (the bucket only ever drains
// `burst` allows), which is still a valid — if strict — bound; production always
// passes a positive refill.
func newResnapshotLimiter(burst int, refill time.Duration) *resnapshotLimiter {
	if burst < 1 {
		burst = 1
	}
	// last is left as the zero value: the FIRST allowAt call computes a huge
	// elapsed and refills, but the bucket already starts at `burst` so the cap
	// pins it right back to burst (a harmless no-op) and sets last to that call's
	// clock. This keeps allowAt a pure function of its injected `now` (unit-testable
	// with any time base) while behaving identically in production (allow() passes
	// time.Now()).
	return &resnapshotLimiter{
		burst:  float64(burst),
		refill: refill,
		tokens: float64(burst),
	}
}

// allow reports whether a dom_resnapshot may drive a dom.Resync now, consuming one
// token. NON-BLOCKING: it never sleeps — an empty bucket returns false immediately.
func (l *resnapshotLimiter) allow() bool { return l.allowAt(time.Now()) }

// allowAt is the pure, time-injected core (unit-testable without a real clock): it
// refills tokens for the elapsed time (capped at burst), then consumes one if
// available. Returns false immediately when the bucket is empty.
func (l *resnapshotLimiter) allowAt(now time.Time) bool {
	if l.refill > 0 {
		if elapsed := now.Sub(l.last); elapsed > 0 {
			l.tokens += float64(elapsed) / float64(l.refill)
			if l.tokens > l.burst {
				l.tokens = l.burst
			}
			l.last = now
		}
	}
	if l.tokens >= 1 {
		l.tokens--
		return true
	}
	return false
}
