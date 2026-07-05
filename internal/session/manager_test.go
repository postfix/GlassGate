package session

import (
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/oklog/ulid/v2"

	"github.com/postfix/GlassGate/internal/config"
)

func testManager() *Manager {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	return New(config.Defaults(), logger)
}

func TestCreateIDFormat(t *testing.T) {
	m := testManager()
	s := m.Create()

	if !strings.HasPrefix(s.ID, "s_") {
		t.Fatalf("session ID %q missing s_ prefix", s.ID)
	}
	body := strings.TrimPrefix(s.ID, "s_")
	if len(body) != 26 {
		t.Errorf("ULID body %q length = %d, want 26", body, len(body))
	}
	if _, err := ulid.Parse(body); err != nil {
		t.Errorf("ULID body %q not a valid ULID: %v", body, err)
	}
	if s.Width != config.Defaults().Browser.DefaultWidth {
		t.Errorf("Width = %d, want default %d", s.Width, config.Defaults().Browser.DefaultWidth)
	}
	if s.CreatedAt.IsZero() || s.ExpiresAt.IsZero() {
		t.Error("timestamps not initialized")
	}
	if !s.ExpiresAt.After(s.CreatedAt) {
		t.Error("ExpiresAt should be after CreatedAt")
	}
}

func TestCreateUniqueness(t *testing.T) {
	m := testManager()
	const n = 2000
	seen := make(map[string]struct{}, n)
	for range n {
		id := m.Create().ID
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate session ID minted: %q", id)
		}
		seen[id] = struct{}{}
	}
}

func TestGetAndClose(t *testing.T) {
	m := testManager()
	s := m.Create()

	got, ok := m.Get(s.ID)
	if !ok || got != s {
		t.Fatalf("Get(%q) = (%v, %v), want the created session", s.ID, got, ok)
	}

	m.Close(s.ID)
	if !s.Closed.Load() {
		t.Error("session not marked Closed after Close")
	}
	if _, ok := m.Get(s.ID); ok {
		t.Error("session still present after Close")
	}

	// Idempotent: closing again (and closing unknown ids) must be safe no-ops.
	m.Close(s.ID)
	m.Close("s_unknown")
}

func TestConcurrentCreateClose(t *testing.T) {
	m := testManager()
	const workers = 32
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for range 50 {
				s := m.Create()
				if _, ok := m.Get(s.ID); !ok {
					t.Errorf("session %q not found immediately after Create", s.ID)
				}
				m.Close(s.ID)
			}
		}()
	}
	wg.Wait()
	if got := len(m.List()); got != 0 {
		t.Errorf("List() = %d sessions, want 0 after all closed", got)
	}
}
