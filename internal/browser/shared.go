package browser

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/download"
)

// Shared owns ONE long-lived Chromium process and mints one incognito
// BrowserContext (+ one page) per session — the resource-efficient default
// isolation mode (ISO-01, browser.isolation="shared"). It is the counterpart to
// browser.Launch (one dedicated process per session, browser.isolation="process").
//
// One shared process serves N sessions. Per-session teardown disposes only that
// session's incognito context: the per-session *Launched holds the incognito
// *rod.Browser, whose Close() routes a non-empty BrowserContextID to
// Target.disposeBrowserContext (rod browser.go:178-182) — it does NOT kill the
// process. The process is killed once at Shared.Close (wired to Manager.Shutdown).
//
// The trade-off vs process-per-session (accepted 2026-07-06, co-driver): a
// browser-process crash takes down ALL sessions at once (vs one). This is a
// documented residual risk (PSEC-03), mitigated by v3.0 persistence (a crashed
// session's state is restorable from the store).
//
// The process boots lazily on the first NewSession, so a server with no live
// sessions spawns no Chromium.
type Shared struct {
	cfg     config.Config
	log     *slog.Logger
	profile string // the single shared --user-data-dir (0700, removed on Close)

	mu         sync.Mutex
	browser    *rod.Browser
	stopProc   func() // Leakless Kill()+Cleanup() of the shared process
	controlURL string
	pid        int
	booted     bool

	// downloads routes connection-wide Browser-domain download events (all
	// incognito contexts share one CDP connection) to the owning session's
	// per-context download.Manager by frame ownership. Started once at boot.
	downloads *downloadRouter
}

// NewShared builds a shared-browser handle. profileParent is the directory under
// which the single shared profile dir lives; it uses the sessions root so the
// shared profile sits ALONGSIDE (not inside) any per-session dir and is not
// swept by StartupSweep (which only removes s_<ULID> dirs). Nothing is launched
// until the first NewSession.
func NewShared(cfg config.Config, profileParent string, log *slog.Logger) *Shared {
	return &Shared{
		cfg:       cfg,
		log:       log,
		profile:   filepath.Join(profileParent, "shared-browser-profile"),
		downloads: newDownloadRouter(),
	}
}

// boot lazily launches the shared Chromium process on the first session. It must
// be called under s.mu. It starts from a clean profile dir (removing any stale
// one left by a crashed run, which avoids a Chromium SingletonLock), launches
// with the same flags as browser.Launch (Leakless on; sandbox unless disabled),
// connects Rod, and starts the connection-wide download event pump.
func (s *Shared) boot() error {
	if s.booted {
		return nil
	}
	_ = os.RemoveAll(s.profile) // clean slate: no stale SingletonLock from a crash
	if err := os.MkdirAll(s.profile, dirPerm); err != nil {
		return fmt.Errorf("create shared profile dir: %w", err)
	}

	l := launcher.New().
		Bin(s.cfg.Browser.ChromiumPath).
		UserDataDir(s.profile).
		HeadlessNew(s.cfg.Browser.Headless).
		Leakless(true).
		Set("no-first-run").
		Set("no-default-browser-check").
		Set("disable-dev-shm-usage").
		Set("window-size", "1366,768")
	if s.cfg.Browser.NoSandbox {
		l.NoSandbox(true)
	}

	u, err := l.Launch()
	if err != nil {
		l.Kill()
		_ = os.RemoveAll(s.profile)
		return fmt.Errorf("launch shared chromium: %w", err)
	}

	b := rod.New().ControlURL(u).NoDefaultDevice()
	if err := b.Connect(); err != nil {
		l.Kill()
		l.Cleanup()
		_ = os.RemoveAll(s.profile)
		return fmt.Errorf("connect shared chromium: %w", err)
	}

	s.browser = b
	s.controlURL = u
	s.pid = l.PID()
	s.stopProc = func() {
		l.Kill()    // kills the process GROUP (zygote/renderers), waits ~1s
		l.Cleanup() // blocks until exit, then removes UserDataDir
	}
	s.startDownloadPump()
	s.booted = true
	return nil
}

// startDownloadPump subscribes the connection-wide Browser-domain download
// events once and routes each to the owning session's Manager. Because all
// incognito contexts share one CDP connection, Browser.EachEvent (empty session
// filter) sees every context's downloads; the router demultiplexes by frame.
func (s *Shared) startDownloadPump() {
	// Wire the MaxFileSizeMB cap + cancel hook so orphan (sub-frame) downloads,
	// which have no owning session Manager, are still size-capped (parity with
	// process mode). Set before the pump subscribes; read-only thereafter.
	s.downloads.configure(
		int64(s.cfg.Downloads.MaxFileSizeMB)*1024*1024,
		func(guid string) { _ = proto.BrowserCancelDownload{GUID: guid}.Call(s.browser) },
	)
	wait := s.browser.EachEvent(
		func(e *proto.BrowserDownloadWillBegin) { s.downloads.onWillBegin(e) },
		func(e *proto.BrowserDownloadProgress) { s.downloads.onProgress(e) },
	)
	go func() { wait() }()
}

