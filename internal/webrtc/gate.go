package webrtc

import (
	"errors"
	"sync/atomic"
)

// ErrAtCapacity is returned by Manager.TryStart when the configured concurrent
// WebRTC session cap is already reached. The caller sheds the session to the
// WS-binary transport instead (RTC-03) — WebRTC coexists with WS as the
// always-available fallback, so over-cap is graceful, never an error to surface.
var ErrAtCapacity = errors.New("webrtc: at concurrent-session capacity")

// Gate is the concurrent-WebRTC-session admission counter enforcing the
// Phase-11 gate's per-host cap (default 4). TryAcquire admits a session iff the
// live count is below max; Release frees one slot. It is the runtime
// enforcement of the measured CPU budget: at most max sessions transcode at
// once, so per-session CPU stays under the ceiling.
type Gate struct {
	max  int64
	live atomic.Int64
}

// NewGate returns an admission gate allowing at most max concurrent sessions.
// A max < 1 is clamped to 1 (WebRTC is enabled, so at least one session must be
// admissible).
func NewGate(max int) *Gate {
	if max < 1 {
		max = 1
	}
	return &Gate{max: int64(max)}
}

// TryAcquire admits a session, returning true and incrementing the live count
// iff it is below the cap. It is a lock-free CAS loop, safe for concurrent
// callers. A false return means the caller must shed to a WS transport.
func (g *Gate) TryAcquire() bool {
	for {
		cur := g.live.Load()
		if cur >= g.max {
			return false
		}
		if g.live.CompareAndSwap(cur, cur+1) {
			return true
		}
	}
}

// Release frees one admitted slot. It never drives the live count below zero
// (a double Release is a no-op at the floor), so it is safe as the idempotent
// release hook a Conn calls on Close.
func (g *Gate) Release() {
	for {
		cur := g.live.Load()
		if cur <= 0 {
			return
		}
		if g.live.CompareAndSwap(cur, cur-1) {
			return
		}
	}
}

// Live reports the current number of admitted sessions.
func (g *Gate) Live() int { return int(g.live.Load()) }

// Max reports the configured concurrent-session cap.
func (g *Gate) Max() int { return int(g.max) }

// Manager owns the process-wide concurrent-session Gate and mints per-session
// Conns bound to the gate's Release. The server holds one Manager (Phase 13);
// each negotiating session calls TryStart, which admits-and-builds or reports
// ErrAtCapacity so the caller falls back to WS-binary.
type Manager struct {
	gate *Gate
}

// NewManager returns a Manager enforcing maxSessions concurrent WebRTC sessions.
func NewManager(maxSessions int) *Manager {
	return &Manager{gate: NewGate(maxSessions)}
}

// TryStart admits a session against the cap and builds a Conn bound to the
// gate's Release. It returns ErrAtCapacity when the cap is reached (shed to WS),
// or the construction error (e.g. vp8.ErrNoCGO in a cgo-free build) — releasing
// the slot in that case so a failed build never leaks capacity.
func (m *Manager) TryStart(opts Options) (*Conn, error) {
	if !m.gate.TryAcquire() {
		return nil, ErrAtCapacity
	}
	c, err := New(opts, m.gate.Release)
	if err != nil {
		m.gate.Release()
		return nil, err
	}
	return c, nil
}

// Gate exposes the admission gate (for metrics/observability).
func (m *Manager) Gate() *Gate { return m.gate }
