package session

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/browserstate"
	"github.com/postfix/GlassGate/internal/config"
	applog "github.com/postfix/GlassGate/internal/log"
	"github.com/postfix/GlassGate/internal/metrics"
	"github.com/postfix/GlassGate/internal/persistence"
)

// newRestoreToken mints an opaque restore-token: 256 bits from crypto/rand,
// base64url-encoded (STORE-02 / PSEC-04 — resists guessing, no timestamp
// component). It is a bearer credential; whoever presents it restores that state.
func newRestoreToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand never fails on Linux; ignore per stdlib guidance
	return "rt_" + base64.RawURLEncoding.EncodeToString(b)
}

// LaunchFunc is the browser-launch seam (research/ARCHITECTURE §2.6: session
// drives browser). Its signature matches browser.Launch, which Manager.New wires
// by default; tests inject a fake via SetLauncher to exercise the registry
// lifecycle without a real Chromium.
type LaunchFunc func(cfg config.Config, profileDir, downloadDir string, log *slog.Logger) (*browser.Launched, error)

// defaultSweepInterval is the cadence at which the Manager's sweeper goroutine
// reaps idle/absolute/grace-expired sessions (Phase 7). It is overridable per
// Manager via the sweepInterval field so tests can run with short timeouts.
const defaultSweepInterval = 5 * time.Second

// Manager is the session registry: a map[string]*Session guarded by an RWMutex.
// It is the only component allowed to create or destroy sessions, and the only
// caller of the browser launcher. A single sweeper goroutine (started in New,
// stopped on Shutdown) reaps sessions whose idle, absolute, or disconnect-grace
// timeout has expired.
type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*Session
	cfg      config.Config
	log      *slog.Logger
	launch   LaunchFunc
	// sweepIntervalNanos is the cadence of the sweeper goroutine (Phase 7) in
	// nanoseconds, stored atomically so SetSweepInterval can change it
	// concurrently with the sweeper's read. Tests shorten it to exercise
	// timeout expiry with short timeouts.
	sweepIntervalNanos atomic.Int64

	// sweepCtx/sweepCancel bound the sweeper goroutine's lifetime. Shutdown
	// cancels it; the goroutine exits on the next tick. sweepReset is pulsed
	// by SetSweepInterval to wake the sweeper immediately so a new interval
	// takes effect without waiting for the old timer. sweepDone is closed
	// when the goroutine exits so Shutdown can join it.
	sweepCtx    context.Context
	sweepCancel context.CancelFunc
	sweepReset  chan struct{}
	sweepDone   chan struct{}

	// shared is the shared-browser handle in browser.isolation="shared" mode
	// (one Chromium process, one incognito context per session). Nil in
	// "process" mode and whenever a test injects a fake launcher via
	// SetLauncher. Torn down by Shutdown.
	shared *browser.Shared

	// store persists per-session BrowserState under a restore token (v3.0). Nil
	// = persistence OFF (the default posture): no token, no snapshot goroutine,
	// no teardown capture. Set via SetStore (Phase 18 wires the durable SQLite
	// store when a key is configured; Phase 17 uses an in-memory store for E2E).
	store persistence.Store
	// snapshotInterval is the periodic-snapshot cadence (STATE-02), used only
	// when store is set. Read once per snapshot loop start.
	snapshotInterval time.Duration
}

