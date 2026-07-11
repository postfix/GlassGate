package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/server"
	"github.com/postfix/GlassGate/internal/session"
)

// harnessConfig builds a THROWAWAY-gate server config for one transport, serving
// the given loopback fixture URL as the kiosk start page. Shared isolation is the
// DEFAULT posture the P6 memory concern references; AllowPrivateTargets opens the
// loopback fixture + proxy; metrics feed the tile-baseline byte counters.
func harnessConfig(chromium, transport, startURL, rootDir string) config.Config {
	cfg := config.Defaults()
	cfg.Browser.ChromiumPath = chromium
	cfg.Browser.Headless = true
	cfg.Browser.Isolation = "shared"
	cfg.Sessions.RootDir = rootDir
	cfg.Sessions.DisconnectGrace = config.Duration(0)
	cfg.Security.AllowPrivateTargets = true
	cfg.Streaming.Transport = transport
	cfg.Metrics.Enabled = true
	cfg.WebRTC.Enabled = false
	cfg.Server.StartURL = startURL
	return cfg
}

// serverRig is a running in-process GlassGate server for one measurement.
type serverRig struct {
	cfg     config.Config
	mgr     *session.Manager
	ts      *httptest.Server
	rootDir string
}

func startRig(chromium, transport, startURL string) (*serverRig, error) {
	return startRigGrace(chromium, transport, startURL, 0)
}

// startRigGrace is startRig with an explicit disconnect-grace override. The
// steady-state probes use grace 0 (harnessConfig's default: a disconnected
// session is reaped immediately so server browsers never accumulate across the
// many sequential runs). measureReconnect needs a real grace WINDOW — websocket.go
// closes the session synchronously on WS drop when grace == 0 (legacy branch), so
// the reload could never reconnect — and passes the production default (30s) to
// exercise the true F-32 reconnect path the real ssbp binary uses.
func startRigGrace(chromium, transport, startURL string, grace time.Duration) (*serverRig, error) {
	rootDir, err := os.MkdirTemp("", "domgate-*")
	if err != nil {
		return nil, err
	}
	cfg := harnessConfig(chromium, transport, startURL, rootDir)
	cfg.Sessions.DisconnectGrace = config.Duration(grace)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	mgr := session.New(cfg, logger)
	srv := server.New(cfg, mgr, logger)
	ts := httptest.NewServer(srv.Handler())
	return &serverRig{cfg: cfg, mgr: mgr, ts: ts, rootDir: rootDir}, nil
}

func (r *serverRig) close() {
	if r.ts != nil {
		r.ts.Close()
	}
	if r.mgr != nil {
		r.mgr.Shutdown()
	}
	if r.rootDir != "" {
		_ = os.RemoveAll(r.rootDir)
	}
}

// clientTab opens the thin-client page for a session in the shared client browser.
func clientTab(br *rod.Browser, url string) (*rod.Page, error) {
	page, err := br.Page(proto.TargetCreateTarget{URL: url})
	if err != nil {
		return nil, err
	}
	if err := page.Timeout(25 * time.Second).WaitLoad(); err != nil {
		_ = page.Close()
		return nil, fmt.Errorf("client page load: %w", err)
	}
	return page, nil
}

// evalNum evaluates a JS function returning a number (0 on error).
func evalNum(page *rod.Page, js string) float64 {
	res, err := page.Timeout(5 * time.Second).Eval(js)
	if err != nil || res == nil {
		return 0
	}
	return res.Value.Num()
}

// evalBool evaluates a JS function returning a bool.
func evalBool(page *rod.Page, js string) bool {
	res, err := page.Timeout(5 * time.Second).Eval(js)
	if err != nil || res == nil {
		return false
	}
	return res.Value.Bool()
}

// evalStr evaluates a JS function returning a string.
func evalStr(page *rod.Page, js string) string {
	res, err := page.Timeout(5 * time.Second).Eval(js)
	if err != nil || res == nil {
		return ""
	}
	return res.Value.Str()
}

// evalJSON evaluates a JS function returning a JSON string and unmarshals it.
func evalJSON(page *rod.Page, js string, out any) error {
	s := evalStr(page, js)
	if s == "" {
		return fmt.Errorf("empty eval result")
	}
	return json.Unmarshal([]byte(s), out)
}

