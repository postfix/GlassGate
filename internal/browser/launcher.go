// Package browser owns GlassGate's Rod/Chromium high-level surface. It launches
// a fresh, isolated Chromium for one session (its own --user-data-dir), connects
// a Rod control channel, pins the viewport, and stops/kills the whole process
// tree so nothing leaks (research/PITFALLS Pitfall 1). It holds no session or
// registry knowledge; internal/session drives it (research/ARCHITECTURE §2.6).
package browser

import (
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/download"
)

// dirPerm is the mode for the per-session dirs: owner-only. Profiles hold
// cookies/cache and downloads hold fetched files; neither is world-readable.
const dirPerm = 0o700

// Launched is the handle to one session's running Chromium: the Rod browser and
// its initial page, the CDP control URL, the process pid, the ephemeral dirs,
// and an idempotent teardown. A nil *Launched is a valid no-op, and Stop is safe
// on a partially-built handle — the session layer never has to special-case a
// launch that failed mid-construction.
type Launched struct {
	Browser     *rod.Browser
	Page        *rod.Page
	ControlURL  string
	PID         int
	ProfileDir  string
	DownloadDir string

	// DownloadMgr is the per-session download interceptor (Phase 6). It records
	// Browser-domain download events and emits metadata-only WS events. The
	// session layer wires its Send field to session.Session.Send after Launch.
	DownloadMgr *download.Manager

	// Origins records the visited-origin list (ISO-04) via the SSRF guard's
	// onNavigate hook; the session reads it (Session.VisitedOrigins) for the
	// per-origin capture/restore of Phase 16.
	Origins *OriginTracker

	guard        *rod.HijackRouter
	downloadStop func()
	stop         func() error
}

