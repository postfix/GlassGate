package perf

// runner.go is the Phase-8 fixed-workload baseline runner (PERF-03, PERF-05,
// D-04/D-09). It captures the FROZEN base64-JPEG-over-WebSocket baseline from a
// hermetic deterministic workload with a HYBRID harness:
//
//   - a headless Chromium (Rod) loads /browser/{id}, runs web/client.js, and
//     renders real frames -> client decode CPU + glass-to-glass latency, read
//     out-of-band from window.__ggMetrics (localhost_valid);
//   - a Go WebSocket measurement client on /ws/{id} drains frames -> server-side
//     produced/delivered FPS, drop, bandwidth, and per-frame marshal/send/size
//     percentiles (scraped from /debug/metrics), and simultaneously CAPTURES the
//     JPEG corpus by base64-decoding the wire frames (the exact bytes the server
//     encoded). It preserves SetReadLimit(1<<20) (forward-looking XPORT-04).
//
// The two probes run on SEPARATE sessions, sequentially, so the server-side
// CPU-timing metrics are not perturbed by a second server-side Chromium and the
// browser client (low-perturbation-instrumentation). Warm-up trim + percentiles
// + variance are computed off-line here, never in the streaming hot path.
//
// It composes the 08-02 helpers (extract.go client timings, netem.go link
// honesty) and the cpumsframe standalone helper; it adds nothing to the live
// render path.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/metrics"
	"github.com/postfix/GlassGate/internal/server"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/perf/cpumsframe"
)

