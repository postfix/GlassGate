package perf

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"github.com/postfix/GlassGate/internal/metrics"
)

// FrameTiming mirrors one entry of the browser's window.__ggMetrics ring (see
// web/client.js). arrival and rendered are performance.now() readings (ms since
// the page's timeOrigin, same monotonic clock), so rendered-arrival is a valid
// client decode+draw duration. serverTS is the server's Unix-milli stamp from
// the frame envelope (frameMessage.TS); turning rendered-serverTS into
// glass-to-glass latency needs a clock offset the harness supplies (08-03).
type FrameTiming struct {
	Seq      uint64  `json:"seq"`
	ServerTS int64   `json:"serverTS"`
	Arrival  float64 `json:"arrival"`
	Rendered float64 `json:"rendered"`
}

// ParseGGMetrics decodes the JSON produced by
// page.Eval("() => JSON.stringify(window.__ggMetrics)") into frame timings. A
// null/absent ring (hook never ran) decodes to a nil slice with no error, so a
// caller can distinguish "no samples" from a malformed payload.
func ParseGGMetrics(raw []byte) ([]FrameTiming, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var entries []FrameTiming
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("parse __ggMetrics: %w", err)
	}
	return entries, nil
}

// ExtractOptions configure percentile computation over the client timings.
type ExtractOptions struct {
	// TrimFraction is the fraction of leading (warm-up) samples to discard
	// before computing percentiles, in [0,1). Cold-start decodes (JIT, first
	// paint, GC) are unrepresentative; trimming them keeps p50/p95 honest. A
	// zero value applies DefaultTrimFraction; pass a negative value to disable.
	TrimFraction float64
	// ClockOffsetMS is added to ServerTS before computing glass-to-glass latency
	// (rendered - (serverTS + offset)). It aligns the server Unix-milli clock
	// with the client performance.now/timeOrigin clock; the harness (08-03)
	// measures it. Left 0 here, GlassToGlassMS is raw and not yet meaningful.
	ClockOffsetMS float64
}

// DefaultTrimFraction drops the first 10% of samples as warm-up when
// ExtractOptions.TrimFraction is left at its zero value.
const DefaultTrimFraction = 0.10

// ClientLatency is the computed client-side latency summary (localhost_valid:
// these are CPU/latency numbers that stay meaningful on loopback).
type ClientLatency struct {
	// Total is the number of raw entries supplied.
	Total int `json:"total"`
	// Trimmed is how many leading warm-up samples were dropped.
	Trimmed int `json:"trimmed"`
	// Samples is the number of entries the percentiles were computed over
	// (Total - Trimmed).
	Samples int `json:"samples"`
	// DecodeMS is the client decode+draw proxy (rendered - arrival), the
	// PERF-03 client decode-CPU signal.
	DecodeMS metrics.Percentile `json:"decodeMs"`
	// GlassToGlassMS is rendered - (serverTS + ClockOffsetMS): motion-to-photon
	// latency once the harness aligns clocks. With offset 0 it is raw.
	GlassToGlassMS metrics.Percentile `json:"glassToGlassMs"`
}

// ComputeClientLatency trims warm-up samples and computes p50/p95 of the client
// decode proxy and glass-to-glass latency. Entries are ordered by their seq
// (the ring appends in arrival order, but a defensive sort makes the warm-up
// trim deterministic regardless of read order). It never panics on an empty or
// fully-trimmed input: the percentiles are then zero and Samples is 0.
func ComputeClientLatency(entries []FrameTiming, opts ExtractOptions) ClientLatency {
	result := ClientLatency{Total: len(entries)}
	if len(entries) == 0 {
		return result
	}

	ordered := make([]FrameTiming, len(entries))
	copy(ordered, entries)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Seq < ordered[j].Seq })

	trim := opts.TrimFraction
	switch {
	case trim < 0: // explicit opt-out
		trim = 0
	case trim == 0:
		trim = DefaultTrimFraction
	}
	drop := int(math.Floor(trim * float64(len(ordered))))
	if drop >= len(ordered) { // never trim away everything
		drop = len(ordered) - 1
	}
	kept := ordered[drop:]
	result.Trimmed = drop
	result.Samples = len(kept)

	decode := make([]float64, 0, len(kept))
	g2g := make([]float64, 0, len(kept))
	for _, e := range kept {
		decode = append(decode, e.Rendered-e.Arrival)
		g2g = append(g2g, e.Rendered-(float64(e.ServerTS)+opts.ClockOffsetMS))
	}
	result.DecodeMS = percentiles(decode)
	result.GlassToGlassMS = percentiles(g2g)
	return result
}

// percentiles returns the p50/p95 of values (order-independent; it sorts a
// copy). The quantile matches internal/metrics: the numpy/"R-7" linear
// interpolation between the two closest ranks, so the client and server
// percentiles are computed identically.
func percentiles(values []float64) metrics.Percentile {
	if len(values) == 0 {
		return metrics.Percentile{}
	}
	sorted := make([]float64, len(values))
	copy(sorted, values)
	sort.Float64s(sorted)
	return metrics.Percentile{
		P50: quantileSorted(sorted, 0.50),
		P95: quantileSorted(sorted, 0.95),
	}
}

// quantileSorted returns the q-quantile (0..1) of an ascending-sorted slice by
// linear interpolation between the two closest ranks (numpy/"R-7" default),
// mirroring internal/metrics.quantileSorted so client-side and server-side
// percentiles use one algorithm.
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

// LocalhostValid groups metrics that stay meaningful on loopback (CPU/latency),
// mirroring internal/metrics.Snapshot's grouping. The client decode/latency
// percentiles live here; the 08-03 runner adds the server-side Snapshot's
// localhost-valid fields alongside.
type LocalhostValid struct {
	Client ClientLatency `json:"client"`
}

// NetworkDependent groups metrics only honest over a real link. Bandwidth is
// carried together with the netem Profile that produced it, so a bytes/s number
// is never read without the link conditions behind it.
type NetworkDependent struct {
	Netem                Profile `json:"netem"`
	BandwidthBytesPerSec float64 `json:"bandwidthBytesPerSec"`
}

// HarnessReport is the 08-02 network-honest output schema: an explicit
// localhost_valid vs network_dependent split (matching the internal/metrics
// Snapshot JSON keys) plus the NetemStatus provenance for the run. The 08-03
// workload runner fills it from a live session; here it defines the shape.
type HarnessReport struct {
	NetemStatus      NetemStatus      `json:"netemStatus"`
	LocalhostValid   LocalhostValid   `json:"localhost_valid"`
	NetworkDependent NetworkDependent `json:"network_dependent"`
}

// NewHarnessReport assembles a report from a netem outcome, the client latency
// summary, and the observed loopback bandwidth. The netem profile is recorded on
// both the status and the network_dependent group so bandwidth always travels
// with its link conditions.
func NewHarnessReport(status NetemStatus, client ClientLatency, bandwidthBytesPerSec float64) HarnessReport {
	return HarnessReport{
		NetemStatus:    status,
		LocalhostValid: LocalhostValid{Client: client},
		NetworkDependent: NetworkDependent{
			Netem:                status.Profile,
			BandwidthBytesPerSec: bandwidthBytesPerSec,
		},
	}
}
