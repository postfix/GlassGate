// Command cpumsframe is the STANDALONE per-frame CPU-cost microbench (PERF-05,
// D-10b): it loads the committed JPEG corpus and measures encode CPU-ms/frame
// with warm-up trim + p50/p95 — with NO browser, NO server, NO CDP. Phase 8 uses
// it to re-measure the current base64 encode cost against the published budget;
// Phase 11 reuses it by swapping the measure function for a JPEG->VP8 transcode
// over the SAME corpus.
//
//	go run ./perf/cmd/cpumsframe -corpus perf/corpus -iters 20
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/postfix/GlassGate/perf"
	"github.com/postfix/GlassGate/perf/cpumsframe"
)

func main() {
	corpusDir := flag.String("corpus", "perf/corpus", "directory of *.jpg corpus frames")
	iters := flag.Int("iters", 20, "times to replay the corpus (more => steadier percentiles)")
	warmup := flag.Float64("warmup", cpumsframe.DefaultTrimFraction, "leading warm-up fraction dropped")
	asJSON := flag.Bool("json", false, "emit the result as JSON")
	flag.Parse()

	frames, err := loadCorpus(*corpusDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cpumsframe: %v\n", err)
		os.Exit(1)
	}

	res, err := cpumsframe.Measure(frames, perf.Base64EncodeMeasure, cpumsframe.Options{
		Iterations: *iters,
		WarmupTrim: *warmup,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "cpumsframe: %v\n", err)
		os.Exit(1)
	}

	if *asJSON {
		data, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(data))
		return
	}
	fmt.Printf("corpus: %s\n", *corpusDir)
	fmt.Printf("frames=%d iterations=%d total=%d trimmed=%d samples=%d\n", res.Frames, res.Iterations, res.Total, res.Trimmed, res.Samples)
	fmt.Printf("base64 encode CPU-ms/frame: p50=%.4f p95=%.4f mean=%.4f min=%.4f max=%.4f\n",
		res.MS.P50, res.MS.P95, res.MeanMS, res.MinMS, res.MaxMS)
}

// loadCorpus reads every *.jpg in dir (sorted by name) into memory.
func loadCorpus(dir string) ([][]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read corpus dir: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".jpg" {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no *.jpg frames in %s", dir)
	}
	sort.Strings(names)
	frames := make([][]byte, 0, len(names))
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", n, err)
		}
		frames = append(frames, data)
	}
	return frames, nil
}
