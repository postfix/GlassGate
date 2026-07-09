// Command domgate is the Phase-31 (v6.0) THROWAWAY DOM-transport feasibility
// harness (GATE-02). It drives a real go-rod client against an in-process
// GlassGate server in --transport dom vs a --transport tile/pixel baseline over a
// local SPA corpus spanning the win→loss spectrum plus two adversarial pages, and
// emits the pre-registered rubric's metric set as JSON + a human summary.
//
// It exists ONLY to MEASURE. Every number is labeled localhost-valid (CPU /
// latency / sizes — meaningful on loopback) vs network-dependent (raw bandwidth).
// p50/p95 are reported for the repeated-trial metrics; steady-state rates use a
// warm-up trim.
//
// Run from the repo root:
//   go run ./perf/domgate -out .planning/phases/31-dom-transport-feasibility-gate/31-results
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"

	"github.com/postfix/GlassGate/internal/dom"
)

func main() {
	chromium := flag.String("chromium", "/usr/bin/chromium", "path to the Chromium binary")
	corpusDir := flag.String("corpus", "perf/domgate/corpus", "local corpus fixture dir")
	outDir := flag.String("out", "perf/domgate/results", "results output dir")
	warmupSec := flag.Float64("warmup", 2.0, "warm-up trim seconds before steady-state sampling")
	windowSec := flag.Float64("window", 6.0, "steady-state measurement window seconds")
	stormSec := flag.Float64("storm", 30.0, "P2 storm measurement seconds")
	maxSessions := flag.Int("sessions", 3, "max concurrent sessions for the memory×N probe")
	wikipedia := flag.Bool("wikipedia", true, "also attempt a live public baseline (Wikipedia) for acceptance evidence")
	flag.Parse()

	if _, err := os.Stat(*chromium); err != nil {
		fmt.Printf("chromium not available at %q: %v\n", *chromium, err)
		os.Exit(2)
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Printf("mkdir out: %v\n", err)
		os.Exit(1)
	}

	// Fixture server (persistent). Serves the local corpus over loopback.
	fx, err := startFixtureServer(*corpusDir)
	if err != nil {
		fmt.Printf("fixture server: %v\n", err)
		os.Exit(1)
	}
	defer fx.Close()

	// Shared client browser (a UserDataDir OUTSIDE any rig rootDir so /proc
	// attribution never confuses it with a server browser).
	clientDir, _ := os.MkdirTemp("", "ggdomclient-*")
	defer os.RemoveAll(clientDir)
	cl := launcher.New().Bin(*chromium).UserDataDir(clientDir).
		HeadlessNew(true).Leakless(true).
		Set("no-first-run").Set("no-default-browser-check").
		Set("disable-dev-shm-usage").Set("window-size", "1200,800")
	cu, err := cl.Launch()
	if err != nil {
		fmt.Printf("launch client chromium: %v\n", err)
		os.Exit(1)
	}
	defer func() { cl.Kill(); cl.Cleanup() }()
	br := rod.New().ControlURL(cu).NoDefaultDevice()
	if err := br.Connect(); err != nil {
		fmt.Printf("connect client chromium: %v\n", err)
		os.Exit(1)
	}
	defer br.Close()

	warmup := time.Duration(*warmupSec * float64(time.Second))
	window := time.Duration(*windowSec * float64(time.Second))
	storm := time.Duration(*stormSec * float64(time.Second))

	report := &Report{
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		Config: map[string]any{
			"chromium": *chromium, "warmupSec": *warmupSec, "windowSec": *windowSec,
			"stormSec": *stormSec, "maxSessions": *maxSessions, "isolation": "shared",
		},
	}

	// The corpus (win→loss + the two adversarial pages + interaction/IME).
	classes := []struct{ name, file string }{
		{"static-doc", "static-doc.html"},       // baseline WIN
		{"dashboard", "dashboard.html"},          // low-motion WIN/neutral
		{"infinite-scroll", "infinite-scroll.html"}, // moderate
		{"heavy-app", "heavy-app.html"},          // very-heavy framework (adversarial #2)
		{"storm", "storm.html"},                  // mutation storm LOSS (P1)
		{"canvas", "canvas.html"},                // structural wall
		{"video", "video.html"},                  // structural wall
		{"anti-instrument", "anti-instrument.html"}, // adversarial #1
	}

	for _, c := range classes {
		url := fx.url(c.file)
		for _, transport := range []string{"dom", "tile"} {
			fmt.Printf("== steady: %-16s %-4s ==\n", c.name, transport)
			res := measureClass(*chromium, br, c.name, url, transport, warmup, window)
			report.Classes = append(report.Classes, res)
			printClass(res)
			// Acceptance screenshot: dom mirror of the baseline + heavy app.
			if transport == "dom" && (c.name == "static-doc" || c.name == "heavy-app" || c.name == "interactive") {
				shot(br, *chromium, url, filepath.Join(*outDir, "mirror-"+c.name+".png"))
			}
		}
	}

	// Interaction (INPUT-01 round-trip + latency + echo) on the interactive fixture.
	for _, transport := range []string{"dom", "tile"} {
		fmt.Printf("== interaction %-4s ==\n", transport)
		ir := measureInteraction(*chromium, br, fx.url("interactive.html"), transport)
		report.Interactions = append(report.Interactions, ir)
		fmt.Printf("   click rt=%.0fms echo=%v  type rt=%.0fms echo=%q correct=%v  %v\n",
			ir.ClickRoundTripMs, ir.ClickEchoCorrect, ir.TypeReturnMs, ir.MirroredText, ir.TypeEchoCorrect, ir.Notes)
	}
	shot(br, *chromium, fx.url("interactive.html"), filepath.Join(*outDir, "mirror-interactive.png"))

	// CJK/IME return-path fidelity (dom).
	report.IME = measureIME(*chromium, br, fx.url("cjk-ime.html"))
	fmt.Printf("== IME dom: sent=%q mirrored=%q correct=%v rt=%.0fms %v\n",
		report.IME.Sent, report.IME.Mirrored, report.IME.Correct, report.IME.CommitReturnMs, report.IME.Notes)

	// P2 storm ordered-delivery signal (dom + tile), steady vs monotonic.
	for _, transport := range []string{"dom", "tile"} {
		fmt.Printf("== storm %-4s (%.0fs) ==\n", transport, storm.Seconds())
		sr := measureStorm(*chromium, br, fx.url("storm.html"), transport, warmup, storm)
		report.Storms = append(report.Storms, sr)
		fmt.Printf("   verdict=%s producedRate=%.0f/s deliveredRate=%.0f/s backlogSlope=%.1f/s finalBacklog=%d longtask=%.0fms\n",
			sr.Verdict, sr.ProducedRatePerSec, sr.DeliveredRatePerSec, sr.BacklogSlopePerSec, sr.FinalBacklog, sr.ServerLongTaskMs)
	}

	// Memory ×N under shared isolation (heavy-app), dom + tile.
	for _, transport := range []string{"dom", "tile"} {
		fmt.Printf("== memory×N %-4s ==\n", transport)
		mr := measureMemory(*chromium, br, fx.url("heavy-app.html"), transport, *maxSessions)
		report.Memory = append(report.Memory, mr)
		fmt.Printf("   rss@1=%dkB rss@%d=%dkB perSession=%.0fkB clientHeap@1=%dB\n",
			mr.RSSByN[1], *maxSessions, mr.RSSByN[*maxSessions], mr.PerSessionKB, mr.ClientHeapByN[1])
	}

	// rrweb robustness on the two adversarial pages (dom).
	for _, p := range []string{"anti-instrument.html", "heavy-app.html"} {
		rr := measureRobustness(*chromium, br, fx.url(p), p)
		report.Robustness = append(report.Robustness, rr)
		fmt.Printf("== robustness %-22s verdict=%s applied=%d snapshots=%d errors=%d %v\n",
			p, rr.Verdict, rr.AppliedMutations, rr.Snapshots, rr.AddEventErrors, rr.Notes)
	}

	// Live public baseline (network-dependent) for the acceptance evidence.
	if *wikipedia {
		fmt.Printf("== live baseline: Wikipedia (dom) ==\n")
		wr := measureClass(*chromium, br, "wikipedia-live", "https://en.wikipedia.org/wiki/Cat", "dom", warmup, window)
		report.Classes = append(report.Classes, wr)
		printClass(wr)
		shot(br, *chromium, "https://en.wikipedia.org/wiki/Cat", filepath.Join(*outDir, "mirror-wikipedia.png"))
	}

	report.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	writeReport(report, *outDir)
	fmt.Printf("\nResults written to %s\n", *outDir)
}

