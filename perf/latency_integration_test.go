package perf

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/server"
	"github.com/postfix/GlassGate/internal/session"
)

// animatedPageHTML keeps the server-side Chromium's compositor repainting via a
// rAF canvas loop, so the screencast keeps emitting frames for the client to
// render (a static page repaints once and stops).
const animatedPageHTML = `<!doctype html><html><head><meta charset="utf-8"></head>
<body style="margin:0;background:#000">
<canvas id="c" width="640" height="480"></canvas>
<script>
var cv=document.getElementById('c'),x=cv.getContext('2d'),t=0;
function f(){t++;x.fillStyle='rgb('+(t%256)+','+((t*3)%256)+','+((t*7)%256)+')';
x.fillRect(0,0,640,480);x.fillStyle='#fff';x.fillRect((t*9)%600,(t*5)%440,40,40);
requestAnimationFrame(f);}requestAnimationFrame(f);
</script></body></html>`

// requireChromium skips when no Chromium binary is present, mirroring the
// internal/* integration harnesses.
func requireChromium(t *testing.T, cfg config.Config) {
	t.Helper()
	info, err := os.Stat(cfg.Browser.ChromiumPath)
	if err != nil || info.IsDir() {
		t.Skipf("chromium not available at %q; skipping latency-hook integration test", cfg.Browser.ChromiumPath)
	}
}

// mintSession creates a session (launching its server-side Chromium) via the
// JSON API and returns its id.
func mintSession(t *testing.T, ts *httptest.Server) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/session/new", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /session/new: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /session/new status = %d, want 200", resp.StatusCode)
	}
	var body struct {
		SessionID string `json:"session_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode session_new: %v", err)
	}
	if body.SessionID == "" {
		t.Fatal("session_new returned empty session_id")
	}
	return body.SessionID
}

// launchClientBrowser starts a bare headless Chromium (no SSRF guard — this is
// the local CLIENT browser, not a remote-browsing session) and returns a
// connected Rod browser plus teardown.
func launchClientBrowser(t *testing.T, cfg config.Config) *rod.Browser {
	t.Helper()
	l := launcher.New().
		Bin(cfg.Browser.ChromiumPath).
		UserDataDir(t.TempDir()).
		HeadlessNew(true).
		Leakless(true).
		Set("no-first-run").
		Set("no-default-browser-check").
		Set("disable-dev-shm-usage")
	if cfg.Browser.NoSandbox {
		l.NoSandbox(true)
	}
	u, err := l.Launch()
	if err != nil {
		t.Fatalf("launch client chromium: %v", err)
	}
	t.Cleanup(func() {
		l.Kill()
		l.Cleanup()
	})
	b := rod.New().ControlURL(u).NoDefaultDevice()
	if err := b.Connect(); err != nil {
		t.Fatalf("connect client chromium: %v", err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b
}

// TestLatencyHookIntegrationChromium drives the FULL glass-to-glass path with
// two real headless Chromiums: a GlassGate session streams frames from an
// animated loopback page, and a separate CLIENT Chromium loads /browser/{id},
// runs web/client.js, and renders those frames. It then reads the passive
// window.__ggMetrics ring out-of-band via page.Eval and asserts the recorded
// per-frame timings are sane (monotonic seq, non-negative decode, positive
// server stamp), finally computing decode-latency percentiles with the T4
// extraction helper. Skip-if-absent, time-bounded, never binds :8080.
func TestLatencyHookIntegrationChromium(t *testing.T) {
	animated := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, animatedPageHTML)
	}))
	t.Cleanup(animated.Close)

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Browser.Headless = true
	cfg.Security.AllowPrivateTargets = true // both the animated page and the client load loopback
	cfg.Server.StartURL = animated.URL
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Sessions.IdleTimeout = config.Duration(5 * time.Minute)
	cfg.Sessions.AbsoluteTimeout = config.Duration(5 * time.Minute)
	cfg.Sessions.DisconnectGrace = config.Duration(5 * time.Minute)
	requireChromium(t, cfg)

	mgr := session.New(cfg, logger)
	t.Cleanup(mgr.Shutdown)
	t.Cleanup(func() {
		for _, s := range mgr.List() {
			mgr.Close(s.ID)
		}
	})
	srv := server.New(cfg, mgr, logger)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	id := mintSession(t, ts) // launches the server-side Chromium session

	// Client browser loads the thin client, which opens the WS and renders frames.
	client := launchClientBrowser(t, cfg)
	page, err := client.Page(proto.TargetCreateTarget{URL: ts.URL + "/browser/" + id})
	if err != nil {
		t.Fatalf("open client page: %v", err)
	}
	if err := page.Timeout(20 * time.Second).WaitLoad(); err != nil {
		t.Fatalf("client page load: %v", err)
	}

	// Let frames flow and render for a bounded window so the ring fills.
	time.Sleep(6 * time.Second)

	res, err := page.Timeout(10 * time.Second).Eval(`() => JSON.stringify(window.__ggMetrics || [])`)
	if err != nil {
		t.Fatalf("eval window.__ggMetrics: %v", err)
	}
	raw := []byte(res.Value.Str())

	entries, err := ParseGGMetrics(raw)
	if err != nil {
		t.Fatalf("parse __ggMetrics: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("window.__ggMetrics empty; the client latency hook produced no timings")
	}

	// Seq must be strictly increasing in recorded order (the stale-seq drop only
	// records newer frames, and rAF callbacks for sequential frames fire in FIFO
	// order).
	for i := 1; i < len(entries); i++ {
		if entries[i].Seq <= entries[i-1].Seq {
			t.Errorf("seq not strictly increasing at index %d: %d then %d", i, entries[i-1].Seq, entries[i].Seq)
			break
		}
	}

	// Every timing must be physically plausible.
	for _, e := range entries {
		if e.Arrival <= 0 {
			t.Errorf("seq %d: arrival %v not positive", e.Seq, e.Arrival)
		}
		if e.Rendered < e.Arrival {
			t.Errorf("seq %d: rendered %v < arrival %v (negative decode)", e.Seq, e.Rendered, e.Arrival)
		}
		if e.ServerTS <= 0 {
			t.Errorf("seq %d: serverTS %v not positive", e.Seq, e.ServerTS)
		}
	}

	cl := ComputeClientLatency(entries, ExtractOptions{})
	t.Logf("__ggMetrics: %d entries; first=%+v last=%+v", len(entries), entries[0], entries[len(entries)-1])
	t.Logf("client decode latency: p50=%.3fms p95=%.3fms (samples=%d, warm-up trimmed=%d)",
		cl.DecodeMS.P50, cl.DecodeMS.P95, cl.Samples, cl.Trimmed)
	if cl.DecodeMS.P50 < 0 {
		t.Errorf("decode p50 %v is negative", cl.DecodeMS.P50)
	}
}
