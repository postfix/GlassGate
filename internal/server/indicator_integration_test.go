package server

// Browser-driven integration test for the connection-indicator UI toggle
// (ui.show_connection_indicator). It drives a REAL headless Chromium as the THIN
// CLIENT — the browser a user points at the server — pointed at the served
// /browser/{id} page, and asserts the actual rendered state of the #status
// connection indicator: visible by default, hidden when the operator disables it
// in config. This locks in the full path (config -> template injection ->
// client.js -> DOM) that the unit tests only cover in halves.
//
// The server-side per-session Chromium is faked (newTestServer's fakeLaunch), so
// exactly one real browser runs (the client). Skipped when no Chromium binary is
// present, mirroring the internal/browser and internal/input integration tests.

import (
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
)

// clientBrowser launches a plain headless Chromium to act as the thin client. It
// carries no SSRF guard or viewport pinning (that is the faked server-side
// session browser's job), so it simply renders the served page and runs the real
// client.js. The process tree is killed and the temp profile removed at test end.
func clientBrowser(t *testing.T, chromiumPath string) *rod.Browser {
	t.Helper()
	l := launcher.New().
		Bin(chromiumPath).
		UserDataDir(t.TempDir()).
		HeadlessNew(true).
		Leakless(true).
		Set("no-first-run").
		Set("no-default-browser-check").
		Set("disable-dev-shm-usage")
	u, err := l.Launch()
	if err != nil {
		l.Kill()
		t.Fatalf("launch client chromium: %v", err)
	}
	t.Cleanup(func() {
		l.Kill()
		l.Cleanup()
	})
	br := rod.New().ControlURL(u).NoDefaultDevice()
	if err := br.Connect(); err != nil {
		t.Fatalf("connect client chromium: %v", err)
	}
	t.Cleanup(func() { _ = br.Close() })
	return br
}

// indicatorDisplay opens the thin-client page for a session in the client browser
// and returns the computed CSS `display` of the #status connection indicator once
// the page has loaded (client.js is parser-blocking, so it has run by WaitLoad).
// "none" means client.js hid it per the injected config; anything else is shown.
func indicatorDisplay(t *testing.T, br *rod.Browser, pageURL string) string {
	t.Helper()
	page, err := br.Page(proto.TargetCreateTarget{URL: pageURL})
	if err != nil {
		t.Fatalf("open client page %s: %v", pageURL, err)
	}
	t.Cleanup(func() { _ = page.Close() })
	if err := page.Timeout(20 * time.Second).WaitLoad(); err != nil {
		t.Fatalf("wait page load: %v", err)
	}
	res, err := page.Eval(`() => getComputedStyle(document.getElementById('status')).display`)
	if err != nil {
		t.Fatalf("eval #status display: %v", err)
	}
	return res.Value.Str()
}

// TestConnectionIndicatorShownByDefault: with the default config the #status
// overlay is rendered (not hidden) in a real browser.
func TestConnectionIndicatorShownByDefault(t *testing.T) {
	cfg := config.Defaults()
	requireChromium(t, cfg)
	ts := newTestServer(t) // config.Defaults(): ShowConnectionIndicator = true
	id := mintSession(t, ts)
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	if got := indicatorDisplay(t, br, ts.URL+"/browser/"+id); got == "none" || got == "" {
		t.Errorf("connection indicator display = %q, want visible by default", got)
	}
}

// TestConnectionIndicatorHiddenWhenDisabled: ui.show_connection_indicator=false
// makes client.js hide the #status overlay (computed display:none) in a real
// browser — the end-to-end proof of the toggle.
func TestConnectionIndicatorHiddenWhenDisabled(t *testing.T) {
	cfg := config.Defaults()
	cfg.UI.ShowConnectionIndicator = false
	requireChromium(t, cfg)
	ts := newTestServerWithConfig(t, cfg)
	id := mintSession(t, ts)
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	if got := indicatorDisplay(t, br, ts.URL+"/browser/"+id); got != "none" {
		t.Errorf("connection indicator display = %q, want \"none\" when disabled", got)
	}
}
