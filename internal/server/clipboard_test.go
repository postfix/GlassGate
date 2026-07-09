package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// --- caps handshake matrix (CLIP-01, no Chromium) --------------------------

// newClipboardCapsServer builds a fake-launcher (no Chromium) server pinned to a
// given isolation mode + clipboard toggle, so the caps-advertise rule can be
// exercised without a browser. caps is computed from cfg alone (it precedes the
// Page check), so the fake session is sufficient.
func newClipboardCapsServer(t *testing.T, isolation string, enabled bool) (*httptest.Server, *session.Manager) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Browser.Isolation = isolation
	cfg.Clipboard.Enabled = enabled
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(fakeLaunch)
	t.Cleanup(mgr.Shutdown)
	srv := New(cfg, mgr, logger)
	srv.pingInterval = time.Second
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr
}

// TestCapsAdvertisesClipboardEffectiveOnly proves caps.clipboard encodes the
// effective-clipboard rule (D-27-clip04-fork Option 1): advertised true ONLY when
// clipboard.enabled && browser.isolation=="process", false otherwise. This is the
// bit the client gates all local-clipboard access on (CLIP-01 / folded MINOR-3).
func TestCapsAdvertisesClipboardEffectiveOnly(t *testing.T) {
	cases := []struct {
		name      string
		isolation string
		enabled   bool
		want      bool
	}{
		{"process+enabled", "process", true, true},
		{"shared+enabled", "shared", true, false},
		{"process+disabled", "process", false, false},
		{"shared+disabled", "shared", false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ts, mgr := newClipboardCapsServer(t, c.isolation, c.enabled)
			sess, err := mgr.Create()
			if err != nil {
				t.Fatalf("create session: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cc := dialRaw(t, ctx, ts, sess.ID)
			defer func() { _ = cc.CloseNow() }()

			cm := readCapsMsg(t, ctx, cc)
			if cm.Clipboard != c.want {
				t.Errorf("caps.clipboard = %v, want %v (isolation=%q enabled=%v)",
					cm.Clipboard, c.want, c.isolation, c.enabled)
			}
			// binary+base64 stay advertised regardless (clipboard is additive).
			if !cm.Binary || !cm.Base64 {
				t.Errorf("caps = %+v, want binary+base64 always advertised", cm)
			}
		})
	}
}

// --- paste E2E (PASTE-02, requireChromium) ---------------------------------

// clipboardProbeHTML is a secure-context page with a contenteditable that has a
// REAL paste handler (a paste-intercepting target, not a bare <input>) recording
// the paste count, isTrusted, and the pasted text/plain for out-of-band readback.
const clipboardProbeHTML = `<!doctype html><html><head><meta charset="utf-8"></head><body>
<div id="ce" contenteditable="true" style="position:fixed;inset:0;font-size:24px;padding:8px">edit-here</div>
<script>
window.__paste = {count:0, trusted:null, text:null};
document.getElementById('ce').addEventListener('paste', function(e){
  window.__paste.count += 1;
  window.__paste.trusted = e.isTrusted;
  window.__paste.text = (e.clipboardData ? e.clipboardData.getData('text/plain') : '');
});
</script>
</body></html>`

type pasteState struct {
	Count   int    `json:"count"`
	Trusted bool   `json:"trusted"`
	Text    string `json:"text"`
}

// newClipboardBrowserServer builds a REAL-browser server (no fake launcher) in the
// given isolation mode with clipboard enabled, kiosk-navigating each session to a
// loopback contenteditable probe page. It returns the WS httptest server + the
// live manager. requireChromium-skipped.
func newClipboardBrowserServer(t *testing.T, isolation string) (*httptest.Server, *session.Manager) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	probeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, clipboardProbeHTML)
	}))
	t.Cleanup(probeSrv.Close)

	cfg := config.Defaults()
	cfg.Browser.Headless = true
	cfg.Browser.Isolation = isolation
	cfg.Clipboard.Enabled = true
	cfg.Security.AllowPrivateTargets = true // loopback probe page is a secure context
	cfg.Server.StartURL = probeSrv.URL
	cfg.Streaming.Transport = "ws-base64"
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Sessions.AbsoluteTimeout = config.Duration(5 * time.Minute)
	requireChromium(t, cfg)

	mgr := session.New(cfg, logger)
	t.Cleanup(func() {
		for _, s := range mgr.List() {
			mgr.Close(s.ID)
		}
		mgr.Shutdown()
	})
	srv := New(cfg, mgr, logger)
	srv.pingInterval = 2 * time.Second
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr
}

