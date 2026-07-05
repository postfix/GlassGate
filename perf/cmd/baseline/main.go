// Command baseline captures GlassGate's committed Phase-8 base64-JPEG-over-WS
// baseline (PERF-03) from the hermetic deterministic workload and writes the
// reusable WebRTC gate artifacts (D-10):
//
//	perf/baseline-08-base64.json  frozen, machine-diffable baseline
//	perf/BASELINE.md              human summary (incl. the tc-absent caveat)
//	perf/corpus/*.jpg + README.md JPEG-frame corpus + provenance
//	perf/webrtc-budget.json/.md   published go/adjust CPU budget (target=4)
//
// It launches its own workload server, GlassGate server, sessions, and headless
// Chromiums; it binds only ephemeral ports (never :8080). Run:
//
//	go run ./perf/cmd/baseline -runs 3 -duration 8s
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/perf"
)

func main() {
	runs := flag.Int("runs", 3, "number of capture runs (>=2 for the variance gate)")
	duration := flag.Duration("duration", 8*time.Second, "steady-state capture window per probe")
	warmup := flag.Float64("warmup", perf.DefaultTrimFraction, "leading warm-up fraction dropped before percentiles")
	corpusN := flag.Int("corpus", 48, "number of JPEG frames to write to the corpus")
	outDir := flag.String("out", "perf", "output directory for the artifacts")
	chromium := flag.String("chromium", "/usr/bin/chromium", "path to the Chromium binary")
	headed := flag.Bool("headed", false, "run Chromium headed (default headless)")
	verbose := flag.Bool("v", true, "verbose progress to stderr")
	flag.Parse()

	// Server internals log at WARN to stderr (verbose) or are discarded; capture
	// progress is printed via RunConfig.Out regardless.
	logDest := io.Discard
	if *verbose {
		logDest = os.Stderr
	}
	logger := slog.New(slog.NewTextHandler(logDest, &slog.HandlerOptions{Level: slog.LevelWarn}))

	rc := perf.RunConfig{
		ChromiumPath: *chromium,
		Headless:     !*headed,
		Duration:     *duration,
		WarmupTrim:   *warmup,
		Logger:       logger,
		Out:          os.Stderr,
	}

	if info, err := os.Stat(*chromium); err != nil || info.IsDir() {
		fatalf("chromium not launchable at %q: %v — cannot capture a REAL baseline (do NOT fabricate)", *chromium, err)
	}

	fmt.Fprintf(os.Stderr, "capturing baseline: runs=%d duration=%s warmup=%.2f\n", *runs, *duration, *warmup)
	results, err := perf.RunBaseline(*runs, rc)
	if err != nil {
		fatalf("capture failed: %v", err)
	}

	defaults := config.Defaults()
	meta := perf.BaselineMeta{
		Host: perf.Host(),
		Workload: perf.WorkloadInfo{
			Name:        "perf/workload/animation.html",
			Description: "hermetic deterministic rAF animation (scrolling gradient + sweeping block + advancing frame counter); content is a pure function of the frame counter, no external network",
			Quality:     defaults.Streaming.Quality,
			MaxFPS:      defaults.Streaming.MaxFPS,
			ViewportW:   defaults.Browser.DefaultWidth,
			ViewportH:   defaults.Browser.DefaultHeight,
		},
		Duration:   *duration,
		WarmupTrim: *warmup,
		Notes: []string{
			"Frozen Phase-8 baseline of the current base64-JPEG-over-WebSocket render path.",
			"Client decode + glass-to-glass captured via a headless Chromium (Rod) rendering /browser/{id}; server-side metrics via a Go WS client scraping /debug/metrics; corpus captured by base64-decoding the wire frames.",
			"Bandwidth is UNSHAPED loopback (tc/netem unavailable); it is NOT link capacity.",
		},
	}

	baseline := perf.BuildBaseline(results, meta)

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fatalf("mkdir %s: %v", *outDir, err)
	}

	// --- baseline JSON ---
	baselinePath := filepath.Join(*outDir, "baseline-08-base64.json")
	writeJSON(baselinePath, baseline)

	// --- corpus (from the run with the most captured frames) ---
	corpus := richestCorpus(results)
	sampleW, sampleH := sampleDims(results)
	corpusDir := filepath.Join(*outDir, "corpus")
	written, sampleSize := writeCorpus(corpusDir, corpus, *corpusN)

	// --- budget (target concurrency = 4; ~2 physical cores headroom, A8-1) ---
	budget := perf.DeriveBudget(4, defaults.Streaming.MaxFPS, 2.0, perf.Percentile{
		P50: baseline.LocalhostValid.EncodeCPUMsPerFrame.P50,
		P95: baseline.LocalhostValid.EncodeCPUMsPerFrame.P95,
	})
	writeJSON(filepath.Join(*outDir, "webrtc-budget.json"), budget)
	writeFile(filepath.Join(*outDir, "webrtc-budget.md"), renderBudgetMD(budget))

	// --- human summaries ---
	writeFile(baselineMDPath(*outDir), renderBaselineMD(baseline, written, sampleW, sampleH, sampleSize))
	writeFile(filepath.Join(corpusDir, "README.md"), renderCorpusREADME(baseline, written, sampleW, sampleH, sampleSize))

	// --- console summary ---
	printSummary(baseline, budget, baselinePath, corpusDir, written)
}

func baselineMDPath(out string) string { return filepath.Join(out, "BASELINE.md") }

func richestCorpus(results []perf.RunResult) [][]byte {
	var best [][]byte
	for _, r := range results {
		if len(r.Corpus) > len(best) {
			best = r.Corpus
		}
	}
	return best
}

func sampleDims(results []perf.RunResult) (int, int) {
	for _, r := range results {
		if r.SampleWidth > 0 {
			return r.SampleWidth, r.SampleHeight
		}
	}
	return 0, 0
}

// writeCorpus writes up to n frames evenly sampled across the corpus and returns
// the count written + the byte size of the first written frame.
func writeCorpus(dir string, corpus [][]byte, n int) (int, int) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fatalf("mkdir %s: %v", dir, err)
	}
	// Clear any stale frames from a previous capture so the count is exact.
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if filepath.Ext(e.Name()) == ".jpg" {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	if len(corpus) == 0 {
		return 0, 0
	}
	if n > len(corpus) {
		n = len(corpus)
	}
	written := 0
	firstSize := 0
	for i := range n {
		// Even stride across the corpus.
		idx := i * len(corpus) / n
		frame := corpus[idx]
		name := filepath.Join(dir, fmt.Sprintf("frame-%03d.jpg", i))
		if err := os.WriteFile(name, frame, 0o644); err != nil {
			fatalf("write corpus frame %s: %v", name, err)
		}
		if written == 0 {
			firstSize = len(frame)
		}
		written++
	}
	return written, firstSize
}

func writeJSON(path string, v any) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fatalf("marshal %s: %v", path, err)
	}
	data = append(data, '\n')
	writeFile(path, string(data))
}

func writeFile(path, content string) {
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		fatalf("write %s: %v", path, err)
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "baseline: "+format+"\n", args...)
	os.Exit(1)
}
