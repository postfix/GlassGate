// Command tilecapture is a THROWAWAY, ONE-SHOT measurement spike for GlassGate
// Phase 21 (the Tile-Transport Measurement Gate). It launches a headless
// Chromium, drives four capture regimes, and records consecutive near-lossless
// CDP screencast frames to the committed corpus under perf/corpus-tiles/. It is
// NOT part of the server and is NOT run in CI — it produces the durable corpus
// that the hermetic perf/cmd/tilebench harness (and Phase 22's Sink) replays.
//
// It binds NO externally-reachable port: the partial-repaint regime is served on
// an ephemeral 127.0.0.1:0 loopback listener (never :8080), and only Chromium
// (the launched browser) touches the network. Everything else is local disk.
//
// Regimes (D-02):
//   - idle             a text-dominant bbc.com news article, held static
//   - scroll           the same article, programmatically scrolled
//   - navigate         alternating top-level navigations between two articles +
//     scroll offsets so every sampled frame is ~100% different
//     (the CPU worst case: ~100% tiles re-encoded)
//   - partial-repaint  the hermetic perf/workload/partial-repaint.html, whose
//     small ticker region is the only thing that changes
//
// Capture formats (D-03, CAP-01): each regime is captured at BOTH near-lossless
// CDP formats — Page.startScreencast {format:"png"} (truest lossless) and
// {format:"jpeg", quality:95} (near-lossless) — so the gate can report the
// <=256-colour split under each and demonstrate (not assert) capture-format
// sensitivity.
//
// Every Page.screencastFrame is ACKed FIRST (research/PITFALLS Pitfall 2)
// before the bytes are handed to the latest-wins holder the sampler reads.
//
// Usage (run with a generous timeout; NOT async):
//
//	go run ./perf/cmd/tilecapture -out perf/corpus-tiles -jpeg-frames 30 -png-frames 16
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/config"
)

// captureFmt pairs a CDP screencast format with the on-disk extension and the
// per-regime frame budget for that format.
type captureFmt struct {
	name    string // "png" | "jpeg"
	cdp     proto.PageStartScreencastFormat
	quality int // ignored for png
	ext     string
	frames  int
}

// regimeProvenance records, for the corpus README, exactly what was captured.
type regimeProvenance struct {
	Regime     string         `json:"regime"`
	Source     string         `json:"source"`
	Detail     string         `json:"detail"`
	Formats    map[string]int `json:"framesByFormat"`
	FirstBytes map[string]int `json:"firstFrameBytesByFormat"`
}

type provenance struct {
	CapturedAt string             `json:"capturedAt"`
	Host       string             `json:"host"`
	Viewport   string             `json:"viewport"`
	Chromium   string             `json:"chromium"`
	Invocation string             `json:"invocation"`
	Article1   string             `json:"article1"`
	Article2   string             `json:"article2"`
	Regimes    []regimeProvenance `json:"regimes"`
}

