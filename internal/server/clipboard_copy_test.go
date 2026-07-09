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
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// --- remote -> local copy E2E (COPY-01, requireChromium) -------------------

// clipboardCopyProbeHTML is a secure-context page exercising BOTH copy capture
// points COPY-01 hooks: (a) a selectable #src node for the copy/cut-event path
// (a real DOM selection + Ctrl+C), and (b) a #btn that calls
// navigator.clipboard.writeText directly (the modern "Copy button" that fires NO
// copy event, folded MAJOR-1). __ggSelectAll (re)sets #src's text and selects it
// so the test can drive a genuine selection before Ctrl+C.
const clipboardCopyProbeHTML = `<!doctype html><html><head><meta charset="utf-8"></head><body>
<button id="btn" style="position:fixed;top:0;left:0;width:220px;height:60px;font-size:18px">copybtn</button>
<div id="src" style="position:fixed;top:80px;left:0;font-size:20px;padding:4px">seed-text</div>
<script>
window.__ggSelectAll = function(txt){
  var el = document.getElementById('src');
  if (typeof txt === 'string') el.textContent = txt;
  var r = document.createRange();
  r.selectNodeContents(el);
  var s = window.getSelection();
  s.removeAllRanges();
  s.addRange(r);
  return el.textContent;
};
window.__ggClearSelection = function(){ var s = window.getSelection(); if (s) s.removeAllRanges(); };
window.__ggBtnText = "";
document.getElementById('btn').addEventListener('click', function(){
  navigator.clipboard.writeText(window.__ggBtnText);
});
</script>
</body></html>`

// newClipboardCopyBrowserServer builds a REAL-browser server (no fake launcher)
// in the given isolation mode with clipboard enabled, kiosk-navigating each
// session to the loopback copy probe. Mirrors newClipboardBrowserServer but with
// the copy probe page. requireChromium-skipped.
func newClipboardCopyBrowserServer(t *testing.T, isolation string) (*httptest.Server, *session.Manager) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	probeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, clipboardCopyProbeHTML)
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

// TestClipboardCopyProcessModeE2E is the COPY-01 acceptance E2E under the ONLY
// mode where clipboard is effective (browser.isolation=process). It drives the
// isolated page through the two capture points and the empty no-op, asserting the
// single-writer copy push each time:
//
//   - a real DOM selection + a real dedicated Ctrl+V-style Ctrl+C ⇒ exactly ONE
//     clipboard_content carrying the byte-exact selected text (incl. non-ASCII);
//   - a page-initiated navigator.clipboard.writeText (the modern Copy button) ⇒
//     exactly ONE clipboard_content carrying that byte-exact text (incl. CJK/emoji);
//   - a whitespace-only selection + Ctrl+C ⇒ NO push (the empty/whitespace no-op,
//     folded MAJOR-4 — never clobber the local clipboard with "").
func TestClipboardCopyProcessModeE2E(t *testing.T) {
	ts, mgr := newClipboardCopyBrowserServer(t, "process")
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
	copies := captureCopies(ctx, c)

	waitCopyProbeReady(t, sess.Page, time.Now().Add(20*time.Second))
	focusPage(t, sess.Page)

	// (a) copy/cut-event path: select real DOM text, then a real Ctrl+C.
	const wantSel = "GG-COPY-«sel»-café-\u00e9\u4e2d-7"
	selectSrc(t, sess.Page, wantSel)
	dispatchCtrlC(t, sess.Page)
	if got := expectOneCopy(t, copies, 15*time.Second); got != wantSel {
		t.Errorf("copy-event push = %q, want %q (byte-exact selection incl. non-ASCII)", got, wantSel)
	}

	// (b) writeText path: a modern "Copy button" that calls writeText directly
	// fires NO copy event — the writeText wrapper must forward it (folded MAJOR-1).
	const wantBtn = "GG-COPY-«btn»-\U0001F4CB\u4e2d\u6587-9"
	setBtnText(t, sess.Page, wantBtn)
	clickBtn(t, ctx, c)
	if got := expectOneCopy(t, copies, 15*time.Second); got != wantBtn {
		t.Errorf("writeText push = %q, want %q (byte-exact incl. emoji/CJK)", got, wantBtn)
	}

	// (c) empty/whitespace-only selection: a copy must be a NO-OP (never push "").
	selectSrc(t, sess.Page, "   \t  ")
	dispatchCtrlC(t, sess.Page)
	expectNoCopy(t, copies, 3*time.Second)
}

// TestClipboardCopySharedModeInertE2E proves the shared-isolation inertness
// (Option 1 / INV-07): under the default shared isolation NO copy hook is
// installed, so caps.clipboard=false and neither a selection+Ctrl+C nor a
// page-initiated writeText produces any clipboard_content — nothing can leak the
// process-global buffer out to the client.
func TestClipboardCopySharedModeInertE2E(t *testing.T) {
	ts, mgr := newClipboardCopyBrowserServer(t, "shared")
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
	copies := captureCopies(ctx, c)

	waitCopyProbeReady(t, sess.Page, time.Now().Add(20*time.Second))
	focusPage(t, sess.Page)

	selectSrc(t, sess.Page, "SHOULD-NOT-COPY")
	dispatchCtrlC(t, sess.Page)
	setBtnText(t, sess.Page, "ALSO-SHOULD-NOT-COPY")
	clickBtn(t, ctx, c)
	// No hook installed ⇒ no clipboard_content for the whole window.
	expectNoCopy(t, copies, 3*time.Second)
}

