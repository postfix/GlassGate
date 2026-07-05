package browser

import (
	"fmt"
	"net/url"
	"time"

	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/security"
)

// navTimeout bounds a single navigation's total lifecycle wait (SPEC §7: 30s).
// It is a package var so tests can shorten it; full per-session timeout wiring
// is Phase 7.
var navTimeout = 30 * time.Second

// Navigate normalizes rawURL (SPEC §15 pre-check), navigates the page, waits for
// load, and returns the committed URL + title. Normalize rejects empty/control/
// bad-scheme input before Chromium is touched. When allowPrivate is false a
// belt-and-suspenders host pre-check rejects a top-level private/metadata target
// here so the client gets a clean navigation_error; the hijack guard remains the
// real boundary and independently blocks redirects, sub-resources, and the
// resolve-time cases the string check cannot see (decision D3-ssrf).
func Navigate(page *rod.Page, allowPrivate bool, rawURL string) (finalURL, title string, err error) {
	if page == nil {
		return "", "", fmt.Errorf("nil page")
	}
	normalized, err := security.Normalize(rawURL)
	if err != nil {
		return "", "", err
	}
	if !allowPrivate {
		if u, perr := url.Parse(normalized); perr == nil {
			if blocked, reason := security.HostIsBlocked(u.Hostname()); blocked {
				return normalized, "", fmt.Errorf("blocked private target: %s", reason)
			}
		}
	}

	p := page.Timeout(navTimeout)
	if err := p.Navigate(normalized); err != nil {
		return normalized, "", err
	}
	if err := p.WaitLoad(); err != nil {
		return normalized, "", err
	}
	info, err := page.Info()
	if err != nil {
		return normalized, "", err
	}
	return info.URL, info.Title, nil
}

// Back, Forward, and Reload drive the history / re-fetch the current page, each
// bounded by navTimeout. Stop aborts in-flight loading immediately (no wait).
func Back(page *rod.Page) error    { return page.Timeout(navTimeout).NavigateBack() }
func Forward(page *rod.Page) error { return page.Timeout(navTimeout).NavigateForward() }
func Reload(page *rod.Page) error  { return page.Timeout(navTimeout).Reload() }
func Stop(page *rod.Page) error    { return page.StopLoading() }
