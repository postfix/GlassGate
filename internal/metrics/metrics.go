// Package metrics owns GlassGate's per-session performance instrumentation for
// the current base64-JPEG-over-WebSocket render path (PERF-01/PERF-02). It is
// built for the "measure without disturbing" discipline (CONTEXT
// low-perturbation-instrumentation): the per-frame hot path only bumps atomic
// counters and feeds fixed-capacity reservoirs guarded by a light mutex — no
// per-frame allocation and no per-frame logging. Percentiles are computed off
// the hot path, on scrape (Snapshot) or at session end.
//
// A Recorder is created per session from the config toggle: New(true) builds a
// live recorder, New(false) returns a no-op whose methods are cost-free, so the
// default-OFF path adds nothing to the base64 baseline it exists to measure.
//
// Snapshot labels its numbers PERF-05-style: CPU/latency/size metrics that stay
// meaningful on loopback are grouped under localhost_valid; bandwidth (only
// honest over a real link, measured under tc netem in 08-02) is grouped under
// network_dependent so a localhost bytes/s is never mistaken for link capacity.
package metrics

import (
	"math"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Recorder is the per-session instrumentation sink. Every method is safe for
// concurrent use: RecordProduced/RecordDropped/RecordEncoded fire from the CDP
// screencast callback goroutine, RecordSent from the single WS write pump, and
// Snapshot from the /debug/metrics handler or session teardown — none of them
// ever touch the socket or block a caller.
type Recorder interface {
	// RecordProduced counts one frame received from CDP (post-ack).
	RecordProduced()
	// RecordDropped counts one frame not delivered — a rate-limiter skip or a
	// latest-wins mailbox drain.
	RecordDropped()
	// RecordEncoded records the raw JPEG size (len(e.Data)), the marshaled wire
	// size (len(b), which exposes base64's ~33% inflation), and the ns spent in
	// json.Marshal for one frame.
	RecordEncoded(rawBytes, wireBytes int, marshalNS int64)
	// RecordSent records one delivered frame: its wire size and the ns spent in
	// the socket write. It bumps the delivered-frame counter.
	RecordSent(wireBytes int, sendNS int64)
	// RecentProducedFPS reports the produced-frame rate over the last recent
	// window (a sliding ~1 s), distinct from Snapshot().ProducedFPS's session-
	// total average. It is the "near-cap production" motion signal for the Phase-24
	// adaptive video-mode detector (ADAPT-01, D-03). Safe to call concurrently
	// with RecordProduced (single-writer record, atomic-load read).
	RecentProducedFPS() float64
	// Snapshot renders the current per-session metrics. It computes percentiles
	// off the hot path and is safe to call at any time.
	Snapshot() Snapshot
}

// New returns a live recorder when enabled, else a no-op recorder. The no-op is
// a zero-size value: boxing it into the Recorder interface does not allocate, so
// the default-OFF path is free.
func New(enabled bool) Recorder {
	if enabled {
		return newRecorder()
	}
	return nopRecorder{}
}

// Percentile is a p50/p95 pair for one per-frame series.
type Percentile struct {
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
}

// Counts are the session-total frame/byte counters.
type Counts struct {
	FramesProduced  uint64 `json:"framesProduced"`
	FramesDelivered uint64 `json:"framesDelivered"`
	FramesDropped   uint64 `json:"framesDropped"`
	BytesSentTotal  uint64 `json:"bytesSentTotal"`
}

// LocalhostValid groups the metrics that stay meaningful on loopback (PERF-05):
// CPU cost, content sizes, frame rates, and drop count. These are the numbers a
// later "faster" claim can rest on without a real network link.
type LocalhostValid struct {
	ProducedFPS   float64    `json:"producedFPS"`
	DeliveredFPS  float64    `json:"deliveredFPS"`
	DropCount     uint64     `json:"dropCount"`
	RawSizeBytes  Percentile `json:"rawSizeBytes"`
	WireSizeBytes Percentile `json:"wireSizeBytes"`
	MarshalMS     Percentile `json:"marshalMs"`
	SendMS        Percentile `json:"sendMs"`
}

// NetworkDependent groups metrics that are only honest over a real link (PERF-05).
// On loopback the bandwidth reflects the encode/send rate, not link capacity, so
// it is labeled distinctly; 08-02 re-measures it under tc netem.
type NetworkDependent struct {
	BandwidthBytesPerSec float64 `json:"bandwidthBytesPerSec"`
}

// Snapshot is the JSON-serializable per-session metrics view.
type Snapshot struct {
	Counts           Counts           `json:"counts"`
	WindowSeconds    float64          `json:"windowSeconds"`
	LocalhostValid   LocalhostValid   `json:"localhost_valid"`
	NetworkDependent NetworkDependent `json:"network_dependent"`
}

// nopRecorder is the disabled recorder: every method is a no-op and Snapshot is
// zero. It is a zero-size struct with value receivers, so it costs nothing to
// use and nothing to box into the Recorder interface.
type nopRecorder struct{}

func (nopRecorder) RecordProduced()               {}
func (nopRecorder) RecordDropped()                {}
func (nopRecorder) RecordEncoded(int, int, int64) {}
func (nopRecorder) RecordSent(int, int64)         {}
func (nopRecorder) RecentProducedFPS() float64    { return 0 }
func (nopRecorder) Snapshot() Snapshot            { return Snapshot{} }

// recorder is the live per-session recorder. Counters are atomic; the four
// per-frame series live in fixed-capacity reservoirs so the hot path never
// grows an unbounded slice.
type recorder struct {
	start time.Time

	framesProduced  atomic.Uint64
	framesDelivered atomic.Uint64
	framesDropped   atomic.Uint64
	bytesSentTotal  atomic.Uint64

	rawSize   *reservoir // len(e.Data)   — raw JPEG bytes
	wireSize  *reservoir // len(b)        — marshaled (base64) wire bytes
	marshalNS *reservoir // json.Marshal duration, ns
	sendNS    *reservoir // c.Write duration, ns

	// produced is the recent-window (sliding ~1 s) produced-frame counter feeding
	// RecentProducedFPS — the Phase-24 motion signal (ADAPT-01, D-03). It lives
	// here (fed by RecordProduced) so it stays SINK-INDEPENDENT: RecordProduced
	// fires from the screencast callback before the sink runs, so the signal keeps
	// updating across a tile->WebRTC sink swap, which the exit detector relies on.
	produced producedWindow
}

func newRecorder() *recorder {
	return &recorder{
		start:     time.Now(),
		rawSize:   newReservoir(),
		wireSize:  newReservoir(),
		marshalNS: newReservoir(),
		sendNS:    newReservoir(),
	}
}

func (r *recorder) RecordProduced() { r.framesProduced.Add(1); r.produced.record(time.Now()) }

func (r *recorder) RecentProducedFPS() float64 { return r.produced.fps(time.Now()) }
func (r *recorder) RecordDropped()             { r.framesDropped.Add(1) }

func (r *recorder) RecordEncoded(rawBytes, wireBytes int, marshalNS int64) {
	r.rawSize.add(float64(rawBytes))
	r.wireSize.add(float64(wireBytes))
	r.marshalNS.add(float64(marshalNS))
}

func (r *recorder) RecordSent(wireBytes int, sendNS int64) {
	r.framesDelivered.Add(1)
	r.bytesSentTotal.Add(uint64(wireBytes))
	r.sendNS.add(float64(sendNS))
}

func (r *recorder) Snapshot() Snapshot {
	window := time.Since(r.start).Seconds()
	produced := r.framesProduced.Load()
	delivered := r.framesDelivered.Load()
	dropped := r.framesDropped.Load()
	bytesSent := r.bytesSentTotal.Load()

	var producedFPS, deliveredFPS, bandwidth float64
	if window > 0 {
		producedFPS = float64(produced) / window
		deliveredFPS = float64(delivered) / window
		bandwidth = float64(bytesSent) / window
	}

	rawP50, rawP95 := r.rawSize.quantiles()
	wireP50, wireP95 := r.wireSize.quantiles()
	marshalP50, marshalP95 := r.marshalNS.quantiles()
	sendP50, sendP95 := r.sendNS.quantiles()

	return Snapshot{
		Counts: Counts{
			FramesProduced:  produced,
			FramesDelivered: delivered,
			FramesDropped:   dropped,
			BytesSentTotal:  bytesSent,
		},
		WindowSeconds: window,
		LocalhostValid: LocalhostValid{
			ProducedFPS:   producedFPS,
			DeliveredFPS:  deliveredFPS,
			DropCount:     dropped,
			RawSizeBytes:  Percentile{P50: rawP50, P95: rawP95},
			WireSizeBytes: Percentile{P50: wireP50, P95: wireP95},
			MarshalMS:     Percentile{P50: nsToMS(marshalP50), P95: nsToMS(marshalP95)},
			SendMS:        Percentile{P50: nsToMS(sendP50), P95: nsToMS(sendP95)},
		},
		NetworkDependent: NetworkDependent{
			BandwidthBytesPerSec: bandwidth,
		},
	}
}

func nsToMS(ns float64) float64 { return ns / 1e6 }

// recentWindowDur is the sliding window RecentProducedFPS averages the produced-
// frame rate over — the "near-cap production" motion signal for the Phase-24
// adaptive video-mode detector (ADAPT-01, D-03). ~1 s reacts to a motion episode
// within a fraction of a second while smoothing single-frame jitter; the state
// machine's separate enter/exit dwell times supply the actual anti-flap hysteresis.
const recentWindowDur = time.Second

// recentBuckets divides recentWindowDur into fixed time slots. A bucketed sliding
// window is O(1) to record and O(recentBuckets) to read, with FIXED memory and no
// dependence on the frame cap (unlike a per-frame timestamp ring), and it decays
// to zero on its own when frames stop — the settle signal the exit detector needs.
const recentBuckets = 20

// producedWindow is a lock-free bucketed sliding-window counter of produced
// frames feeding RecentProducedFPS (ADAPT-01, D-03). record is called from a
// single goroutine (the CDP screencast callback, per the Recorder concurrency
// contract) so it needs no lock; fps is read from the detector ticker goroutine
// via atomic loads. A transient reset/increment interleave perturbs one bucket's
// count by at most one sample — negligible for a control signal sampled at a few Hz.
type producedWindow struct {
	buckets [recentBuckets]atomic.Int64 // produced-frame count per slot
	epochs  [recentBuckets]atomic.Int64 // absolute bucket-epoch each slot currently holds
}

// bucketNanos is the wall duration of one bucket in nanoseconds.
func bucketNanos() int64 { return int64(recentWindowDur) / recentBuckets }

// record counts one produced frame observed at now (single writer). It reclaims
// a slot whose epoch has rolled over before counting, so a stale bucket from a
// prior window never inflates the rate.
func (w *producedWindow) record(now time.Time) {
	idx := now.UnixNano() / bucketNanos()
	slot := int(((idx % recentBuckets) + recentBuckets) % recentBuckets)
	if w.epochs[slot].Load() != idx {
		w.epochs[slot].Store(idx)
		w.buckets[slot].Store(0)
	}
	w.buckets[slot].Add(1)
}

// fps returns the produced-frame rate (frames/second) over the recentWindowDur
// ending at now: it sums the buckets whose epoch falls within the window and
// divides by the window length. Buckets older than the window are excluded, so
// the rate decays to zero once frames stop arriving.
func (w *producedWindow) fps(now time.Time) float64 {
	cur := now.UnixNano() / bucketNanos()
	var sum int64
	for i := range w.buckets {
		if age := cur - w.epochs[i].Load(); age >= 0 && age < recentBuckets {
			sum += w.buckets[i].Load()
		}
	}
	return float64(sum) / recentWindowDur.Seconds()
}

// reservoirCap bounds each per-frame series. At the FPS cap a session yields a
// few thousand frames per minute; 4096 samples give stable p50/p95 while keeping
// the accumulator's memory fixed regardless of session length.
const reservoirCap = 4096

// reservoir is a fixed-capacity uniform sample of one per-frame series (Vitter's
// Algorithm R). The first reservoirCap observations are kept exactly; after that
// each new observation replaces a uniformly-random slot with probability
// reservoirCap/count, so the sample stays representative without an unbounded
// slice. add() is O(1) and allocation-free (the backing array is preallocated);
// quantiles() copies + sorts off the hot path.
type reservoir struct {
	mu      sync.Mutex
	samples []float64
	count   uint64 // total observations
	rng     uint64 // per-reservoir xorshift state (never 0)
}

// reservoirSeed distributes distinct non-zero seeds across reservoirs so their
// sampling decisions are not correlated across series.
var reservoirSeed atomic.Uint64

func newReservoir() *reservoir {
	s := reservoirSeed.Add(0x9E3779B97F4A7C15)
	if s == 0 {
		s = 0x9E3779B97F4A7C15
	}
	return &reservoir{samples: make([]float64, 0, reservoirCap), rng: s}
}

// add feeds one observation into the reservoir. It never allocates: below
// capacity it appends into the preallocated backing array; at capacity it
// overwrites a slot in place.
func (r *reservoir) add(v float64) {
	r.mu.Lock()
	r.count++
	if len(r.samples) < reservoirCap {
		r.samples = append(r.samples, v)
	} else if j := r.nextRand() % r.count; j < reservoirCap {
		r.samples[j] = v
	}
	r.mu.Unlock()
}

// nextRand advances the reservoir's xorshift64* state and returns the next value.
// It is called under r.mu.
func (r *reservoir) nextRand() uint64 {
	x := r.rng
	x ^= x >> 12
	x ^= x << 25
	x ^= x >> 27
	r.rng = x
	return x * 0x2545F4914F6CDD1D
}

// quantiles returns the p50 and p95 of the sampled series. It snapshots the
// reservoir under the lock, then sorts the copy off the hot path.
func (r *reservoir) quantiles() (p50, p95 float64) {
	r.mu.Lock()
	n := len(r.samples)
	if n == 0 {
		r.mu.Unlock()
		return 0, 0
	}
	buf := make([]float64, n)
	copy(buf, r.samples)
	r.mu.Unlock()

	sort.Float64s(buf)
	return quantileSorted(buf, 0.50), quantileSorted(buf, 0.95)
}

// quantileSorted returns the q-quantile (0..1) of an ascending-sorted slice by
// linear interpolation between the two closest ranks (the numpy/"R-7" default).
func quantileSorted(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	rank := q * float64(n-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	if lo == hi {
		return sorted[lo]
	}
	return sorted[lo] + (rank-float64(lo))*(sorted[hi]-sorted[lo])
}