// NewSession mints one incognito context (+ page) for a session and returns a
// *Launched whose Stop disposes ONLY that context (never the process). It wires
// the same per-page SSRF guard + viewport as browser.Launch and a per-context
// download quarantine (behavior scoped to this BrowserContextID; events routed
// to this session's Manager). On any mid-construction failure it disposes what
// it built and returns a nil handle + error.
//
// profileDir from the LaunchFunc seam is ignored: an incognito context has no
// per-session on-disk profile (it shares the process's one --user-data-dir with
// in-memory storage isolation). Only the per-session downloadDir is created.
func (s *Shared) NewSession(downloadDir string) (*Launched, error) {
	s.mu.Lock()
	if err := s.boot(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	root, controlURL, pid := s.browser, s.controlURL, s.pid
	s.mu.Unlock()

	incog, err := root.Incognito()
	if err != nil {
		return nil, fmt.Errorf("create incognito context: %w", err)
	}
	ctxID := incog.BrowserContextID

	// disposeCtx tears down the incognito context (and its in-memory storage).
	disposeCtx := func() {
		_ = proto.TargetDisposeBrowserContext{BrowserContextID: ctxID}.Call(root)
	}

	if err := os.MkdirAll(downloadDir, dirPerm); err != nil {
		disposeCtx()
		return nil, fmt.Errorf("create download dir: %w", err)
	}

	page, err := incog.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		_ = os.RemoveAll(downloadDir)
		disposeCtx()
		return nil, fmt.Errorf("open initial page: %w", err)
	}

	if err := applyViewport(page, s.cfg); err != nil {
		_ = page.Close()
		_ = os.RemoveAll(downloadDir)
		disposeCtx()
		return nil, fmt.Errorf("set viewport: %w", err)
	}

	// Per-page SSRF guard: identical to browser.Launch (the guard is page/target-
	// scoped, so a shared process changes nothing about the SSRF boundary).
	origins := newOriginTracker()
	guard := InstallGuard(page, s.cfg.Security.AllowPrivateTargets, func(reqURL, reason string) {
		s.log.Warn("ssrf request blocked",
			slog.String("url", reqURL),
			slog.String("reason", reason))
	}, origins.Record)

	// Auto-answer JS dialogs (alert/confirm/prompt/beforeunload) on this session's
	// page so a page dialog never wedges the headless renderer (see HandleDialogs).
	// Per-page (per incognito context); goroutine ends when the page closes at
	// context disposal.
	HandleDialogs(page, s.log)

	// Per-context download quarantine: behavior scoped to THIS incognito context
	// (so session A's downloads never land in session B's dir), events routed to
	// THIS session's Manager by main-frame ownership.
	mgr := download.New(s.cfg, downloadDir, s.log)
	mgr.SetClient(root)
	if err := downloadBehaviorCtx(s.cfg, downloadDir, ctxID).Call(root); err != nil {
		s.log.Warn("set download behavior", "err", err)
	}
	frameID := page.FrameID
	s.downloads.register(frameID, mgr)
	downloadStop := func() { s.downloads.unregister(frameID, mgr) }

	launched := &Launched{
		Browser:      incog,
		Page:         page,
		ControlURL:   controlURL,
		PID:          pid,
		ProfileDir:   "", // shared: no per-session on-disk profile
		DownloadDir:  downloadDir,
		DownloadMgr:  mgr,
		guard:        guard,
		downloadStop: downloadStop,
		Origins:      origins,
	}
	launched.stop = func() error {
		// Per-session teardown: unregister downloads, stop the guard, close the
		// page, and DISPOSE the incognito context (incog.Close routes a non-empty
		// BrowserContextID to Target.disposeBrowserContext). The process is NOT
		// touched — it is shared and killed only by Shared.Close.
		var errs []error
		downloadStop()
		if guard != nil {
			_ = guard.Stop()
		}
		if e := page.Close(); e != nil {
			errs = append(errs, e)
		}
		if e := incog.Close(); e != nil {
			errs = append(errs, e)
		}
		if err := errors.Join(errs...); err != nil {
			s.log.Warn("session context dispose had errors", slog.String("err", err.Error()))
			return err
		}
		return nil
	}
	return launched, nil
}

