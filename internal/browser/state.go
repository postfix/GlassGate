package browser

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/browserstate"
)

// Capture/restore path timeouts (F1): shorter than the interactive navTimeout so
// a hostile or slow origin cannot stall session teardown/creation — and thus the
// shared sweeper. The localStorage Evals run in the renderer (which an attacker-
// controlled page can hang), so they MUST be bounded; the total budget caps a
// many-origin session's teardown/restore wall-clock.
var (
	evalTimeout       = 5 * time.Second  // per localStorage read/write Eval
	captureNavTimeout = 8 * time.Second  // per-origin navigate/reload in capture/restore
	captureBudget     = 20 * time.Second // total wall-clock budget across all origins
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

	deadline := time.Now().Add(captureBudget)
	for _, origin := range origins {
		if page == nil {
			break
		}
		if time.Now().After(deadline) {
			logWarn(log, "capture budget exceeded; remaining origins skipped", origin, fmt.Errorf("budget %s", captureBudget))
			break
		}
		if _, _, err := navigateWithin(page, allowPrivate, origin, captureNavTimeout); err != nil {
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

	deadline := time.Now().Add(captureBudget)
	for origin, items := range state.LocalStorage {
		if page == nil || len(items) == 0 {
			continue
		}
		if time.Now().After(deadline) {
			logWarn(log, "restore budget exceeded; remaining origins skipped", origin, fmt.Errorf("budget %s", captureBudget))
			break
		}
		if _, _, err := navigateWithin(page, allowPrivate, origin, captureNavTimeout); err != nil {
			logWarn(log, "restore navigate origin blocked/failed", origin, err)
			continue
		}
		if err := writeLocalStorage(page, items); err != nil {
			logWarn(log, "restore write localStorage failed", origin, err)
			continue
		}
		if err := reloadWithin(page, captureNavTimeout); err != nil {
			logWarn(log, "restore reload failed", origin, err)
			continue
		}
	}
	return nil
}

// readLocalStorage returns the current page origin's localStorage as a key→value
// map via a single Eval. The page MUST be on the target origin (not about:blank).
func readLocalStorage(page *rod.Page) (map[string]string, error) {
	res, err := page.Timeout(evalTimeout).Eval(`() => {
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
	_, err := page.Timeout(evalTimeout).Eval(`(data) => {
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

// SnapshotLive captures a session's state WITHOUT navigating — for the periodic
// snapshot of a LIVE session (STATE-02), which must not disrupt the user. Cookies
// come from the context-scoped GetCookies (all-origin, reliable live); per-origin
// localStorage comes from DOMStorage.getDOMStorageItems keyed by securityOrigin
// (no navigation). Fidelity note vs the teardown Capture (navigate-per-origin):
// this reads only what the context's storage backend holds for each origin at
// snapshot time. A crash loses at most the last snapshot (last-snapshot-wins).
func SnapshotLive(b *rod.Browser, page *rod.Page, origins []string, log *slog.Logger) (*browserstate.BrowserState, error) {
	if b == nil {
		return nil, fmt.Errorf("nil browser")
	}
	state := &browserstate.BrowserState{LocalStorage: make(map[string]map[string]string)}

	cookies, err := b.GetCookies()
	if err != nil {
		return nil, fmt.Errorf("get cookies: %w", err)
	}
	state.Cookies = toCookieParams(cookies)

	if page == nil {
		return state, nil
	}
	// DOMStorage must be enabled on the page's target session before
	// getDOMStorageItems. Enable is idempotent; a failure degrades to a
	// cookies-only snapshot (still crash-useful for auth).
	if err := (proto.DOMStorageEnable{}).Call(page); err != nil {
		logWarn(log, "snapshot enable DOMStorage failed", "", err)
		return state, nil
	}
	for _, origin := range origins {
		res, err := (proto.DOMStorageGetDOMStorageItems{
			StorageID: &proto.DOMStorageStorageID{SecurityOrigin: origin, IsLocalStorage: true},
		}).Call(page)
		if err != nil {
			logWarn(log, "snapshot getDOMStorageItems failed", origin, err)
			continue
		}
		if items := entriesToMap(res.Entries); len(items) > 0 {
			state.LocalStorage[origin] = items
		}
	}
	return state, nil
}

// entriesToMap flattens DOMStorage [key, value] pairs into a map.
func entriesToMap(entries []proto.DOMStorageItem) map[string]string {
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		if len(e) >= 2 {
			out[e[0]] = e[1]
		}
	}
	return out
}
