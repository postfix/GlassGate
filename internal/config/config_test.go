package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaults(t *testing.T) {
	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil): %v", err)
	}
	if got := cfg.Server.ListenAddr; got != "127.0.0.1:8080" {
		t.Errorf("ListenAddr = %q, want 127.0.0.1:8080", got)
	}
	if got := time.Duration(cfg.Sessions.IdleTimeout); got != 10*time.Minute {
		t.Errorf("IdleTimeout = %v, want 10m", got)
	}
	if got := time.Duration(cfg.Sessions.AbsoluteTimeout); got != 60*time.Minute {
		t.Errorf("AbsoluteTimeout = %v, want 60m", got)
	}
	if got := time.Duration(cfg.Sessions.DisconnectGrace); got != 30*time.Second {
		t.Errorf("DisconnectGrace = %v, want 30s", got)
	}
	if cfg.Security.AllowPrivateTargets {
		t.Error("AllowPrivateTargets = true, want false")
	}
	if got := cfg.Security.AllowedSchemes; len(got) != 2 || got[0] != "http" || got[1] != "https" {
		t.Errorf("AllowedSchemes = %v, want [http https]", got)
	}
	if got := cfg.Browser.DefaultWidth; got != 1366 {
		t.Errorf("DefaultWidth = %d, want 1366", got)
	}
}

// writeConfig writes a YAML file into a temp dir and returns its path.
func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ssbp.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestYAMLOverridesDefaults(t *testing.T) {
	path := writeConfig(t, `
server:
  listen_addr: "0.0.0.0:9999"
sessions:
  idle_timeout: "5m"
security:
  allow_private_targets: true
  allowed_schemes:
    - "https"
`)
	cfg, err := Load([]string{"--config", path})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Server.ListenAddr; got != "0.0.0.0:9999" {
		t.Errorf("ListenAddr = %q, want 0.0.0.0:9999 (YAML override)", got)
	}
	if got := time.Duration(cfg.Sessions.IdleTimeout); got != 5*time.Minute {
		t.Errorf("IdleTimeout = %v, want 5m (YAML override)", got)
	}
	if !cfg.Security.AllowPrivateTargets {
		t.Error("AllowPrivateTargets = false, want true (YAML override)")
	}
	if got := cfg.Security.AllowedSchemes; len(got) != 1 || got[0] != "https" {
		t.Errorf("AllowedSchemes = %v, want [https] (YAML override)", got)
	}
	// A field absent from YAML must retain its default.
	if got := time.Duration(cfg.Sessions.AbsoluteTimeout); got != 60*time.Minute {
		t.Errorf("AbsoluteTimeout = %v, want 60m (default retained)", got)
	}
	if got := cfg.Browser.ChromiumPath; got != "/usr/bin/chromium" {
		t.Errorf("ChromiumPath = %q, want /usr/bin/chromium (default retained)", got)
	}
}

