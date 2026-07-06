// Package browserstate holds the serializable, credential-bearing per-session
// browser state (v3.0 persistence): all-origin cookies + per-origin localStorage.
//
// It is deliberately a standalone, rod-free package (it imports only
// github.com/go-rod/rod/lib/proto, a types-only package — no Chromium) so the
// Phase-18 encrypted SQLite store can serialize/encrypt a BrowserState WITHOUT
// depending on the full internal/browser (rod/Chromium) surface. The capture and
// restore FUNCTIONS that produce/consume this type live in internal/browser
// (rod-centric, research/ARCHITECTURE §2.6).
package browserstate

import "github.com/go-rod/rod/lib/proto"

// BrowserState is one session's persistable browser state. It is
// credential-bearing (auth cookies + localStorage) and MUST be encrypted at rest
// (Phase 18) and never exposed to the client or logged.
type BrowserState struct {
	// Cookies is the all-origin cookie jar in the settable NetworkCookieParam
	// form (a full round-trip of Name/Value/Domain/Path/Secure/SameSite/
	// HTTPOnly/Expires/...). Session cookies (no expiry) carry a zero Expires.
	Cookies []*proto.NetworkCookieParam `json:"cookies"`

	// LocalStorage maps an origin (scheme://host[:port]) to that origin's
	// localStorage key→value map. Per-origin because localStorage is
	// origin-partitioned; the origins come from the session's visited-origins
	// list (ISO-04).
	LocalStorage map[string]map[string]string `json:"local_storage"`
}

// IsEmpty reports whether the state carries nothing worth persisting/restoring.
func (s *BrowserState) IsEmpty() bool {
	if s == nil {
		return true
	}
	if len(s.Cookies) > 0 {
		return false
	}
	for _, kv := range s.LocalStorage {
		if len(kv) > 0 {
			return false
		}
	}
	return true
}
