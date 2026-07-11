package server

// DOM-mode clipboard E2E (Phase 37, CLIP-05/06/07, requireChromium).
//
// These mirror the v5.0 pixel-path clipboard E2E patterns (clipboard_copy_test.go
// / clipboard_test.go) for the branch-experimental DOM transport:
//
//   - CLIP-05 copy-out is CLIENT-SIDE (programmatic selection of the inert mirror +
//     navigator.clipboard.writeText), so it needs a REAL client browser and it works
//     under EITHER isolation (gated on the DOM transport being active, caps.dom — NOT
//     on caps.clipboard). Byte-exact incl. non-ASCII; an empty selection is a no-op.
//   - CLIP-06 paste-in reuses the v5.0 server mechanism UNCHANGED (transport-agnostic
//     clipboard_paste -> ClipboardPaste seed + dedicated Ctrl+V), so it is proven
//     server-driven: DOM+process fires the real page's own paste isTrusted exactly
//     once; DOM+shared is INERT (the ClipboardEffective gate drops it — CLIP-07).

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// domCopyProbeHTML is a static, secure-context fixture with a single absolutely-
// positioned selectable text node at a known spot (padding gives the copy-out
// gesture a safe margin so its outward-biased caret points clamp to the full
// text). It carries NO script — the mirror rebuild is inert (UI-02); the selection
// is built by the TRUSTED client parent realm.
const domCopyProbeHTML = `<!doctype html><html><head><meta charset="utf-8"></head><body style="margin:0;background:#fff">
<div id="src" style="position:absolute;top:140px;left:80px;padding:6px 24px;font-size:28px;white-space:nowrap;font-family:monospace">GG-DOM-COPY café 中文 🚀 tail-7</div>
</body></html>`

// newDOMTransportServer builds a REAL-browser server (no fake launcher) on the DOM
// transport in the given isolation mode with clipboard enabled, kiosk-navigating
// each session to the given loopback fixture. Returns the WS httptest server, the
// live manager, and the resolved config (for the client chromium path).
func newDOMTransportServer(t *testing.T, isolation, fixtureHTML string) (*httptest.Server, *session.Manager, config.Config) {
	return newDOMTransportServerCfg(t, isolation, fixtureHTML, nil)
}

// newDOMTransportServerCfg is newDOMTransportServer with an optional cfg mutator
// applied AFTER the DOM-transport defaults are set and BEFORE the server is built,
// so a test can flip a knob (e.g. Streaming.DomFallback) the running server observes.
func newDOMTransportServerCfg(t *testing.T, isolation, fixtureHTML string, mutate func(*config.Config)) (*httptest.Server, *session.Manager, config.Config) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	probeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, fixtureHTML)
	}))
	t.Cleanup(probeSrv.Close)

	cfg := config.Defaults()
	cfg.Browser.Headless = true
	cfg.Browser.Isolation = isolation
	cfg.Clipboard.Enabled = true
	cfg.Security.AllowPrivateTargets = true // loopback fixture is a secure context
	cfg.Server.StartURL = probeSrv.URL
	cfg.Streaming.Transport = "dom" // EXPERIMENTAL DOM transport under test
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Sessions.AbsoluteTimeout = config.Duration(5 * time.Minute)
	if mutate != nil {
		mutate(&cfg)
	}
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
	return ts, mgr, cfg
}

// grantClientClipboard grants clipboard read+write on the CLIENT browser's default
// context (mirrors internal/browser.GrantClipboard, applied to the thin-client
// browser so its navigator.clipboard.writeText/readText resolve headlessly).
func grantClientClipboard(t *testing.T, br *rod.Browser) {
	t.Helper()
	for _, name := range []string{"clipboard-read", "clipboard-write"} {
		err := proto.BrowserSetPermission{
			Permission: &proto.BrowserPermissionDescriptor{Name: name, AllowWithoutSanitization: true},
			Setting:    proto.BrowserPermissionSettingGranted,
		}.Call(br)
		if err != nil {
			t.Fatalf("grant client %s: %v", name, err)
		}
	}
}