func main() {
	outDir := flag.String("out", "perf/corpus-tiles", "corpus output root")
	jpegFrames := flag.Int("jpeg-frames", 30, "frames per regime for the jpeg-q95 set (>=30 for stable percentiles)")
	pngFrames := flag.Int("png-frames", 16, "frames per regime for the png set (>=16; colour-split demo)")
	jpegQ := flag.Int("jpeg-quality", 95, "near-lossless JPEG quality")
	newsIndex := flag.String("news", "https://www.bbc.com/news", "bbc news index to pick articles from")
	settle := flag.Duration("settle", 3*time.Second, "post-navigation settle wait")
	sample := flag.Duration("sample", 120*time.Millisecond, "inter-frame sampling interval")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

	cfg := config.Defaults()
	cfg.Browser.Headless = true
	cfg.Security.AllowPrivateTargets = true // loopback partial-repaint workload

	base, err := os.MkdirTemp("", "tilecapture-*")
	if err != nil {
		fatalf("tempdir: %v", err)
	}
	defer os.RemoveAll(base)

	l, err := browser.Launch(cfg, filepath.Join(base, "profile"), filepath.Join(base, "downloads"), log)
	if err != nil {
		fatalf("launch chromium: %v", err)
	}
	defer func() { _ = l.Stop() }()
	page := l.Page

	// Serve the hermetic partial-repaint workload on an ephemeral loopback port.
	repaintURL, stopSrv, err := serveWorkload("perf/workload/partial-repaint.html")
	if err != nil {
		fatalf("serve workload: %v", err)
	}
	defer stopSrv()

	// Pick two real bbc articles for idle/scroll/navigate; record the URLs.
	art1, art2, err := pickArticles(page, *newsIndex)
	if err != nil {
		fatalf("pick bbc articles: %v", err)
	}
	log.Warn("selected articles", slog.String("article1", art1), slog.String("article2", art2))

	formats := []captureFmt{
		{name: "png", cdp: proto.PageStartScreencastFormatPng, ext: "png", frames: *pngFrames},
		{name: "jpeg", cdp: proto.PageStartScreencastFormatJpeg, quality: *jpegQ, ext: "jpg", frames: *jpegFrames},
	}

	prov := provenance{
		CapturedAt: time.Now().UTC().Format(time.RFC3339),
		Host:       hostname(),
		Viewport:   fmt.Sprintf("%dx%d", cfg.Browser.DefaultWidth, cfg.Browser.DefaultHeight),
		Chromium:   cfg.Browser.ChromiumPath,
		Invocation: fmt.Sprintf("go run ./perf/cmd/tilecapture -out %s -jpeg-frames %d -png-frames %d -jpeg-quality %d",
			*outDir, *jpegFrames, *pngFrames, *jpegQ),
		Article1: art1,
		Article2: art2,
	}

	regimes := []struct {
		name   string
		source string
		detail string
		drive  driver
	}{
		{"idle", art1, "bbc.com article held static (nudge-composited)", idleDriver(art1, *settle)},
		{"scroll", art1, "bbc.com article auto-scrolled via injected rAF", scrollDriver(art1, *settle)},
		{"navigate", art1 + " <-> " + art2, "alternating top-level navigations + scroll offsets (~100% change/frame)", navigateDriver(art1, art2, *settle)},
		{"partial-repaint", repaintURL, "hermetic partial-repaint.html small ticker region", partialDriver(repaintURL, *settle)},
	}

	for _, rg := range regimes {
		rp := regimeProvenance{
			Regime: rg.name, Source: rg.source, Detail: rg.detail,
			Formats: map[string]int{}, FirstBytes: map[string]int{},
		}
		for _, f := range formats {
			log.Warn("capturing", slog.String("regime", rg.name), slog.String("format", f.name), slog.Int("target", f.frames))
			frames, err := captureRegime(page, f, rg.drive, *sample)
			if err != nil {
				fatalf("capture %s/%s: %v", rg.name, f.name, err)
			}
			dir := filepath.Join(*outDir, rg.name, f.name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				fatalf("mkdir %s: %v", dir, err)
			}
			for i, b := range frames {
				name := filepath.Join(dir, fmt.Sprintf("frame-%03d.%s", i, f.ext))
				if err := os.WriteFile(name, b, 0o644); err != nil {
					fatalf("write %s: %v", name, err)
				}
			}
			rp.Formats[f.name] = len(frames)
			if len(frames) > 0 {
				rp.FirstBytes[f.name] = len(frames[0])
			}
			fmt.Printf("%-16s %-4s -> %d frames (first %d bytes)\n", rg.name, f.name, len(frames), rp.FirstBytes[f.name])
		}
		prov.Regimes = append(prov.Regimes, rp)
	}

	// Emit machine-readable provenance next to the corpus (folded into README).
	pj, _ := json.MarshalIndent(prov, "", "  ")
	if err := os.WriteFile(filepath.Join(*outDir, "provenance.json"), append(pj, '\n'), 0o644); err != nil {
		fatalf("write provenance: %v", err)
	}
	fmt.Printf("wrote corpus under %s (provenance.json)\n", *outDir)
}

// driver drives the page for one regime while frames are being sampled. It is
// invoked once per (regime, format) capture with a live latest-wins holder; it
// returns after it has produced `n` sampled frames via the supplied sample fn.
type driver func(page *rod.Page, n int, interval time.Duration, latest *frameHolder, sample func()) error

// frameHolder is the latest-wins store the ACK-first screencast goroutine writes
// and the driver's sampler reads. It mirrors the production 1-slot mailbox shape
// (internal/session), but for a one-shot capture we keep only the newest bytes.
type frameHolder struct {
	mu  sync.Mutex
	buf []byte
	n   int64 // monotonically increasing frame counter (for freshness waits)
}