func TestFlagOverridesYAML(t *testing.T) {
	path := writeConfig(t, `
server:
  listen_addr: "0.0.0.0:9999"
browser:
  chromium_path: "/opt/chrome"
security:
  allow_private_targets: false
`)
	cfg, err := Load([]string{
		"--config", path,
		"--listen", "127.0.0.1:7000",
		"--chromium", "/usr/bin/google-chrome",
		"--allow-private-targets",
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Server.ListenAddr; got != "127.0.0.1:7000" {
		t.Errorf("ListenAddr = %q, want 127.0.0.1:7000 (flag override)", got)
	}
	if got := cfg.Browser.ChromiumPath; got != "/usr/bin/google-chrome" {
		t.Errorf("ChromiumPath = %q, want /usr/bin/google-chrome (flag override)", got)
	}
	if !cfg.Security.AllowPrivateTargets {
		t.Error("AllowPrivateTargets = false, want true (flag override beats YAML false)")
	}
}

func TestAbsentConfigFileIsDefaults(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	cfg, err := Load([]string{"--config", missing})
	if err != nil {
		t.Fatalf("Load with missing config: %v", err)
	}
	if got := cfg.Server.ListenAddr; got != "127.0.0.1:8080" {
		t.Errorf("ListenAddr = %q, want default 127.0.0.1:8080", got)
	}
}

func TestBadDurationIsError(t *testing.T) {
	path := writeConfig(t, "sessions:\n  idle_timeout: \"not-a-duration\"\n")
	if _, err := Load([]string{"--config", path}); err == nil {
		t.Fatal("Load with invalid duration: want error, got nil")
	}
}

func TestMetricsDefaultOff(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	cfg, err := Load([]string{"--config", missing})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Metrics.Enabled {
		t.Error("Metrics.Enabled = true, want false by default")
	}
}

func TestMetricsFlagEnables(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	cfg, err := Load([]string{"--config", missing, "--metrics"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Metrics.Enabled {
		t.Error("Metrics.Enabled = false, want true with --metrics")
	}
}

func TestMetricsYAMLEnables(t *testing.T) {
	path := writeConfig(t, "metrics:\n  enabled: true\n")
	cfg, err := Load([]string{"--config", path})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Metrics.Enabled {
		t.Error("Metrics.Enabled = false, want true from YAML")
	}
}

func TestTransportDefaultWSBinary(t *testing.T) {
	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil): %v", err)
	}
	if got := cfg.Streaming.Transport; got != "ws-binary" {
		t.Errorf("Transport = %q, want ws-binary by default (v4.1 default; supersedes D-v4.0-transport-default)", got)
	}
}

func TestTransportYAMLOverridesDefault(t *testing.T) {
	path := writeConfig(t, "streaming:\n  transport: \"ws-binary\"\n")
	cfg, err := Load([]string{"--config", path})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Streaming.Transport; got != "ws-binary" {
		t.Errorf("Transport = %q, want ws-binary (YAML override)", got)
	}
}

func TestTransportFlagOverridesYAML(t *testing.T) {
	path := writeConfig(t, "streaming:\n  transport: \"ws-base64\"\n")
	cfg, err := Load([]string{"--config", path, "--transport", "ws-binary"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.Streaming.Transport; got != "ws-binary" {
		t.Errorf("Transport = %q, want ws-binary (flag beats YAML)", got)
	}
}

func TestValidTransportModesAccepted(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	for _, mode := range []string{"auto", "ws-binary", "ws-base64"} {
		cfg, err := Load([]string{"--config", missing, "--transport", mode})
		if err != nil {
			t.Fatalf("Load(--transport %s): %v", mode, err)
		}
		if cfg.Streaming.Transport != mode {
			t.Errorf("Transport = %q, want %q", cfg.Streaming.Transport, mode)
		}
	}
}

func TestInvalidTransportIsError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	if _, err := Load([]string{"--config", missing, "--transport", "ws-binry"}); err == nil {
		t.Fatal("Load with invalid --transport: want error, got nil")
	}
}

func TestValidCodecAccepted(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	cfg, err := Load([]string{"--config", missing, "--codec", "jpeg"})
	if err != nil {
		t.Fatalf("Load(--codec jpeg): %v", err)
	}
	if cfg.Streaming.Format != "jpeg" {
		t.Errorf("Format = %q, want jpeg", cfg.Streaming.Format)
	}
}

func TestInvalidCodecIsError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	if _, err := Load([]string{"--config", missing, "--codec", "gif"}); err == nil {
		t.Fatal("Load with invalid --codec: want error, got nil")
	}
}

func TestQualityAndMaxFPSFlags(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	cfg, err := Load([]string{"--config", missing, "--quality", "42", "--max-fps", "24"})
	if err != nil {
		t.Fatalf("Load(--quality --max-fps): %v", err)
	}
	if cfg.Streaming.Quality != 42 {
		t.Errorf("Quality = %d, want 42", cfg.Streaming.Quality)
	}
	if cfg.Streaming.MaxFPS != 24 {
		t.Errorf("MaxFPS = %d, want 24", cfg.Streaming.MaxFPS)
	}
}

func TestUIShowConnectionIndicatorDefaultOn(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	cfg, err := Load([]string{"--config", missing})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.UI.ShowConnectionIndicator {
		t.Error("UI.ShowConnectionIndicator = false, want true by default")
	}
}

func TestUIShowConnectionIndicatorYAMLDisables(t *testing.T) {
	path := writeConfig(t, "ui:\n  show_connection_indicator: false\n")
	cfg, err := Load([]string{"--config", path})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.UI.ShowConnectionIndicator {
		t.Error("UI.ShowConnectionIndicator = true, want false from YAML")
	}
}

// TestUIAbsentSectionKeepsDefault proves a config file with other sections but no
// ui block leaves the indicator at its default (true) — yaml.Unmarshal only
// overwrites keys that are present, so an absent field is never zeroed.
func TestUIAbsentSectionKeepsDefault(t *testing.T) {
	path := writeConfig(t, "metrics:\n  enabled: true\n")
	cfg, err := Load([]string{"--config", path})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.UI.ShowConnectionIndicator {
		t.Error("UI.ShowConnectionIndicator = false, want true when the ui section is absent")
	}
}

// TestWebRTCDefaults pins the built-in WebRTC defaults (SPEC §17 / Phase 12).
func TestWebRTCDefaults(t *testing.T) {
	got := Defaults().WebRTC
	want := WebRTCConfig{
		Enabled:             false,
		BitrateKbps:         6000,
		KeyframeIntervalSec: 2,
		MaxSessions:         4,
		KeepaliveInterval:   Duration(time.Second),
	}
	if got != want {
		t.Errorf("Defaults().WebRTC = %+v, want %+v", got, want)
	}
}

// TestLoadRejectsBadWebRTC proves Load fails loud on nonsensical WebRTC values
// (0 sessions / bitrate / keyframe interval / keepalive) rather than silently
// degrading, and that a valid override loads and is applied. Each bad YAML sets
// only one field; the rest stay at their valid defaults, so the named field is
// the one that trips validation.
func TestLoadRejectsBadWebRTC(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		wantErr bool
	}{
		{"zero max_sessions", "webrtc:\n  max_sessions: 0\n", true},
		{"zero bitrate_kbps", "webrtc:\n  bitrate_kbps: 0\n", true},
		{"zero keyframe_interval_sec", "webrtc:\n  keyframe_interval_sec: 0\n", true},
		{"zero keepalive_interval", "webrtc:\n  keepalive_interval: \"0s\"\n", true},
		{"valid override", "webrtc:\n  max_sessions: 2\n  bitrate_kbps: 1500\n  keyframe_interval_sec: 3\n  keepalive_interval: \"500ms\"\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfig(t, tt.yaml)
			cfg, err := Load([]string{"--config", path})
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Load(%s): want error, got nil", tt.name)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load(%s): unexpected error: %v", tt.name, err)
			}
			if cfg.WebRTC.MaxSessions != 2 || cfg.WebRTC.BitrateKbps != 1500 ||
				cfg.WebRTC.KeyframeIntervalSec != 3 ||
				time.Duration(cfg.WebRTC.KeepaliveInterval) != 500*time.Millisecond {
				t.Errorf("valid WebRTC override not applied: %+v", cfg.WebRTC)
			}
		})
	}
}

