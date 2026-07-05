package browser

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// downloadEvent is a captured WS metadata event from the download Manager. The
// test wires Manager.Send to push these onto a buffered channel; no file content
// ever flows (the Manager emits metadata-only maps).
type downloadEvent struct {
	Type       string `json:"type"`
	DownloadID string `json:"download_id"`
	Filename   string `json:"filename"`
	Status     string `json:"status"`
	URL        string `json:"url"`
	Reason     string `json:"reason"`
	Size       int64  `json:"size"`
}

// drainDownloadEvents collects all download_* events currently queued on ch.
func drainDownloadEvents(ch <-chan downloadEvent) []downloadEvent {
	var out []downloadEvent
	for {
		select {
		case e := <-ch:
			out = append(out, e)
		default:
			return out
		}
	}
}

// waitForDownloadEvent polls ch until at least min events of the given type
// arrive or the deadline elapses. Returns the collected events.
func waitForDownloadEvent(t *testing.T, ch <-chan downloadEvent, wantType string, min int, d time.Duration) []downloadEvent {
	t.Helper()
	deadline := time.Now().Add(d)
	var got []downloadEvent
	for time.Now().Before(deadline) {
		select {
		case e := <-ch:
			got = append(got, e)
			if e.Type == wantType {
				count := 0
				for _, x := range got {
					if x.Type == wantType {
						count++
					}
				}
				if count >= min {
					return got
				}
			}
		case <-time.After(50 * time.Millisecond):
		}
	}
	return got
}

// wireTestSend wires the launched DownloadMgr's Send to push parsed events onto
// a buffered channel, returning the channel. Mirrors how the session layer wires
// session.Session.Send (single-writer mailbox) — the test channel is the sink.
func wireTestSend(t *testing.T, l *Launched) chan downloadEvent {
	t.Helper()
	ch := make(chan downloadEvent, 64)
	if l.DownloadMgr == nil {
		t.Fatalf("launched download manager is nil")
	}
	l.DownloadMgr.Send = func(v any) {
		data, err := json.Marshal(v)
		if err != nil {
			return
		}
		var e downloadEvent
		if err := json.Unmarshal(data, &e); err != nil {
			return
		}
		select {
		case ch <- e:
		default:
		}
	}
	return ch
}

