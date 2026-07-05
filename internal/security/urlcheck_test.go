package security

import (
	"errors"
	"testing"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr error
	}{
		// Bare host gets https:// (SPEC §15).
		{"bare host", "example.com", "https://example.com", nil},
		{"bare host with path", "example.com/a/b", "https://example.com/a/b", nil},
		{"host:port", "localhost:8080", "https://localhost:8080", nil},
		{"ipv4:port bare", "127.0.0.1:9000", "https://127.0.0.1:9000", nil},
		{"trims whitespace", "   example.com  ", "https://example.com", nil},
		{"keeps http", "http://example.com", "http://example.com", nil},
		{"keeps https", "https://example.com/x?y=1", "https://example.com/x?y=1", nil},
		{"uppercases scheme normalized", "HTTP://Example.com", "http://Example.com", nil},
		{"about:blank allowed", "about:blank", "about:blank", nil},
		{"about:blank case-insensitive", "ABOUT:BLANK", "about:blank", nil},

		// Empty / control chars.
		{"empty", "", "", ErrEmptyURL},
		{"whitespace only", "   ", "", ErrEmptyURL},
		{"embedded newline", "http://exa\nmple.com", "", ErrControlChar},
		{"embedded tab", "http://exa\tmple.com", "", ErrControlChar},
		{"embedded null", "http://x\x00y", "", ErrControlChar},

		// Disallowed schemes (SPEC §12.1).
		{"file", "file:///etc/passwd", "", ErrDisallowedScheme},
		{"ftp", "ftp://host/x", "", ErrDisallowedScheme},
		{"data", "data:text/html,<h1>x</h1>", "", ErrDisallowedScheme},
		{"javascript", "javascript:alert(1)", "", ErrDisallowedScheme},
		{"chrome", "chrome://settings", "", ErrDisallowedScheme},
		{"chrome-extension", "chrome-extension://abc/x.html", "", ErrDisallowedScheme},
		{"devtools", "devtools://devtools/bundled/x", "", ErrDisallowedScheme},
		{"about not blank", "about:config", "", ErrDisallowedScheme},
		{"ws", "ws://host/socket", "", ErrDisallowedScheme},

		// No host after scheme.
		{"http no host", "http://", "", ErrNoHost},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Normalize(tc.in)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Normalize(%q) err = %v, want %v", tc.in, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Normalize(%q) unexpected err: %v", tc.in, err)
			}
			if got != tc.want {
				t.Errorf("Normalize(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