// --- copy-E2E helpers ------------------------------------------------------

// captureCopies drains the WS in the background (keeping the single write pump
// unblocked) and routes every clipboard_content text onto the returned channel.
func captureCopies(ctx context.Context, c *websocket.Conn) <-chan string {
	out := make(chan string, 16)
	go func() {
		for {
			typ, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageText {
				continue
			}
			var m struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if json.Unmarshal(raw, &m) == nil && m.Type == "clipboard_content" {
				select {
				case out <- m.Text:
				default:
				}
			}
		}
	}()
	return out
}

// expectOneCopy waits for exactly one clipboard_content and asserts no extra one
// follows within a short settle window (proving a single copy = a single push).
func expectOneCopy(t *testing.T, copies <-chan string, timeout time.Duration) string {
	t.Helper()
	var got string
	select {
	case got = <-copies:
	case <-time.After(timeout):
		t.Fatalf("no clipboard_content pushed within %s", timeout)
	}
	select {
	case extra := <-copies:
		t.Fatalf("a second clipboard_content pushed (%q) — a single copy must be a single push", extra)
	case <-time.After(1500 * time.Millisecond):
	}
	return got
}

// expectNoCopy asserts no clipboard_content arrives for the whole window.
func expectNoCopy(t *testing.T, copies <-chan string, window time.Duration) {
	t.Helper()
	select {
	case got := <-copies:
		t.Fatalf("clipboard_content pushed (%q) when none was expected (empty no-op / inert)", got)
	case <-time.After(window):
	}
}

func waitCopyProbeReady(t *testing.T, page *rod.Page, deadline time.Time) {
	t.Helper()
	for {
		res, err := page.Eval(`() => !!(document.getElementById('src') && document.getElementById('btn') && window.__ggSelectAll)`)
		if err == nil && res.Value.Bool() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("copy probe page never loaded (#src/#btn/__ggSelectAll not present)")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// focusPage enables focus emulation so the page is treated as focused for the
// copy event + async clipboard (mirrors browser.SeedClipboard's hardening).
func focusPage(t *testing.T, page *rod.Page) {
	t.Helper()
	if err := (proto.EmulationSetFocusEmulationEnabled{Enabled: true}).Call(page); err != nil {
		t.Fatalf("focus emulation: %v", err)
	}
}

func selectSrc(t *testing.T, page *rod.Page, text string) {
	t.Helper()
	if _, err := page.Eval(`(t) => window.__ggSelectAll(t)`, text); err != nil {
		t.Fatalf("select #src %q: %v", text, err)
	}
}

func setBtnText(t *testing.T, page *rod.Page, text string) {
	t.Helper()
	if _, err := page.Eval(`(t) => { window.__ggBtnText = t; }`, text); err != nil {
		t.Fatalf("set btn text %q: %v", text, err)
	}
}

// clickBtn dispatches a real CDP mouse click on the copy button (top-left), so the
// button's writeText runs with transient activation (resolving cleanly) and the
// COPY-01 writeText wrapper forwards the text.
func clickBtn(t *testing.T, ctx context.Context, c *websocket.Conn) {
	t.Helper()
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_down", "x": 40, "y": 20, "button": "left", "click_count": 1}))
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_up", "x": 40, "y": 20, "button": "left", "click_count": 1}))
}

// dispatchCtrlC sends a real, dedicated Ctrl+C key sequence (Control down, C down,
// C up, Control up) via CDP — the copy counterpart of input.Paste — so the browser's
// native copy fires a real copy event the COPY-01 capture listener reads.
func dispatchCtrlC(t *testing.T, page *rod.Page) {
	t.Helper()
	const (
		ctrlMod = 2  // CDP modifier bit for Ctrl
		vkC     = 67 // 0x43, Windows virtual key code for C
		vkCtrl  = 17 // 0x11, VK_CONTROL
	)
	seq := []proto.InputDispatchKeyEvent{
		{Type: proto.InputDispatchKeyEventTypeKeyDown, Key: "Control", Code: "ControlLeft", WindowsVirtualKeyCode: vkCtrl, Modifiers: ctrlMod},
		{Type: proto.InputDispatchKeyEventTypeKeyDown, Key: "c", Code: "KeyC", WindowsVirtualKeyCode: vkC, Modifiers: ctrlMod},
		{Type: proto.InputDispatchKeyEventTypeKeyUp, Key: "c", Code: "KeyC", WindowsVirtualKeyCode: vkC, Modifiers: ctrlMod},
		{Type: proto.InputDispatchKeyEventTypeKeyUp, Key: "Control", Code: "ControlLeft", WindowsVirtualKeyCode: vkCtrl},
	}
	for _, ev := range seq {
		if err := ev.Call(page); err != nil {
			t.Fatalf("dispatch Ctrl+C step %v: %v", ev.Type, err)
		}
	}
}
