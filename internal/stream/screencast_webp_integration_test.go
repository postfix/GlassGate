//go:build cgo

package stream

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/image/webp"

	"github.com/postfix/GlassGate/internal/session"
)

// TestScreencastWebPEndToEnd drives the full config->codec->transform->sink path
// with a real Chromium: with streaming.format=webp, the base64 "frame" envelopes
// must carry format "webp" and a payload that decodes as a valid WebP image
// (CODEC-01/02 end-to-end). cgo build only (the webp codec + decoder).
func TestScreencastWebPEndToEnd(t *testing.T) {
	cfg := streamTestConfig(t)
	requireChromium(t, cfg)
	cfg.Streaming.Format = "webp"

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
	sess.Navigate(srv.URL)

	stop, err := Start(sess.Page, sess, cfg, logger)
	if err != nil {
		t.Fatalf("stream.Start: %v", err)
	}
	sess.SetStreamStop(stop)

	count, first := collectFrames(sess, 3*time.Second)
	if count == 0 || first == nil {
		t.Fatalf("no webp frames captured in 3s (count=%d)", count)
	}

	var fm struct {
		Type   string `json:"type"`
		Format string `json:"format"`
		Data   string `json:"data"`
	}
	if err := json.Unmarshal(first, &fm); err != nil {
		t.Fatalf("frame is not JSON: %v", err)
	}
	if fm.Type != "frame" || fm.Format != "webp" {
		t.Fatalf("frame envelope type=%q format=%q, want frame/webp", fm.Type, fm.Format)
	}
	raw, err := base64.StdEncoding.DecodeString(fm.Data)
	if err != nil {
		t.Fatalf("frame data not valid base64: %v", err)
	}
	cfgImg, err := webp.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("frame payload is not decodable WebP: %v", err)
	}
	t.Logf("WEBP E2E: %d frames; first %dx%d, %d webp bytes", count, cfgImg.Width, cfgImg.Height, len(raw))
}
