package download

import (
	"crypto/rand"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-rod/rod/lib/proto"
	"github.com/oklog/ulid/v2"

	"github.com/postfix/GlassGate/internal/config"
	applog "github.com/postfix/GlassGate/internal/log"
)

// SendFunc enqueues a WS metadata event for the client via the session's
// single write pump (SPEC §14.5 single-writer). It MUST NOT touch the socket
// directly and MUST be nil-safe before the session layer wires it. The event
// is any JSON-marshalable value; download events are metadata-only (no bytes).
type SendFunc func(v any)

// Manager is the per-session download interceptor. One Manager is created in
// browser.Launch per session; it records Browser-domain download events, enforces
// MaxFileSizeMB, renames GUID-named files to suggested filenames inside the
// server download dir, and emits metadata-only WS events. It owns no file
// content and never sends bytes to the client.
//
// mu guards the downloads map (GUID -> *Download). Send and client are set once
// by the session/browser layers after Launch returns and are read-only
// thereafter; both are nil-safe (a Manager whose session never wired them just
// drops events / no-ops cancel).
type Manager struct {
	mu          sync.Mutex
	downloads   map[string]*Download // guid -> record
	downloadDir string               // server-side quarantine dir
	cfg         config.Config
	log         *slog.Logger

	// Send is the session's WS enqueue (session.Session.Send). Set once by the
	// session layer after Launch; nil-safe (events are dropped until wired).
	Send SendFunc

	// client is the CDP client (rod.Browser implements proto.Client) used to
	// cancel oversize downloads via BrowserCancelDownload. Set once by the
	// browser layer after Launch; nil-safe. Kept as proto.Client (not
	// *rod.Browser) so this package does not import rod (no cycle).
	client proto.Client
}

// New creates a per-session download Manager rooted at downloadDir. The caller
// (browser.Launch) wires Send (via the session layer) and the CDP client
// (SetClient) after construction.
func New(cfg config.Config, downloadDir string, log *slog.Logger) *Manager {
	return &Manager{
		downloads:   make(map[string]*Download),
		downloadDir: downloadDir,
		cfg:         cfg,
		log:         log,
	}
}

// SetClient wires the CDP client used to cancel oversize downloads. Called once
// by the browser layer after Launch; nil-safe.
func (m *Manager) SetClient(c proto.Client) {
	if m == nil {
		return
	}
	m.client = c
}

// emit enqueues a metadata-only WS event if Send is wired. It never blocks and
// never touches the socket; the session write pump drains it.
func (m *Manager) emit(v any) {
	if m == nil || m.Send == nil {
		return
	}
	m.Send(v)
}

// HandleWillBegin processes a Browser.DownloadWillBegin event. It assigns a
// dl_-prefixed ULID, records the Download (status downloading), and emits
// download_captured{download_id,filename,status:downloading} to the client.
//
// In block mode the Deny behavior already cancels the transfer at the Chromium
// layer; this still observes WillBegin so the client learns WHAT was blocked,
// and emits download_blocked{url,reason} instead of download_captured.
//
// MaxFileSizeMB is NOT enforceable at WillBegin (TotalBytes is unknown until
// progress), so size enforcement happens in HandleProgress.
func (m *Manager) HandleWillBegin(e *proto.BrowserDownloadWillBegin) {
	if m == nil {
		return
	}
	now := time.Now()
	id := "dl_" + ulid.MustNew(ulid.Timestamp(now), rand.Reader).String()

	d := &Download{
		ID:        id,
		URL:       e.URL,
		Filename:  e.SuggestedFilename,
		CreatedAt: now,
		Status:    StatusDownloading,
	}

	m.mu.Lock()
	m.downloads[e.GUID] = d
	m.mu.Unlock()

	if m.cfg.Downloads.Mode == "block" {
		// BehaviorDeny cancels the transfer; surface the block to the client with
		// metadata only (no content ever flows).
		d.Status = StatusBlocked
		m.emit(map[string]any{
			"type":   "download_blocked",
			"url":    e.URL,
			"reason": "downloads blocked by policy",
		})
		applog.Event(m.log, "download_blocked",
			slog.String("download_id", id),
			slog.String("url", e.URL),
		)
		return
	}

	m.emit(map[string]any{
		"type":        "download_captured",
		"download_id": id,
		"filename":    e.SuggestedFilename,
		"status":      string(StatusDownloading),
	})
	applog.Event(m.log, "download_captured",
		slog.String("download_id", id),
		slog.String("url", e.URL),
		slog.String("filename", e.SuggestedFilename),
		slog.String("status", string(StatusDownloading)),
	)
}