// TestClipboardPasteProcessModeE2E is the PASTE-02 acceptance E2E under the ONLY
// mode where clipboard is effective (browser.isolation=process): one client
// clipboard_paste over the WS ⇒ the server grants + seeds + dispatches a REAL,
// dedicated Ctrl+V ⇒ the isolated page's own paste handler fires exactly ONCE with
// isTrusted:true carrying the seeded text (no double dispatch, not a synthetic
// event). The E2E clicks-to-focus the contenteditable first (folded MINOR-4).
func TestClipboardPasteProcessModeE2E(t *testing.T) {
	ts, mgr := newClipboardBrowserServer(t, "process")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c := dialRaw(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	if cm := readCapsMsg(t, ctx, c); !cm.Clipboard {
		t.Fatalf("caps.clipboard = false under process isolation, want true (effective)")
	}
	go drainWS(ctx, c)

	waitProbeReady(t, sess.Page, time.Now().Add(20*time.Second))

	// Click-to-focus the paste-intercepting target: the paste lands only in a
	// focused editable, relying on the user's prior forwarded click gesture.
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_down", "x": 80, "y": 80, "button": "left", "click_count": 1}))
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_up", "x": 80, "y": 80, "button": "left", "click_count": 1}))

	const want = "GG-PASTE-«clip»-42\ttab"
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "clipboard_paste", "text": want}))

	ps := waitPaste(t, sess.Page, time.Now().Add(15*time.Second))
	if ps.Count != 1 {
		t.Errorf("page paste count = %d, want exactly 1 (one Ctrl+V, no double dispatch)", ps.Count)
	}
	if !ps.Trusted {
		t.Errorf("page paste isTrusted = false, want true (real dedicated Ctrl+V, not synthetic)")
	}
	if ps.Text != want {
		t.Errorf("pasted text = %q, want %q", ps.Text, want)
	}
}

// TestClipboardSharedModeInertE2E proves the shared-isolation inertness (Option
// 1): a session under the default shared isolation advertises caps.clipboard=false
// AND a clipboard_paste driven over the WS is a NO-OP — the readLoop effective
// gate drops it, so NO grant/seed/Ctrl+V runs and the page's paste never fires
// (nothing ever seeds the process-global buffer, preserving INV-07).
func TestClipboardSharedModeInertE2E(t *testing.T) {
	ts, mgr := newClipboardBrowserServer(t, "shared")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c := dialRaw(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	if cm := readCapsMsg(t, ctx, c); cm.Clipboard {
		t.Fatalf("caps.clipboard = true under shared isolation, want false (inert)")
	}
	go drainWS(ctx, c)

	waitProbeReady(t, sess.Page, time.Now().Add(20*time.Second))

	// Focus + a paste attempt over the WS: the readLoop MUST drop it (not
	// effective). Even a well-formed clipboard_paste triggers no paste.
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_down", "x": 80, "y": 80, "button": "left", "click_count": 1}))
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_up", "x": 80, "y": 80, "button": "left", "click_count": 1}))
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "clipboard_paste", "text": "SHOULD-NOT-PASTE"}))

	// Hold a window open; the count must remain 0 for its entirety.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ps := readPasteState(t, sess.Page); ps.Count != 0 {
			t.Fatalf("shared-mode clipboard_paste fired a paste (count=%d) — the readLoop effective gate is not inert", ps.Count)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// --- shared test helpers ---------------------------------------------------

func readCapsMsg(t *testing.T, ctx context.Context, c *websocket.Conn) caps {
	t.Helper()
	typ, raw, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read caps: %v", err)
	}
	if typ != websocket.MessageText {
		t.Fatalf("caps type = %v, want text", typ)
	}
	var cm caps
	if err := json.Unmarshal(raw, &cm); err != nil {
		t.Fatalf("unmarshal caps: %v; raw=%s", err, raw)
	}
	if cm.Type != "caps" {
		t.Fatalf("first connect message type = %q, want caps", cm.Type)
	}
	return cm
}

// drainWS reads and discards everything (status, frames, pings) so the server's
// single write pump never blocks on a full send buffer while the test writes
// control messages on the same connection.
func drainWS(ctx context.Context, c *websocket.Conn) {
	for {
		if _, _, err := c.Read(ctx); err != nil {
			return
		}
	}
}

func ctlJSON(m map[string]any) string {
	b, _ := json.Marshal(m)
	return string(b)
}

func readPasteState(t *testing.T, page *rod.Page) pasteState {
	t.Helper()
	res, err := page.Eval(`() => JSON.stringify({count: window.__paste ? (window.__paste.count|0) : 0, trusted: !!(window.__paste && window.__paste.trusted), text: String((window.__paste && window.__paste.text) || "")})`)
	if err != nil {
		t.Fatalf("read __paste: %v", err)
	}
	var ps pasteState
	if err := json.Unmarshal([]byte(res.Value.Str()), &ps); err != nil {
		t.Fatalf("unmarshal __paste %q: %v", res.Value.Str(), err)
	}
	return ps
}

// waitProbeReady blocks until the connect-navigate reaches the probe page (the
// contenteditable + recorder exist) or the deadline elapses.
func waitProbeReady(t *testing.T, page *rod.Page, deadline time.Time) {
	t.Helper()
	for {
		res, err := page.Eval(`() => !!(document.getElementById('ce') && window.__paste)`)
		if err == nil && res.Value.Bool() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("probe page never loaded (contenteditable + recorder not present)")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitPaste polls until at least one paste is recorded or the deadline elapses.
func waitPaste(t *testing.T, page *rod.Page, deadline time.Time) pasteState {
	t.Helper()
	for {
		ps := readPasteState(t, page)
		if ps.Count >= 1 {
			return ps
		}
		if time.Now().After(deadline) {
			t.Fatalf("no paste fired within the window (last=%+v)", ps)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
