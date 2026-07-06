package browser

import (
	"log/slog"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/download"
)

// downloadBehavior resolves the CDP Browser.SetDownloadBehavior for cfg.Downloads.Mode.
// quarantine -> AllowAndName (file lands in the server download dir, named by
// GUID, renamed to the suggested filename on completion); block -> Deny (transfer
// canceled at the Chromium layer). The download dir is the absolute server-side
// quarantine path; it is only used in quarantine mode.
func downloadBehavior(cfg config.Config, downloadDir string) proto.BrowserSetDownloadBehavior {
	return downloadBehaviorCtx(cfg, downloadDir, "")
}

// downloadBehaviorCtx is downloadBehavior scoped to a specific BrowserContextID
// (ISO-01 shared-isolation mode): the quarantine/deny behavior applies ONLY to
// that incognito context, so one session's download policy + path never leaks
// into another context sharing the same Chromium process. An empty ctxID targets
// the default context (process-per-session mode), leaving that path unchanged.
func downloadBehaviorCtx(cfg config.Config, downloadDir string, ctxID proto.BrowserBrowserContextID) proto.BrowserSetDownloadBehavior {
	if cfg.Downloads.Mode == "block" {
		return proto.BrowserSetDownloadBehavior{
			Behavior:         proto.BrowserSetDownloadBehaviorBehaviorDeny,
			BrowserContextID: ctxID,
			EventsEnabled:    true,
		}
	}
	return proto.BrowserSetDownloadBehavior{
		Behavior:         proto.BrowserSetDownloadBehaviorBehaviorAllowAndName,
		BrowserContextID: ctxID,
		DownloadPath:     downloadDir,
		EventsEnabled:    true,
	}
}

// wireDownloads sets the Browser-domain download behavior and subscribes the
// Browser.DownloadWillBegin / Browser.DownloadProgress events on b, forwarding
// them to the per-session download.Manager. It returns the Manager and a stop
// function that unsubscribes the event router; call stop before browser teardown
// so no download event is dispatched after the browser is gone.
//
// EventsEnabled is set on the behavior so Browser-domain events fire in BOTH
// modes — in block mode the Deny behavior cancels the transfer, but we still
// observe WillBegin to emit download_blocked to the client.
//
// The Manager's Send field (the WS enqueue) is left nil here; the session layer
// wires it to session.Session.Send after Launch returns. The CDP client is wired
// via SetClient so oversize downloads can be canceled with BrowserCancelDownload.
func wireDownloads(b *rod.Browser, cfg config.Config, downloadDir string, log *slog.Logger) (*download.Manager, func()) {
	mgr := download.New(cfg, downloadDir, log)
	// Set the Browser-domain download behavior BEFORE subscribing events and
	// before any navigation: without this Call, Chromium keeps the default
	// behavior and Browser.DownloadWillBegin/Progress never fire (the bug that
	// stalled this phase). AllowAndName + DownloadPath for quarantine; Deny for
	// block. EventsEnabled is set in downloadBehavior so events fire in both
	// modes.
	if err := downloadBehavior(cfg, downloadDir).Call(b); err != nil {
		log.Warn("set download behavior", "err", err)
	}
	// Wire the CDP client so the manager can cancel oversize downloads via
	// BrowserCancelDownload. The browser implements proto.Client.
	mgr.SetClient(b)
	wait := b.EachEvent(
		func(e *proto.BrowserDownloadWillBegin) { mgr.HandleWillBegin(e) },
		func(e *proto.BrowserDownloadProgress) { mgr.HandleProgress(e) },
	)
	// EachEvent's wait blocks until the handlers are removed. Rod removes
	// browser-level handlers when the browser closes, so wait() returns
	// naturally during launched.Stop() (which closes the browser). We drive it
	// in a background goroutine so wireDownloads does not block; the stop func
	// is a no-op marker — teardown ordering (Close calls SetDownloadStop first,
	// then launched.Stop) ensures no download event is dispatched after the
	// session is torn down, because the browser is the source of those events
	// and it is killed immediately after.
	go func() { wait() }()
	return mgr, func() {}
}
