package persistence

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// key32 is a deterministic 32-byte key for exact-equality assertions.
func key32() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

// writeFile writes content to a fresh file in the test temp dir, returning path.
func writeFile(t *testing.T, name string, content []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, content, 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return p
}

// TestResolveKeyEnvHex: a valid 32-byte hex value in the env var resolves.
func TestResolveKeyEnvHex(t *testing.T) {
	want := key32()
	t.Setenv(KeyEnvVar, hex.EncodeToString(want))
	got, err := ResolveKey("")
	if err != nil {
		t.Fatalf("ResolveKey: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("key mismatch: got %x want %x", got, want)
	}
}

// TestResolveKeyEnvBase64: a valid 32-byte base64 value in the env var resolves.
func TestResolveKeyEnvBase64(t *testing.T) {
	want := key32()
	t.Setenv(KeyEnvVar, base64.StdEncoding.EncodeToString(want))
	got, err := ResolveKey("")
	if err != nil {
		t.Fatalf("ResolveKey: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("key mismatch: got %x want %x", got, want)
	}
}

// TestResolveKeyEnvInvalidLength: a well-formed but wrong-length env value fails
// closed (nil, error) — never a truncated/expanded key.
func TestResolveKeyEnvInvalidLength(t *testing.T) {
	t.Setenv(KeyEnvVar, hex.EncodeToString(make([]byte, 16))) // 16 bytes != 32
	got, err := ResolveKey("")
	if err == nil {
		t.Fatal("want error for a 16-byte key")
	}
	if got != nil {
		t.Fatalf("want nil key on error, got %x", got)
	}
}

// TestResolveKeyEnvNonDecodable: an env value decodable by no encoding fails
// closed.
func TestResolveKeyEnvNonDecodable(t *testing.T) {
	t.Setenv(KeyEnvVar, "@@@not-decodable@@@")
	got, err := ResolveKey("")
	if err == nil {
		t.Fatal("want error for a non-decodable key")
	}
	if got != nil {
		t.Fatalf("want nil key on error, got %x", got)
	}
}

// TestResolveKeyFileRaw32: a keyFile of exactly 32 raw bytes resolves as-is.
func TestResolveKeyFileRaw32(t *testing.T) {
	t.Setenv(KeyEnvVar, "") // ensure no env source shadows the file
	want := key32()
	p := writeFile(t, "raw.key", want)
	got, err := ResolveKey(p)
	if err != nil {
		t.Fatalf("ResolveKey: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("key mismatch: got %x want %x", got, want)
	}
}

// TestResolveKeyFileHexText: a keyFile holding hex text (with trailing newline)
// resolves. 64 hex chars (+\n) is not 32 bytes, so it takes the decode path.
func TestResolveKeyFileHexText(t *testing.T) {
	t.Setenv(KeyEnvVar, "")
	want := key32()
	p := writeFile(t, "hex.key", []byte(hex.EncodeToString(want)+"\n"))
	got, err := ResolveKey(p)
	if err != nil {
		t.Fatalf("ResolveKey: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("key mismatch: got %x want %x", got, want)
	}
}

// TestResolveKeyFileBase64Text: a keyFile holding base64 text resolves.
func TestResolveKeyFileBase64Text(t *testing.T) {
	t.Setenv(KeyEnvVar, "")
	want := key32()
	p := writeFile(t, "b64.key", []byte(base64.StdEncoding.EncodeToString(want)+"\n"))
	got, err := ResolveKey(p)
	if err != nil {
		t.Fatalf("ResolveKey: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("key mismatch: got %x want %x", got, want)
	}
}

// TestResolveKeyFileWrongLength: a keyFile that is neither 32 raw bytes nor
// decodes to 32 fails closed.
func TestResolveKeyFileWrongLength(t *testing.T) {
	t.Setenv(KeyEnvVar, "")
	p := writeFile(t, "short.key", []byte("deadbeef")) // 8 bytes; hex->4 bytes
	got, err := ResolveKey(p)
	if err == nil {
		t.Fatal("want error for a wrong-length key file")
	}
	if got != nil {
		t.Fatalf("want nil key on error, got %x", got)
	}
}

// TestResolveKeyFileMissing: a configured-but-absent keyFile fails closed.
func TestResolveKeyFileMissing(t *testing.T) {
	t.Setenv(KeyEnvVar, "")
	p := filepath.Join(t.TempDir(), "does-not-exist.key")
	got, err := ResolveKey(p)
	if err == nil {
		t.Fatal("want error for a missing key file")
	}
	if got != nil {
		t.Fatalf("want nil key on error, got %x", got)
	}
}

// TestResolveKeyNoSource: no env and no keyFile -> (nil, nil) = persistence off.
func TestResolveKeyNoSource(t *testing.T) {
	t.Setenv(KeyEnvVar, "")
	got, err := ResolveKey("")
	if err != nil {
		t.Fatalf("no source must not error, got %v", err)
	}
	if got != nil {
		t.Fatalf("no source must return a nil key, got %x", got)
	}
}

// TestResolveKeyEnvPrecedence: the env var wins over a (valid, different) keyFile.
func TestResolveKeyEnvPrecedence(t *testing.T) {
	envKey := key32()
	fileKey := make([]byte, 32)
	for i := range fileKey {
		fileKey[i] = byte(255 - i) // distinct from envKey
	}
	t.Setenv(KeyEnvVar, hex.EncodeToString(envKey))
	p := writeFile(t, "file.key", fileKey)

	got, err := ResolveKey(p)
	if err != nil {
		t.Fatalf("ResolveKey: %v", err)
	}
	if !bytes.Equal(got, envKey) {
		t.Fatalf("env var must take precedence: got %x want %x", got, envKey)
	}
	if bytes.Equal(got, fileKey) {
		t.Fatal("keyFile was used despite env precedence")
	}
}