// evalStrClient evaluates a JS function on the client page and returns its string
// result (rod awaits a returned promise, so navigator.clipboard.readText resolves).
func evalStrClient(t *testing.T, page *rod.Page, js string, args ...interface{}) string {
	t.Helper()
	res, err := page.Timeout(10*time.Second).Eval(js, args...)
	if err != nil {
		t.Fatalf("client eval: %v", err)
	}
	return res.Value.Str()
}

// waitDOMMirrorText polls until the client's reconstructed (inert) mirror doc holds
// the element `id` with the wanted text, or the deadline elapses.
func waitDOMMirrorText(t *testing.T, page *rod.Page, id, want string, deadline time.Time) {
	t.Helper()
	js := `(id) => { try { const d = window.__ggDomClient && window.__ggDomClient.getMirrorDoc(); if (!d) return ""; const e = d.getElementById(id); return e ? (e.textContent || "") : ""; } catch (e) { return ""; } }`
	for {
		res, err := page.Timeout(5*time.Second).Eval(js, id)
		if err == nil && res.Value.Str() == want {
			return
		}
		if time.Now().After(deadline) {
			got := ""
			if res != nil {
				got = res.Value.Str()
			}
			t.Fatalf("mirror #%s text never became %q (last %q) — DOM reconstruction did not deliver the fixture", id, want, got)
		}
		time.Sleep(80 * time.Millisecond)
	}
}