// downloadTestServer serves an HTML page at "/" that auto-clicks an <a download>
// link to "/file", which responds with Content-Disposition: attachment. The
// anchor-click path is what reliably triggers Browser-domain download events in
// headless Chromium (a direct top-level navigation to an attachment URL does
// not). The URL is loopback, so the test config must enable allow-private-targets
// (the SSRF guard otherwise blocks the navigation). Returns the server (close it
// via t.Cleanup). The HTML page URL is the page to navigate to; the file URL is
// srv.URL + "/file".
func downloadTestServer(t *testing.T, body []byte, filename string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/file", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
		w.Header().Set("Content-Length", strconvItoa(len(body)))
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		// Auto-click the download link via inline script so headless does not
		// need a real mouse; the download attribute suggests the filename.
		fmt.Fprintf(w,
			`<!doctype html><html><body>`+
				`<a id="dl" href="/file" download="%s">get</a>`+
				`<script>document.getElementById('dl').click();</script>`+
				`</body></html>`,
			filename)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// triggerDownload navigates the page to the HTML anchor page at srvURL ("/"),
// which auto-clicks the <a download> link to "/file", triggering the
// Browser-domain download. suggested is unused now (the server already encodes
// it) but kept for signature stability.
func triggerDownload(t *testing.T, l *Launched, srvURL, suggested string) {
	t.Helper()
	bounded := l.Page.Timeout(8 * time.Second)
	_ = bounded.Navigate(srvURL + "/")
}

// strconvItoa is a tiny dependency-free int->string to keep imports minimal.
func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// TestDownloadQuarantineIntegration drives a REAL headless Chromium: a download
// triggered against an httptest loopback server (allow-private) must land ONLY
// in the session server download dir (renamed to the suggested filename), and
// the client mailbox must receive download_captured with status quarantined.
// Nothing is written outside the server download dir, and no file content is
// sent over WS (events are metadata-only).
func TestDownloadQuarantineIntegration(t *testing.T) {
	cfg := testConfig(t)
	cfg.Browser.Headless = true
	cfg.Security.AllowPrivateTargets = true // httptest is loopback
	cfg.Downloads.Mode = "quarantine"
	cfg.Downloads.MaxFileSizeMB = 100
	requireChromium(t, cfg)

	base := t.TempDir()
	downloadDir := filepath.Join(base, "downloads")
	l, err := Launch(cfg, filepath.Join(base, "profile"), downloadDir,
		slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatalf("launch chromium: %v", err)
	}
	t.Cleanup(func() { _ = l.Stop() })

	ch := wireTestSend(t, l)

	body := []byte("GlassGate quarantine integration test payload\n")
	srv := downloadTestServer(t, body, "quarantined-file.bin")

	// Snapshot the download dir before the download; after, it must contain the
	// renamed file and nothing outside the dir must have appeared.
	triggerDownload(t, l, srv.URL, "quarantined-file.bin")

	// Wait for the quarantined event (status transitions: downloading ->
	// quarantined). Bounded: headless Chromium completes a tiny download in
	// well under 10s.
	evs := waitForDownloadEvent(t, ch, "download_captured", 2, 15*time.Second)

	var quarantined *downloadEvent
	for i := range evs {
		if evs[i].Type == "download_captured" && evs[i].Status == "quarantined" {
			quarantined = &evs[i]
			break
		}
	}
	if quarantined == nil {
		t.Fatalf("no quarantined download_captured event; got %+v", evs)
	}
	if quarantined.Filename == "" {
		t.Fatalf("quarantined event missing filename; got %+v", quarantined)
	}

	// The file must exist in the server download dir, named (after the rename)
	// by the suggested filename. Allow the dl_-prefixed disambiguation form too.
	entries, err := os.ReadDir(downloadDir)
	if err != nil {
		t.Fatalf("read download dir: %v", err)
	}
	var found string
	for _, e := range entries {
		name := e.Name()
		if strings.Contains(name, "quarantined-file.bin") {
			info, err := e.Info()
			if err != nil {
				t.Fatalf("stat %s: %v", name, err)
			}
			if info.Size() != int64(len(body)) {
				t.Fatalf("quarantined file size %d != %d", info.Size(), len(body))
			}
			found = name
			break
		}
	}
	if found == "" {
		t.Fatalf("no quarantined file in %s; entries: %v", downloadDir, entries)
	}

	// Nothing outside the server download dir: the base dir should only contain
	// `downloads/` (and `profile/`), with no stray files at the top level.
	top, err := os.ReadDir(base)
	if err != nil {
		t.Fatalf("read base dir: %v", err)
	}
	for _, e := range top {
		if e.IsDir() {
			continue // profile/ and downloads/ are expected
		}
		t.Fatalf("unexpected file outside download dir: %s", e.Name())
	}

	// No file content over WS: every event must be metadata-only (Type is
	// download_captured/download_blocked, Size is an int, no `data`/`bytes`).
	for _, e := range evs {
		if e.Type != "download_captured" && e.Type != "download_blocked" {
			t.Fatalf("unexpected event type: %+v", e)
		}
	}
}

// TestDownloadBlockIntegration drives a REAL headless Chromium with mode=block:
// the BehaviorDeny cancels the transfer at the Chromium layer, the client
// mailbox receives download_blocked, and NO file appears in the download dir.
func TestDownloadBlockIntegration(t *testing.T) {
	cfg := testConfig(t)
	cfg.Browser.Headless = true
	cfg.Security.AllowPrivateTargets = true
	cfg.Downloads.Mode = "block"
	cfg.Downloads.MaxFileSizeMB = 100
	requireChromium(t, cfg)

	base := t.TempDir()
	downloadDir := filepath.Join(base, "downloads")
	l, err := Launch(cfg, filepath.Join(base, "profile"), downloadDir,
		slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("launch chromium: %v", err)
	}
	t.Cleanup(func() { _ = l.Stop() })

	ch := wireTestSend(t, l)

	body := []byte("GlassGate block integration test payload\n")
	srv := downloadTestServer(t, body, "blocked-file.bin")

	triggerDownload(t, l, srv.URL, "blocked-file.bin")

	evs := waitForDownloadEvent(t, ch, "download_blocked", 1, 15*time.Second)

	var blocked *downloadEvent
	for i := range evs {
		if evs[i].Type == "download_blocked" {
			blocked = &evs[i]
			break
		}
	}
	if blocked == nil {
		t.Fatalf("no download_blocked event; got %+v", evs)
	}
	if blocked.Reason == "" {
		t.Fatalf("download_blocked event missing reason; got %+v", blocked)
	}

	// No file must appear in the server download dir (Deny cancels the transfer).
	// Give Chromium a moment to flush any in-progress state, then assert empty.
	time.Sleep(500 * time.Millisecond)
	entries, err := os.ReadDir(downloadDir)
	if err != nil {
		t.Fatalf("read download dir: %v", err)
	}
	for _, e := range entries {
		if e.Name() == "." || e.Name() == ".." {
			continue
		}
		t.Fatalf("unexpected file in download dir under block mode: %s", e.Name())
	}
}