// New builds an empty session manager whose sessions launch a real Chromium via
// browser.Launch. It starts the sweeper goroutine (Phase 7) and runs a startup
// orphan sweep of the sessions root, removing any stale session dirs left by a
// crashed previous run.
func New(cfg config.Config, logger *slog.Logger) *Manager {
	m := &Manager{
		sessions: make(map[string]*Session),
		cfg:      cfg,
		log:      logger,
		launch:   browser.Launch,
	}
	// Select the per-session isolation mechanism (ISO-01). "process" keeps the
	// v1/v2 dedicated-process launcher (the literal default above). "shared"
	// (the config default) mints incognito contexts off one long-lived process;
	// profileDir from the seam is ignored (an incognito context has no on-disk
	// profile). SetLauncher overrides m.launch and leaves m.shared nil, so the
	// entire existing test surface (fake launcher) is preserved.
	if cfg.Browser.Isolation == "shared" {
		m.shared = browser.NewShared(cfg, cfg.Sessions.RootDir, logger)
		m.launch = func(_ config.Config, _, downloadDir string, _ *slog.Logger) (*browser.Launched, error) {
			return m.shared.NewSession(downloadDir)
		}
	}
	m.snapshotInterval = time.Duration(cfg.Sessions.SnapshotInterval)
	m.sweepIntervalNanos.Store(int64(defaultSweepInterval))
	m.sweepCtx, m.sweepCancel = context.WithCancel(context.Background())
	m.sweepReset = make(chan struct{}, 1)
	m.sweepDone = make(chan struct{})
	go m.sweep()
	m.StartupSweep()
	return m
}

// SetLauncher overrides the browser-launch function (the ARCHITECTURE §2.6 seam).
// It is intended for tests that exercise the registry lifecycle without spawning
// a real Chromium; production leaves the browser.Launch default from New.
func (m *Manager) SetLauncher(fn LaunchFunc) { m.launch = fn }

// SetStore installs the persistence Store (v3.0). Nil (the default) = persistence
// OFF: no restore token, no snapshot goroutine, no teardown capture — the v1/v2
// ephemeral posture. Phase 18 wires the durable SQLite store when a key is
// configured; tests / the Phase-17 E2E inject an in-memory store. Call before
// creating sessions.
func (m *Manager) SetStore(store persistence.Store) { m.store = store }

// PersistedState returns the currently-stored BrowserState for token,
// read-only (debug visibility only — the session-debug panel,
// internal/server/routes.go, gated behind config.DebugConfig.Enabled). It
// returns nil when persistence is off, the token is empty/unknown, or the
// Store.Load call errors (a decrypt failure is treated exactly like an
// absent token here, same discipline as CreateWithToken). This performs a
// plain Store.Load; it never mutates session or store state.
//
// BrowserState is credential-bearing (internal/browserstate's own doc
// comment: cookies + localStorage, MUST NOT be exposed to the client or
// logged). Every caller of this method MUST gate exposure behind the
// explicit debug flag — this accessor itself performs no such gating, so it
// must never be wired to a route that isn't already behind that check.
func (m *Manager) PersistedState(token string) *browserstate.BrowserState {
	if m.store == nil || token == "" {
		return nil
	}
	state, err := m.store.Load(token)
	if err != nil {
		return nil
	}
	return state
}

// SetSnapshotInterval overrides the periodic-snapshot cadence (v3.0). Tests
// shorten it to observe a snapshot within the test window. Call before creating
// the sessions whose snapshots you want to observe.
func (m *Manager) SetSnapshotInterval(d time.Duration) { m.snapshotInterval = d }

// SetSweepInterval overrides the sweeper cadence (Phase 7). The sweeper re-reads
// it each iteration and is woken immediately, so a change takes effect on the
// next tick — tests call it to shorten the cadence and exercise timeout expiry
// with short timeouts. Call it before creating sessions whose expiry you want
// to observe within the test window.
func (m *Manager) SetSweepInterval(d time.Duration) {
	m.sweepIntervalNanos.Store(int64(d))
	// Wake the sweeper so the new interval takes effect immediately instead
	// of after the old timer elapses. Non-blocking: the channel has a 1-slot
	// buffer, so a pulse is coalesced if the sweeper has not yet drained it.
	select {
	case m.sweepReset <- struct{}{}:
	default:
	}
}