// domStats mirrors web/dom-client.js window.__ggDomStats.
type domStats struct {
	ConnectAtMs          float64 `json:"connectAtMs"`
	FirstSnapshotAtMs    float64 `json:"firstSnapshotAtMs"`
	FirstNonBlankAtMs    float64 `json:"firstNonBlankAtMs"` // LOAD-02: reveal instant (first non-blank snapshot)
	RebuiltAtMs          float64 `json:"rebuiltAtMs"`
	SnapshotsApplied     uint64  `json:"snapshotsApplied"`
	MutationsApplied     uint64  `json:"mutationsApplied"`
	MutationsBuffered    uint64  `json:"mutationsBuffered"`
	BytesSnapshot        uint64  `json:"bytesSnapshot"`
	BytesMutation        uint64  `json:"bytesMutation"`
	AddEventErrors       uint64  `json:"addEventErrors"`
	SnapshotDecodeErrors uint64  `json:"snapshotDecodeErrors"` // LOAD-01: dom_snapshot decode/inflate failures
	LastEventAppliedMs   float64 `json:"lastEventAppliedAtMs"`
}

func readDomStats(page *rod.Page) domStats {
	var s domStats
	_ = evalJSON(page, "() => JSON.stringify(window.__ggDomStats||{})", &s)
	return s
}

// clientHeapBytes reads Chrome's performance.memory.usedJSHeapSize (0 if absent).
func clientHeapBytes(page *rod.Page) uint64 {
	return uint64(evalNum(page, "() => (performance.memory ? performance.memory.usedJSHeapSize : 0)"))
}

// serverFixtureMutations reads window.__fixtureMutations on the SERVER page.
func serverFixtureMutations(page *rod.Page) uint64 {
	return uint64(evalNum(page, "() => (window.__fixtureMutations||0)"))
}

// serverLongTaskMs reads the injected rrweb server-main-thread long-task total.
func serverLongTaskMs(page *rod.Page) (float64, uint64) {
	ms := evalNum(page, "() => (window.__ggDomServerLongTaskMs||0)")
	n := uint64(evalNum(page, "() => (window.__ggDomServerLongTasks||0)"))
	return ms, n
}

// waitServerFixtureReady polls the server page until the fixture set __fixtureReady.
func waitServerFixtureReady(page *rod.Page, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if evalBool(page, "() => window.__fixtureReady===true") {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// waitClientRendered waits until the client has visibly rendered: dom → first
// snapshot applied; pixel → the server delivered a frame.
func waitClientRendered(page *rod.Page, sess *session.Session, transport string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if transport == "dom" {
			if readDomStats(page).FirstSnapshotAtMs > 0 {
				return true
			}
		} else {
			if sess.Metrics().Snapshot().Counts.FramesDelivered > 0 {
				return true
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

// tileWireBytes returns the server-delivered wire bytes (tile/pixel baseline).
func pixelWireBytes(sess *session.Session) uint64 {
	return sess.Metrics().Snapshot().Counts.BytesSentTotal
}

// dispatchClientClick dispatches a trusted-shaped mousedown+mouseup on the client
// overlay canvas at (x,y) client CSS px, exercising the real GlassGate input path
// (INPUT-01): client.js forwards mouse_down/up → server CDP → the real page.
func dispatchClientClick(page *rod.Page, x, y float64) {
	js := fmt.Sprintf(`() => {
      const c=document.getElementById('viewport');
      const opt={clientX:%f,clientY:%f,button:0,bubbles:true,cancelable:true};
      c.dispatchEvent(new MouseEvent('mousedown',opt));
      c.dispatchEvent(new MouseEvent('mouseup',opt));
    }`, x, y)
	_, _ = page.Timeout(5 * time.Second).Eval(js)
}

// typeClientChar dispatches a keydown on the client document (client.js forwards
// key_down; the server KeyDown sets Text for a printable key → the char types).
func typeClientChar(page *rod.Page, ch string) {
	js := fmt.Sprintf(`() => document.dispatchEvent(new KeyboardEvent('keydown',{key:%q,code:'Key%s',bubbles:true}))`, ch, ch)
	_, _ = page.Timeout(5 * time.Second).Eval(js)
}

// mirrorText reads a text field from the client's reconstructed (mirror) document
// by element id (dom mode only). Returns "" if the mirror/element is absent.
func mirrorText(page *rod.Page, id string) string {
	js := fmt.Sprintf(`() => { try { const d=window.__ggDomClient && window.__ggDomClient.getMirrorDoc(); if(!d) return ""; const e=d.getElementById(%q); return e? (e.textContent||"") : ""; } catch(e){ return ""; } }`, id)
	return evalStr(page, js)
}
