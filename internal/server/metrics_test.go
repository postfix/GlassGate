package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// newMetricsServer builds a metrics-enabled fake-launcher server and returns it
// alongside the manager so tests can seed a session's recorder directly.
func newMetricsServer(t *testing.T) (*httptest.Server, *session.Manager) {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	cfg.Metrics.Enabled = true
	cfg.Sessions.RootDir = t.TempDir()
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(fakeLaunch)
	t.Cleanup(mgr.Shutdown)
	srv := New(cfg, mgr, logger)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr
}

// TestDebugMetricsRouteAbsentWhenDisabled confirms default-OFF: with metrics off
// the /debug/metrics route is never registered, so a scrape 404s.
func TestDebugMetricsRouteAbsentWhenDisabled(t *testing.T) {
	ts := newTestServer(t) // config.Defaults() -> metrics disabled
	resp, err := http.Get(ts.URL + "/debug/metrics")
	if err != nil {
		t.Fatalf("GET /debug/metrics: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (route unregistered when metrics off)", resp.StatusCode)
	}
}

// TestDebugMetricsEndpointSeeded proves the endpoint shape when metrics are on:
// it emits {session_id, ...Snapshot} per live session with the Snapshot fields
// flattened at top level, and reflects seeded records (wire > raw ~1.33,
// producedFPS >= deliveredFPS).
func TestDebugMetricsEndpointSeeded(t *testing.T) {
	ts, mgr := newMetricsServer(t)
	id := mintSession(t, ts)

	sess, ok := mgr.Get(id)
	if !ok {
		t.Fatalf("session %s not found", id)
	}
	rec := sess.Metrics()
	const frames = 100
	for i := range frames {
		rec.RecordProduced()
		raw := 1000 + i%400
		wire := raw * 4 / 3 // base64 inflation
		rec.RecordEncoded(raw, wire, int64(400_000+i))
		if i%2 == 0 { // half the frames delivered -> produced >= delivered
			rec.RecordSent(wire, int64(150_000+i))
		} else {
			rec.RecordDropped()
		}
	}

	resp, err := http.Get(ts.URL + "/debug/metrics")
	if err != nil {
		t.Fatalf("GET /debug/metrics: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	t.Logf("/debug/metrics response: %s", body)

	var got []debugMetrics
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("metrics entries = %d, want 1", len(got))
	}
	m := got[0]
	if m.SessionID != id {
		t.Errorf("session_id = %q, want %q", m.SessionID, id)
	}
	if m.Counts.FramesProduced != frames {
		t.Errorf("framesProduced = %d, want %d", m.Counts.FramesProduced, frames)
	}
	if m.Counts.FramesDelivered != frames/2 {
		t.Errorf("framesDelivered = %d, want %d", m.Counts.FramesDelivered, frames/2)
	}
	if m.Counts.FramesDropped != frames/2 {
		t.Errorf("framesDropped = %d, want %d", m.Counts.FramesDropped, frames/2)
	}
	rawP50 := m.LocalhostValid.RawSizeBytes.P50
	wireP50 := m.LocalhostValid.WireSizeBytes.P50
	if wireP50 <= rawP50 {
		t.Errorf("wire p50 %v not > raw p50 %v", wireP50, rawP50)
	}
	if ratio := wireP50 / rawP50; ratio < 1.30 || ratio > 1.36 {
		t.Errorf("wire/raw ratio = %v, want ~1.33", ratio)
	}
	if m.LocalhostValid.ProducedFPS < m.LocalhostValid.DeliveredFPS {
		t.Errorf("producedFPS %v < deliveredFPS %v", m.LocalhostValid.ProducedFPS, m.LocalhostValid.DeliveredFPS)
	}
	if m.NetworkDependent.BandwidthBytesPerSec <= 0 {
		t.Errorf("bandwidthBytesPerSec = %v, want > 0", m.NetworkDependent.BandwidthBytesPerSec)
	}
}

// requireChromium skips when no Chromium binary is present, mirroring the
// browser/input integration harnesses.
func requireChromium(t *testing.T, cfg config.Config) {
	t.Helper()
	info, err := os.Stat(cfg.Browser.ChromiumPath)
	if err != nil || info.IsDir() {
		t.Skipf("chromium not available at %q; skipping metrics integration test", cfg.Browser.ChromiumPath)
	}
}

// animatedPageHTML keeps Chromium's compositor repainting via a rAF canvas loop,
// so the screencast keeps emitting frames (a static page repaints once and stops).
const animatedPageHTML = `<!doctype html><html><head><meta charset="utf-8"></head>
<body style="margin:0;background:#000">
<canvas id="c" width="640" height="480"></canvas>
<script>
var cv=document.getElementById('c'),x=cv.getContext('2d'),t=0;
function f(){t++;x.fillStyle='rgb('+(t%256)+','+((t*3)%256)+','+((t*7)%256)+')';
x.fillRect(0,0,640,480);x.fillStyle='#fff';x.fillRect((t*9)%600,(t*5)%440,40,40);
requestAnimationFrame(f);}requestAnimationFrame(f);
</script></body></html>`

// TestMetricsIntegrationChromium drives a REAL headless Chromium end-to-end: a
// session streams frames from an animated loopback page, a WS client drains
// them, and /debug/metrics reports nonzero produced/delivered frames with wire >
// raw (~33% base64 inflation) and producedFPS >= deliveredFPS. Skip-if-absent
// and time-bounded. It never binds :8080 (httptest picks a random port) and
// tears down its own Chromium.
func TestMetricsIntegrationChromium(t *testing.T) {
	animated := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, animatedPageHTML)
	}))
	t.Cleanup(animated.Close)

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := config.Defaults()
	// Explicit ws-base64: this test asserts the ~33% base64 wire inflation
	// (wireP50 > rawP50), which only holds on the base64 wire format — pin it
	// rather than ride the tile default (v4.0/PERF-07), whose binary tile
	// envelopes carry no such inflation.
	cfg.Streaming.Transport = "ws-base64"
	cfg.Metrics.Enabled = true
	cfg.Browser.Headless = true
	cfg.Security.AllowPrivateTargets = true // the animated page is loopback
	cfg.Server.StartURL = animated.URL
	cfg.Sessions.RootDir = t.TempDir()
	requireChromium(t, cfg)

	mgr := session.New(cfg, logger) // real browser.Launch (no SetLauncher)
	t.Cleanup(mgr.Shutdown)
	t.Cleanup(func() {
		for _, s := range mgr.List() {
			mgr.Close(s.ID)
		}
	})
	srv := New(cfg, mgr, logger)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	id := mintSession(t, ts) // launches Chromium

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/" + id
	c, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	c.SetReadLimit(1 << 20)

	// Drain frames for a bounded window so the pump keeps delivering.
	readCtx, readCancel := context.WithTimeout(ctx, 6*time.Second)
	defer readCancel()
	read := 0
	for {
		if _, _, err := c.Read(readCtx); err != nil {
			break
		}
		read++
	}
	if read == 0 {
		t.Fatal("client read 0 messages; expected status + frames")
	}

	resp, err := http.Get(ts.URL + "/debug/metrics")
	if err != nil {
		t.Fatalf("GET /debug/metrics: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got []debugMetrics
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("metrics entries = %d, want 1", len(got))
	}
	m := got[0]
	t.Logf("integration snapshot: %+v", m)
	if m.Counts.FramesProduced == 0 {
		t.Error("framesProduced = 0, want > 0")
	}
	if m.Counts.FramesDelivered == 0 {
		t.Error("framesDelivered = 0, want > 0")
	}
	if m.LocalhostValid.ProducedFPS < m.LocalhostValid.DeliveredFPS {
		t.Errorf("producedFPS %v < deliveredFPS %v", m.LocalhostValid.ProducedFPS, m.LocalhostValid.DeliveredFPS)
	}
	rawP50 := m.LocalhostValid.RawSizeBytes.P50
	wireP50 := m.LocalhostValid.WireSizeBytes.P50
	if rawP50 > 0 && wireP50 <= rawP50 {
		t.Errorf("wire p50 %v not > raw p50 %v (expected ~33%% base64 inflation)", wireP50, rawP50)
	}
}
