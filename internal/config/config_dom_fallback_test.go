package config

import (
	"path/filepath"
	"testing"
)

// TestDomFallbackDefaultTrue proves the HYBRID-03 automatic content-class DOM→pixel
// fallback is ON by default (the v7.0 fail-safe posture): absent any config the knob
// is enabled.
func TestDomFallbackDefaultTrue(t *testing.T) {
	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil): %v", err)
	}
	if !cfg.Streaming.DomFallback {
		t.Error("Streaming.DomFallback = false, want true (v7.0 fail-safe default on)")
	}
}

// TestDomFallbackFlagDisables proves --dom-fallback=false turns the automatic
// content-class fallback off (the flag default is true, so only an explicit false
// overrides).
func TestDomFallbackFlagDisables(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.yaml")
	cfg, err := Load([]string{"--config", missing, "--dom-fallback=false"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Streaming.DomFallback {
		t.Error("Streaming.DomFallback = true after --dom-fallback=false, want false")
	}
}

// TestDomFallbackYAMLDisables proves streaming.dom_fallback: false via YAML disables it.
func TestDomFallbackYAMLDisables(t *testing.T) {
	path := writeConfig(t, "streaming:\n  dom_fallback: false\n")
	cfg, err := Load([]string{"--config", path})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Streaming.DomFallback {
		t.Error("Streaming.DomFallback = true after yaml streaming.dom_fallback:false, want false")
	}
}