// HandleProgress processes a Browser.DownloadProgress event. On InProgress it
// enforces MaxFileSizeMB (cancel via BrowserCancelDownload + download_blocked on
// oversize). On Completed it renames the GUID-named file written by
// BehaviorAllowAndName into the server download dir to the suggested filename,
// records Size + StatusQuarantined, and emits download_captured{...,status:
// quarantined}. On Canceled it sets StatusFailed and emits download_blocked.
func (m *Manager) HandleProgress(e *proto.BrowserDownloadProgress) {
	if m == nil {
		return
	}

	// Size enforcement: cancel oversize transfers BEFORE they fill the disk. The
	// MaxFileSizeMB=0 sentinel means "no limit" (disabled), matching the config
	// default semantics.
	if max := int64(m.cfg.Downloads.MaxFileSizeMB) * 1024 * 1024; max > 0 && int64(e.TotalBytes) > max {
		_ = proto.BrowserCancelDownload{GUID: e.GUID}.Call(m.browserClient())
		m.markStatus(e.GUID, StatusBlocked)
		m.emit(map[string]any{
			"type":   "download_blocked",
			"url":    m.urlFor(e.GUID),
			"reason": "exceeds max file size",
		})
		applog.Event(m.log, "download_oversize_canceled",
			slog.String("guid", e.GUID),
			slog.Float64("total_bytes", e.TotalBytes),
			slog.Int64("max_bytes", max),
		)
		return
	}

	switch e.State {
	case proto.BrowserDownloadProgressStateCompleted:
		m.complete(e)
	case proto.BrowserDownloadProgressStateCanceled:
		m.markStatus(e.GUID, StatusFailed)
		m.emit(map[string]any{
			"type":   "download_blocked",
			"url":    m.urlFor(e.GUID),
			"reason": "download canceled",
		})
		applog.Event(m.log, "download_canceled",
			slog.String("guid", e.GUID),
		)
	}
	// InProgress events otherwise just update progress; we do not spam the client
	// with intermediate progress (metadata-only, low-volume by design).
}

// complete renames the GUID-named file written by BehaviorAllowAndName into the
// suggested filename inside the server download dir and emits the quarantined
// event. With AllowAndName, Chromium writes the file named exactly by its GUID
// (no extension) into DownloadPath, so we rename GUID -> SuggestedFilename.
func (m *Manager) complete(e *proto.BrowserDownloadProgress) {
	m.mu.Lock()
	d, ok := m.downloads[e.GUID]
	m.mu.Unlock()
	if !ok {
		// Unknown GUID (e.g. block-mode WillBegin recorded nothing for an
		// AllowAndName path); nothing to rename.
		return
	}

	src := filepath.Join(m.downloadDir, e.GUID)
	dst := filepath.Join(m.downloadDir, d.Filename)

	// Rename the GUID-named file to the suggested filename. If the suggested
	// filename collides with an existing file, prefix the download id to
	// disambiguate (never overwrite a prior quarantine).
	if _, err := os.Stat(dst); err == nil {
		dst = filepath.Join(m.downloadDir, d.ID+"-"+d.Filename)
	}
	if err := os.Rename(src, dst); err != nil {
		// The file may not yet be flushed, or AllowAndName named it differently
		// across Chromium versions. Surface the failure; no content leaks either
		// way (the GUID file stays in the server dir and is never sent).
		applog.Event(m.log, "download_rename_failed",
			slog.String("guid", e.GUID),
			slog.String("src", src),
			slog.String("dst", dst),
			slog.String("err", err.Error()),
		)
		m.mu.Lock()
		d.Status = StatusFailed
		m.mu.Unlock()
		m.emit(map[string]any{
			"type":        "download_blocked",
			"download_id": d.ID,
			"filename":    d.Filename,
			"url":         d.URL,
			"reason":      "quarantine rename failed",
		})
		return
	}

	m.mu.Lock()
	d.Path = dst
	d.Size = int64(e.TotalBytes)
	d.Status = StatusQuarantined
	m.mu.Unlock()

	m.emit(map[string]any{
		"type":        "download_captured",
		"download_id": d.ID,
		"filename":    d.Filename,
		"status":      string(StatusQuarantined),
		"size":        int64(e.TotalBytes),
	})
	applog.Event(m.log, "download_quarantined",
		slog.String("download_id", d.ID),
		slog.String("path", dst),
		slog.Int64("size", int64(e.TotalBytes)),
	)
}

// markStatus updates a recorded download's status under the lock.
func (m *Manager) markStatus(guid string, status Status) {
	m.mu.Lock()
	if d, ok := m.downloads[guid]; ok {
		d.Status = status
	}
	m.mu.Unlock()
}

// urlFor returns the recorded URL for a GUID (best-effort for progress events,
// which carry no URL).
func (m *Manager) urlFor(guid string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if d, ok := m.downloads[guid]; ok {
		return d.URL
	}
	return ""
}

// browserClient returns the CDP client used to cancel oversize downloads. It is
// nil for a Manager whose browser was never wired (BrowserCancelDownload on a
// nil client returns an error we already ignore).
func (m *Manager) browserClient() proto.Client {
	if m == nil || m.client == nil {
		return nil
	}
	return m.client
}
