//go:build !cgo

package config

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestCodecWebpRejectedWithoutCgo proves a CGO_ENABLED=0 build fails loud when
// webp is requested (CODEC-03): webp is not registered, so config Load must error
// with a cgo-build hint rather than silently degrading to jpeg.
func TestCodecWebpRejectedWithoutCgo(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	_, err := Load([]string{"--config", missing, "--codec", "webp"})
	if err == nil {
		t.Fatal("Load(--codec webp) without cgo: want error, got nil")
	}
	if !strings.Contains(err.Error(), "cgo") {
		t.Errorf("error %q should mention the cgo requirement", err)
	}
}
