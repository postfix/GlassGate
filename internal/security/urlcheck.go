// Package security holds GlassGate's pure, table-testable safety checks: URL
// normalization + scheme allow-listing (urlcheck.go) and private/loopback/
// link-local/metadata IP classification (privateip.go). It carries no browser or
// session knowledge; internal/browser installs these checks into the Rod hijack
// request path (SPEC §15, research/PITFALLS Pitfall 6, decision D3-ssrf) so the
// BROWSER's requests — not the Go process's — are gated, and the session/WS layer
// pre-checks navigations for a clean client error.
package security

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Normalization errors. Callers can errors.Is against these to distinguish an
// empty/garbage URL from a disallowed scheme when surfacing a navigation_error.
var (
	ErrEmptyURL         = errors.New("empty url")
	ErrControlChar      = errors.New("url contains control characters")
	ErrDisallowedScheme = errors.New("disallowed url scheme")
	ErrNoHost           = errors.New("url has no host")
)

// schemeRe matches a leading RFC-3986 scheme token ("http", "chrome-extension",
// …) up to and including its ':'. A bare "host:port" ("localhost:8080") also
// matches this shape, so Normalize only treats the token as a real scheme when
// it is either followed by "//" (hierarchical) or is one of the known opaque
// schemes we explicitly reject; otherwise it is a host:port and gets https://.
var schemeRe = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.\-]*):`)

// opaqueSchemes are the non-hierarchical (no "//") schemes we explicitly reject
// (SPEC §12.1). "about" is included; the exact literal about:blank is allowed and
// is special-cased before this map is consulted.
var opaqueSchemes = map[string]bool{
	"about": true, "javascript": true, "data": true, "file": true,
	"ftp": true, "chrome": true, "chrome-extension": true, "devtools": true,
	"mailto": true, "blob": true, "ws": true, "wss": true,
}

// Normalize trims raw, rejects empty/control-char input, prepends "https://"
// when no scheme is present (SPEC §15: "example.com" -> "https://example.com"),
// and returns the parsed URL string — but only for http/https targets (plus the
// exact literal "about:blank"). Every other scheme (file/ftp/data/javascript/
// chrome/chrome-extension/devtools/about≠blank) is a typed ErrDisallowedScheme.
//
// This is the SPEC §12.1/§15 pre-navigation gate. It is necessary but NOT
// sufficient for SSRF: the hijack IP guard (privateip.go, installed into the Rod
// request path) is the real boundary, because Chromium — not this process —
// makes the network request (research/PITFALLS Pitfall 6).
func Normalize(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ErrEmptyURL
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return "", ErrControlChar
		}
	}
	// about:blank is the one non-http(s) target we allow (SPEC §12.1).
	if strings.EqualFold(s, "about:blank") {
		return "about:blank", nil
	}

	if m := schemeRe.FindStringSubmatch(s); m == nil {
		// No scheme token at all ("example.com", "example.com/path") -> https.
		s = "https://" + s
	} else {
		scheme := strings.ToLower(m[1])
		rest := s[len(m[0]):]
		switch {
		case strings.HasPrefix(rest, "//"):
			// Hierarchical scheme://… — must be http or https.
			if scheme != "http" && scheme != "https" {
				return "", fmt.Errorf("%w: %q", ErrDisallowedScheme, scheme)
			}
		case opaqueSchemes[scheme]:
			// Opaque scheme:opaque we reject (javascript:, data:, about:config…).
			return "", fmt.Errorf("%w: %q", ErrDisallowedScheme, scheme)
		default:
			// Not a recognized scheme and no "//": really a host:port(/path),
			// e.g. "localhost:8080" — prepend https.
			s = "https://" + s
		}
	}

	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("parse url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%w: %q", ErrDisallowedScheme, u.Scheme)
	}
	if u.Host == "" {
		return "", ErrNoHost
	}
	return u.String(), nil
}
