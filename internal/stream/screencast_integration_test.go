package stream

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// animatedPage repaints continuously via a CSS animation, so Chromium's
// compositor keeps producing screencast frames — a static page would emit ~1
// frame regardless of the ack, defeating the ack test's premise.
const animatedPage = `<!doctype html><html><head><meta charset="utf-8"><style>
html,body{margin:0;height:100%;background:#111}
.box{position:absolute;top:50%;left:50%;width:120px;height:120px;margin:-60px;
background:linear-gradient(#f0f,#0ff);animation:spin 1s linear infinite}
@keyframes spin{from{transform:rotate(0)}to{transform:rotate(360deg)}}
</style></head><body><div class="box"></div></body></html>`

func streamTestConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.Defaults()
	// Explicit auto (non-tile): these screencast tests exercise the whole-frame
	// codec path (jpeg/webp Transform + the default base64 "frame" envelope),
	// which tile mode bypasses (near-lossless capture handed verbatim to the tile
	// Sink). Pin it rather than ride the tile default (v4.0/PERF-07).
	cfg.Streaming.Transport = "auto"
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Browser.Headless = true
	// The animated target is served on loopback; permit it (SPEC §15).
	cfg.Security.AllowPrivateTargets = true
	cfg.Sessions.AbsoluteTimeout = config.Duration(5 * time.Minute)
	return cfg
}

func requireChromium(t *testing.T, cfg config.Config) {
	t.Helper()
	info, err := os.Stat(cfg.Browser.ChromiumPath)
	if err != nil || info.IsDir() {
		t.Skipf("chromium not available at %q; skipping screencast integration test", cfg.Browser.ChromiumPath)
	}
}

// collectFrames drains sess.Frames() for d, returning how many arrived and the
// first frame's raw JSON. The 1-slot latest-wins channel drops stale frames
// between reads, so this counts delivered (not produced) frames — enough to
// distinguish "stream flowing" (many) from "stalled after the ack" (≈1).
func collectFrames(sess *session.Session, d time.Duration) (int, []byte) {
	var count int
	var first []byte
	deadline := time.After(d)
	for {
		select {
		case f := <-sess.Frames():
			count++
			if first == nil {
				first = f.Meta
			}
		case <-deadline:
			return count, first
		}
	}
}

// TestScreencastAckKeepsStreamAlive is the key acceptance test (Pitfall 2): with
// the mandatory frame-ack wired, a continuously-repainting page yields a
// SUSTAINED stream of frames. Without the ack Chromium stalls at ~1 frame, so a
// count well above that proves the ack is in place. It also verifies the frame
// envelope is valid base64 JPEG (magic FF D8) — i.e. rod's decoded []byte is
// re-encoded exactly once, not double-encoded.
func TestScreencastAckKeepsStreamAlive(t *testing.T) {
	cfg := streamTestConfig(t)
	requireChromium(t, cfg)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, animatedPage)
	}))
	defer srv.Close()

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	m := session.New(cfg, logger)
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	sess, err := m.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	// Load the animated page so the compositor has fresh content to stream.
	sess.Navigate(srv.URL)

	stop, err := Start(sess.Page, sess, cfg, logger)
	if err != nil {
		t.Fatalf("stream.Start: %v", err)
	}
	// Exercise the real teardown wiring (Manager.Close -> stopStream -> stop).
	sess.SetStreamStop(stop)

	count, first := collectFrames(sess, 2*time.Second)
	t.Logf("ACK TEST: received %d frames in 2s (headless)", count)

	if count < 5 {
		t.Fatalf("received %d frames in 2s, want >=5 — the ack is likely not wired (Chromium stalls at ~1 frame)", count)
	}
	if first == nil {
		t.Fatal("no frame captured to validate")
	}

	var fm struct {
		Type   string `json:"type"`
		Seq    uint64 `json:"seq"`
		Format string `json:"format"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
		Data   string `json:"data"`
	}
	if err := json.Unmarshal(first, &fm); err != nil {
		t.Fatalf("frame is not JSON: %v", err)
	}
	if fm.Type != "frame" || fm.Format != "jpeg" {
		t.Errorf("frame envelope type=%q format=%q, want frame/jpeg", fm.Type, fm.Format)
	}
	if fm.Seq == 0 {
		t.Errorf("frame seq = 0, want a positive per-session counter")
	}
	raw, err := base64.StdEncoding.DecodeString(fm.Data)
	if err != nil {
		t.Fatalf("frame data is not valid base64: %v", err)
	}
	if len(raw) < 2 || raw[0] != 0xFF || raw[1] != 0xD8 {
		t.Errorf("decoded frame is not a JPEG (magic %x); data may be double-encoded", raw[:min(4, len(raw))])
	}
	t.Logf("ACK TEST: first frame %dx%d, %d JPEG bytes, seq=%d", fm.Width, fm.Height, len(raw), fm.Seq)

	// Update-after-nav (loose): reloading keeps frames flowing.
	sess.Reload()
	post, _ := collectFrames(sess, 1500*time.Millisecond)
	t.Logf("POST-NAV: received %d frames in 1.5s", post)
	if post == 0 {
		t.Errorf("no frames after navigation, want frames to keep flowing")
	}
}
