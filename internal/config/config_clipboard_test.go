package config

import (
	"path/filepath"
	"testing"
)

// TestClipboardEnabledDefaultTrue proves CLIP-03's default-on posture: absent any
// config the clipboard knob is enabled.
func TestClipboardEnabledDefaultTrue(t *testing.T) {
	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil): %v", err)
	}
	if !cfg.Clipboard.Enabled {
		t.Error("Clipboard.Enabled = false, want true (CLIP-03 default on)")
	}
}

// TestClipboardEffectiveRule proves the D-27-clip04-fork Option 1 effective rule:
// clipboard is EFFECTIVE only when the operator knob is on AND isolation is
// "process" (per-process buffers, proven isolated by CLIP-04). Under the default
// "shared" isolation, or when disabled, it is inert.
func TestClipboardEffectiveRule(t *testing.T) {
	cases := []struct {
		enabled   bool
		isolation string
		want      bool
	}{
		{true, "process", true},
		{true, "shared", false},
		{false, "process", false},
		{false, "shared", false},
	}
	for _, c := range cases {
		cfg := Defaults()
		cfg.Clipboard.Enabled = c.enabled
		cfg.Browser.Isolation = c.isolation
		if got := cfg.ClipboardEffective(); got != c.want {
			t.Errorf("ClipboardEffective(enabled=%v, isolation=%q) = %v, want %v",
				c.enabled, c.isolation, got, c.want)
		}
	}
}

// TestClipboardFlagDisables proves --clipboard=false turns the knob off (the flag
// default is true, so only an explicit false overrides).
func TestClipboardFlagDisables(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.yaml")
	cfg, err := Load([]string{"--config", missing, "--clipboard=false"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Clipboard.Enabled {
		t.Error("Clipboard.Enabled = true after --clipboard=false, want false")
	}
}

// TestClipboardYAMLDisables proves clipboard.enabled: false via YAML disables it.
func TestClipboardYAMLDisables(t *testing.T) {
	path := writeConfig(t, "clipboard:\n  enabled: false\n")
	cfg, err := Load([]string{"--config", path})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Clipboard.Enabled {
		t.Error("Clipboard.Enabled = true after yaml clipboard.enabled:false, want false")
	}
}
