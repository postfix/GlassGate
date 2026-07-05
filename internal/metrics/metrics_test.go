package metrics

import (
	"math"
	"sync"
	"testing"
)

const eps = 1e-9

func approx(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > eps {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

// TestCountsProducedDeliveredDropped proves the atomic counters and the derived
// count fields track produced/delivered/dropped and total bytes exactly.
func TestCountsProducedDeliveredDropped(t *testing.T) {
	r := New(true)
	for range 5 {
		r.RecordProduced()
	}
	r.RecordSent(100, 1000)
	r.RecordSent(200, 2000)
	r.RecordSent(300, 3000)
	r.RecordDropped()
	r.RecordDropped()

	snap := r.Snapshot()
	if snap.Counts.FramesProduced != 5 {
		t.Errorf("FramesProduced = %d, want 5", snap.Counts.FramesProduced)
	}
	if snap.Counts.FramesDelivered != 3 {
		t.Errorf("FramesDelivered = %d, want 3", snap.Counts.FramesDelivered)
	}
	if snap.Counts.FramesDropped != 2 {
		t.Errorf("FramesDropped = %d, want 2", snap.Counts.FramesDropped)
	}
	if snap.LocalhostValid.DropCount != 2 {
		t.Errorf("DropCount = %d, want 2", snap.LocalhostValid.DropCount)
	}
	if snap.Counts.BytesSentTotal != 600 {
		t.Errorf("BytesSentTotal = %d, want 600", snap.Counts.BytesSentTotal)
	}
	// producedFPS >= deliveredFPS since produced(5) >= delivered(3) over the same window.
	if snap.LocalhostValid.ProducedFPS < snap.LocalhostValid.DeliveredFPS {
		t.Errorf("producedFPS %v < deliveredFPS %v", snap.LocalhostValid.ProducedFPS, snap.LocalhostValid.DeliveredFPS)
	}
}

// TestEncodedWireExceedsRaw proves RecordEncoded surfaces the base64 inflation:
// the wire-size percentile is the ~4/3 of the raw-size percentile.
func TestEncodedWireExceedsRaw(t *testing.T) {
	r := New(true)
	for _, raw := range []int{900, 1200, 1500, 1800} {
		wire := raw * 4 / 3 // model base64's ~33% inflation
		r.RecordEncoded(raw, wire, 500_000)
	}
	snap := r.Snapshot()
	rawP50 := snap.LocalhostValid.RawSizeBytes.P50
	wireP50 := snap.LocalhostValid.WireSizeBytes.P50
	if wireP50 <= rawP50 {
		t.Errorf("wire p50 %v not > raw p50 %v", wireP50, rawP50)
	}
	// Within a few percent of 4/3.
	if ratio := wireP50 / rawP50; ratio < 1.30 || ratio > 1.36 {
		t.Errorf("wire/raw ratio = %v, want ~1.33", ratio)
	}
}

// TestPercentileMathKnownInputs checks the interpolation directly and through a
// recorder on inputs whose p50/p95 are hand-computable (all below reservoirCap,
// so the reservoir keeps them exactly).
func TestPercentileMathKnownInputs(t *testing.T) {
	// sorted [10,20,30,40], n=4:
	//   p50 rank = 0.50*3 = 1.5 -> 20 + 0.5*(30-20) = 25
	//   p95 rank = 0.95*3 = 2.85 -> 30 + 0.85*(40-30) = 38.5
	sorted := []float64{10, 20, 30, 40}
	approx(t, "quantileSorted p50", quantileSorted(sorted, 0.50), 25)
	approx(t, "quantileSorted p95", quantileSorted(sorted, 0.95), 38.5)

	// Single element: any quantile is that element.
	approx(t, "quantileSorted single", quantileSorted([]float64{7}, 0.95), 7)
	// Empty: zero.
	approx(t, "quantileSorted empty", quantileSorted(nil, 0.50), 0)

	// Through the recorder: marshalNS 1..4 ms -> MarshalMS p50=2.5, p95=3.85.
	r := New(true)
	for _, ms := range []int64{1, 2, 3, 4} {
		r.RecordEncoded(1000, 1333, ms*1_000_000)
	}
	snap := r.Snapshot()
	if got := snap.LocalhostValid.MarshalMS.P50; math.Abs(got-2.5) > 1e-6 {
		t.Errorf("MarshalMS.P50 = %v, want 2.5", got)
	}
	if got := snap.LocalhostValid.MarshalMS.P95; math.Abs(got-3.85) > 1e-6 {
		t.Errorf("MarshalMS.P95 = %v, want 3.85", got)
	}
}

// TestReservoirBoundedExactBelowCap confirms sub-capacity series are sampled
// exactly (no reservoir replacement) so percentiles are precise on real inputs.
func TestReservoirBoundedExactBelowCap(t *testing.T) {
	res := newReservoir()
	for i := 1; i <= 100; i++ {
		res.add(float64(i))
	}
	if got := len(res.samples); got != 100 {
		t.Fatalf("samples = %d, want 100 (all kept below cap)", got)
	}
	p50, p95 := res.quantiles()
	// sorted 1..100, n=100: p50 rank=49.5 -> 50.5 ; p95 rank=94.05 -> 95.05
	if math.Abs(p50-50.5) > 1e-9 {
		t.Errorf("p50 = %v, want 50.5", p50)
	}
	if math.Abs(p95-95.05) > 1e-9 {
		t.Errorf("p95 = %v, want 95.05", p95)
	}
}

// TestReservoirStaysBounded confirms the reservoir never grows past its cap even
// under a flood far exceeding it (the low-perturbation "no unbounded slice" rule).
func TestReservoirStaysBounded(t *testing.T) {
	res := newReservoir()
	for i := range reservoirCap * 4 {
		res.add(float64(i))
	}
	if got := len(res.samples); got != reservoirCap {
		t.Errorf("samples = %d, want capped at %d", got, reservoirCap)
	}
	if got := res.count; got != uint64(reservoirCap*4) {
		t.Errorf("count = %d, want %d", got, reservoirCap*4)
	}
}

// TestNewFalseIsNoOp proves the disabled recorder records nothing: every method
// is a no-op and Snapshot is zero.
func TestNewFalseIsNoOp(t *testing.T) {
	r := New(false)
	if _, ok := r.(nopRecorder); !ok {
		t.Fatalf("New(false) = %T, want nopRecorder", r)
	}
	for range 100 {
		r.RecordProduced()
		r.RecordEncoded(1000, 1333, 500_000)
		r.RecordSent(1333, 200_000)
		r.RecordDropped()
	}
	snap := r.Snapshot()
	if snap != (Snapshot{}) {
		t.Errorf("nop Snapshot = %+v, want zero", snap)
	}
}

// TestOffPathZeroAllocs is the hard gate for the low-perturbation discipline: the
// disabled recorder's per-frame methods must allocate nothing.
func TestOffPathZeroAllocs(t *testing.T) {
	r := New(false)
	allocs := testing.AllocsPerRun(1000, func() {
		r.RecordProduced()
		r.RecordEncoded(1000, 1333, 500_000)
		r.RecordSent(1333, 200_000)
		r.RecordDropped()
	})
	if allocs != 0 {
		t.Errorf("OFF path allocs/op = %v, want 0", allocs)
	}
}

// TestNewFalseNoAllocOnConstruct confirms boxing the no-op into the interface is
// itself allocation-free (zero-size value uses runtime.zerobase).
func TestNewFalseNoAllocOnConstruct(t *testing.T) {
	var sink Recorder
	allocs := testing.AllocsPerRun(1000, func() {
		sink = New(false)
	})
	_ = sink
	if allocs != 0 {
		t.Errorf("New(false) allocs/op = %v, want 0", allocs)
	}
}

// TestConcurrentRecordAndSnapshot exercises the mutex/atomic paths from multiple
// producers while a reader snapshots, so `-race` proves the accumulators are safe
// (RecordEncoded fires from the CDP goroutine, RecordSent from the write pump).
func TestConcurrentRecordAndSnapshot(t *testing.T) {
	r := New(true)
	stop := make(chan struct{})
	var readerWG, producerWG sync.WaitGroup

	readerWG.Add(1)
	go func() { // reader: snapshots concurrently with the producers
		defer readerWG.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = r.Snapshot()
			}
		}
	}()

	const producers, perProducer = 4, 5000
	for range producers {
		producerWG.Add(1)
		go func() {
			defer producerWG.Done()
			for i := range perProducer {
				r.RecordProduced()
				r.RecordEncoded(1000+i%500, 1333+i%700, int64(i))
				r.RecordSent(1333+i%700, int64(i))
				if i%3 == 0 {
					r.RecordDropped()
				}
			}
		}()
	}
	producerWG.Wait()
	close(stop)
	readerWG.Wait()

	snap := r.Snapshot()
	if want := uint64(producers * perProducer); snap.Counts.FramesProduced != want {
		t.Errorf("FramesProduced = %d, want %d", snap.Counts.FramesProduced, want)
	}
	if want := uint64(producers * perProducer); snap.Counts.FramesDelivered != want {
		t.Errorf("FramesDelivered = %d, want %d", snap.Counts.FramesDelivered, want)
	}
}

// BenchmarkRecorderOff reports the OFF-path allocs/op for the acceptance report.
func BenchmarkRecorderOff(b *testing.B) {
	r := New(false)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		r.RecordProduced()
		r.RecordEncoded(1000, 1333, 500_000)
		r.RecordSent(1333, 200_000)
		r.RecordDropped()
	}
}

// BenchmarkRecorderOn reports the ON-path allocs/op — the live recorder's hot
// path must also be allocation-free per the low-perturbation discipline.
func BenchmarkRecorderOn(b *testing.B) {
	r := New(true)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		r.RecordProduced()
		r.RecordEncoded(1000+i%500, 1333+i%700, int64(i))
		r.RecordSent(1333+i%700, int64(i))
	}
}
