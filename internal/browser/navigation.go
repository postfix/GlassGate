package browser

import (
	"fmt"
	"net/url"
	"time"

	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/security"
)

// NavTimeout bounds a single navigation's total lifecycle wait (SPEC §7: 30s).
// It is a package var so tests can shorten it. Exported so callers that
// dispatch Navigate asynchronously (internal/server's connect-time kiosk
// navigate) can size an outer observability watchdog off the same value
// instead of duplicating the constant.
var NavTimeout = 30 * time.Second

// Navigate normalizes rawURL (SPEC §15 pre-check), navigates the page, waits for
// load, and returns the committed URL + title. Normalize rejects empty/control/
// bad-scheme input before Chromium is touched. When allowPrivate is false a
// belt-and-suspenders host pre-check rejects a top-level private/metadata target
// here so the client gets a clean navigation_error; the hijack guard remains the
// real boundary and independently blocks redirects, sub-resources, and the
// resolve-time cases the string check cannot see (decision D3-ssrf).
func Navigate(page *rod.Page, allowPrivate bool, rawURL string) (finalURL, title string, err error) {
	return navigateWithin(page, allowPrivate, rawURL, NavTimeout)
}

// navigateWithin is Navigate bounded by an explicit per-navigation timeout. The
// interactive path uses navTimeout (SPEC §7); the capture/restore paths use a
// shorter bound so a hostile or slow origin cannot stall session teardown /
// creation (and thus the shared sweeper) for the full 30s.
func navigateWithin(page *rod.Page, allowPrivate bool, rawURL string, timeout time.Duration) (finalURL, title string, err error) {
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

	p := page.Timeout(timeout)
	if err := p.Navigate(normalized); err != nil {
		return normalized, "", err
	}
	if err := p.WaitLoad(); err != nil {
		return normalized, "", err
	}
	info, err := p.Info()
	if err != nil {
		return normalized, "", err
	}
	return info.URL, info.Title, nil
}

// Back, Forward, and Reload drive the history / re-fetch the current page, each
// bounded by navTimeout. Stop aborts in-flight loading immediately (no wait).
func Back(page *rod.Page) error    { return page.Timeout(NavTimeout).NavigateBack() }
func Forward(page *rod.Page) error { return page.Timeout(NavTimeout).NavigateForward() }
func Reload(page *rod.Page) error  { return reloadWithin(page, NavTimeout) }

// reloadWithin is Reload bounded by an explicit timeout (capture/restore use a
// shorter bound than the interactive navTimeout).
func reloadWithin(page *rod.Page, timeout time.Duration) error { return page.Timeout(timeout).Reload() }
func Stop(page *rod.Page) error                                { return page.StopLoading() }
