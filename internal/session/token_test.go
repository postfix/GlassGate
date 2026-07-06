package session

import (
	"encoding/base64"
	"strings"
	"testing"
)

// TestNewRestoreTokenFormat: the token has the "rt_" prefix and its body is
// base64url that decodes to exactly 32 bytes of entropy (PSEC-04 / STORE-02).
func TestNewRestoreTokenFormat(t *testing.T) {
	tok := newRestoreToken()
	if !strings.HasPrefix(tok, "rt_") {
		t.Fatalf("token missing rt_ prefix: %q", tok)
	}
	body := strings.TrimPrefix(tok, "rt_")
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("token body is not base64url: %v (%q)", err, body)
	}
	if len(raw) != 32 {
		t.Fatalf("token decodes to %d bytes, want 32 (256 bits)", len(raw))
	}
}

// TestNewRestoreTokenUniqueness: 1000 freshly-minted tokens are all distinct
// (crypto/rand entropy, no timestamp component).
func TestNewRestoreTokenUniqueness(t *testing.T) {
	const n = 1000
	seen := make(map[string]struct{}, n)
	for i := range n {
		tok := newRestoreToken()
		if _, dup := seen[tok]; dup {
			t.Fatalf("duplicate token at iteration %d: %q", i, tok)
		}
		seen[tok] = struct{}{}
	}
}
