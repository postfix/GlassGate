package session

import (
	"time"

	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/browser"
)

// Server→client control events (SPEC §13). session owns the outbound mailbox, so
// it owns the shapes it emits; Send marshals whatever it is handed.
type (
	statusEvent struct {
		Type  string `json:"type"`  // "status"
		State string `json:"state"` // starting|connected|navigating|ready|error|closing|closed
	}
	urlEvent struct {
		Type string `json:"type"` // "url"
		URL  string `json:"url"`
	}
	titleEvent struct {
		Type  string `json:"type"` // "title"
		Title string `json:"title"`
	}
	navErrorEvent struct {
		Type  string `json:"type"` // "navigation_error"
		URL   string `json:"url,omitempty"`
		Error string `json:"error"`
	}
)

// Touch records client activity for the idle-timeout accounting (SPEC §14.2).
// Navigation-command goroutines call it concurrently, so it is mutex-guarded.
func (s *Session) Touch() {
	s.mu.Lock()
	s.LastActivityAt = time.Now()
	s.mu.Unlock()
}

// Navigate drives a SPEC §12.1 navigate command: it marks the session busy,
// navigates the page (with the SPEC §15 normalization + private-target pre-check
// in internal/browser, backed by the hijack guard), and emits the resulting
// url/title/status — or a navigation_error + status:error on failure (SPEC §13).
func (s *Session) Navigate(rawURL string) {
	s.Touch()
	if s.Page == nil {
		return
	}
	s.Send(statusEvent{Type: "status", State: "navigating"})
	finalURL, title, err := browser.Navigate(s.Page, s.AllowPrivateTargets, rawURL)
	if err != nil {
		s.Send(navErrorEvent{Type: "navigation_error", URL: rawURL, Error: err.Error()})
		s.Send(statusEvent{Type: "status", State: "error"})
		return
	}
	s.Send(urlEvent{Type: "url", URL: finalURL})
	s.Send(titleEvent{Type: "title", Title: title})
	s.ForceKeyframe()
	s.Send(statusEvent{Type: "status", State: "ready"})
}

// Back, Forward, Reload, and Stop drive the SPEC §12.10 browser commands and
// report the resulting url/title/status back to the client.
func (s *Session) Back()    { s.runNav(browser.Back) }
func (s *Session) Forward() { s.runNav(browser.Forward) }
func (s *Session) Reload()  { s.runNav(browser.Reload) }
func (s *Session) Stop()    { s.runNav(browser.Stop) }

// runNav applies a history/reload/stop action and emits the resulting page state.
func (s *Session) runNav(fn func(*rod.Page) error) {
	s.Touch()
	if s.Page == nil {
		return
	}
	if err := fn(s.Page); err != nil {
		s.Send(navErrorEvent{Type: "navigation_error", Error: err.Error()})
		s.Send(statusEvent{Type: "status", State: "error"})
		return
	}
	if info, err := s.Page.Info(); err == nil {
		s.Send(urlEvent{Type: "url", URL: info.URL})
		s.Send(titleEvent{Type: "title", Title: info.Title})
	}
	s.ForceKeyframe()
	s.Send(statusEvent{Type: "status", State: "ready"})
}