func (h *frameHolder) put(b []byte) {
	h.mu.Lock()
	h.buf = b
	h.n++
	h.mu.Unlock()
}

func (h *frameHolder) get() ([]byte, int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.buf == nil {
		return nil, h.n
	}
	out := make([]byte, len(h.buf))
	copy(out, h.buf)
	return out, h.n
}

// captureRegime starts a near-lossless screencast, runs the regime driver, and
// returns the sampled frames. The screencast goroutine ACKs every frame FIRST
// (Pitfall 2) before storing it in the latest-wins holder.
func captureRegime(page *rod.Page, f captureFmt, drive driver, interval time.Duration) ([][]byte, error) {
	start := proto.PageStartScreencast{
		Format:    f.cdp,
		MaxWidth:  new(1366),
		MaxHeight: new(768),
	}
	if f.cdp == proto.PageStartScreencastFormatJpeg {
		start.Quality = new(f.quality)
	}
	if err := start.Call(page); err != nil {
		return nil, fmt.Errorf("start screencast: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	evPage := page.Context(ctx)
	holder := &frameHolder{}
	wait := evPage.EachEvent(func(e *proto.PageScreencastFrame) {
		// ACK FIRST — mandatory, or Chromium stalls after one frame (Pitfall 2).
		if err := (proto.PageScreencastFrameAck{SessionID: e.SessionID}.Call(page)); err != nil {
			return
		}
		if len(e.Data) > 0 {
			holder.put(e.Data)
		}
	})
	go wait()
	stop := func() {
		cancel()
		_ = proto.PageStopScreencast{}.Call(page)
	}
	defer stop()

	var frames [][]byte
	sample := func() {
		b, _ := holder.get()
		if b != nil {
			frames = append(frames, b)
		}
	}
	if err := drive(page, f.frames, interval, holder, sample); err != nil {
		return nil, err
	}
	return frames, nil
}

// waitFirstFrame blocks until the holder has received at least one frame (or a
// deadline elapses), so the first sample is never nil on a slow first paint.
func waitFirstFrame(h *frameHolder, d time.Duration) {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if _, n := h.get(); n > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// nudgeJS is an invisible compositor-only animation: a 0-size fixed element whose
// 3D transform advances every rAF. It forces Chromium to keep producing
// compositor frames (so screencast keeps emitting) WITHOUT changing any visible
// pixel — the honest way to sample consecutive frames of a static page (idle).
const nudgeJS = `() => {
  if (window.__ggNudge) return;
  var el = document.createElement('div');
  el.style.cssText = 'position:fixed;left:0;top:0;width:0;height:0;pointer-events:none;opacity:0;will-change:transform;';
  document.documentElement.appendChild(el);
  var k = 0;
  function step(){ k = (k + 1) % 1000; el.style.transform = 'translate3d(0,0,' + (k*0.0001) + 'px)'; window.__ggNudge = requestAnimationFrame(step); }
  window.__ggNudge = requestAnimationFrame(step);
}`

const stopNudgeJS = `() => { if (window.__ggNudge) { cancelAnimationFrame(window.__ggNudge); window.__ggNudge = 0; } }`

// scrollJS injects a rAF auto-scroll that advances scrollY every frame and wraps
// at the bottom, producing a continuous stream of distinct scrolled frames.
const scrollJS = `() => {
  if (window.__ggScroll) return;
  function step(){
    var max = Math.max(1, document.body.scrollHeight - window.innerHeight);
    var y = (window.scrollY + 24);
    if (y >= max) y = 0;
    window.scrollTo(0, y);
    window.__ggScroll = requestAnimationFrame(step);
  }
  window.__ggScroll = requestAnimationFrame(step);
}`

const stopScrollJS = `() => { if (window.__ggScroll) { cancelAnimationFrame(window.__ggScroll); window.__ggScroll = 0; window.scrollTo(0,0); } }`

func idleDriver(url string, settle time.Duration) driver {
	return func(page *rod.Page, n int, interval time.Duration, h *frameHolder, sample func()) error {
		if err := navigateAndSettle(page, url, settle); err != nil {
			return err
		}
		if _, err := page.Eval(nudgeJS); err != nil {
			return err
		}
		defer page.Eval(stopNudgeJS)
		waitFirstFrame(h, 5*time.Second)
		for range n {
			time.Sleep(interval)
			sample()
		}
		return nil
	}
}

func scrollDriver(url string, settle time.Duration) driver {
	return func(page *rod.Page, n int, interval time.Duration, h *frameHolder, sample func()) error {
		if err := navigateAndSettle(page, url, settle); err != nil {
			return err
		}
		if _, err := page.Eval(scrollJS); err != nil {
			return err
		}
		defer page.Eval(stopScrollJS)
		waitFirstFrame(h, 5*time.Second)
		for range n {
			time.Sleep(interval)
			sample()
		}
		return nil
	}
}

// navigateDriver samples ONE settled frame per top-level navigation, alternating
// between the two articles and cycling scroll offsets, so each consecutive
// sampled frame differs ~100% (the CPU worst case: ~100% tiles re-encoded).
func navigateDriver(a, b string, settle time.Duration) driver {
	return func(page *rod.Page, n int, interval time.Duration, h *frameHolder, sample func()) error {
		urls := []string{a, b}
		offsets := []int{0, 900, 1800}
		for i := range n {
			url := urls[i%2]
			if err := navigateAndSettle(page, url, settle); err != nil {
				return err
			}
			off := offsets[(i/2)%len(offsets)]
			if _, err := page.Eval(fmt.Sprintf(`() => window.scrollTo(0, %d)`, off)); err != nil {
				return err
			}
			// Nudge one composite so the holder has the post-scroll settled frame.
			if _, err := page.Eval(nudgeJS); err != nil {
				return err
			}
			time.Sleep(interval + 200*time.Millisecond)
			page.Eval(stopNudgeJS)
			sample()
		}
		return nil
	}
}

func partialDriver(url string, settle time.Duration) driver {
	return func(page *rod.Page, n int, interval time.Duration, h *frameHolder, sample func()) error {
		if err := navigateAndSettle(page, url, settle); err != nil {
			return err
		}
		// The workload self-animates via rAF; no injection needed.
		waitFirstFrame(h, 5*time.Second)
		for range n {
			time.Sleep(interval)
			sample()
		}
		return nil
	}
}

func navigateAndSettle(page *rod.Page, url string, settle time.Duration) error {
	if err := page.Navigate(url); err != nil {
		return fmt.Errorf("navigate %s: %w", url, err)
	}
	if err := page.WaitLoad(); err != nil {
		// Some pages never fire a clean load; the settle wait below still applies.
		_ = err
	}
	time.Sleep(settle)
	return nil
}

// pickArticles loads the bbc news index and returns two distinct article URLs.
func pickArticles(page *rod.Page, index string) (string, string, error) {
	if err := navigateAndSettle(page, index, 3*time.Second); err != nil {
		return "", "", err
	}
	obj, err := page.Eval(`() => {
		const seen = new Set();
		const out = [];
		for (const a of document.querySelectorAll('a[href]')) {
			let h = a.href;
			if (!h) continue;
			// bbc article URLs contain /news/articles/ or /news/<slug>-<digits>.
			if (/\/news\/(articles\/|[a-z0-9-]*-?\d{6,})/.test(h) && !seen.has(h)) {
				seen.add(h);
				out.push(h);
			}
			if (out.length >= 8) break;
		}
		return out;
	}`)
	if err != nil {
		return "", "", err
	}
	var urls []string
	if err := obj.Value.Unmarshal(&urls); err != nil {
		return "", "", err
	}
	if len(urls) < 2 {
		return "", "", fmt.Errorf("found only %d article links on %s", len(urls), index)
	}
	return urls[0], urls[1], nil
}

// serveWorkload serves a single local file on an ephemeral 127.0.0.1 port and
// returns its URL + a stop function. It NEVER binds :8080.
func serveWorkload(path string) (string, func(), error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", nil, err
	}
	if _, err := os.Stat(abs); err != nil {
		return "", nil, fmt.Errorf("workload %s: %w", abs, err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeFile(w, r, abs)
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	url := fmt.Sprintf("http://%s/", ln.Addr().String())
	stop := func() { _ = srv.Close() }
	return url, stop, nil
}

func hostname() string {
	h, err := os.Hostname()
	if err != nil {
		return "unknown"
	}
	return h
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "tilecapture: "+format+"\n", a...)
	os.Exit(1)
}