// Shutdown stops the sweeper goroutine (Phase 7). It is idempotent. Call it on
// server shutdown so the goroutine does not leak. It does NOT close live
// sessions — the caller is responsible for that (or for letting their timeouts
// fire, which cannot happen after the sweeper stops).
func (m *Manager) Shutdown() {
	m.sweepCancel()
	<-m.sweepDone
	// Tear down the shared Chromium process (shared-isolation mode) after the
	// sweeper stops. Nil in process mode / fake-launcher tests. Live sessions
	// are the caller's responsibility (as documented above); this only reclaims
	// the shared process itself.
	if m.shared != nil {
		if err := m.shared.Close(); err != nil {
			m.log.Warn("shared browser close error", slog.String("err", err.Error()))
		}
	}
}

// StartupSweep removes stale session dirs from the sessions root that do not
// match any live session id (Phase 7). Chromium processes from a crashed server
// are reaped by Leakless; this sweep handles the lingering dirs. It ONLY sweeps
// the configured sessions root, never anything else. Logs orphan_sweep with the
// count of removed dirs.
func (m *Manager) StartupSweep() {
	root := m.cfg.Sessions.RootDir
	entries, err := os.ReadDir(root)
	if err != nil {
		// Missing root is not an error: no sessions to sweep, and Launch will
		// MkdirAll the per-session dirs when a session is created.
		return
	}
	live := make(map[string]struct{})
	m.mu.RLock()
	for id := range m.sessions {
		live[id] = struct{}{}
	}
	m.mu.RUnlock()

	var removed int
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() {
			continue
		}
		if _, ok := live[name]; ok {
			continue
		}
		// Only remove dirs that look like session dirs (s_ prefix) so we never
		// sweep unrelated entries a user may have placed in the root.
		if !isSessionID(name) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, name)); err != nil {
			m.log.Warn("orphan sweep remove failed",
				slog.String("dir", name),
				slog.String("err", err.Error()))
			continue
		}
		removed++
	}
	if removed > 0 {
		applog.Event(m.log, "orphan_sweep", slog.Int("removed", removed))
	}
}

// isSessionID reports whether name looks like a session dir id (s_<26 ULID>).
// It is the guard that keeps StartupSweep from removing unrelated entries.
func isSessionID(name string) bool {
	const prefix = "s_"
	if len(name) != len(prefix)+26 || name[:len(prefix)] != prefix {
		return false
	}
	_, err := ulid.Parse(name[len(prefix):])
	return err == nil
}

// Create mints a new session with a fresh ephemeral browser (v1/v2 behavior). It
// is CreateWithToken with no restore token: a fresh session, plus — when a
// persistence Store is configured — a freshly-minted restore token.
func (m *Manager) Create() (*Session, error) { return m.CreateWithToken("") }

