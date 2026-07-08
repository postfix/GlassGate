package session

import (
	"io"
	"log/slog"
	"testing"

	"github.com/postfix/GlassGate/internal/persistence"
)

// TestRestoreTokenNotAdoptedOnUnknown proves the H1 session-fixation defense: a
// client-presented token that maps to NO prior state is NOT adopted as the
// session's restore key — the Manager mints a fresh, unguessable token instead.
// So an attacker who fixes a victim's ggrt cookie to a chosen value cannot have
// the victim's later-captured state persisted under that attacker-known token
// (which would let the attacker replay it to hijack the session).
func TestRestoreTokenNotAdoptedOnUnknown(t *testing.T) {
	cfg := integrationConfig(t)
	cfg.Security.AllowPrivateTargets = true
	requireChromium(t, cfg)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	m := New(cfg, logger)
	m.SetStore(persistence.NewMemStore())
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	// An attacker-chosen token with NO prior state in the store.
	s, err := m.CreateWithToken("attacker-chosen-known-value")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got := s.RestoreToken()
	if got == "" {
		t.Fatal("expected a minted restore token with the store set")
	}
	if got == "attacker-chosen-known-value" {
		t.Fatal("session fixation: unknown presented token was ADOPTED instead of minting a fresh one (H1)")
	}
	m.Close(s.ID)
	// The attacker-known token has no persisted state (a fresh session was never
	// captured under it), so replaying it yields a clean session.
	s2, err := m.CreateWithToken("attacker-chosen-known-value")
	if err != nil {
		t.Fatalf("replay create: %v", err)
	}
	if g2 := s2.RestoreToken(); g2 == "attacker-chosen-known-value" {
		t.Fatal("replay of attacker token was adopted (no fixation defense on the replay path)")
	}
	m.Close(s2.ID)
}
