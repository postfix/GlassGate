// Command domgate is the DOM-transport perf/measurement harness (GATE-02),
// RETAINED as a shipped perf tool (D-43-plumbing-retain). It drives a real go-rod
// client against an in-process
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
//
//	go run ./perf/domgate -out .planning/phases/31-dom-transport-feasibility-gate/31-results
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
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
	trials := flag.Int("trials", 5, "N trials per baseline class × transport for p50/p95 variance (MEAS-03)")
	bbc := flag.Bool("bbc", true, "also run a live qualitative bbc.com arm (network-dependent, excluded from the baseline/variance gate)")
	only := flag.String("only", "", "run only one probe: 'warmcache' (Phase-35 ASSET-04, D-35-7) | 'load' (Phase-36 LOAD-01/02/03 deflate A/B + reveal + reconnect, D-36-5); empty = full sweep")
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
			"trials": *trials, "bbc": *bbc,
		},
	}

	// Phase-35 ASSET-04 cross-session warm-cache probe (D-35-7). Runs ONLY this
	// probe (host-safe: 2 arms × 2 sessions, serial) and writes 35-results/.
	if *only == "warmcache" {
		fmt.Printf("== warm-cache probe (article, baseline off -> after on) ==\n")
		report.WarmCache = measureWarmCache(*chromium, br, fx.url("article.html"))
		for _, wc := range report.WarmCache {
			fmt.Printf("   cacheEnabled=%-5v s1: req=%d up=%d cookieCDP=%d | s2(cross-session): req=%d up=%d hits=%d cookieCDP=%d %v\n",
				wc.CacheEnabled, wc.Session1Requests, wc.Session1UpstreamFetches, wc.Session1CookieCDPCalls,
				wc.Session2Requests, wc.Session2UpstreamFetches, wc.Session2CacheHits, wc.Session2CookieCDPCalls, wc.Notes)
		}
		report.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		writeReport(report, *outDir)
		fmt.Printf("\nResults written to %s\n", *outDir)
		return
	}

	// Phase-36 LOAD-01/02/03 probe (D-36-5). Runs ONLY this probe (host-safe:
	// 2 fixtures × 2 arms serial + 1 reconnect probe) and writes 36-results/.
	if *only == "load" {
		fmt.Printf("== LOAD probe: dom_snapshot deflate A/B (baseline off -> after on) ==\n")
		loadFixtures := []struct{ name, url string }{
			{"article", fx.url("article.html")},
			{"heavy-app", fx.url("heavy-app.html")},
		}
		report.Load = measureLoad(*chromium, br, loadFixtures)
		for _, lr := range report.Load {
			ratio := 0.0
			if lr.SnapshotRawBytes > 0 {
				ratio = float64(lr.SnapshotWireBytes) / float64(lr.SnapshotRawBytes)
			}
			fmt.Printf("   %-10s deflate=%-5v neg=%-5v snap wire=%d raw=%d ratio=%.3f | firstPaint=%.0fms reveal=%.0fms rebuild=%.0fms goCPU=%.0fms decErr=%d %v\n",
				lr.Class, lr.DomDeflate, lr.Negotiated, lr.SnapshotWireBytes, lr.SnapshotRawBytes, ratio,
				lr.FirstPaintConnectMs, lr.RevealConnectMs, lr.RebuildConnectMs, lr.GoServerCPUMs, lr.DecodeErrors, lr.Notes)
		}
		// Reveal-on-first-non-blank + F-32 reconnect no-regression under compression
		// (DomDeflate default on), on the article fixture.
		fmt.Printf("== LOAD reconnect no-regression (article, dom, deflate on) ==\n")
		rc := measureReconnect(*chromium, br, fx.url("article.html"), "dom")
		report.Reconnects = append(report.Reconnects, rc)
		fmt.Printf("   outcome=%s blank=%v reSnapshots=%d addEventErrors=%d %v\n",
			rc.Outcome, rc.Blank, rc.ReSnapshots, rc.AddEventErrors, rc.Notes)
		report.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		writeReport(report, *outDir)
		fmt.Printf("\nResults written to %s\n", *outDir)
		return
	}

	// The corpus (win→loss + the two adversarial pages + interaction/IME).
	classes := []struct{ name, file string }{
		{"static-doc", "static-doc.html"},           // baseline WIN
		{"dashboard", "dashboard.html"},             // low-motion WIN/neutral
		{"infinite-scroll", "infinite-scroll.html"}, // moderate
		{"heavy-app", "heavy-app.html"},             // very-heavy framework (adversarial #2)
		{"storm", "storm.html"},                     // mutation storm LOSS (P1)
		{"canvas", "canvas.html"},                   // structural wall
		{"video", "video.html"},                     // structural wall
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

	// Phase-34 MEAS-03 baseline: N-trial p50/p95 variance for the GO/HYBRID
	// classes only, dom vs tile. Deterministic byte/count signals are
	// exact-by-construction (Min==Max → VarianceOK); latency/CPU carry the real
	// CV. The single-shot full-corpus Classes sweep above is kept UNCHANGED.
	baselineClasses := []struct{ name, file string }{
		{"static-doc", "static-doc.html"},
		{"dashboard", "dashboard.html"},
		{"article", "article.html"},
		{"infinite-scroll", "infinite-scroll.html"},
		{"heavy-app", "heavy-app.html"},
	}
	for _, bc := range baselineClasses {
		url := fx.url(bc.file)
		bl := BaselineClass{Class: bc.name}
		var domRuns, tileRuns []ClassResult
		for t := range *trials {
			fmt.Printf("== baseline %-16s trial %d/%d ==\n", bc.name, t+1, *trials)
			domRuns = append(domRuns, measureClass(*chromium, br, bc.name, url, "dom", warmup, window))
			tileRuns = append(tileRuns, measureClass(*chromium, br, bc.name, url, "tile", warmup, window))
		}
		bl.Dom = aggregateSignals(domRuns)
		bl.Tile = aggregateSignals(tileRuns)
		report.Baseline = append(report.Baseline, bl)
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

	// Reconnect re-render outcome (F-32, D-34-4) on the article fixture, dom + tile.
	for _, transport := range []string{"dom", "tile"} {
		fmt.Printf("== reconnect %-4s (article) ==\n", transport)
		rc := measureReconnect(*chromium, br, fx.url("article.html"), transport)
		report.Reconnects = append(report.Reconnects, rc)
		fmt.Printf("   outcome=%s blank=%v reSnapshots=%d reconnectRedundant=%d addEventErrors=%d %v\n",
			rc.Outcome, rc.Blank, rc.ReSnapshots, rc.ReconnectRedundantFetches, rc.AddEventErrors, rc.Notes)
	}

	// Clipboard-absent "before" (D-34-4) on the article fixture (dom).
	report.ClipboardBefore = measureClipboardAbsent(*chromium, br, fx.url("article.html"))
	fmt.Printf("== clipboard-before: copyOut=%v pasteIn=%v method=%s %v\n",
		report.ClipboardBefore.CopyOutWorks, report.ClipboardBefore.PasteInWorks,
		report.ClipboardBefore.Method, report.ClipboardBefore.Notes)

	// Live public baseline (network-dependent) for the acceptance evidence.
	if *wikipedia {
		fmt.Printf("== live baseline: Wikipedia (dom) ==\n")
		wr := measureClass(*chromium, br, "wikipedia-live", "https://en.wikipedia.org/wiki/Cat", "dom", warmup, window)
		report.Classes = append(report.Classes, wr)
		printClass(wr)
		shot(br, *chromium, "https://en.wikipedia.org/wiki/Cat", filepath.Join(*outDir, "mirror-wikipedia.png"))
	}

	// Live qualitative baseline: bbc.com (dom) — network-dependent, NOT
	// variance-bound (labeled by measureClass, excluded from Report.Baseline).
	if *bbc {
		fmt.Printf("== live qualitative: bbc.com (dom) ==\n")
		bbcRes := measureClass(*chromium, br, "bbc-live", "https://www.bbc.com", "dom", warmup, window)
		report.Classes = append(report.Classes, bbcRes)
		printClass(bbcRes)
		shot(br, *chromium, "https://www.bbc.com", filepath.Join(*outDir, "mirror-bbc.png"))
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

// percentiles summarizes a per-trial signal: p50/p95 (linear interpolation),
// min/max, CVPct (100·stddev/mean), and VarianceOK (CVPct<10 OR integer-exact
// Min==Max). N==0 → zero value.
func percentiles(xs []float64) Percentile {
	p := Percentile{N: len(xs)}
	if len(xs) == 0 {
		return p
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	p.Min, p.Max = s[0], s[len(s)-1]
	p.P50 = pctl(s, 0.50)
	p.P95 = pctl(s, 0.95)
	var sum float64
	for _, v := range s {
		sum += v
	}
	mean := sum / float64(len(s))
	var ss float64
	for _, v := range s {
		d := v - mean
		ss += d * d
	}
	std := math.Sqrt(ss / float64(len(s)))
	if mean != 0 {
		p.CVPct = 100 * std / mean
	}
	p.VarianceOK = p.CVPct < 10 || p.Min == p.Max
	return p
}

// pctl returns the q-quantile (0..1) of a sorted slice by linear interpolation.
func pctl(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	idx := q * float64(n-1)
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return sorted[lo]
	}
	return sorted[lo]*(float64(hi)-idx) + sorted[hi]*(idx-float64(lo))
}

// aggregateSignals reduces N per-trial ClassResults to a SignalStats, skipping
// error trials. Byte/count signals are exact-by-construction; latency/CPU carry
// the real CV.
func aggregateSignals(runs []ClassResult) SignalStats {
	pick := func(f func(ClassResult) float64) Percentile {
		xs := make([]float64, 0, len(runs))
		for _, r := range runs {
			if r.Error != "" {
				continue
			}
			xs = append(xs, f(r))
		}
		return percentiles(xs)
	}
	return SignalStats{
		FirstPaintConnectMs:   pick(func(r ClassResult) float64 { return r.FirstPaintConnectMs }),
		ServerBrowserCPUMs:    pick(func(r ClassResult) float64 { return r.ServerBrowserCPUMs }),
		WireBytesProduced:     pick(func(r ClassResult) float64 { return float64(r.WireBytesProduced) }),
		InitialSnapshotBytes:  pick(func(r ClassResult) float64 { return float64(r.InitialSnapshotBytes) }),
		ProxyUpstreamFetches:  pick(func(r ClassResult) float64 { return float64(r.ProxyUpstreamFetches) }),
		ProxyRedundantFetches: pick(func(r ClassResult) float64 { return float64(r.ProxyRedundantFetches) }),
	}
}