// wsFrame is the client-side view of the SPEC §11 Option A frame envelope. The
// Data field is []byte, so encoding/json base64-DECODES the wire "data" string
// back into the exact raw JPEG bytes the server encoded — that is how the corpus
// is captured without a codec of our own.
type wsFrame struct {
	Type   string `json:"type"`
	Seq    uint64 `json:"seq"`
	TS     int64  `json:"ts"`
	Format string `json:"format"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Data   []byte `json:"data"`
}

// RunConfig parameterizes one baseline capture.
type RunConfig struct {
	ChromiumPath string        // path to the Chromium binary
	Headless     bool          // run both server-side and client Chromium headless
	Duration     time.Duration // steady-state capture window per probe
	WarmupTrim   float64       // leading warm-up fraction dropped before percentiles
	CorpusCap    int           // max frames retained per run for corpus + cpumsframe
	Netem        Profile       // link-shaping profile (degrades gracefully off-root)
	Logger       *slog.Logger  // server/manager logger (nil -> discard)
	Out          io.Writer     // progress + netem notices (nil -> discard)
	// Transport pins the screencast wire format for this capture (XPORT-05):
	// "" leaves the config default ("auto": base64 for the Go WS probe, and the
	// browser probe negotiates binary), "ws-binary" forces Option B, "ws-base64"
	// forces Option A. The compare command forces the two modes to measure them.
	Transport string
}

// RunResult is one run's captured metrics. Rate metrics (FPS/drop/bandwidth) are
// windowed over the steady-state interval (first frame -> end) so they are not
// diluted by session-launch/connect idle time; per-frame percentiles come from
// the session's reservoirs at end of window.
type RunResult struct {
	ProducedFPS          float64
	DeliveredFPS         float64
	DropCount            uint64
	BandwidthBytesPerSec float64

	MarshalMS     metrics.Percentile
	SendMS        metrics.Percentile
	RawSizeBytes  metrics.Percentile
	WireSizeBytes metrics.Percentile

	Client ClientLatency

	// Client-side transport negotiation + the F8 floor-robust decode aggregate,
	// read out-of-band from the browser (window.__ggTransport / __ggDecodeAgg).
	// ClientTransport is the wire format the client SELECTED ("ws-binary" proves
	// the caps handshake). DecodeAggMs = total client decode wall-time / frame
	// count — the floor-robust client-decode metric (F8) the per-frame
	// performance.now() proxy cannot resolve. ClientSample keeps a few post-
	// warmup __ggMetrics entries as a concrete latency/negotiation sample.
	ClientTransport string
	DecodeTotalMs   float64
	DecodeFrames    int
	DecodeAggMs     float64
	ClientSample    []FrameTiming

	EncodeMS cpumsframe.Percentile // current base64 encode cost/frame on this run's corpus

	Corpus       [][]byte
	SampleWidth  int
	SampleHeight int

	Netem NetemStatus
}

// serveWorkload starts a loopback (127.0.0.1:0) static server for the embedded
// deterministic workload page and returns its URL + a close func. It is
// hermetic: the only resource served is animation.html.
func serveWorkload() (string, func()) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(animationHTML)
	})
	ts := httptest.NewServer(mux)
	return ts.URL, ts.Close
}

// baselineConfig builds the GlassGate config for a capture: metrics ON, kiosk
// start URL pointed at the loopback workload, private targets permitted (the
// workload and client are on loopback), generous timeouts, temp session root.
func baselineConfig(rc RunConfig, workloadURL, rootDir string) config.Config {
	cfg := config.Defaults()
	cfg.Metrics.Enabled = true
	cfg.Browser.Headless = rc.Headless
	if rc.ChromiumPath != "" {
		cfg.Browser.ChromiumPath = rc.ChromiumPath
	}
	cfg.Security.AllowPrivateTargets = true
	// This harness (Phase 8 baseline + Phase 9 compare) measures the WS
	// wire-format question (base64/JSON vs binary) — a concern that predates
	// WebRTC (Phase 12/13) and is orthogonal to it. config.Defaults() now
	// defaults WebRTC on, which pre-empts "auto" WS negotiation (auto picks
	// webrtc when offered, never reaching the ws-binary-vs-base64 choice this
	// tool exists to measure) and breaks its own negotiation assertion.
	// Disable it here so "auto" tests exactly what this harness claims to
	// test, regardless of WebRTC's default posture elsewhere.
	cfg.WebRTC.Enabled = false
	cfg.Server.StartURL = workloadURL
	cfg.Sessions.RootDir = rootDir
	cfg.Sessions.IdleTimeout = config.Duration(30 * time.Minute)
	cfg.Sessions.AbsoluteTimeout = config.Duration(30 * time.Minute)
	cfg.Sessions.DisconnectGrace = config.Duration(30 * time.Minute)
	if rc.Transport != "" {
		cfg.Streaming.Transport = rc.Transport
	}
	return cfg
}

// RunOnce performs one full capture and returns its metrics. It launches (and
// tears down) its own workload server, GlassGate server, sessions, and browsers.
func RunOnce(rc RunConfig) (RunResult, error) {
	logger := rc.Logger
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	out := rc.Out
	if out == nil {
		out = io.Discard
	}
	if rc.Duration <= 0 {
		rc.Duration = 8 * time.Second
	}
	if rc.CorpusCap <= 0 {
		rc.CorpusCap = 512
	}

	workloadURL, closeWorkload := serveWorkload()
	defer closeWorkload()

	rootDir, err := os.MkdirTemp("", "gg-baseline-*")
	if err != nil {
		return RunResult{}, fmt.Errorf("session root tempdir: %w", err)
	}
	defer os.RemoveAll(rootDir)

	cfg := baselineConfig(rc, workloadURL, rootDir)

	mgr := session.New(cfg, logger)
	defer mgr.Shutdown()
	defer func() {
		for _, s := range mgr.List() {
			mgr.Close(s.ID)
		}
	}()
	srv := server.New(cfg, mgr, logger)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Link honesty: attempt the netem profile. Off-root/no-tc it degrades and
	// records why; a privileged host would shape the loopback for the window.
	netStatus, teardown, _ := Apply(out, rc.Netem)
	defer func() { _ = teardown() }()

	var res RunResult
	res.Netem = netStatus

	// --- Probe 1: Go WS measurement client (server-side metrics + corpus) ---
	fmt.Fprintf(out, "  probe: server-side (Go WS client + corpus capture) for %s\n", rc.Duration)
	if err := captureServer(ts, mgr, &res, rc); err != nil {
		return RunResult{}, fmt.Errorf("server-side capture: %w", err)
	}

	// --- Probe 2: headless Chromium client (client decode CPU + glass-to-glass) ---
	fmt.Fprintf(out, "  probe: client-side (headless Chromium via Rod) for %s\n", rc.Duration)
	if err := captureClient(ts, mgr, cfg, &res, rc); err != nil {
		return RunResult{}, fmt.Errorf("client-side capture: %w", err)
	}

	// Current server encode/marshal cost per frame, measured STANDALONE on this
	// run's captured corpus (the budget pivot; Phase 11 reuses this on the same
	// corpus for JPEG->VP8).
	if len(res.Corpus) > 0 {
		encRes, err := cpumsframe.Measure(res.Corpus, Base64EncodeMeasure, cpumsframe.Options{
			Iterations: 30, // replay the corpus enough to steady the p50/p95 pivot
			WarmupTrim: rc.WarmupTrim,
		})
		if err != nil {
			return RunResult{}, fmt.Errorf("cpumsframe measure: %w", err)
		}
		res.EncodeMS = encRes.MS
	}

	return res, nil
}

// captureServer dials the Go WS measurement client, drains frames for the window,
// captures the JPEG corpus, and records windowed rate metrics + per-frame
// percentiles from /debug/metrics.
func captureServer(ts *httptest.Server, mgr *session.Manager, res *RunResult, rc RunConfig) error {
	id, err := mintSessionHTTP(ts.URL)
	if err != nil {
		return err
	}
	defer mgr.Close(id)

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/" + id
	dialCtx, dialCancel := context.WithTimeout(context.Background(), 20*time.Second)
	c, _, err := websocket.Dial(dialCtx, wsURL, nil)
	dialCancel()
	if err != nil {
		return fmt.Errorf("dial ws: %w", err)
	}
	defer func() { _ = c.CloseNow() }()
	// Preserve the 100-300KB frame read limit (XPORT-04 forward-looking): the
	// default 32KB limit would fail on the first frame.
	c.SetReadLimit(1 << 20)

	ctx, cancel := context.WithTimeout(context.Background(), rc.Duration+45*time.Second)
	defer cancel()

	var (
		firstSeen bool
		t0        time.Time
		snap0     metrics.Snapshot
		frames    int
		// Option B pairing: a frame_meta text message stashes the pending
		// dimensions; the raw-JPEG MessageBinary that the single writer sends
		// immediately after is paired with it (mirrors web/client.js).
		pendingW, pendingH int
		awaitingBinary     bool
	)
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return fmt.Errorf("ws read (after %d frames): %w", frames, err)
		}
		var (
			jpeg   []byte
			fw, fh int
		)
		switch typ {
		case websocket.MessageText:
			var f wsFrame
			if err := json.Unmarshal(data, &f); err != nil {
				continue // non-JSON; ignore
			}
			switch f.Type {
			case "frame": // Option A: base64 JPEG inline (json base64-DECODED into Data)
				if len(f.Data) == 0 {
					continue
				}
				jpeg, fw, fh = f.Data, f.Width, f.Height
			case "frame_meta": // Option B: the raw-JPEG binary body follows next
				pendingW, pendingH = f.Width, f.Height
				awaitingBinary = true
				continue
			default:
				continue // caps/status/url/title/etc. control messages
			}
		case websocket.MessageBinary:
			if !awaitingBinary || len(data) == 0 {
				continue // orphan binary without its frame_meta; ignore
			}
			awaitingBinary = false
			jpeg, fw, fh = data, pendingW, pendingH
		default:
			continue
		}
		// One complete frame: Option A "frame" OR the Option B meta+binary pair.
		if !firstSeen {
			firstSeen = true
			t0 = time.Now()
			snap0, _ = scrapeMetrics(ts.URL, id) // steady-state start counters
			res.SampleWidth, res.SampleHeight = fw, fh
		}
		frames++
		if len(res.Corpus) < rc.CorpusCap {
			res.Corpus = append(res.Corpus, jpeg)
		}
		if time.Since(t0) >= rc.Duration {
			break
		}
	}

	t1 := time.Now()
	snap1, err := scrapeMetrics(ts.URL, id)
	if err != nil {
		return fmt.Errorf("scrape metrics: %w", err)
	}

	window := t1.Sub(t0).Seconds()
	if window <= 0 {
		return fmt.Errorf("non-positive capture window")
	}
	dProduced := snap1.Counts.FramesProduced - snap0.Counts.FramesProduced
	dDelivered := snap1.Counts.FramesDelivered - snap0.Counts.FramesDelivered
	dDropped := snap1.Counts.FramesDropped - snap0.Counts.FramesDropped
	dBytes := snap1.Counts.BytesSentTotal - snap0.Counts.BytesSentTotal

	res.ProducedFPS = float64(dProduced) / window
	res.DeliveredFPS = float64(dDelivered) / window
	res.DropCount = dDropped
	res.BandwidthBytesPerSec = float64(dBytes) / window

	// Per-frame percentiles from the end-of-window reservoirs (per-frame CPU cost
	// is stable; the handful of cold frames is negligible over the window).
	res.MarshalMS = snap1.LocalhostValid.MarshalMS
	res.SendMS = snap1.LocalhostValid.SendMS
	res.RawSizeBytes = snap1.LocalhostValid.RawSizeBytes
	res.WireSizeBytes = snap1.LocalhostValid.WireSizeBytes

	_ = c.Close(websocket.StatusNormalClosure, "capture done")
	return nil
}

// captureClient launches a headless Chromium via Rod, loads /browser/{id} (the
// thin client renders frames), lets window.__ggMetrics fill for the window, then
// reads the ring out-of-band and computes client decode + glass-to-glass
// percentiles. Clocks are aligned via performance.timeOrigin (the browser's
// timeOrigin is Unix-epoch ms on the same host as the server's frame stamp).
func captureClient(ts *httptest.Server, mgr *session.Manager, cfg config.Config, res *RunResult, rc RunConfig) error {
	id, err := mintSessionHTTP(ts.URL)
	if err != nil {
		return err
	}
	defer mgr.Close(id)

	browser, closeBrowser, err := launchBrowser(cfg)
	if err != nil {
		return err
	}
	defer closeBrowser()

	page, err := browser.Page(proto.TargetCreateTarget{URL: ts.URL + "/browser/" + id})
	if err != nil {
		return fmt.Errorf("open client page: %w", err)
	}
	if err := page.Timeout(25 * time.Second).WaitLoad(); err != nil {
		return fmt.Errorf("client page load: %w", err)
	}

	time.Sleep(rc.Duration)

	// timeOrigin: Unix-epoch ms of the page's monotonic clock. rendered/arrival
	// are ms since timeOrigin, serverTS is Unix-epoch ms; offset -timeOrigin
	// turns rendered-(serverTS+offset) into (timeOrigin+rendered)-serverTS =
	// wall(render) - wall(frame build) = true glass-to-glass latency.
	toRes, err := page.Timeout(10 * time.Second).Eval(`() => performance.timeOrigin`)
	if err != nil {
		return fmt.Errorf("eval timeOrigin: %w", err)
	}
	timeOrigin := toRes.Value.Num()

	ringRes, err := page.Timeout(10 * time.Second).Eval(`() => JSON.stringify(window.__ggMetrics || [])`)
	if err != nil {
		return fmt.Errorf("eval __ggMetrics: %w", err)
	}
	entries, err := ParseGGMetrics([]byte(ringRes.Value.Str()))
	if err != nil {
		return fmt.Errorf("parse __ggMetrics: %w", err)
	}
	if len(entries) == 0 {
		return fmt.Errorf("window.__ggMetrics empty: the client latency hook produced no timings")
	}
	res.Client = ComputeClientLatency(entries, ExtractOptions{
		TrimFraction:  rc.WarmupTrim,
		ClockOffsetMS: -timeOrigin,
	})

	// Transport negotiation + the F8 floor-robust decode aggregate, read
	// out-of-band (window.__ggTransport / window.__ggDecodeAgg): proves the caps
	// handshake and yields a client-decode-CPU number that survives the ~0.1ms
	// per-frame performance.now() floor (F8) — total client decode wall-time /
	// frame count. Absent on the base64 path (count 0) — harmless.
	if tRes, err := page.Timeout(10 * time.Second).Eval(`() => window.__ggTransport || ""`); err == nil {
		res.ClientTransport = tRes.Value.Str()
	}
	if aggRes, err := page.Timeout(10 * time.Second).Eval(`() => JSON.stringify(window.__ggDecodeAgg || {totalMs:0,count:0})`); err == nil {
		var agg struct {
			TotalMs float64 `json:"totalMs"`
			Count   int     `json:"count"`
		}
		if json.Unmarshal([]byte(aggRes.Value.Str()), &agg) == nil {
			res.DecodeTotalMs = agg.TotalMs
			res.DecodeFrames = agg.Count
			if agg.Count > 0 {
				res.DecodeAggMs = agg.TotalMs / float64(agg.Count)
			}
		}
	}
	// Keep a few post-warmup __ggMetrics entries as a concrete latency sample.
	if n := len(entries); n > 0 {
		start := n / 10 // skip ~10% warm-up
		sample := entries[start:]
		if len(sample) > 5 {
			sample = sample[:5]
		}
		res.ClientSample = append(res.ClientSample, sample...)
	}
	return nil
}

// launchBrowser starts a bare headless Chromium for the CLIENT role (no SSRF
// guard — it only loads the loopback thin client) and returns it plus a close.
func launchBrowser(cfg config.Config) (*rod.Browser, func(), error) {
	dir, err := os.MkdirTemp("", "gg-client-*")
	if err != nil {
		return nil, nil, fmt.Errorf("client profile tempdir: %w", err)
	}
	l := launcher.New().
		Bin(cfg.Browser.ChromiumPath).
		UserDataDir(dir).
		HeadlessNew(cfg.Browser.Headless).
		Leakless(true).
		Set("no-first-run").
		Set("no-default-browser-check").
		Set("disable-dev-shm-usage")
	if cfg.Browser.NoSandbox {
		l.NoSandbox(true)
	}
	u, err := l.Launch()
	if err != nil {
		l.Kill()
		_ = os.RemoveAll(dir)
		return nil, nil, fmt.Errorf("launch client chromium: %w", err)
	}
	b := rod.New().ControlURL(u).NoDefaultDevice()
	if err := b.Connect(); err != nil {
		l.Kill()
		_ = os.RemoveAll(dir)
		return nil, nil, fmt.Errorf("connect client chromium: %w", err)
	}
	closeFn := func() {
		_ = b.Close()
		l.Kill()
		l.Cleanup()
		_ = os.RemoveAll(dir)
	}
	return b, closeFn, nil
}

// mintSessionHTTP creates a session via the JSON API and returns its id.
func mintSessionHTTP(baseURL string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, baseURL+"/session/new", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET /session/new status %d", resp.StatusCode)
	}
	var body struct {
		SessionID string `json:"session_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", err
	}
	if body.SessionID == "" {
		return "", fmt.Errorf("empty session_id")
	}
	return body.SessionID, nil
}

