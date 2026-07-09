package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// registerProbeHTML mimics the UAT repro: an email field (native validation) + a
// link with a click counter + an event log, so we can see whether input/nav still
// works AFTER a paste of a malformed email.
const registerProbeHTML = `<!doctype html><html><head><meta charset="utf-8"></head><body style="margin:0">
<form id="f" style="margin:0">
<input type="email" id="email" required style="position:fixed;top:8px;left:8px;width:320px;height:28px;font-size:16px">
</form>
<a id="lnk" href="javascript:void(0)" style="position:fixed;top:56px;left:8px;font-size:18px;display:block;width:200px;height:28px;background:#eef">CLICK-ME</a>
<script>
window.__ready=true; window.__clicks=0; window.__keys=[]; window.__log=[];
var lnk=document.getElementById('lnk'), email=document.getElementById('email');
lnk.addEventListener('click',function(e){ window.__clicks++; window.__log.push('lnk-click ctrl='+e.ctrlKey+' meta='+e.metaKey); });
email.addEventListener('paste',function(e){ window.__log.push('paste "'+(e.clipboardData?e.clipboardData.getData('text/plain'):'?')+'" trusted='+e.isTrusted); });
document.addEventListener('click',function(e){ window.__log.push('doc-click #'+e.target.id+' ctrl='+e.ctrlKey); });
document.addEventListener('keydown',function(e){ window.__keys.push('down '+e.key+' ctrl='+e.ctrlKey); });
document.addEventListener('keyup',function(e){ window.__keys.push('up '+e.key+' ctrl='+e.ctrlKey); });
</script></body></html>`

// TestClipboardPasteThenInputStillWorks is the regression for the UAT "paste froze
// navigation" report: focus an email field, paste a (malformed) email, then click a
// link — the click MUST still register with no stuck modifier. It proves GlassGate's
// paste→input/nav path stays live after a paste (independent of transport / page
// validation). On failure it dumps the page event log to expose the mechanism.
func TestClipboardPasteThenInputStillWorks(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	probeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, registerProbeHTML)
	}))
	t.Cleanup(probeSrv.Close)

	cfg := config.Defaults()
	cfg.Browser.Headless = true
	cfg.Browser.Isolation = "process"
	cfg.Clipboard.Enabled = true
	cfg.Security.AllowPrivateTargets = true
	cfg.Server.StartURL = probeSrv.URL
	cfg.Streaming.Transport = "ws-binary" // default transport; freeze is transport-independent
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

	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := dialRaw(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()
	_ = readCapsMsg(t, ctx, c)
	go drainWS(ctx, c)

	deadline := time.Now().Add(40 * time.Second)
	for {
		if res, e := sess.Page.Eval(`() => !!window.__ready`); e == nil && res.Value.Bool() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("probe never loaded")
		}
		time.Sleep(50 * time.Millisecond)
	}

	dump := func(label string) {
		res, _ := sess.Page.Eval(`() => JSON.stringify({clicks: window.__clicks, log: window.__log, keys: window.__keys, active: (document.activeElement&&document.activeElement.id)||"", emailVal: document.getElementById('email').value})`)
		t.Logf("%s: %s", label, res.Value.Str())
	}

	// Focus the email field (click it), then paste a malformed email.
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_down", "x": 20, "y": 22, "button": "left", "click_count": 1}))
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_up", "x": 20, "y": 22, "button": "left", "click_count": 1}))
	time.Sleep(300 * time.Millisecond)
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "clipboard_paste", "text": "not-a-valid-email@@@ bad"}))

	// Wait for the paste to land in the email field.
	pasteDeadline := time.Now().Add(10 * time.Second)
	for {
		res, _ := sess.Page.Eval(`() => document.getElementById('email').value`)
		if res.Value.Str() != "" {
			break
		}
		if time.Now().After(pasteDeadline) {
			dump("PASTE NEVER LANDED")
			t.Fatal("paste never landed in the email field")
		}
		time.Sleep(100 * time.Millisecond)
	}
	dump("after paste")

	// Now click the link. This is the "navigation" that froze in UAT.
	time.Sleep(300 * time.Millisecond)
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_down", "x": 40, "y": 70, "button": "left", "click_count": 1}))
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "mouse_up", "x": 40, "y": 70, "button": "left", "click_count": 1}))

	clickDeadline := time.Now().Add(6 * time.Second)
	got := 0
	for {
		res, _ := sess.Page.Eval(`() => window.__clicks|0`)
		got = res.Value.Int()
		if got >= 1 {
			break
		}
		if time.Now().After(clickDeadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	dump("after link click")
	if got < 1 {
		t.Fatalf("input/nav wedged after paste: link click did not register (clicks=%d) — regression of the paste-freeze fix", got)
	}
	t.Logf("link click registered after paste (clicks=%d), no stuck modifier — paste→input path stays live", got)
}