// TestLoadRejectsBadDomResnapshotBurst proves the DOS-02 knob fails loud: a burst
// < 1 would drop EVERY client-driven drift recovery (breaking REL-05 self-heal),
// so it is an operator error, not a silent default; a valid override loads.
func TestLoadRejectsBadDomResnapshotBurst(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		wantErr bool
	}{
		{"zero burst", "streaming:\n  dom_resnapshot_burst: 0\n", true},
		{"negative burst", "streaming:\n  dom_resnapshot_burst: -3\n", true},
		{"valid override", "streaming:\n  dom_resnapshot_burst: 16\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfig(t, tt.yaml)
			cfg, err := Load([]string{"--config", path})
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Load(%s): want error, got nil", tt.name)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load(%s): unexpected error: %v", tt.name, err)
			}
			if cfg.Streaming.DomResnapshotBurst != 16 {
				t.Errorf("valid dom_resnapshot_burst override not applied: got %d, want 16", cfg.Streaming.DomResnapshotBurst)
			}
		})
	}
}

func TestInsecureForcesDomTransport(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	cfg, err := Load([]string{"--config", missing, "--insecure"})
	if err != nil {
		t.Fatalf("Load(--insecure): %v", err)
	}
	if !cfg.Insecure {
		t.Errorf("Insecure = false, want true")
	}
	if cfg.Streaming.Transport != "dom" {
		t.Errorf("Transport = %q, want dom (--insecure is the DOM-only profile)", cfg.Streaming.Transport)
	}
}

func TestInsecureWithExplicitDomTransportOK(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	cfg, err := Load([]string{"--config", missing, "--transport", "dom", "--insecure"})
	if err != nil {
		t.Fatalf("Load(--transport dom --insecure): %v", err)
	}
	if !cfg.Insecure || cfg.Streaming.Transport != "dom" {
		t.Errorf("got Insecure=%v Transport=%q, want true / dom", cfg.Insecure, cfg.Streaming.Transport)
	}
}

func TestInsecureConflictingExplicitTransportIsError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	for _, mode := range []string{"tile", "ws-binary", "ws-base64", "auto"} {
		if _, err := Load([]string{"--config", missing, "--transport", mode, "--insecure"}); err == nil {
			t.Errorf("Load(--transport %s --insecure): want error (contradictory explicit transport), got nil", mode)
		}
	}
}

func TestInsecureYAMLForcesDomOverYAMLTransport(t *testing.T) {
	path := writeConfig(t, "insecure: true\nstreaming:\n  transport: \"ws-binary\"\n")
	cfg, err := Load([]string{"--config", path})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Insecure {
		t.Errorf("Insecure = false, want true (from YAML)")
	}
	if cfg.Streaming.Transport != "dom" {
		t.Errorf("Transport = %q, want dom (--insecure forces dom over a non-CLI transport)", cfg.Streaming.Transport)
	}
}

func TestInsecureDefaultsOff(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.yaml")
	cfg, err := Load([]string{"--config", missing})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Insecure {
		t.Errorf("Insecure = true by default, want false (hardened fail-safe posture)")
	}
}