// Launch starts a fresh isolated Chromium for one session. It creates profileDir
// and downloadDir (0700), launches Chromium through the Rod launcher with
// Leakless on (a watchdog reaps the process tree if this process dies — Pitfall
// 1) and the sandbox on unless cfg.Browser.NoSandbox is set (SPEC §8), connects
// Rod, opens an about:blank page, and pins the viewport to the configured
// geometry. On any failure it tears down whatever it started and removes the
// dirs it created, returning a non-nil error and a nil handle: the caller never
// receives a half-built browser.
func Launch(cfg config.Config, profileDir, downloadDir string, log *slog.Logger) (*Launched, error) {
	if err := os.MkdirAll(profileDir, dirPerm); err != nil {
		return nil, fmt.Errorf("create profile dir: %w", err)
	}
	if err := os.MkdirAll(downloadDir, dirPerm); err != nil {
		_ = os.RemoveAll(profileDir)
		return nil, fmt.Errorf("create download dir: %w", err)
	}
	// removeDirs undoes the two MkdirAll calls above on every failure path.
	removeDirs := func() {
		_ = os.RemoveAll(profileDir)
		_ = os.RemoveAll(downloadDir)
	}

	l := launcher.New().
		Bin(cfg.Browser.ChromiumPath).
		UserDataDir(profileDir).
		HeadlessNew(cfg.Browser.Headless).
		Leakless(true).
		Set("no-first-run").
		Set("no-default-browser-check").
		Set("disable-dev-shm-usage").
		Set("window-size", "1366,768")
	if cfg.Browser.NoSandbox {
		l.NoSandbox(true)
	}

	u, err := l.Launch()
	if err != nil {
		// On a Launch error the process either never started (cmd.Start failed, so
		// the exit-watcher goroutine that closes l.exit never ran — l.Cleanup would
		// block forever) or Launch already reaped it. Kill is pid-0-safe; only the
		// dirs need removing here.
		l.Kill()
		removeDirs()
		return nil, fmt.Errorf("launch chromium: %w", err)
	}

	// stopLauncher force-kills the whole process group (zygote/renderers, not just
	// the parent — Pitfall 1) then waits for exit. Used both on the failure paths
	// below and inside the returned Stop closure.
	stopLauncher := func() {
		l.Kill()    // kills the process GROUP; sleeps ~1s so children are reaped
		l.Cleanup() // blocks until the process exits, then removes UserDataDir
	}

	b := rod.New().ControlURL(u).NoDefaultDevice()
	if err := b.Connect(); err != nil {
		stopLauncher()
		removeDirs()
		return nil, fmt.Errorf("connect chromium: %w", err)
	}

	// Open about:blank first (not the start URL): TargetCreateTarget with a real
	// URL can cause Chromium to create a new target on redirect, leaving sess.Page
	// stale. Open blank, set up the guard + viewport, THEN navigate to the start
	// URL so the page handle stays valid for the screencast.
	page, err := b.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		_ = b.Close()
		stopLauncher()
		removeDirs()
		return nil, fmt.Errorf("open initial page: %w", err)
	}

	if err := applyViewport(page, cfg); err != nil {
		_ = page.Close()
		_ = b.Close()
		stopLauncher()
		removeDirs()
		return nil, fmt.Errorf("set viewport: %w", err)
	}

	// Install the SSRF request guard on the page before any navigation, so EVERY
	// request the browser makes — top-level, sub-resource, redirect — is gated by
	// the SPEC §15 host policy in Chromium's own request path (decision D3-ssrf).
	// onBlock only logs here (the browser layer holds no session/WS handle); the
	// client-facing navigation_error is surfaced by the session pre-check.
	origins := newOriginTracker()
	guard := InstallGuard(page, cfg.Security.AllowPrivateTargets, func(reqURL, reason string) {
		log.Warn("ssrf request blocked",
			slog.String("url", reqURL),
			slog.String("reason", reason))
	}, origins.Record)

	// Wire Browser-domain download interception (Phase 6): set the download
	// behavior (AllowAndName for quarantine, Deny for block) and subscribe
	// Browser.DownloadWillBegin / Browser.DownloadProgress, forwarding to the
	// per-session download.Manager. The Manager's Send field is wired by the
	// session layer after Launch returns; wireDownloads only sets the CDP
	// client. downloadStop is a no-op marker; the events stop when the browser
	// closes in Stop below (Close calls SetDownloadStop before that).
	downloadMgr, downloadStop := wireDownloads(b, cfg, downloadDir, log)

	// Auto-answer JS dialogs (alert/confirm/prompt/beforeunload) so a page dialog
	// never wedges the headless renderer — GlassGate enables the Page domain for
	// the screencast, so it MUST answer dialogs or they block the page + all input
	// forever (the pixel client has no native dialog UI). Goroutine ends at page
	// close (like wireDownloads).
	HandleDialogs(page, log)

	launched := &Launched{
		Browser:      b,
		Page:         page,
		ControlURL:   u,
		PID:          l.PID(),
		ProfileDir:   profileDir,
		DownloadDir:  downloadDir,
		DownloadMgr:  downloadMgr,
		guard:        guard,
		downloadStop: downloadStop,
		Origins:      origins,
	}
	launched.stop = func() error {
		// Ordered teardown (SPEC §6.3 / Pitfall 1): stop the hijack router, close
		// the page and browser gracefully, then force-kill the process group and
		// wait for exit. Deleting the ephemeral dirs is the caller's job, done
		// AFTER Stop returns so the process is confirmed dead before removal.
		var errs []error
		if downloadStop != nil {
			downloadStop()
		}
		if guard != nil {
			_ = guard.Stop()
		}
		if e := page.Close(); e != nil {
			errs = append(errs, e)
		}
		if e := b.Close(); e != nil {
			errs = append(errs, e)
		}
		stopLauncher()
		if err := errors.Join(errs...); err != nil {
			log.Warn("browser stop had errors", slog.String("err", err.Error()))
			return err
		}
		return nil
	}
	return launched, nil
}

// Stop tears the browser down: it closes the page and browser, force-kills the
// Chromium process group, and waits for exit. It is nil-safe — a nil handle, or
// one whose launch failed mid-construction (stop unset), is a no-op — so callers
// need not distinguish a fully- from a partially-built session.
func (l *Launched) Stop() error {
	if l == nil || l.stop == nil {
		return nil
	}
	return l.stop()
}

// SetStop installs a custom teardown function (test seam). It is intended only
// for fakes that stand in for a real Chromium so tests can assert the "process"
// was killed without spawning one. Production code never calls it; browser.Launch
// sets stop internally. fn may be nil to make Stop a no-op.
func (l *Launched) SetStop(fn func() error) { l.stop = fn }

// DownloadStop returns the Browser-domain download event subscription stop
// function (Phase 6), or nil if none was wired. The session layer records it via
// SetDownloadStop so Manager.Close can halt download events before killing the
// browser. It is intended to be called once at Launch hand-off; the returned
// func is nil-safe and idempotent.
func (l *Launched) DownloadStop() func() {
	if l == nil {
		return nil
	}
	return l.downloadStop
}
