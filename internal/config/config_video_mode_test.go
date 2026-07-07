package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestVideoModeDefaults proves the shipped adaptive video-mode defaults satisfy
// the hysteresis contract (enter > exit for both fps and area, positive dwells).
func TestVideoModeDefaults(t *testing.T) {
	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil): %v", err)
	}
	s := cfg.Streaming
	if !(s.VideoModeEnterFPS > s.VideoModeExitFPS) {
		t.Errorf("enter fps %v must exceed exit fps %v", s.VideoModeEnterFPS, s.VideoModeExitFPS)
	}
	if !(s.VideoModeEnterArea > s.VideoModeExitArea) {
		t.Errorf("enter area %v must exceed exit area %v", s.VideoModeEnterArea, s.VideoModeExitArea)
	}
	if s.VideoModeEnterDwell <= 0 || s.VideoModeExitDwell <= 0 {
		t.Errorf("dwells must be > 0: enter=%v exit=%v", s.VideoModeEnterDwell, s.VideoModeExitDwell)
	}
}

func writeVMConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ssbp.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// TestVideoModeValidationRejectsInversions proves Load fails loud on a threshold
// that would break hysteresis (enter ≤ exit), an out-of-range area, or a
// non-positive dwell — the fail-loud config discipline.
func TestVideoModeValidationRejectsInversions(t *testing.T) {
	cases := map[string]string{
		"enter fps not above exit":  "streaming:\n  video_mode_enter_fps: 4\n  video_mode_exit_fps: 4\n",
		"enter area not above exit": "streaming:\n  video_mode_enter_area: 0.15\n  video_mode_exit_area: 0.15\n",
		"area above 1":              "streaming:\n  video_mode_enter_area: 1.5\n",
		"negative exit area":        "streaming:\n  video_mode_exit_area: -0.1\n",
		"zero enter dwell":          "streaming:\n  video_mode_enter_dwell: \"0s\"\n",
		"zero exit dwell":           "streaming:\n  video_mode_exit_dwell: \"0s\"\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeVMConfig(t, body)
			if _, err := Load([]string{"--config", path}); err == nil {
				t.Fatalf("Load with %s: want error, got nil", name)
			}
		})
	}
}

// TestVideoModeFlagsOverride proves the CLI flags reach the config.
func TestVideoModeFlagsOverride(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.yaml")
	cfg, err := Load([]string{
		"--config", missing,
		"--video-mode-enter-fps", "12",
		"--video-mode-exit-fps", "3",
		"--video-mode-enter-area", "0.7",
		"--video-mode-exit-area", "0.1",
		"--video-mode-enter-dwell", "800ms",
		"--video-mode-exit-dwell", "1500ms",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	s := cfg.Streaming
	if s.VideoModeEnterFPS != 12 || s.VideoModeExitFPS != 3 || s.VideoModeEnterArea != 0.7 || s.VideoModeExitArea != 0.1 {
		t.Errorf("flag overrides not applied: %+v", s)
	}
}

// TestShippedConfigParses proves the repository's configs/ssbp.yaml (with the new
// video-mode knobs) parses AND passes validation — a shipped-config regression guard.
func TestShippedConfigParses(t *testing.T) {
	path := filepath.Join("..", "..", "configs", "ssbp.yaml")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("shipped config not found at %s: %v", path, err)
	}
	cfg, err := Load([]string{"--config", path})
	if err != nil {
		t.Fatalf("Load(shipped configs/ssbp.yaml): %v", err)
	}
	if cfg.Streaming.VideoModeEnterFPS <= cfg.Streaming.VideoModeExitFPS {
		t.Errorf("shipped config video-mode thresholds invalid: %+v", cfg.Streaming)
	}
}