// scrapedMetrics mirrors server.debugMetrics: session_id + the flattened
// per-session Snapshot (anonymous embed promotes the Snapshot JSON keys).
type scrapedMetrics struct {
	SessionID string `json:"session_id"`
	metrics.Snapshot
}

// scrapeMetrics pulls /debug/metrics and returns the Snapshot for the given id.
func scrapeMetrics(baseURL, id string) (metrics.Snapshot, error) {
	resp, err := http.Get(baseURL + "/debug/metrics")
	if err != nil {
		return metrics.Snapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return metrics.Snapshot{}, fmt.Errorf("GET /debug/metrics status %d", resp.StatusCode)
	}
	var all []scrapedMetrics
	if err := json.NewDecoder(resp.Body).Decode(&all); err != nil {
		return metrics.Snapshot{}, err
	}
	for _, m := range all {
		if m.SessionID == id {
			return m.Snapshot, nil
		}
	}
	return metrics.Snapshot{}, fmt.Errorf("session %s not found in /debug/metrics", id)
}

// RunBaseline performs n runs and returns each run's result. n<1 is treated as 1.
func RunBaseline(n int, rc RunConfig) ([]RunResult, error) {
	if n < 1 {
		n = 1
	}
	out := rc.Out
	if out == nil {
		out = io.Discard
	}
	runs := make([]RunResult, 0, n)
	for i := range n {
		fmt.Fprintf(out, "run %d/%d:\n", i+1, n)
		r, err := RunOnce(rc)
		if err != nil {
			return runs, fmt.Errorf("run %d: %w", i+1, err)
		}
		runs = append(runs, r)
	}
	return runs, nil
}

// cpuModel best-effort reads the CPU model name from /proc/cpuinfo (Linux); an
// empty string when unavailable.
func cpuModel() string {
	data, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "model name") {
			if i := strings.Index(line, ":"); i >= 0 {
				return strings.TrimSpace(line[i+1:])
			}
		}
	}
	return ""
}

// Host captures the machine identity the baseline was frozen on.
func Host() HostInfo {
	return HostInfo{
		OS:     runtime.GOOS,
		Arch:   runtime.GOARCH,
		NumCPU: runtime.NumCPU(),
		CPU:    cpuModel(),
	}
}
