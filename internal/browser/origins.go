package browser

import (
	"net/url"
	"sync"
)

// OriginTracker records the ordered, de-duplicated set of origins whose
// documents a session loaded (ISO-04). It is populated by the per-page SSRF
// guard on every allowed navigation (Document-type) request — top-level
// navigations, redirect landings, and framed documents — which is the one
// per-request seam already running in both isolation modes (the guard is
// page/target-scoped, so origin-tracking is identical for a dedicated process
// and an incognito context).
//
// The list is the PRECONDITION for per-origin capture/restore (STATE-01/03,
// Phase 16): localStorage is per-origin, so capture must iterate every origin
// the session touched, not just the current page's. An origin with no
// localStorage yields an empty map at capture time — harmless. The tracker never
// misses a top-level origin (the requirement's intent); it may also include
// framed-document origins, a benign superset addressed by the Phase-19 threat
// model (which origins' storage is persisted).
type OriginTracker struct {
	mu    sync.Mutex
	seen  map[string]struct{}
	order []string
}

func newOriginTracker() *OriginTracker {
	return &OriginTracker{seen: make(map[string]struct{})}
}

// Record extracts the origin (scheme://host[:port]) from rawURL and appends it
// if not already present. Non-http(s) or unparseable URLs are ignored (the SSRF
// guard already fails non-http(s) schemes before this is called). Safe for
// concurrent use — the guard router runs on its own goroutine.
func (o *OriginTracker) Record(rawURL string) {
	origin := originOf(rawURL)
	if origin == "" {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, ok := o.seen[origin]; ok {
		return
	}
	o.seen[origin] = struct{}{}
	o.order = append(o.order, origin)
}

// List returns a copy of the visited origins in first-seen order.
func (o *OriginTracker) List() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]string, len(o.order))
	copy(out, o.order)
	return out
}

// originOf returns the scheme://host[:port] origin of rawURL, or "" if it is not
// an http(s) URL with a host.
func originOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
