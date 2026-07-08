package server

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/config"
)

// video_mode_client_test.go closes tracked debt O24-1 (Phase-24 QA): the client-side
// video_mode display-switch glue (web/client.js handleVideoMode) had no executing
// regression test — the server side is fully proven (TestVideoModeHandoffAndRevert),
// but the ~6 lines that react to the server-authored video_mode control message on
// the client were untested. This is the requireChromium E2E that covers them.

// ggVideoModeState mirrors the client's window.__ggVideoMode telemetry (O24-1).
type ggVideoModeState struct {
	Active  bool `json:"active"`
	PcReady bool `json:"pcReady"`
	Calls   int  `json:"calls"`
}

// readVideoModeState reads the client's __ggVideoMode telemetry out-of-band.
func readVideoModeState(t *testing.T, page *rod.Page) ggVideoModeState {
	t.Helper()
	res, err := page.Eval(`() => { const v = window.__ggVideoMode || {}; return JSON.stringify({active: !!v.active, pcReady: !!v.pcReady, calls: v.calls|0}); }`)
	if err != nil {
		t.Fatalf("read __ggVideoMode: %v", err)
	}
	var vm ggVideoModeState
	if err := json.Unmarshal([]byte(res.Value.Str()), &vm); err != nil {
		t.Fatalf("unmarshal __ggVideoMode %q: %v", res.Value.Str(), err)
	}
	return vm
}

// waitVideoModeState polls the client telemetry until want() holds or the deadline
// elapses (never a fixed sleep — the WS message is delivered + handled asynchronously).
func waitVideoModeState(t *testing.T, page *rod.Page, want func(ggVideoModeState) bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var last ggVideoModeState
	for {
		last = readVideoModeState(t, page)
		if want(last) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s (last __ggVideoMode=%+v)", desc, last)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestVideoModeClientDisplaySwitch (O24-1, Phase 26) loads the REAL web/client.js in
// a real headless Chromium against a forced-tile session and injects the exact
// server-authored control messages the Phase-24 detector emits (video_mode.go
// videoModeMsg) over the WS: {"type":"video_mode","active":true,"surface":"video"}
// then {"active":false,"surface":"canvas"}. It asserts the client's reaction via the
// window.__ggVideoMode telemetry flag + the live display styles:
//
//   - ENTER (active:true): the client PREPARES a PeerConnection (pcReady) so the
//     forthcoming server offer can be ANSWERED — the client never initiates the video
//     path (D-02). No display flip yet: the surface flips to <video> only once a real
//     track connects (via showVideo), which needs no coverage here (no real media).
//   - EXIT (active:false): the client reverts to the tile canvas and tears the
//     PeerConnection down (pcReady false) — the tile-restore. The canvas stays visible
//     (it carries the tile compositor + input listeners) and the <video> is hidden.
//
// No real media (no live VP8 track): the client-side prep/toggle is the O24-1 surface.
// The full negotiated hand-off is proven server-side by TestVideoModeHandoffAndRevert
// and the browser tile render by tile_integration_test.go. The server-side per-session
// Chromium is faked (fakeLaunch), so exactly one real browser (the client) runs.
// requireChromium-skipped when the binary is absent.
func TestVideoModeClientDisplaySwitch(t *testing.T) {
	cfg := config.Defaults()
	requireChromium(t, cfg)

	ts, mgr := newTileBrowserServer(t, "tile")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "tile")

	// Baseline: the client has handled no video_mode message yet.
	if vm := readVideoModeState(t, page); vm.Calls != 0 {
		t.Fatalf("precondition: __ggVideoMode.calls = %d, want 0 (no video_mode handled yet)", vm.Calls)
	}

	// ENTER: the detector's onEnter sends video_mode{active:true,surface:video}. The
	// client prepares a PeerConnection to answer the incoming server offer (D-02).
	sess.Send(videoModeMsg{Type: "video_mode", Active: true, Surface: "video"})
	waitVideoModeState(t, page, func(vm ggVideoModeState) bool {
		return vm.Calls >= 1 && vm.Active && vm.PcReady
	}, "video_mode{active:true}: client should prepare a PeerConnection (pcReady) and record active")

	// EXIT: the detector's onExit sends video_mode{active:false,surface:canvas}. The
	// client reverts to the tile canvas and tears the PeerConnection down.
	sess.Send(videoModeMsg{Type: "video_mode", Active: false, Surface: "canvas"})
	waitVideoModeState(t, page, func(vm ggVideoModeState) bool {
		return vm.Calls >= 2 && !vm.Active && !vm.PcReady
	}, "video_mode{active:false}: client should revert to tile and tear the PeerConnection down")

	// Tile-restore display contract: the canvas is visible (it carries the tile
	// compositor + every mouse/wheel listener) and the <video> is hidden (fallbackToWS).
	res, err := page.Eval(`() => { const c = document.getElementById('viewport'); const v = document.getElementById('rtcvideo'); return JSON.stringify({canvas: c ? getComputedStyle(c).display : 'missing', video: v ? getComputedStyle(v).display : 'missing'}); }`)
	if err != nil {
		t.Fatalf("read display state: %v", err)
	}
	var disp struct {
		Canvas string `json:"canvas"`
		Video  string `json:"video"`
	}
	if err := json.Unmarshal([]byte(res.Value.Str()), &disp); err != nil {
		t.Fatalf("unmarshal display state %q: %v", res.Value.Str(), err)
	}
	if disp.Canvas != "block" {
		t.Errorf("tile-restore: canvas display = %q, want block (canvas must stay visible for the tile compositor + input)", disp.Canvas)
	}
	if disp.Video != "none" {
		t.Errorf("tile-restore: <video> display = %q, want none (video hidden on revert)", disp.Video)
	}
	t.Logf("O24-1 closed: video_mode{true} -> PC-prep (pcReady); video_mode{false} -> tile-restore (canvas=%s, video=%s, PC torn down)",
		disp.Canvas, disp.Video)
}