// shot opens a fresh dom-mode client tab, waits for the mirror, and saves a
// screenshot as acceptance evidence that the slice live-mirrors the page.
func shot(br *rod.Browser, chromium, url, outPath string) {
	rig, err := startRig(chromium, "dom", url)
	if err != nil {
		return
	}
	defer rig.close()
	sess, err := rig.mgr.Create()
	if err != nil {
		return
	}
	page, err := clientTab(br, rig.ts.URL+"/browser/"+sess.ID)
	if err != nil {
		return
	}
	defer page.Close()
	waitClientRendered(page, sess, "dom", 30*time.Second)
	waitServerFixtureReady(sess.Page, 20*time.Second)
	time.Sleep(2 * time.Second) // let mutations settle / assets load through /proxy
	data, err := page.Screenshot(false, nil)
	if err == nil {
		_ = os.WriteFile(outPath, data, 0o644)
		fmt.Printf("   screenshot -> %s (%d bytes)\n", outPath, len(data))
	}
}

// writeReport serializes the full JSON report + a compact summary.
func writeReport(r *Report, outDir string) {
	b, _ := json.MarshalIndent(r, "", "  ")
	_ = os.WriteFile(filepath.Join(outDir, "domgate-results.json"), b, 0o644)
	_ = os.WriteFile(filepath.Join(outDir, "domgate-summary.txt"), []byte(r.summary()), 0o644)
}

func printClass(c ClassResult) {
	if c.Error != "" {
		fmt.Printf("   ERROR: %s\n", c.Error)
		return
	}
	fmt.Printf("   initSnap=%dB firstPaint=%.0fms  steady: recs/s=%.0f wireB/s=%.0f longtask=%.0fms srvCPU=%.0fms goCPU=%.0fms rss=%dkB clientHeap=%dB drift=%d errs=%d\n",
		c.InitialSnapshotBytes, c.FirstPaintMs, c.RecordsPerSec, c.WireBytesPerSec, c.ServerLongTaskMs,
		c.ServerBrowserCPUMs, c.GoProcCPUMs, c.ServerBrowserRSSKB, c.ClientHeapBytes, c.DriftDrops, c.AddEventErrors)
}

// dom import kept referenced by measure_extra.go (StatsFor) — silence unused in
// case of build-tag pruning.
var _ = dom.StatsFor

// sortedKeys returns the int keys of m in ascending order (summary helper).
func sortedKeys(m map[int]uint64) []int {
	ks := make([]int, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Ints(ks)
	return ks
}
