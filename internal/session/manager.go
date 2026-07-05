package session

import (
	"crypto/rand"
	"log/slog"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/postfix/GlassGate/internal/config"
	applog "github.com/postfix/GlassGate/internal/log"
)

// Manager is the session registry: a map[string]*Session guarded by an RWMutex.
// It is the only component allowed to create or destroy sessions.
type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*Session
	cfg      config.Config
	log      *slog.Logger
}

// New builds an empty session manager.
func New(cfg config.Config, logger *slog.Logger) *Manager {
	return &Manager{
		sessions: make(map[string]*Session),
		cfg:      cfg,
		log:      logger,
	}
}

// Create mints a new session with an "s_"-prefixed ULID, sets its lifecycle
// timestamps from the configured timeouts and default viewport, registers it,
// and logs session_created. crypto/rand is the ULID entropy source, which is
// safe for concurrent use.
func (m *Manager) Create() *Session {
	now := time.Now()
	id := "s_" + ulid.MustNew(ulid.Timestamp(now), rand.Reader).String()

	s := newSession()
	s.ID = id
	s.CreatedAt = now
	s.LastActivityAt = now
	s.ExpiresAt = now.Add(time.Duration(m.cfg.Sessions.AbsoluteTimeout))
	s.Width = m.cfg.Browser.DefaultWidth
	s.Height = m.cfg.Browser.DefaultHeight
	s.DeviceScale = m.cfg.Browser.DefaultDeviceScale

	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()

	applog.Event(m.log, "session_created", slog.String("session_id", id))
	return s
}

// Get returns the session with the given id, if it exists.
func (m *Manager) Get(id string) (*Session, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[id]
	return s, ok
}

// Close tears down a session idempotently. Only the caller that flips Closed
// false->true removes it from the registry and logs session_closed, so racing
// disconnect / timeout / explicit-close paths converge on a single teardown.
func (m *Manager) Close(id string) {
	m.mu.RLock()
	s, ok := m.sessions[id]
	m.mu.RUnlock()
	if !ok {
		return
	}
	if !s.Closed.CompareAndSwap(false, true) {
		return
	}

	m.mu.Lock()
	delete(m.sessions, id)
	m.mu.Unlock()

	applog.Event(m.log, "session_closed", slog.String("session_id", id))
}

// List returns a snapshot of the live sessions.
func (m *Manager) List() []*Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s)
	}
	return out
}
