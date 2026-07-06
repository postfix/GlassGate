// Package persistence is the durable-store seam for v3.0 session persistence: a
// Store keyed by an opaque restore token, holding an encrypted-at-rest
// BrowserState (Phase 18). Phase 17 defines the interface + an in-memory
// implementation used for the lifecycle integration and the functional-
// equivalence E2E; Phase 18 backs it with a pure-Go SQLite store + AES-256-GCM.
package persistence

import (
	"sync"

	"github.com/postfix/GlassGate/internal/browserstate"
)

// Store persists a session's BrowserState under an opaque restore token. It is
// the seam between the session lifecycle (capture/restore) and the durable
// backend. Implementations MUST be safe for concurrent use (the periodic-
// snapshot goroutine and teardown capture both Save; Create Loads).
//
// Load returns (nil, nil) for an absent/unknown token — never an error — so an
// absent or unknown restore token yields a clean new session (STORE-02).
type Store interface {
	Save(token string, state *browserstate.BrowserState) error
	Load(token string) (*browserstate.BrowserState, error)
}

// MemStore is an in-memory Store for tests and the Phase-17 functional-
// equivalence E2E. It is NOT the durable store (Phase 18 = SQLite + AES-GCM);
// it holds cleartext state in memory only, so it MUST NOT be used in production.
type MemStore struct {
	mu sync.Mutex
	m  map[string]*browserstate.BrowserState
}

// NewMemStore builds an empty in-memory store.
func NewMemStore() *MemStore {
	return &MemStore{m: make(map[string]*browserstate.BrowserState)}
}

// Save records state under token (overwrites; last-write-wins, matching the
// last-snapshot-wins crash-resilience model).
func (s *MemStore) Save(token string, state *browserstate.BrowserState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[token] = state
	return nil
}

// Load returns the state for token, or (nil, nil) if none is stored.
func (s *MemStore) Load(token string) (*browserstate.BrowserState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[token], nil
}
