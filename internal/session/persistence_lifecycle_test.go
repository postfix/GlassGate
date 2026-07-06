package session

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/persistence"
)

// persistenceFixture is the STATE-04 seeder+oracle loopback server, shared by
// the lifecycle tests. Its behavior is a function of the request's auth cookie:
//   - No auth cookie (a first visit): it plants Set-Cookie auth=alice and returns
//     HTML whose inline script always seeds localStorage theme=dark, plus the
//     marker "first-visit".
//   - An auth cookie present (a returning visit): it echoes "authed:<value>" as
//     plain text, so a rendered "authed:alice" is *proof the request carried the
//     restored cookie*.
//
// httptest's URL is scheme://host with no path, so it equals the origin recorded
// by VisitedOrigins (ISO-04) — the precondition for per-origin capture/restore.
func persistenceFixture(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("auth"); err == nil {
			_, _ = io.WriteString(w, "authed:"+c.Value)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "auth", Value: "alice", Path: "/"})
		_, _ = io.WriteString(w, `<!DOCTYPE html><html><head><title>first</title></head>`+
			`<body>first-visit<script>localStorage.setItem('theme','dark')</script></body></html>`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

// TestPersistenceCreateCloseRestoreEquivalence is the STATE-04 functional-
// equivalence gate: it proves that a session's cookie jar AND per-origin
// localStorage round-trip through the PRODUCTION Manager lifecycle — not the raw
// Capture/Restore calls (TestSessionStateRoundTrip covers those), but the wired
// seams: CreateWithToken restore-on-create -> a live session -> Manager.Close
// captureOnClose (Save under the token) -> a SECOND CreateWithToken on the same
// token that restores the prior state into a FRESH incognito context.
//
// A restored session B, presented tok-1 after A was closed under tok-1, must be
// functionally equivalent to A at close: its request carries auth=alice (so the
// oracle echoes "authed:alice") and its page reads localStorage theme=dark.
// Assertions are exact — a failure to round-trip either the cookie or the
// localStorage through the store fails the gate rather than degrading.
func TestPersistenceCreateCloseRestoreEquivalence(t *testing.T) {
	cfg := integrationConfig(t)
	cfg.Security.AllowPrivateTargets = true // loopback fixture + capture/restore navigations
	requireChromium(t, cfg)

	logger := discardLogger()
	m := New(cfg, logger)
	m.SetStore(persistence.NewMemStore())
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	fixture := persistenceFixture(t)

	// --- Session A: mint a fresh restore token, seed the auth cookie + localStorage.
	// (H1 session-fixation defense: an unknown/empty presented token mints a fresh
	// one rather than adopting a client-chosen value, so seed A with an empty token
	// and capture what the server mints.)
	a, err := m.CreateWithToken("")
	if err != nil {
		t.Fatalf("create session A: %v", err)
	}
	tok := a.RestoreToken()
	if tok == "" {
		t.Fatalf("A RestoreToken() = \"\" — expected a minted token with the store set")
	}
	a.Navigate(fixture.URL) // synchronous: waits for load (cookie set, script ran)

	// --- Close A: captureOnClose persists A's complete state under tok. ---
	m.Close(a.ID)

	// --- Session B: present tok again. Restore-on-create runs INSIDE Create,
	// before B is registered, so B is usable-with-restored-state on return. ---
	b, err := m.CreateWithToken(tok)
	if err != nil {
		t.Fatalf("create session B: %v", err)
	}
	if got := b.RestoreToken(); got != tok {
		t.Fatalf("B RestoreToken() = %q, want %q — known token not adopted on restore", got, tok)
	}

	// --- Prove the COOKIE round-tripped through the store: B's request carries
	// auth=alice, so the fixture echoes "authed:alice". A missing/wrong cookie
	// would render "first-visit". ---
	b.Navigate(fixture.URL)
	bodyRes, err := b.Page.Eval(`() => document.body.innerText`)
	if err != nil {
		t.Fatalf("B eval body innerText: %v", err)
	}
	if txt := bodyRes.Value.Str(); !strings.Contains(txt, "authed:alice") {
		t.Fatalf("B rendered body = %q, want it to contain %q — cookie did NOT round-trip through the store", txt, "authed:alice")
	}

	// --- Prove LOCALSTORAGE round-tripped through the store: theme=dark is
	// readable on B's page. ---
	lsRes, err := b.Page.Eval(`() => localStorage.getItem('theme')`)
	if err != nil {
		t.Fatalf("B eval localStorage.getItem('theme'): %v", err)
	}
	if got := lsRes.Value.Str(); got != "dark" {
		t.Fatalf("B localStorage theme = %q, want %q — localStorage did NOT round-trip through the store", got, "dark")
	}
}

// TestPersistenceOffByDefault proves the default ephemeral posture is unchanged:
// with no Store configured, Create mints NO restore token, and a create ->
// navigate -> close cycle neither persists anything nor panics on the (skipped)
// snapshot/capture paths.
func TestPersistenceOffByDefault(t *testing.T) {
	cfg := integrationConfig(t)
	cfg.Security.AllowPrivateTargets = true
	requireChromium(t, cfg)

	logger := discardLogger()
	m := New(cfg, logger) // NO SetStore -> persistence OFF
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	fixture := persistenceFixture(t)

	s, err := m.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if got := s.RestoreToken(); got != "" {
		t.Fatalf("RestoreToken() = %q, want \"\" — a token was minted with persistence OFF", got)
	}
	s.Navigate(fixture.URL)

	// No goroutine may have started when persistence is off: the snapshotLoop is
	// only launched when a Store is set.
	if n := countSnapshotLoops(); n != 0 {
		t.Fatalf("countSnapshotLoops() = %d, want 0 — snapshotLoop started with persistence OFF", n)
	}

	// A clean teardown: captureOnClose is a no-op with no Store, so Close must
	// not panic and must persist nothing.
	m.Close(s.ID)
}

// TestSnapshotGoroutineReaped proves the periodic-snapshot goroutine (STATE-02)
// is (a) started per persisted session, (b) actually snapshots live state to the
// Store, and (c) is REAPED at Close — the s.ctx-bound snapshotLoop must exit when
// Manager.Close cancels the session context, or it leaks one goroutine per
// session for the process lifetime.
//
// The gate uses two measurements:
//   - runtime.NumGoroutine() returns to ~baseline after Close (the assignment's
//     literal leak check, with a small slack for transient Rod/CDP settling).
//   - countSnapshotLoops() (a stack-trace scan for the snapshotLoop frame) is the
//     SHARP, noise-free assertion: exactly N while the sessions are alive, and
//     exactly 0 after Close. A leak fails this deterministically.
func TestSnapshotGoroutineReaped(t *testing.T) {
	cfg := integrationConfig(t)
	cfg.Security.AllowPrivateTargets = true
	requireChromium(t, cfg)

	logger := discardLogger()
	ms := persistence.NewMemStore()
	m := New(cfg, logger)
	m.SetStore(ms)
	m.SetSnapshotInterval(50 * time.Millisecond)
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	fixture := persistenceFixture(t)

	// Warm up the shared Chromium so the NumGoroutine baseline includes its
	// long-lived goroutines (the process persists until Shutdown, not per-session
	// Close). The warm-up's own snapshotLoop must be gone before we baseline.
	warm, err := m.CreateWithToken("warmup")
	if err != nil {
		t.Fatalf("create warm-up session: %v", err)
	}
	warm.Navigate(fixture.URL)
	m.Close(warm.ID)
	if n := waitSnapshotLoops(0, 2*time.Second); n != 0 {
		t.Fatalf("warm-up snapshotLoop not reaped: countSnapshotLoops() = %d, want 0", n)
	}
	baseline := settleGoroutines()

	const n = 3
	tokens := make([]string, 0, n)
	ids := make([]string, 0, n)
	for i := range n {
		s, err := m.CreateWithToken(fmt.Sprintf("tok-%d", i))
		if err != nil {
			t.Fatalf("create session %d: %v", i, err)
		}
		s.Navigate(fixture.URL)
		tokens = append(tokens, s.RestoreToken())
		ids = append(ids, s.ID)
	}

	// Wait > 2 snapshot intervals so each snapshotLoop has ticked and Saved.
	time.Sleep(150 * time.Millisecond)

	// The snapshot actually fired: at least one token has non-empty state Saved.
	saved := 0
	for _, tok := range tokens {
		st, lerr := ms.Load(tok)
		if lerr != nil {
			t.Fatalf("MemStore.Load(%q): %v", tok, lerr)
		}
		if st != nil && !st.IsEmpty() {
			saved++
		}
	}
	if saved == 0 {
		t.Fatalf("no snapshot Saved for any of %d sessions — snapshotLoop did not fire", n)
	}

	// Sharp: exactly N snapshotLoop goroutines are running while the sessions live.
	if got := countSnapshotLoops(); got != n {
		t.Fatalf("countSnapshotLoops() = %d while %d sessions alive, want %d", got, n, n)
	}

	// Close all N. The s.ctx-bound snapshotLoop must exit on each Close.
	for _, id := range ids {
		m.Close(id)
	}

	// Sharp leak gate: no snapshotLoop goroutine survives Close.
	if got := waitSnapshotLoops(0, 2*time.Second); got != 0 {
		t.Fatalf("countSnapshotLoops() = %d after Close, want 0 — snapshotLoop LEAKED (not reaped by s.ctx cancel)", got)
	}

	// Literal leak check: NumGoroutine returns to ~baseline (small slack for
	// transient Rod/CDP settling; the sharp gate above already proved no loop
	// leaked).
	const slack = 4
	final := waitNumGoroutines(baseline+slack, 2*time.Second)
	if final > baseline+slack {
		t.Fatalf("NumGoroutine did not return to baseline: baseline=%d final=%d slack=%d", baseline, final, slack)
	}
}

// countSnapshotLoops returns the number of goroutines whose stack contains the
// snapshotLoop frame — a precise, Rod-noise-free count of live periodic-snapshot
// goroutines.
func countSnapshotLoops() int {
	buf := make([]byte, 1<<16)
	for {
		nn := runtime.Stack(buf, true)
		if nn < len(buf) {
			return strings.Count(string(buf[:nn]), ".snapshotLoop")
		}
		buf = make([]byte, len(buf)*2)
	}
}

// waitSnapshotLoops polls countSnapshotLoops until it equals want or timeout.
func waitSnapshotLoops(want int, timeout time.Duration) int {
	deadline := time.Now().Add(timeout)
	for {
		got := countSnapshotLoops()
		if got == want || time.Now().After(deadline) {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitNumGoroutines polls runtime.NumGoroutine (after a GC) until it is <= target
// or timeout, returning the last reading.
func waitNumGoroutines(target int, timeout time.Duration) int {
	deadline := time.Now().Add(timeout)
	for {
		runtime.GC()
		n := runtime.NumGoroutine()
		if n <= target || time.Now().After(deadline) {
			return n
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// settleGoroutines lets the goroutine count quiesce, then returns it as a stable
// baseline.
func settleGoroutines() int {
	prev := -1
	for range 40 {
		runtime.GC()
		n := runtime.NumGoroutine()
		if n == prev {
			return n
		}
		prev = n
		time.Sleep(25 * time.Millisecond)
	}
	return prev
}
