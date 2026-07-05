package session

import (
	"crypto/rand"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/config"
	applog "github.com/postfix/GlassGate/internal/log"
)

// LaunchFunc is the browser-launch seam (research/ARCHITECTURE §2.6: session
// drives browser). Its signature matches browser.Launch, which Manager.New wires
// by default; tests inject a fake via SetLauncher to exercise the registry
// lifecycle without a real Chromium.
type LaunchFunc func(cfg config.Config, profileDir, downloadDir string, log *slog.Logger) (*browser.Launched, error)

// Manager is the session registry: a map[string]*Session guarded by an RWMutex.
// It is the only component allowed to create or destroy sessions, and the only
// caller of the browser launcher.
type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*Session
	cfg      config.Config
	log      *slog.Logger
	launch   LaunchFunc
}

// New builds an empty session manager whose sessions launch a real Chromium via
// browser.Launch.
func New(cfg config.Config, logger *slog.Logger) *Manager {
	return &Manager{
		sessions: make(map[string]*Session),
		cfg:      cfg,
		log:      logger,
		launch:   browser.Launch,
	}
}

// SetLauncher overrides the browser-launch function (the ARCHITECTURE §2.6 seam).
// It is intended for tests that exercise the registry lifecycle without spawning
// a real Chromium; production leaves the browser.Launch default from New.
func (m *Manager) SetLauncher(fn LaunchFunc) { m.launch = fn }

// Create mints a new session with an "s_"-prefixed ULID, launches an isolated
// Chromium under {RootDir}/{id} (own profile + download dirs), registers the
// session, arms the absolute-timeout auto-close, and logs session_created +
// browser_started. If the launch fails it removes any partial dirs, logs
// browser_launch_failed, and returns the error WITHOUT registering a half-session
// (SPEC §14.2 / PITFALLS Pitfall 1). crypto/rand is the ULID entropy source and
// is safe for concurrent use.
func (m *Manager) Create() (*Session, error) {
	now := time.Now()
	id := "s_" + ulid.MustNew(ulid.Timestamp(now), rand.Reader).String()

	sessionDir := filepath.Join(m.cfg.Sessions.RootDir, id)
	profileDir := filepath.Join(sessionDir, "profile")
	downloadDir := filepath.Join(sessionDir, "downloads")

	launched, err := m.launch(m.cfg, profileDir, downloadDir, m.log)
	if err != nil {
		// Never register a half-session; drop any partial dirs the launcher left.
		_ = os.RemoveAll(sessionDir)
		applog.Event(m.log, "browser_launch_failed",
			slog.String("session_id", id),
			slog.String("err", err.Error()),
		)
		return nil, fmt.Errorf("launch browser for session %s: %w", id, err)
	}

	s := newSession()
	s.ID = id
	s.CreatedAt = now
	s.LastActivityAt = now
	s.ExpiresAt = now.Add(time.Duration(m.cfg.Sessions.AbsoluteTimeout))
	s.Width = m.cfg.Browser.DefaultWidth
	s.Height = m.cfg.Browser.DefaultHeight
	s.DeviceScale = m.cfg.Browser.DefaultDeviceScale
	s.ProfileDir = launched.ProfileDir
	s.DownloadDir = launched.DownloadDir
	s.Browser = launched.Browser
	s.Page = launched.Page
	s.launched = launched
	s.AllowPrivateTargets = m.cfg.Security.AllowPrivateTargets

	// Wire the Browser-domain download interceptor (Phase 6): the Manager's
	// Send field is the session's WS enqueue (single write pump, SPEC §14.5),
	// and the download event subscription stop is recorded for teardown. Nil-
	// safe: a launch that produced no DownloadMgr/downloadStop just skips.
	if launched.DownloadMgr != nil {
		launched.DownloadMgr.Send = s.Send
	}
	s.SetDownloadStop(launched.DownloadStop())

	// Register and arm the absolute-timeout timer atomically under the lock: the
	// session becomes visible in the registry at the same instant s.timer is set,
	// so Close (which reads the timer under the same lock) never races the arm.
	// The timer is basic here; the full idle/grace suite is Phase 7.
	m.mu.Lock()
	m.sessions[id] = s
	if d := time.Duration(m.cfg.Sessions.AbsoluteTimeout); d > 0 {
		s.timer = time.AfterFunc(d, func() { m.Close(id) })
	}
	m.mu.Unlock()

	applog.Event(m.log, "session_created", slog.String("session_id", id))
	applog.Event(m.log, "browser_started",
		slog.String("session_id", id),
		slog.String("profile_dir", profileDir),
		slog.Int("pid", launched.PID),
	)
	return s, nil
}

// Get returns the session with the given id, if it exists.
func (m *Manager) Get(id string) (*Session, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[id]
	return s, ok
}

// Close tears a session down idempotently (SESS-05). Only the caller that flips
// Closed false->true proceeds; racing disconnect / timeout / explicit-close paths
// converge on a single teardown. Order (SPEC §6.3 / PITFALLS Pitfall 1): cancel
// the timer, stop+kill the browser process tree (waits for exit), delete the
// ephemeral dirs AFTER the process is dead, deregister, and log browser_killed +
// profile_deleted + session_closed. Every step is nil-safe.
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
	// Cancel the absolute-timeout timer under the lock (paired with the arm in
	// Create). Stop() on an already-fired timer is a harmless no-op.
	m.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
	}
	m.mu.Unlock()

	// Stop the CDP screencast (PageStopScreencast + unsubscribe) BEFORE killing
	// the browser, so no frame arrives after the page is torn down (Pitfall 2).
	// Nil-safe/idempotent: a session whose WS never connected has no stream.
	s.stopStream()

	// Stop the Browser-domain download event subscription BEFORE killing the
	// browser (Phase 6), so no download event is dispatched into a closing
	// session. Nil-safe/idempotent: a session with no downloads wired is a no-op.
	s.stopDownloads()

	// Stop + kill the browser (waits for the process to exit). launched is nil
	// only for a session that failed mid-construction, which Create never
	// registers; guarded anyway.
	if err := s.launched.Stop(); err != nil {
		m.log.Warn("browser stop error", slog.String("session_id", id), slog.String("err", err.Error()))
	}
	applog.Event(m.log, "browser_killed", slog.String("session_id", id))

	// Delete the ephemeral dirs only after the process is confirmed dead, so we
	// never RemoveAll a profile Chromium still holds open (Pitfall 1).
	sessionDir := filepath.Join(m.cfg.Sessions.RootDir, id)
	if err := os.RemoveAll(sessionDir); err != nil {
		m.log.Warn("profile delete error", slog.String("session_id", id), slog.String("err", err.Error()))
	}
	applog.Event(m.log, "profile_deleted",
		slog.String("session_id", id),
		slog.String("profile_dir", s.ProfileDir),
	)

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
