package tile

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"testing"

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// newBuildSink returns a Sink whose buildFrame/ForceKeyframe/dedup can be driven
// directly. buildFrame never touches the session, so a zero-value session
// pointer is enough — no Manager, no browser, no disk. Use newMetricsSink for
// the SendFrame path (which records on the session's metrics recorder).
func newBuildSink(opts Options) *Sink {
	return NewSink(&session.Session{}, slog.New(slog.NewJSONHandler(io.Discard, nil)), opts)
}

// newMetricsSink builds a real session via a fake launcher (no Chromium) with
// metrics ENABLED, so the SendFrame path can be exercised end to end and its
// RecordEncoded proven through the session's live recorder Snapshot.
func newMetricsSink(t *testing.T, opts Options) (*Sink, *session.Session) {
	t.Helper()
	cfg := config.Defaults()
	cfg.Metrics.Enabled = true
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	mgr := session.New(cfg, logger)
	mgr.SetLauncher(func(_ config.Config, profileDir, downloadDir string, _ *slog.Logger) (*browser.Launched, error) {
		return &browser.Launched{ProfileDir: profileDir, DownloadDir: downloadDir}, nil
	})
	t.Cleanup(mgr.Shutdown)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create fake session: %v", err)
	}
	return NewSink(sess, logger, opts), sess
}

// fillTile paints rect r of img a solid colour c.
func fillTile(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

// solidFrame builds a w x h opaque frame filled with colour c.
func solidFrame(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fillTile(img, img.Bounds(), c)
	return img
}

// pngBytes / jpegBytes encode a synthetic frame to the wire bytes buildFrame
// consumes (the near-lossless capture form).
func pngBytes(t *testing.T, img *image.RGBA) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

func jpegBytes(t *testing.T, img *image.RGBA, q int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
		t.Fatalf("jpeg encode: %v", err)
	}
	return buf.Bytes()
}

// changedOrigins returns the set of changed-tile top-left origins from a
// buildFrame result, for order-independent set comparison.
func changedOrigins(updates []tileUpdate) map[image.Point]bool {
	out := make(map[image.Point]bool, len(updates))
	for _, u := range updates {
		out[u.Rect.Min] = true
	}
	return out
}
