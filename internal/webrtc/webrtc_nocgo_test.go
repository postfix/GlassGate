//go:build !cgo

package webrtc

import (
	"errors"
	"testing"

	"github.com/postfix/GlassGate/internal/vp8"
)

// TestWebRTCUnavailableWithoutCGO proves the CGO_ENABLED=0 fallback build
// compiles and degrades WebRTC cleanly (Phase 14). The VP8 encoder is the only
// cgo dependency; New builds it FIRST, so in a cgo-free build New returns
// vp8.ErrNoCGO with no PeerConnection and no goroutines started. The caller
// (Phase 13's server) treats that error as "WebRTC unavailable" and keeps the
// session on the always-available WS/JPEG transport — the WS path is pure Go and
// wholly unaffected by the missing encoder. This test exists only on the !cgo
// leg; the cgo-tagged webrtc_test.go covers the real pipeline.
//
// Run with: CGO_ENABLED=0 go test ./internal/webrtc/...
func TestWebRTCUnavailableWithoutCGO(t *testing.T) {
	conn, err := New(Options{Width: 64, Height: 48}, func() {})
	if err == nil {
		if conn != nil {
			conn.Close()
		}
		t.Fatal("New in a cgo-free build: want vp8.ErrNoCGO, got nil error")
	}
	if !errors.Is(err, vp8.ErrNoCGO) {
		t.Fatalf("New error = %v, want vp8.ErrNoCGO", err)
	}
	if conn != nil {
		t.Fatalf("New returned a non-nil Conn (%v) alongside the cgo-free error", conn)
	}
}

// TestManagerTryStartWithoutCGONoCapacityLeak proves the admission gate is not
// stranded when WebRTC is unavailable in a cgo-free build: TryStart acquires a
// slot, New fails with vp8.ErrNoCGO, and TryStart releases the slot before
// returning — so Gate().Live() is 0 and the next session can still try (and
// fall back to WS). A leaked slot here would silently shed later sessions to WS
// forever; this locks that it does not.
func TestManagerTryStartWithoutCGONoCapacityLeak(t *testing.T) {
	mgr := NewManager(4)
	conn, err := mgr.TryStart(Options{Width: 64, Height: 48})
	if !errors.Is(err, vp8.ErrNoCGO) {
		if conn != nil {
			conn.Close()
		}
		t.Fatalf("TryStart error = %v, want vp8.ErrNoCGO", err)
	}
	if conn != nil {
		t.Fatalf("TryStart returned a non-nil Conn (%v) alongside the cgo-free error", conn)
	}
	if got := mgr.Gate().Live(); got != 0 {
		t.Fatalf("gate Live() = %d after a failed cgo-free TryStart, want 0 (no capacity leak)", got)
	}
}
