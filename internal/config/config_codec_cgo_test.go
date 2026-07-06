//go:build cgo

package config

import (
	"path/filepath"
	"testing"
)

// TestCodecWebpAcceptedUnderCgo proves that in the default (cgo) build the webp
// codec is available, so --codec webp loads cleanly (CODEC-01/03).
func TestCodecWebpAcceptedUnderCgo(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	cfg, err := Load([]string{"--config", missing, "--codec", "webp"})
	if err != nil {
		t.Fatalf("Load(--codec webp) under cgo: %v", err)
	}
	if cfg.Streaming.Format != "webp" {
		t.Errorf("Format = %q, want webp", cfg.Streaming.Format)
	}
}