// CreateWithToken mints a session (as Create) and, when a persistence Store is
// configured (v3.0), assigns a restore token and RESTORES any prior state for a
// presented token into the fresh session BEFORE it is registered/returned — so
// restore is atomic w.r.t. the session's usability (STATE-03 gating without
// touching the kiosk goroutine). An empty or unknown token yields a clean new
// session with a freshly-minted token (STORE-02). A launch failure removes any
// partial dirs and returns the error WITHOUT registering a half-session.
func (m *Manager) CreateWithToken(token string) (*Session, error) {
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
	// Per-session performance recorder (Phase 8): live when the metrics toggle
	// is on, else a cost-free no-op. Set before the session is published so the
	// screencast callback and write pump always see a stable, non-nil recorder.
	//
	// It is ALSO forced live when the adaptive video-mode detector is active
	// (Phase 24, ADAPT-01): that path is the tile transport with WebRTC enabled,
	// and the detector's "near-cap production" signal is metrics.RecentProducedFPS,
	// which a no-op recorder reports as 0 — the detector would never fire. This is
	// the minimal condition (no hand-off is possible when WebRTC is off, so no FPS
	// signal is needed there); it does NOT register the /debug/metrics endpoint
	// (that stays gated on Metrics.Enabled), only the live recorder.
	adaptive := m.cfg.Streaming.Transport == "tile" && m.cfg.WebRTC.Enabled
	s.metrics = metrics.New(m.cfg.Metrics.Enabled || adaptive)

	// Wire the Browser-domain download interceptor (Phase 6): the Manager's
	// Send field is the session's WS enqueue (single write pump, SPEC §14.5),
	// and the download event subscription stop is recorded for teardown. Nil-
	// safe: a launch that produced no DownloadMgr/downloadStop just skips.
	if launched.DownloadMgr != nil {
		launched.DownloadMgr.Send = s.Send
	}
	s.SetDownloadStop(launched.DownloadStop())

	// Copy hook (COPY-01): install the per-page copy/cut + writeText observation
	// hook ONLY when clipboard is EFFECTIVE (clipboard.enabled && isolation=="process"
	// — D-27-clip04-fork Option 1). Under the default shared isolation clipboard is
	// inert (the process-global buffer would leak, INV-07), so no hook is installed
	// and nothing can push. Installed here, before the restore navs and before the
	// session is published, so the injected new-document script covers the kiosk
	// (and any restore) navigation. Non-fatal: a hook-install failure degrades
	// clipboard-copy but never fails session creation (mirrors screencast-start).
	// Nil-safe on a fake-launched (no-page) session — InstallCopyHook no-ops.
	if m.cfg.ClipboardEffective() {
		if err := s.InstallCopyHook(m.log); err != nil {
			m.log.Warn("copy hook install failed",
				slog.String("session_id", id), slog.String("err", err.Error()))
		}
	}

	// Persistence (v3.0): when a Store is configured, assign the restore token
	// (mint for a new session, or adopt the presented token) and restore any
	// prior state BEFORE the session is registered — so no client can interact
	// mid-restore (D17-2). Restore honors the SSRF guard and is best-effort; a
	// failure yields a clean session. Store nil = persistence OFF: skip all of
	// this (v1/v2 ephemeral posture preserved).
	if m.store != nil {
		// Session-fixation defense (H1): ADOPT a client-presented token ONLY when
		// it maps to real prior state; otherwise mint a fresh, unguessable token.
		// An unknown/absent/undecryptable token never becomes the session's key —
		// so an attacker who fixes the ggrt cookie to a chosen value cannot have
		// the victim's captured state persisted under an attacker-known token.
		var restored bool
		if token != "" {
			if state, lerr := m.store.Load(token); lerr != nil {
				m.log.Warn("restore load failed", slog.String("session_id", id), slog.String("err", lerr.Error()))
			} else if state != nil {
				if rerr := browser.Restore(s.Browser, s.Page, s.AllowPrivateTargets, state, m.log); rerr != nil {
					m.log.Warn("restore failed", slog.String("session_id", id), slog.String("err", rerr.Error()))
				}
				restored = true
			}
		}
		if !restored {
			token = newRestoreToken()
		}
		s.restoreToken = token
	}

	// Register atomically under the lock: the session becomes visible in the
	// registry at the same instant its fields are fully set, so the sweeper
	// and Close never observe a half-built session. No per-session timer is
	// armed here — the sweeper goroutine reaps idle/absolute/grace expiry.
	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()

	// Periodic-snapshot goroutine (STATE-02), only when persistence is on. Bound
	// to s.Context() (canceled by Close like every per-session goroutine), so it
	// is reaped at teardown across all six triggers.
	if m.store != nil {
		go m.snapshotLoop(s)
	}

	applog.Event(m.log, "session_created", slog.String("session_id", id))
	applog.Event(m.log, "browser_started",
		slog.String("session_id", id),
		slog.String("profile_dir", launched.ProfileDir),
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
// the per-session context (stopping every per-session goroutine), stop+kill the
// browser process tree (waits for exit), delete the ephemeral dirs AFTER the
// process is dead, deregister, and log browser_killed + profile_deleted +
// session_closed. Every step is nil-safe.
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
	// Cancel the per-session lifecycle context (Phase 7). This stops every
	// per-session goroutine bound to it: the WS read loop, write pump,
	// screencast EachEvent, download EachEvent, and the guard router. nil-safe:
	// a session whose context was never set (only a partially-built session,
	// which is never registered) is skipped.
	if s.cancel != nil {
		s.cancel()
	}

	// Stop the WebRTC engine (PeerConnection + VP8 encoder + RTCP reader) and
	// release its concurrent-session slot BEFORE killing the browser (Phase 12).
	// Placed right after the context cancel and before the browser kill so the
	// pion goroutines are gone at teardown across EVERY trigger — including the
	// crash path (Manager.Close -> stopWebRTC). Nil-safe/idempotent: a session
	// that never negotiated WebRTC is a no-op.
	s.StopWebRTC()

	// Stop the CDP screencast (PageStopScreencast + unsubscribe) BEFORE killing
	// the browser, so no frame arrives after the page is torn down (Pitfall 2).
	// Nil-safe/idempotent: a session whose WS never connected has no stream.
	s.stopStream()

	// Stop the Browser-domain download event subscription BEFORE killing the
	// browser (Phase 6), so no download event is dispatched into a closing
	// session. Nil-safe/idempotent: a session with no downloads wired is a no-op.
	s.stopDownloads()

	// Remove the COPY-01 copy hook (binding + injected script + bindingCalled pump
	// goroutine) BEFORE killing the browser, so the copy-hook goroutine is reaped at
	// teardown across all six triggers (INV-07 names it) and no binding call is
	// dispatched into a closing session. Nil-safe/idempotent: never installed under
	// shared isolation, so a no-op there.
	s.stopCopyHook()

	// Graceful teardown capture (v3.0, STATE-02): persist the final complete
	// state BEFORE the browser is killed, gated on a liveness probe (a crash
	// skips it). Runs on the page's browser-rooted context, not the canceled
	// s.ctx. No-op when persistence is off. Placed after the per-session
	// goroutines stop and before launched.Stop() disposes/kills the browser.
	m.captureOnClose(s)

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

	// Session-end performance summary (Phase 8, D-01). Emitted only when metrics
	// are enabled — the durable per-session record alongside the scrape endpoint.
	// The per-session goroutines are already stopped (context canceled,
	// screencast unsubscribed above), so the recorder is quiescent and the
	// snapshot is stable.
	if m.cfg.Metrics.Enabled {
		snap := s.Metrics().Snapshot()
		applog.Event(m.log, "session_metrics",
			slog.String("session_id", id),
			slog.Uint64("frames_produced", snap.Counts.FramesProduced),
			slog.Uint64("frames_delivered", snap.Counts.FramesDelivered),
			slog.Uint64("frames_dropped", snap.Counts.FramesDropped),
			slog.Uint64("bytes_sent_total", snap.Counts.BytesSentTotal),
			slog.Float64("window_seconds", snap.WindowSeconds),
			slog.Float64("produced_fps", snap.LocalhostValid.ProducedFPS),
			slog.Float64("delivered_fps", snap.LocalhostValid.DeliveredFPS),
			slog.Float64("raw_size_p50", snap.LocalhostValid.RawSizeBytes.P50),
			slog.Float64("wire_size_p50", snap.LocalhostValid.WireSizeBytes.P50),
			slog.Float64("marshal_ms_p50", snap.LocalhostValid.MarshalMS.P50),
			slog.Float64("marshal_ms_p95", snap.LocalhostValid.MarshalMS.P95),
			slog.Float64("send_ms_p50", snap.LocalhostValid.SendMS.P50),
			slog.Float64("send_ms_p95", snap.LocalhostValid.SendMS.P95),
			slog.Float64("bandwidth_bytes_per_sec", snap.NetworkDependent.BandwidthBytesPerSec),
		)
	}
}

// captureOnClose persists a graceful teardown's final state (STATE-02): when a
// Store is configured and the page is still LIVE (a liveness probe — the
// graceful/crash discriminator, since Close carries no reason enum), it captures
// the complete all-origin state (navigate-per-origin) and Saves it. A crash
// (probe fails) does NOT attempt live capture. Called after the per-session
// goroutines stop but BEFORE the browser is killed, on the page's browser-rooted
// context (never the canceled s.ctx). No-op when persistence is off.
func (m *Manager) captureOnClose(s *Session) {
	if m.store == nil || s.restoreToken == "" || s.Browser == nil || s.Page == nil {
		return
	}
	// Liveness probe: a short-timeout CDP call. Page dead (crash) -> skip capture.
	if _, err := s.Page.Timeout(2 * time.Second).Info(); err != nil {
		m.log.Warn("skip capture on close: page not live",
			slog.String("session_id", s.ID), slog.String("err", err.Error()))
		return
	}
	state, err := browser.Capture(s.Browser, s.Page, s.AllowPrivateTargets, s.VisitedOrigins(), m.log)
	if err != nil {
		m.log.Warn("capture on close failed",
			slog.String("session_id", s.ID), slog.String("err", err.Error()))
		return
	}
	// Save the COMPLETE captured state unconditionally on success — even an empty
	// state. A genuine logout / storage clear MUST overwrite prior credentials in
	// the store, not leave them to be resurrected on the next restore (F2). The
	// teardown capture is authoritative + complete (navigate-per-origin).
	if err := m.store.Save(s.restoreToken, state); err != nil {
		m.log.Warn("save on close failed",
			slog.String("session_id", s.ID), slog.String("err", err.Error()))
	}
}

// snapshotLoop periodically snapshots a live session's state (STATE-02) to the
// Store, bounding crash loss (last-snapshot-wins). Bound to s.Context(): it exits
// when Close cancels the session context, so it is reaped at teardown across all
// six triggers. Started by Create only when a Store is configured. The live
// snapshot is cookies (all-origin) + current-origin localStorage (DOMStorage, no
// navigation); the complete per-origin capture happens at graceful teardown.
func (m *Manager) snapshotLoop(s *Session) {
	interval := m.snapshotInterval
	if interval <= 0 {
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-s.Context().Done():
			return
		case <-t.C:
			snap, err := browser.SnapshotLive(s.Browser, s.Page, s.VisitedOrigins(), m.log)
			if err != nil {
				m.log.Warn("snapshot failed",
					slog.String("session_id", s.ID), slog.String("err", err.Error()))
				continue
			}
			// If Close began while we were snapshotting (SnapshotLive is slow),
			// skip this Save: captureOnClose is the authoritative final write, and
			// a late PARTIAL snapshot must not clobber the COMPLETE teardown
			// capture (F3). This narrows the window to a Load+Save; the durable
			// Phase-18 store widens the raw window, so guard it here.
			select {
			case <-s.Context().Done():
				return
			default:
			}
			// Merge, don't replace: the live snapshot's localStorage is
			// current-origin-only (DOMStorage), so overlay it onto the prior
			// stored state — refreshing cookies (all-origin authoritative) + the
			// current origin WITHOUT dropping other origins captured by an earlier
			// snapshot or the create-time restore (F2 / partial-snapshot loss).
			prior, _ := m.store.Load(s.restoreToken)
			if err := m.store.Save(s.restoreToken, mergeSnapshot(prior, snap)); err != nil {
				m.log.Warn("snapshot save failed",
					slog.String("session_id", s.ID), slog.String("err", err.Error()))
			}
		}
	}
}

