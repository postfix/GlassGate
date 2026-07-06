package session

import (
	"io"
	"log/slog"
	"testing"

	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/browserstate"
	"github.com/postfix/GlassGate/internal/persistence"
)

// TestPersistenceLogoutClearsStore proves the F2 fix: a session that clears its
// credential state (logout) persists the CLEARED state on graceful close, so a
// later restore does NOT resurrect stale credentials. Before the fix,
// captureOnClose skipped Save when the captured state was empty, leaving the
// prior credentials in the store to be resurrected on the next CreateWithToken.
func TestPersistenceLogoutClearsStore(t *testing.T) {
	cfg := integrationConfig(t)
	cfg.Security.AllowPrivateTargets = true
	requireChromium(t, cfg)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	store := persistence.NewMemStore()
	// Pre-seed a non-empty, credential-bearing state under the token.
	_ = store.Save("tok", &browserstate.BrowserState{
		Cookies: []*proto.NetworkCookieParam{
			{Name: "auth", Value: "alice", Domain: "127.0.0.1", Path: "/"},
		},
	})

	m := New(cfg, logger)
	m.SetStore(store)
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	// CreateWithToken restores the seeded cookie into the fresh incognito context.
	a, err := m.CreateWithToken("tok")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if cs, _ := a.Browser.GetCookies(); len(cs) == 0 {
		t.Fatal("expected the seeded cookie to be restored into the context")
	}

	// Logout: clear the context's cookie jar.
	if err := a.Browser.SetCookies(nil); err != nil {
		t.Fatalf("clear cookies: %v", err)
	}

	// Graceful close -> captureOnClose captures the (now empty) state and MUST
	// persist it, overwriting the seeded credentials.
	m.Close(a.ID)

	got, _ := store.Load("tok")
	if !got.IsEmpty() {
		t.Errorf("after logout+close, store still holds non-empty state (stale-credential resurrection): %+v", got)
	}
}
