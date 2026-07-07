package tile

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// corpusRoot is the committed Phase-21 corpus the tile Sink is verified against
// (D-09). Relative to this package dir (internal/tile).
const corpusRoot = "../../perf/corpus-tiles"

// replayRegime replays a regime's PNG frames (sorted) through a fresh Sink and
// returns the total tile count, the first-frame changed count, and the
// per-subsequent-frame changed counts. Dimensions are pinned to the first
// frame's decoded size for every frame (also exercising the CDP-dims-pinned
// decode path); a differing frame would error and fail the test.
func replayRegime(t *testing.T, dir string) (total, first int, subsequent []int) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Skipf("corpus regime %s unavailable: %v", dir, err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".png" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) < 2 {
		t.Fatalf("regime %s: need >=2 png frames, got %d", dir, len(names))
	}

	// Pin dims from the first frame.
	firstBytes, err := os.ReadFile(filepath.Join(dir, names[0]))
	if err != nil {
		t.Fatalf("read %s: %v", names[0], err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(firstBytes))
	if err != nil {
		t.Fatalf("decode config %s: %v", names[0], err)
	}
	w, h := cfg.Width, cfg.Height
	total = len(tileRects(w, h))

	s := newBuildSink(Options{})
	for i, name := range names {
		payload := firstBytes
		if i > 0 {
			payload, err = os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
		}
		updates, err := s.buildFrame("png", w, h, payload)
		if err != nil {
			t.Fatalf("regime %s frame %s: %v", dir, name, err)
		}
		if i == 0 {
			first = len(updates)
		} else {
			subsequent = append(subsequent, len(updates))
		}
	}
	lo, hi := 0, 0
	if len(subsequent) > 0 {
		lo, hi = subsequent[0], subsequent[0]
		for _, c := range subsequent[1:] {
			lo = min(lo, c)
			hi = max(hi, c)
		}
	}
	t.Logf("regime=%s tiles=%d frames=%d first=%d(all) subsequent-changed: min=%d max=%d mean=%.1f (%.1f%% of tiles)",
		filepath.Base(filepath.Dir(dir)), total, len(names), first, lo, hi, float64(sum(subsequent))/float64(max(len(subsequent), 1)), 100*meanFrac(subsequent, total))
	return total, first, subsequent
}

func sum(xs []int) int {
	s := 0
	for _, x := range xs {
		s += x
	}
	return s
}

func meanFrac(counts []int, total int) float64 {
	if len(counts) == 0 || total == 0 {
		return 0
	}
	return float64(sum(counts)) / float64(len(counts)) / float64(total)
}

// TestCorpusReplayChangeRates is the strongest correctness evidence (D-09):
// replaying the committed near-lossless PNG corpus, the tile Sink's first frame
// is always a full-tile frame (empty baseline) and the subsequent changed-tile
// counts track the Phase-21 gate's measured per-regime change-rate:
//
//	idle             ~0%    (invisible-nudge frames are pixel-identical)
//	navigate         ~100%  (alternating top-level navigations, mean 94.1%)
//	scroll           ~87%   (continuous scrolled frames)
//	partial-repaint  ~11%   (only a ~2-tile ticker changes each frame)
func TestCorpusReplayChangeRates(t *testing.T) {
	if _, err := os.Stat(corpusRoot); err != nil {
		t.Skipf("corpus root %s unavailable: %v", corpusRoot, err)
	}

	t.Run("idle_zero_change", func(t *testing.T) {
		total, first, sub := replayRegime(t, filepath.Join(corpusRoot, "idle", "png"))
		if first != total {
			t.Fatalf("idle first frame changed %d/%d tiles, want full-tile (%d)", first, total, total)
		}
		for i, c := range sub {
			if c != 0 {
				t.Fatalf("idle frame %d changed %d tiles, want 0 (gate: 0%%)", i+1, c)
			}
		}
	})

	t.Run("navigate_near_full_change", func(t *testing.T) {
		total, first, sub := replayRegime(t, filepath.Join(corpusRoot, "navigate", "png"))
		if first != total {
			t.Fatalf("navigate first frame changed %d/%d, want full-tile", first, total)
		}
		if f := meanFrac(sub, total); f < 0.80 {
			t.Fatalf("navigate mean changed fraction = %.2f, want >= 0.80 (gate mean 94.1%%)", f)
		}
	})

	t.Run("scroll_high_change", func(t *testing.T) {
		total, first, sub := replayRegime(t, filepath.Join(corpusRoot, "scroll", "png"))
		if first != total {
			t.Fatalf("scroll first frame changed %d/%d, want full-tile", first, total)
		}
		if f := meanFrac(sub, total); f < 0.50 {
			t.Fatalf("scroll mean changed fraction = %.2f, want >= 0.50 (gate mean 87.4%%)", f)
		}
	})

	t.Run("partial_repaint_small_change", func(t *testing.T) {
		total, first, sub := replayRegime(t, filepath.Join(corpusRoot, "partial-repaint", "png"))
		if first != total {
			t.Fatalf("partial-repaint first frame changed %d/%d, want full-tile", first, total)
		}
		// gate: ~11.1% = ~2 of 18 tiles; every subsequent frame changes a small,
		// non-zero set (the ticker), never a large fraction.
		upper := total / 4 // 25% ceiling (gate p50/max = 11.1%)
		if upper < 1 {
			upper = 1
		}
		for i, c := range sub {
			if c == 0 || c > upper {
				t.Fatalf("partial-repaint frame %d changed %d tiles, want 1..%d (gate ~11%% of %d)", i+1, c, upper, total)
			}
		}
		if f := meanFrac(sub, total); f > 0.25 {
			t.Fatalf("partial-repaint mean changed fraction = %.2f, want small (<=0.25)", f)
		}
	})
}