// Close shuts the shared Chromium process down: it closes the browser (the
// default-context Close = whole-browser close), force-kills the process group,
// waits for exit, and removes the shared profile dir. It is idempotent and
// nil-safe (a never-booted Shared is a no-op). Wired to Manager.Shutdown.
func (s *Shared) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.booted {
		return nil
	}
	var err error
	if s.browser != nil {
		err = s.browser.Close() // BrowserContextID=="" -> Browser.close (whole browser)
	}
	if s.stopProc != nil {
		s.stopProc()
	}
	_ = os.RemoveAll(s.profile)
	s.booted = false
	s.browser = nil
	return err
}

// downloadRouter demultiplexes the connection-wide Browser-domain download
// events to per-session download.Managers in shared-isolation mode. byFrame maps
// a session's main-frame id (page.FrameID) to its Manager; byGUID maps an active
// download to its Manager (established at WillBegin, since Progress events carry
// only the GUID, not the frame).
//
// A download whose frame is NOT mapped to a session (a sub-frame/iframe: its
// FrameID differs from the page's main-frame id) cannot be attributed to a
// session's Manager, so its per-download CLIENT NOTIFICATION is skipped (a
// documented shared-mode UX limitation for the rare iframe-initiated download).
// But the MaxFileSizeMB cap is a resource-abuse (disk-fill) control that MUST
// still hold in the default shared mode — parity with process mode — so orphan
// downloads are size-capped directly here (byGUID-independent), mirroring
// download.Manager's TotalBytes>max cancel. The file itself always quarantines to
// the correct per-context dir via the context-scoped SetDownloadBehavior, so
// cross-session ISOLATION is unaffected in every case.
type downloadRouter struct {
	mu      sync.Mutex
	byFrame map[proto.PageFrameID]*download.Manager
	byGUID  map[string]*download.Manager
	orphans map[string]struct{} // GUIDs of unmapped (sub-frame) downloads, size-capped here

	// maxBytes (0 = no limit) and cancel are set once at boot (configure) before
	// the pump goroutine starts, then only read — no lock needed for them.
	maxBytes int64
	cancel   func(guid string)
}

func newDownloadRouter() *downloadRouter {
	return &downloadRouter{
		byFrame: make(map[proto.PageFrameID]*download.Manager),
		byGUID:  make(map[string]*download.Manager),
		orphans: make(map[string]struct{}),
	}
}

// configure wires the MaxFileSizeMB cap and the download-cancel hook for orphan
// (sub-frame) downloads. Called once at boot before the event pump subscribes.
func (r *downloadRouter) configure(maxBytes int64, cancel func(guid string)) {
	r.maxBytes = maxBytes
	r.cancel = cancel
}

func (r *downloadRouter) register(frameID proto.PageFrameID, mgr *download.Manager) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byFrame[frameID] = mgr
}

// unregister drops the session's frame mapping and any of its still-active
// download GUIDs, so a closing session's Manager receives no further events.
func (r *downloadRouter) unregister(frameID proto.PageFrameID, mgr *download.Manager) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.byFrame, frameID)
	for guid, m := range r.byGUID {
		if m == mgr {
			delete(r.byGUID, guid)
		}
	}
}

func (r *downloadRouter) onWillBegin(e *proto.BrowserDownloadWillBegin) {
	r.mu.Lock()
	mgr := r.byFrame[e.FrameID]
	if mgr != nil {
		r.byGUID[e.GUID] = mgr
	} else {
		// Unmapped (sub-frame) download: track the GUID so its Progress is still
		// size-capped even though no session Manager owns it.
		r.orphans[e.GUID] = struct{}{}
	}
	r.mu.Unlock()
	if mgr != nil {
		mgr.HandleWillBegin(e)
	}
}

func (r *downloadRouter) onProgress(e *proto.BrowserDownloadProgress) {
	terminal := e.State != proto.BrowserDownloadProgressStateInProgress
	r.mu.Lock()
	mgr := r.byGUID[e.GUID]
	_, orphan := r.orphans[e.GUID]
	if mgr != nil && terminal {
		delete(r.byGUID, e.GUID)
	}
	overCap := mgr == nil && orphan && r.maxBytes > 0 && int64(e.TotalBytes) > r.maxBytes
	if orphan && (terminal || overCap) {
		delete(r.orphans, e.GUID)
	}
	r.mu.Unlock()
	if mgr != nil {
		mgr.HandleProgress(e)
		return
	}
	// Orphan (sub-frame) download: enforce the disk-fill cap directly (parity
	// with process mode), then stop tracking it.
	if overCap && r.cancel != nil {
		r.cancel(e.GUID)
	}
}
