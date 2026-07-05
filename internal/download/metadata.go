// Package download owns GlassGate's download interception (SPEC §14.6 / Phase 6).
// It never receives file content — Chromium writes quarantined files into the
// per-session server download dir (BehaviorAllowAndName) and this package only
// records metadata, renames the GUID-named file to the suggested filename on
// completion, and emits WS metadata events to the client. In block mode
// (BehaviorDeny) it emits download_blocked and the transfer is canceled. No HTTP
// route ever serves file content back to the client (SPEC §5 release endpoint is
// a non-goal this phase).
package download

import "time"

// Status is the lifecycle state of an intercepted download (SPEC §14.6).
type Status string

const (
	// StatusBlocked is set for downloads denied by block mode (BehaviorDeny) or
	// canceled by MaxFileSizeMB enforcement.
	StatusBlocked Status = "blocked"
	// StatusDownloading is set on BrowserDownloadWillBegin while the transfer is
	// in flight.
	StatusDownloading Status = "downloading"
	// StatusQuarantined is set when BrowserDownloadProgress reaches Completed and
	// the GUID-named file has been renamed to the suggested filename inside the
	// server download dir.
	StatusQuarantined Status = "quarantined"
	// StatusFailed is set when the progress state is Canceled (the transfer was
	// aborted before completion).
	StatusFailed Status = "failed"
)

// Download is the metadata record for one intercepted download (SPEC §14.6).
// It carries NO file content — only identity, location, size, and lifecycle
// state. Path is the absolute path of the quarantined file inside the session's
// server download dir after the rename to the suggested filename; it is empty
// until StatusQuarantined.
type Download struct {
	ID        string    // dl_-prefixed ULID assigned on WillBegin
	SessionID string    // owning session id (set by the session layer)
	URL       string    // resource URL from BrowserDownloadWillBegin
	Filename  string    // suggested filename (renamed-to on completion)
	Path      string    // absolute server-side path after quarantine rename
	Size      int64     // TotalBytes from progress, on completion
	CreatedAt time.Time // WillBegin time
	Status    Status    // lifecycle state
}
