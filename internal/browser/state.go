package browser

import (
	"fmt"
	"log/slog"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/browserstate"
)

// Capture reads a session's persistable browser state (STATE-01): the all-origin
// cookie jar (context-scoped via Browser.GetCookies) converted to the settable
// NetworkCookieParam form, plus per-origin localStorage read by navigating the
// page to each visited origin (ISO-04) in turn.
//
// It is best-effort per origin: a navigation or localStorage read that fails
// (e.g. an origin now blocked by the SSRF guard, or unreachable) is logged and
// skipped — a partial capture beats none. Cookies are all-or-nothing (one CDP
// call). b MUST be the session's context-scoped handle so GetCookies is scoped
// to that incognito context. Navigating per origin mutates page, so callers use
// Capture on a teardown path (the user is gone), not mid-session.
func Capture(b *rod.Browser, page *rod.Page, allowPrivate bool, origins []string, log *slog.Logger) (*browserstate.BrowserState, error) {
	if b == nil {
		return nil, fmt.Errorf("nil browser")
	}
	state := &browserstate.BrowserState{LocalStorage: make(map[string]map[string]string)}

	cookies, err := b.GetCookies()
	if err != nil {
		return nil, fmt.Errorf("get cookies: %w", err)
	}
	state.Cookies = toCookieParams(cookies)

	for _, origin := range origins {
		if page == nil {
			break
		}
		if _, _, err := Navigate(page, allowPrivate, origin); err != nil {
			logWarn(log, "capture navigate origin failed", origin, err)
			continue
		}
		items, err := readLocalStorage(page)
		if err != nil {
			logWarn(log, "capture read localStorage failed", origin, err)
			continue
		}
		if len(items) > 0 {
			state.LocalStorage[origin] = items
		}
	}
	return state, nil
}

// Restore injects a captured BrowserState into a fresh session (STATE-03),
// BEFORE the kiosk start-url navigation. Ordering is load-bearing:
//  1. SetCookies FIRST, before any navigation (so an origin's first load carries them).
//  2. For each persisted origin: navigate to it (Chrome refuses localStorage on
//     about:blank), inject that origin's localStorage, then reload so the app
//     observes it on a fresh load.
//
// Restore HONORS the SSRF guard (D16-2): navigation goes through browser.Navigate,
// so a persisted origin that now resolves to a blocked target is rejected and
// skipped — not bypassed. It is best-effort per origin (a blocked/failed origin is
// logged + skipped, never fatal); cookies are all-or-nothing. b MUST be the fresh
// session's context-scoped handle. A nil/empty state is a no-op (clean new session).
func Restore(b *rod.Browser, page *rod.Page, allowPrivate bool, state *browserstate.BrowserState, log *slog.Logger) error {
	if b == nil {
		return fmt.Errorf("nil browser")
	}
	if state.IsEmpty() {
		return nil
	}

	if len(state.Cookies) > 0 {
		if err := b.SetCookies(state.Cookies); err != nil {
			return fmt.Errorf("set cookies: %w", err)
		}
	}

	for origin, items := range state.LocalStorage {
		if page == nil || len(items) == 0 {
			continue
		}
		if _, _, err := Navigate(page, allowPrivate, origin); err != nil {
			logWarn(log, "restore navigate origin blocked/failed", origin, err)
			continue
		}
		if err := writeLocalStorage(page, items); err != nil {
			logWarn(log, "restore write localStorage failed", origin, err)
			continue
		}
		if err := Reload(page); err != nil {
			logWarn(log, "restore reload failed", origin, err)
			continue
		}
	}
	return nil
}

// readLocalStorage returns the current page origin's localStorage as a key→value
// map via a single Eval. The page MUST be on the target origin (not about:blank).
func readLocalStorage(page *rod.Page) (map[string]string, error) {
	res, err := page.Eval(`() => {
		const items = {};
		for (let i = 0; i < localStorage.length; i++) {
			const k = localStorage.key(i);
			items[k] = localStorage.getItem(k);
		}
		return items;
	}`)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	if err := res.Value.Unmarshal(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// writeLocalStorage sets each key→value into the current page origin's
// localStorage via a single Eval. The page MUST be on the target origin.
func writeLocalStorage(page *rod.Page, items map[string]string) error {
	_, err := page.Eval(`(data) => {
		for (const k in data) { localStorage.setItem(k, data[k]); }
	}`, items)
	return err
}

// toCookieParams converts the read-only NetworkCookie form (from GetCookies) into
// the settable NetworkCookieParam form (for SetCookies), preserving the fidelity
// fields STATE-01 requires: Secure, SameSite, HTTPOnly, and expiry. A session
// cookie (no expiry) is round-tripped with Expires left unset (NetworkCookieParam
// treats an unset Expires as a session cookie).
func toCookieParams(cookies []*proto.NetworkCookie) []*proto.NetworkCookieParam {
	out := make([]*proto.NetworkCookieParam, 0, len(cookies))
	for _, c := range cookies {
		if c == nil {
			continue
		}
		p := &proto.NetworkCookieParam{
			Name:         c.Name,
			Value:        c.Value,
			Domain:       c.Domain,
			Path:         c.Path,
			Secure:       c.Secure,
			HTTPOnly:     c.HTTPOnly,
			SameSite:     c.SameSite,
			Priority:     c.Priority,
			SameParty:    c.SameParty,
			SourceScheme: c.SourceScheme,
			PartitionKey: c.PartitionKey,
		}
		if !c.Session {
			p.Expires = c.Expires // persistent cookie: keep its expiry
		}
		if c.SourcePort > 0 { // valid port; omit -1/unspecified so Chromium derives it
			sp := c.SourcePort
			p.SourcePort = &sp
		}
		out = append(out, p)
	}
	return out
}

func logWarn(log *slog.Logger, msg, origin string, err error) {
	if log != nil {
		log.Warn(msg, slog.String("origin", origin), slog.String("err", err.Error()))
	}
}
