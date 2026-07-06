package persistence

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
)

// KeyEnvVar is the environment variable holding the AES-256 persistence key
// (out-of-band, PSEC-02): 32 bytes encoded as hex or base64.
const KeyEnvVar = "GLASSGATE_PERSIST_KEY"

// ResolveKey resolves the 32-byte AES-256 key out-of-band. The env var takes
// precedence over keyFile. It returns:
//   - (key, nil)   a valid 32-byte key was found — persistence ON;
//   - (nil, nil)   NO source is configured — persistence OFF (the default posture);
//   - (nil, error) a source IS configured but invalid — the caller MUST fail closed
//     (persistence disabled, never a plaintext write).
//
// The key is never returned to, or derivable from, the store or any log.
func ResolveKey(keyFile string) ([]byte, error) {
	if v := strings.TrimSpace(os.Getenv(KeyEnvVar)); v != "" {
		key, err := decodeKey(v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", KeyEnvVar, err)
		}
		return key, nil
	}
	if keyFile != "" {
		raw, err := os.ReadFile(keyFile)
		if err != nil {
			return nil, fmt.Errorf("read key file %s: %w", keyFile, err)
		}
		if len(raw) == 32 { // raw 32-byte key file
			return raw, nil
		}
		key, err := decodeKey(strings.TrimSpace(string(raw)))
		if err != nil {
			return nil, fmt.Errorf("key file %s: %w", keyFile, err)
		}
		return key, nil
	}
	return nil, nil // no source -> persistence off
}

// decodeKey decodes a hex or base64 (std or raw-url) string into exactly 32 bytes.
func decodeKey(s string) ([]byte, error) {
	if b, err := hex.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil && len(b) == 32 {
		return b, nil
	}
	return nil, fmt.Errorf("key must decode (hex or base64) to exactly 32 bytes")
}
