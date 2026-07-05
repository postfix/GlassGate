// Package cpumsframe is GlassGate's STANDALONE per-frame CPU-cost microbench
// (PERF-05, D-10b). Given an in-memory corpus of encoded frames and a per-frame
// measure function, it computes CPU-ms/frame as p50/p95 after a warm-up trim —
// with NO CDP stream, NO browser, and NO running server, so the Phase-11 WebRTC
// feasibility gate can drive it directly against the published budget
// (perf/webrtc-budget.md) without standing up the whole pipeline.
//
// The measure function is the seam that keeps the helper reusable across phases:
// Phase 8 passes the current base64-JSON frame-envelope encode (the cost the
// baseline freezes); Phase 11 passes a JPEG->VP8 transcode over the SAME corpus,
// and the two numbers are directly comparable because they share this code path,
// this warm-up trim, and this percentile algorithm (the numpy/"R-7" linear
// interpolation used everywhere else in the perf harness).
package cpumsframe

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// DefaultTrimFraction drops the first 10% of samples as warm-up when
// Options.WarmupTrim is left at its zero value (cold JIT/cache/GC observations
// are unrepresentative of steady-state per-frame cost).
const DefaultTrimFraction = 0.10

// MeasureFunc measures the processing cost of one frame's bytes and returns the
// elapsed time for that single frame. It must be self-contained (no shared
// mutable state that would make timings order-dependent). Phase 8 supplies a
// base64-JSON envelope encode; Phase 11 supplies a JPEG->VP8 transcode.
type MeasureFunc func(frame []byte) (time.Duration, error)

// Options tune the measurement.
type Options struct {
	// Iterations repeats the whole corpus this many times (a value < 1 is
	// treated as 1). More iterations yield more samples for steadier percentiles
	// and let per-frame caches warm; the leading warm-up trim then drops the
	// genuinely-cold first observations.
	Iterations int
	// WarmupTrim is the fraction of leading samples to discard, in [0,1). A zero
	// value applies DefaultTrimFraction; a negative value disables trimming.
	WarmupTrim float64
}

// Percentile is a p50/p95 pair (milliseconds), matching internal/metrics and
// perf so every percentile in the harness is computed identically.
type Percentile struct {
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
}

// Result is the CPU-ms/frame summary. All durations are milliseconds.
type Result struct {
	Frames     int        `json:"frames"`     // corpus size (distinct frames)
	Iterations int        `json:"iterations"` // times the corpus was replayed
	Total      int        `json:"total"`      // raw samples = Frames*Iterations
	Trimmed    int        `json:"trimmed"`    // leading warm-up samples dropped
	Samples    int        `json:"samples"`    // samples the percentiles cover
	MS         Percentile `json:"ms"`         // p50/p95 CPU-ms per frame
	MeanMS     float64    `json:"meanMs"`
	MinMS      float64    `json:"minMs"`
	MaxMS      float64    `json:"maxMs"`
}

// Measure runs measure over each frame Iterations times (default 1), records the
// per-frame duration in ms in temporal order, trims the leading warm-up
// fraction, and returns p50/p95 + mean/min/max over the kept samples. It is
// fully standalone: it touches only the supplied frames and measure function.
//
// It never panics on a fully-trimmed input: at least one sample is always kept.
// It returns an error for an empty corpus, a nil measure function, or the first
// measure error (so a broken codec fails loud rather than reporting a bogus 0).
func Measure(frames [][]byte, measure MeasureFunc, opts Options) (Result, error) {
	if len(frames) == 0 {
		return Result{}, fmt.Errorf("cpumsframe: empty corpus")
	}
	if measure == nil {
		return Result{}, fmt.Errorf("cpumsframe: nil measure function")
	}

	iters := opts.Iterations
	if iters < 1 {
		iters = 1
	}

	durs := make([]float64, 0, len(frames)*iters)
	for it := range iters {
		for i, f := range frames {
			d, err := measure(f)
			if err != nil {
				return Result{}, fmt.Errorf("cpumsframe: measure iteration %d frame %d: %w", it, i, err)
			}
			durs = append(durs, float64(d.Nanoseconds())/1e6)
		}
	}

	trim := opts.WarmupTrim
	switch {
	case trim < 0: // explicit opt-out
		trim = 0
	case trim == 0:
		trim = DefaultTrimFraction
	}
	drop := int(math.Floor(trim * float64(len(durs))))
	if drop >= len(durs) { // never trim away everything
		drop = len(durs) - 1
	}
	kept := durs[drop:] // durs is in temporal order, so this drops the cold head

	res := Result{
		Frames:     len(frames),
		Iterations: iters,
		Total:      len(durs),
		Trimmed:    drop,
		Samples:    len(kept),
	}

	sorted := make([]float64, len(kept))
	copy(sorted, kept)
	sort.Float64s(sorted)
	res.MS = Percentile{P50: quantileSorted(sorted, 0.50), P95: quantileSorted(sorted, 0.95)}
	res.MinMS = sorted[0]
	res.MaxMS = sorted[len(sorted)-1]

	var sum float64
	for _, v := range kept {
		sum += v
	}
	res.MeanMS = sum / float64(len(kept))
	return res, nil
}

// quantileSorted returns the q-quantile (0..1) of an ascending-sorted slice by
// linear interpolation between the two closest ranks (numpy/"R-7" default),
// mirroring internal/metrics and perf so every percentile in the harness uses
// one algorithm.
func quantileSorted(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	pos := q * float64(n-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}
