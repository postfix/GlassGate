package browser

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/proto"
)

// dialogProbeHTML serves a page that (on a click, which grants user activation)
// arms an onbeforeunload handler — mimicking the UAT repro (a form with unsaved
// input that raises "Leave site?" on navigation).
const dialogProbeHTML = `<!doctype html><html><head><meta charset="utf-8"></head><body>gg-dialog-probe
<a id="lnk" href="/next">next</a>
<script>
document.addEventListener('click', function(){
  window.onbeforeunload = function(e){ e.preventDefault(); e.returnValue='stay?'; return 'stay?'; };
  window.__armed = true;
});
</script></body></html>`

// TestJSDialogsAutoHandledNoWedge is the freeze regression (UAT: a "Leave site?"
// beforeunload froze the whole session). GlassGate enables the Page domain for the
// screencast, so it MUST answer Page.javascriptDialogOpening or the dialog blocks
// the renderer forever (the pixel client has no dialog UI). This proves the
// synchronous dialogs (confirm/alert/prompt) are auto-answered: each timed Eval
// RETURNS (dialog handled) instead of failing with a deadline (wedged renderer).
func TestJSDialogsAutoHandledNoWedge(t *testing.T) {
	cfg := testConfig(t)
	cfg.Security.AllowPrivateTargets = true
	requireChromium(t, cfg)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, dialogProbeHTML)
	}))
	t.Cleanup(srv.Close)

	base := t.TempDir()
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	l, err := Launch(cfg, filepath.Join(base, "profile"), filepath.Join(base, "downloads"), log)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	t.Cleanup(func() { _ = l.Stop() })
	page := l.Page
	// Reproduce the production condition: the screencast enables the Page domain,
	// which hands dialog control to the CDP client. Enabling it here makes the test
	// LOAD-BEARING — if HandleDialogs were removed, the dialogs below would wedge
	// the renderer instead of being auto-answered (without Page enabled, Chromium
	// would auto-dismiss and the test would pass vacuously).
	_ = (proto.PageEnable{}).Call(page)

	if err := page.Navigate(srv.URL); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	if err := page.WaitLoad(); err != nil {
		t.Fatalf("wait load: %v", err)
	}

	// Each synchronous dialog must RETURN within the timeout (auto-handled) — a
	// wedge would surface as a deadline error on the timed Eval.
	cases := []struct{ name, expr, want string }{
		{"confirm", `() => 'r:'+window.confirm('proceed?')`, "r:false"}, // DISMISS -> false
		{"alert", `() => { window.alert('hi'); return 'r:ok' }`, "r:ok"}, // ACCEPT (OK)
		{"prompt", `() => 'r:'+window.prompt('name?')`, "r:null"},        // DISMISS -> null
	}
	for _, c := range cases {
		res, err := page.Timeout(8 * time.Second).Eval(c.expr)
		if err != nil {
			t.Fatalf("%s() wedged the renderer (dialog not auto-handled): %v", c.name, err)
		}
		if got := res.Value.Str(); got != c.want {
			t.Errorf("%s(): got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestBeforeunloadDoesNotBlockNavigation is the faithful UAT repro: with an armed
// onbeforeunload handler, navigating away must PROCEED (the beforeunload dialog is
// auto-accepted), never wedge. Without the handler the nav would hang on the open
// "Leave site?" dialog and the URL would never change.
func TestBeforeunloadDoesNotBlockNavigation(t *testing.T) {
	cfg := testConfig(t)
	cfg.Security.AllowPrivateTargets = true
	requireChromium(t, cfg)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, dialogProbeHTML)
	}))
	t.Cleanup(srv.Close)

	base := t.TempDir()
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	l, err := Launch(cfg, filepath.Join(base, "profile"), filepath.Join(base, "downloads"), log)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	t.Cleanup(func() { _ = l.Stop() })
	page := l.Page
	// Mimic the screencast enabling the Page domain (see the note in the sibling
	// test) so this beforeunload navigation genuinely exercises HandleDialogs.
	_ = (proto.PageEnable{}).Call(page)

	if err := page.Navigate(srv.URL); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	if err := page.WaitLoad(); err != nil {
		t.Fatalf("wait load: %v", err)
	}

	// A real click grants user activation, so the subsequent onbeforeunload dialog
	// actually fires on navigation (the spec gates beforeunload on activation).
	if el, e := page.Element("body"); e == nil {
		_ = el.Click("left", 1)
	}
	// Confirm the handler is armed (best-effort).
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if r, e := page.Eval(`() => !!window.__armed`); e == nil && r.Value.Bool() {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Navigate away — must PROCEED despite the armed beforeunload (auto-accepted).
	target := srv.URL + "/next"
	if err := page.Timeout(10 * time.Second).Navigate(target); err != nil {
		t.Fatalf("navigation blocked by beforeunload (dialog not auto-accepted): %v", err)
	}
	// Poll the URL to confirm the navigation actually landed on /next.
	navDeadline := time.Now().Add(10 * time.Second)
	for {
		info, e := page.Info()
		if e == nil && info.URL == target {
			return // navigation proceeded — freeze fix holds
		}
		if time.Now().After(navDeadline) {
			cur := "?"
			if info != nil {
				cur = info.URL
			}
			t.Fatalf("navigation did not complete (url=%q, want %q) — beforeunload wedged it", cur, target)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
