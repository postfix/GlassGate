package webrtc

import (
	"errors"
	"sync"
	"testing"
)

// TestGateEnforcesCap proves the admission counter admits exactly Max sessions,
// refuses the one that would exceed the cap, and re-admits after a Release frees
// a slot — the runtime enforcement of the measured per-host CPU budget.
func TestGateEnforcesCap(t *testing.T) {
	g := NewGate(4)
	for i := range 4 {
		if !g.TryAcquire() {
			t.Fatalf("TryAcquire #%d = false, want true (under cap)", i+1)
		}
	}
	if got := g.Live(); got != 4 {
		t.Fatalf("Live() = %d, want 4 (at cap)", got)
	}
	if g.TryAcquire() {
		t.Fatal("5th TryAcquire = true, want false (cap reached)")
	}
	g.Release()
	if got := g.Live(); got != 3 {
		t.Fatalf("Live() = %d after Release, want 3", got)
	}
	if !g.TryAcquire() {
		t.Fatal("TryAcquire after Release = false, want true (slot freed)")
	}
	if got := g.Live(); got != 4 {
		t.Fatalf("Live() = %d after re-acquire, want 4", got)
	}
}

// TestGateReleaseFloor proves Release never drives the live count below zero, so
// it is safe as the idempotent Conn.Close release hook (a double Release is a
// no-op at the floor, and it does not corrupt the counter).
func TestGateReleaseFloor(t *testing.T) {
	g := NewGate(4)
	// Release on a fresh gate must not go negative.
	g.Release()
	if got := g.Live(); got != 0 {
		t.Fatalf("Live() = %d after Release on fresh gate, want 0 (never negative)", got)
	}
	// acquire -> release -> release stays pinned at the floor.
	if !g.TryAcquire() {
		t.Fatal("TryAcquire = false, want true")
	}
	g.Release()
	g.Release()
	if got := g.Live(); got != 0 {
		t.Fatalf("Live() = %d after double Release, want 0", got)
	}
	// The floor must not have corrupted capacity: the full cap is still available.
	for i := range g.Max() {
		if !g.TryAcquire() {
			t.Fatalf("TryAcquire #%d after floor = false, want true (capacity intact)", i+1)
		}
	}
	if g.TryAcquire() {
		t.Fatal("TryAcquire past cap = true, want false (counter not corrupted)")
	}
}

// TestNewGateClampsMax proves a max < 1 is clamped to 1: WebRTC is enabled, so at
// least one session must be admissible.
func TestNewGateClampsMax(t *testing.T) {
	for _, max := range []int{0, -3} {
		g := NewGate(max)
		if got := g.Max(); got != 1 {
			t.Errorf("NewGate(%d).Max() = %d, want 1 (clamped)", max, got)
		}
		if !g.TryAcquire() {
			t.Errorf("NewGate(%d): first TryAcquire = false, want true", max)
		}
		if g.TryAcquire() {
			t.Errorf("NewGate(%d): second TryAcquire = true, want false (clamped to 1)", max)
		}
	}
}

// TestGateConcurrent hammers the lock-free CAS loop from many goroutines under
// -race: the live count must always stay within [0, max] and settle at 0 once
// every acquire is matched by a release.
func TestGateConcurrent(t *testing.T) {
	const (
		max     = 4
		workers = 64
		iters   = 200
	)
	g := NewGate(max)
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for range iters {
				if g.TryAcquire() {
					if live := g.Live(); live < 0 || live > max {
						t.Errorf("Live() = %d out of [0,%d] while holding a slot", live, max)
					}
					g.Release()
				}
			}
		}()
	}
	wg.Wait()
	if got := g.Live(); got != 0 {
		t.Fatalf("final Live() = %d, want 0 (every acquire released)", got)
	}
}

// TestManagerTryStartAtCapacityIsErr proves TryStart returns ErrAtCapacity when
// the gate is full — the shed-to-WS branch. It fills the gate DIRECTLY (no
// encoder, so no cgo needed): TryStart's capacity check runs before New, and a
// rejected start must not touch the live count.
func TestManagerTryStartAtCapacityIsErr(t *testing.T) {
	m := NewManager(2)
	for i := range m.Gate().Max() {
		if !m.Gate().TryAcquire() {
			t.Fatalf("gate TryAcquire #%d = false, want true", i+1)
		}
	}
	_, err := m.TryStart(Options{})
	if !errors.Is(err, ErrAtCapacity) {
		t.Fatalf("TryStart at capacity = %v, want ErrAtCapacity", err)
	}
	if got := m.Gate().Live(); got != m.Gate().Max() {
		t.Errorf("Live() = %d after rejected TryStart, want %d (no capacity leak)", got, m.Gate().Max())
	}
}