// mergeSnapshot overlays a live snapshot onto the prior stored state: cookies are
// taken wholesale from the snapshot (all-origin authoritative — a logout is
// reflected), while localStorage is the prior map with the snapshot's
// (current-origin) entries overlaid. So a partial live snapshot refreshes what it
// can without dropping origins captured by an earlier snapshot or the create-time
// restore. The graceful teardown capture (complete) supersedes this on close.
func mergeSnapshot(prior, snap *browserstate.BrowserState) *browserstate.BrowserState {
	merged := &browserstate.BrowserState{
		Cookies:      snap.Cookies,
		LocalStorage: make(map[string]map[string]string),
	}
	if prior != nil {
		for origin, kv := range prior.LocalStorage {
			merged.LocalStorage[origin] = kv
		}
	}
	for origin, kv := range snap.LocalStorage {
		merged.LocalStorage[origin] = kv
	}
	return merged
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

// CloseAll tears down every live session and returns how many it closed (FIX-01 /
// D6.0-4). The server calls it on shutdown so no per-session Chromium is orphaned
// on exit — critically under --isolation process, where each session owns a
// DEDICATED browser process that only Manager.Close reaps (Shutdown stops the
// sweeper that would otherwise eventually reap idle sessions, and closes only the
// SHARED process). It snapshots the ids under the lock, then closes each OUTSIDE
// the lock: Manager.Close takes the lock itself and is idempotent + nil-safe, so a
// racing sweeper/disconnect close converges harmlessly. Call it BEFORE Shutdown
// (close sessions → dispose contexts / kill per-session processes, THEN tear down
// the shared process + stop the sweeper).
func (m *Manager) CloseAll() int {
	m.mu.RLock()
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.RUnlock()
	for _, id := range ids {
		m.Close(id)
	}
	return len(ids)
}

// sweep is the single reaper goroutine (Phase 7). Every sweepInterval it scans
// the live sessions and closes any whose idle, absolute, or disconnect-grace
// timeout has expired. It exits when sweepCtx is canceled (Shutdown). It reads
// the session snapshot under the lock then closes outside it (Close takes the
// lock itself), so a slow teardown never blocks the registry. The interval is
// re-read each iteration from sweepIntervalNanos; SetSweepInterval pulses
// sweepReset so a change takes effect immediately (tests shorten it to
// exercise timeout expiry).
func (m *Manager) sweep() {
	defer close(m.sweepDone)
	for {
		interval := time.Duration(m.sweepIntervalNanos.Load())
		if interval <= 0 {
			interval = defaultSweepInterval
		}
		timer := time.NewTimer(interval)
		select {
		case <-m.sweepCtx.Done():
			timer.Stop()
			return
		case <-m.sweepReset:
			// Drain any stale timer and loop to re-read the new interval.
			if !timer.Stop() {
				<-timer.C
			}
		case <-timer.C:
			m.sweepOnce()
		}
	}
}

// sweepOnce performs one sweep pass: snapshot the live sessions and close any
// whose idle, absolute, or grace timeout has expired.
func (m *Manager) sweepOnce() {
	now := time.Now()
	snapshot := m.List()
	idle := time.Duration(m.cfg.Sessions.IdleTimeout)
	abs := time.Duration(m.cfg.Sessions.AbsoluteTimeout)
	for _, s := range snapshot {
		if s.Closed.Load() {
			continue
		}
		// Idle expiry: now - LastActivityAt > IdleTimeout.
		if idle > 0 {
			last := s.LastActivity()
			if now.Sub(last) > idle {
				applog.Event(m.log, "session_idle_timeout",
					slog.String("session_id", s.ID))
				m.Close(s.ID)
				continue
			}
		}
		// Absolute expiry: now - CreatedAt > AbsoluteTimeout.
		if abs > 0 {
			if now.Sub(s.CreatedAt) > abs {
				applog.Event(m.log, "session_absolute_timeout",
					slog.String("session_id", s.ID))
				m.Close(s.ID)
				continue
			}
		}
		// Grace expiry: graceDeadline != 0 && now > graceDeadline.
		if gd := s.GraceDeadline(); !gd.IsZero() && now.After(gd) {
			applog.Event(m.log, "session_grace_timeout",
				slog.String("session_id", s.ID))
			m.Close(s.ID)
		}
	}
}