// driveMirrorSelect builds a PROGRAMMATIC selection of the whole #id text node by
// dispatching a mousedown/mouseup gesture on the client overlay canvas at the
// node's exact caret x-positions (outward-biased so caretRangeFromPoint clamps to
// offset 0 and offset N — the full text). It returns the node's textContent and the
// selection the dom-client actually built, so the test asserts the two match before
// copying.
func driveMirrorSelect(t *testing.T, page *rod.Page, id string) (text, sel string) {
	t.Helper()
	js := `(id) => {
      const d = window.__ggDomClient && window.__ggDomClient.getMirrorDoc();
      if (!d) return JSON.stringify({err:"no mirror doc"});
      const el = d.getElementById(id);
      if (!el || !el.firstChild) return JSON.stringify({err:"no #"+id+" text node"});
      const tn = el.firstChild;
      const r0 = d.createRange(); r0.setStart(tn,0); r0.setEnd(tn,0);
      const rN = d.createRange(); rN.setStart(tn, tn.length); rN.setEnd(tn, tn.length);
      const a = r0.getBoundingClientRect(), b = rN.getBoundingClientRect();
      const x1 = a.left - 1, y1 = a.top + a.height/2;
      const x2 = b.left + 1, y2 = b.top + b.height/2;
      const c = document.getElementById('viewport');
      c.dispatchEvent(new MouseEvent('mousedown', {clientX:x1, clientY:y1, button:0, bubbles:true, cancelable:true}));
      c.dispatchEvent(new MouseEvent('mouseup',   {clientX:x2, clientY:y2, button:0, bubbles:true, cancelable:true}));
      return JSON.stringify({text: el.textContent || "", sel: window.__ggDomClient.getSelectionText() || ""});
    }`
	raw := evalStrClient(t, page, js, id)
	var out struct {
		Text string `json:"text"`
		Sel  string `json:"sel"`
		Err  string `json:"err"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("driveMirrorSelect decode %q: %v", raw, err)
	}
	if out.Err != "" {
		t.Fatalf("driveMirrorSelect: %s", out.Err)
	}
	return out.Text, out.Sel
}

// collapseMirrorSelection dispatches a single click (down+up at one point) so the
// dom-client collapses the mirror selection to empty — the empty/whitespace no-op
// input for CLIP-07 (a copy on an empty selection must never clobber the clipboard).
func collapseMirrorSelection(t *testing.T, page *rod.Page) {
	t.Helper()
	js := `() => {
      const c = document.getElementById('viewport');
      const opt = {clientX:5, clientY:5, button:0, bubbles:true, cancelable:true};
      c.dispatchEvent(new MouseEvent('mousedown', opt));
      c.dispatchEvent(new MouseEvent('mouseup', opt));
      return (window.__ggDomClient.getSelectionText() || "");
    }`
	if got := evalStrClient(t, page, js); got != "" {
		t.Fatalf("collapseMirrorSelection left a non-empty selection %q", got)
	}
}

// dispatchClientCopyCombo fires a Ctrl+C keydown on the client document (the DOM
// copy-out arm intercepts it -> copyMirrorSelection). Synthetic events invoke the
// listener synchronously; writeText still succeeds because clipboard-write is
// granted (no transient-activation requirement once the permission is set).
func dispatchClientCopyCombo(t *testing.T, page *rod.Page) {
	t.Helper()
	js := `() => document.dispatchEvent(new KeyboardEvent('keydown', {key:'c', code:'KeyC', ctrlKey:true, bubbles:true, cancelable:true}))`
	if _, err := page.Timeout(5 * time.Second).Eval(js); err != nil {
		t.Fatalf("dispatch client Ctrl+C: %v", err)
	}
}

// clientCopyOutCount reads window.__ggClipboard.copyOut (successful DOM copy-out
// writes) on the client page.
func clientCopyOutCount(t *testing.T, page *rod.Page) int {
	t.Helper()
	res, err := page.Timeout(5 * time.Second).Eval(`() => (window.__ggClipboard ? (window.__ggClipboard.copyOut|0) : -1)`)
	if err != nil {
		t.Fatalf("read copyOut: %v", err)
	}
	return res.Value.Int()
}

// waitClientCopyOut blocks until __ggClipboard.copyOut reaches want (the async
// writeText resolved) or the deadline elapses.
func waitClientCopyOut(t *testing.T, page *rod.Page, want int, deadline time.Time) {
	t.Helper()
	for {
		if clientCopyOutCount(t, page) >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("client copyOut never reached %d (last %d)", want, clientCopyOutCount(t, page))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// --- CLIP-05 copy-out E2E (client browser, BOTH isolations) ----------------

// TestDOMClipboardCopyOutE2E is the CLIP-05 acceptance E2E: in the DOM transport,
// the user selects text in the reconstructed mirror (PROGRAMMATIC selection via the
// overlay's pointer gestures — native selection is blocked by the overlay/inert/
// capture-suppress) and Ctrl/Cmd-C copies it to the LOCAL clipboard. It is purely
// client-side (no server clipboard buffer), so it works under EITHER isolation —
// asserted under both. Byte-exact incl. non-ASCII; a second copy on an empty
// selection is a NO-OP (never clobbers the local clipboard).
func TestDOMClipboardCopyOutE2E(t *testing.T) {
	for _, isolation := range []string{"shared", "process"} {
		isolation := isolation
		t.Run(isolation, func(t *testing.T) {
			ts, mgr, cfg := newDOMTransportServer(t, isolation, domCopyProbeHTML)
			sess, err := mgr.Create()
			if err != nil {
				t.Fatalf("create session: %v", err)
			}

			br := clientBrowser(t, cfg.Browser.ChromiumPath)
			grantClientClipboard(t, br)
			page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "dom")
			focusPage(t, page)

			const wantText = "GG-DOM-COPY café 中文 🚀 tail-7"
			waitDOMMirrorText(t, page, "src", wantText, time.Now().Add(30*time.Second))

			// Copy-out must be enabled on the DOM transport regardless of isolation.
			if got := evalStrClient(t, page, `() => String(window.__ggTransport || "")`); got != "dom" {
				t.Fatalf("client transport = %q, want dom", got)
			}

			// F-QA-37-1 regression-lock: the DOM rung of handleCaps MUST arm the
			// local-clipboard bridge from caps.clipboard via applyClipboardCap, so
			// __ggClipboard.enabled is true iff the clipboard is EFFECTIVE (process
			// isolation) and false under shared. Reverting that DOM-rung call leaves
			// enabled=false under process and FAILS here (paste-in would silently
			// never arm in DOM mode). Caps are fully processed by now: applyClipboardCap
			// runs synchronously in handleCaps before the first dom_snapshot, which
			// waitDOMMirrorText above already confirmed arrived.
			wantClipEnabled := isolation == "process"
			res, err := page.Timeout(5 * time.Second).Eval(`() => !!(window.__ggClipboard && window.__ggClipboard.enabled === true)`)
			if err != nil {
				t.Fatalf("read __ggClipboard.enabled: %v", err)
			}
			if got := res.Value.Bool(); got != wantClipEnabled {
				t.Errorf("__ggClipboard.enabled = %v, want %v (isolation %q: the DOM rung of handleCaps must arm clipboardEnabled from caps.clipboard)", got, wantClipEnabled, isolation)
			}

			// (a) programmatic selection + Ctrl+C ⇒ exactly one local write of the
			// byte-exact selected text (incl. non-ASCII).
			text, sel := driveMirrorSelect(t, page, "src")
			if text != wantText {
				t.Fatalf("mirror #src text = %q, want %q", text, wantText)
			}
			if sel != wantText {
				t.Errorf("programmatic selection = %q, want %q (caretRangeFromPoint gesture did not cover the full node)", sel, wantText)
			}
			dispatchClientCopyCombo(t, page)
			waitClientCopyOut(t, page, 1, time.Now().Add(10*time.Second))
			// F-QA-37-2: a single Ctrl+C is one copyMirrorSelection ⇒ one writeText ⇒
			// exactly one copyOut increment (there is no keyup copy path and no
			// copy-out retry). waitClientCopyOut blocked until the async write resolved
			// (>=1); assert it is EXACTLY 1 — a single gesture must never double-write.
			if got := clientCopyOutCount(t, page); got != 1 {
				t.Errorf("copyOut = %d after a single Ctrl+C, want exactly 1 (one gesture = one write)", got)
			}
			if got := evalStrClient(t, page, `() => navigator.clipboard.readText()`); got != wantText {
				t.Errorf("local clipboard = %q, want %q (byte-exact copy-out incl. non-ASCII)", got, wantText)
			}

			// (b) empty selection + Ctrl+C ⇒ NO-OP: seed a sentinel, collapse the
			// selection, copy, and prove the sentinel survives (never clobber "").
			const sentinel = "SENTINEL-DO-NOT-CLOBBER"
			if got := evalStrClient(t, page, `() => navigator.clipboard.writeText(`+jsString(sentinel)+`).then(() => "ok")`); got != "ok" {
				t.Fatalf("seed sentinel clipboard: %q", got)
			}
			collapseMirrorSelection(t, page)
			before := clientCopyOutCount(t, page)
			dispatchClientCopyCombo(t, page)
			// Give any (erroneous) async write time to land, then assert none did.
			time.Sleep(600 * time.Millisecond)
			if after := clientCopyOutCount(t, page); after != before {
				t.Errorf("copyOut advanced %d->%d on an empty selection (should be a no-op)", before, after)
			}
			if got := evalStrClient(t, page, `() => navigator.clipboard.readText()`); got != sentinel {
				t.Errorf("empty-selection copy clobbered the local clipboard: got %q, want %q", got, sentinel)
			}
		})
	}
}

// jsString renders s as a JS string literal (for inlining into an eval).
func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// --- CLIP-06 paste-in E2E (server-driven, ClipboardEffective gate) ---------

// TestDOMClipboardPasteInProcessModeE2E is the CLIP-06 acceptance E2E under the ONLY
// mode where clipboard is effective (process isolation): in the DOM transport, one
// clipboard_paste over the WS ⇒ the server grants + seeds + dispatches a REAL,
// dedicated Ctrl+V ⇒ the isolated page's OWN paste handler fires exactly ONCE with
// isTrusted:true carrying the seeded text. The server path is transport-agnostic
// (reused v5.0 mechanism, unchanged); this proves it drives into the real page while
// the DOM transport is active.
func TestDOMClipboardPasteInProcessModeE2E(t *testing.T) {
	ts, mgr, _ := newDOMTransportServer(t, "process", clipboardProbeHTML)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c := dialRaw(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	cm := readCapsMsg(t, ctx, c)
	if !cm.Dom {
		t.Fatalf("caps.dom = false on the dom transport, want true")
	}
	if !cm.Clipboard {
		t.Fatalf("caps.clipboard = false under process isolation, want true (effective)")
	}
	go drainWS(ctx, c)

	waitProbeReady(t, sess.Page, time.Now().Add(20*time.Second))

	// Click-to-focus the contenteditable (a prior user gesture, folded MINOR-4),
	// then one client clipboard_paste over the WS.
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_down", "x": 80, "y": 80, "button": "left", "click_count": 1}))
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_up", "x": 80, "y": 80, "button": "left", "click_count": 1}))

	const want = "GG-DOM-PASTE-«clip»-café-中-9\ttab"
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

// TestDOMClipboardPasteInSharedModeInsertsTextE2E proves DOM-mode paste WORKS under
// the default shared isolation — no --isolation process required. A clipboard_paste
// over the WS is routed through insert_text (CDP Input.insertText) into the server
// page's focused field. It touches NO per-process clipboard buffer, so nothing can
// leak across sessions (INV-07 holds). The trade-off vs the process path is asserted
// too: the target's OWN `paste` event never fires (a typed insertion, not a real
// Ctrl+V), so the clipboard buffer stays untouched and caps.clipboard stays false.
func TestDOMClipboardPasteInSharedModeInsertsTextE2E(t *testing.T) {
	ts, mgr, _ := newDOMTransportServer(t, "shared", clipboardProbeHTML)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c := dialRaw(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	cm := readCapsMsg(t, ctx, c)
	if !cm.Dom {
		t.Fatalf("caps.dom = false on the dom transport, want true")
	}
	if cm.Clipboard {
		t.Fatalf("caps.clipboard = true under shared isolation, want false (buffer stays inert)")
	}
	go drainWS(ctx, c)

	waitProbeReady(t, sess.Page, time.Now().Add(20*time.Second))

	// Click-to-focus the contenteditable, then one client clipboard_paste over the WS.
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_down", "x": 80, "y": 80, "button": "left", "click_count": 1}))
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_up", "x": 80, "y": 80, "button": "left", "click_count": 1}))

	const want = "GG-DOM-SHARED-café-中-7"
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "clipboard_paste", "text": want}))

	// The text lands via insert_text (typed into the focused contenteditable).
	deadline := time.Now().Add(15 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		if res, err := sess.Page.Eval(`() => { const e = document.getElementById("ce"); return e ? (e.textContent || "") : ""; }`); err == nil {
			if got = res.Value.Str(); strings.Contains(got, want) {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !strings.Contains(got, want) {
		t.Fatalf("shared-mode DOM paste did not insert the text: #ce.textContent = %q, want it to contain %q", got, want)
	}
	// It was insert_text, NOT a real clipboard paste: the page's own paste handler
	// never fired (no per-process clipboard buffer was touched — INV-07 holds).
	if ps := readPasteState(t, sess.Page); ps.Count != 0 {
		t.Errorf("shared-mode DOM paste fired a real paste event (count=%d) — want a typed insert_text, not a clipboard Ctrl+V", ps.Count)
	}
}
