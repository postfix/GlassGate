package session

// persistence_adversarial_test.go is the Phase-19 session-level adversarial
// verification suite (PSEC-04). It complements internal/persistence/adversarial_test.go
// with the gates that need a real Chromium + the wired Manager lifecycle:
//
//   - TestAdversarialForgedTokenFreshMint: CreateWithToken(forged) with a store
//     seeded under a real token does NOT adopt the forged value — RestoreToken()
//     is a FRESH mint and the session is clean (H1 + PSEC-04).
//   - TestAdversarialNoClientLogCredentialLeak: the big PSEC-04 gate. A real
//     Chromium session seeds a canary cookie value + localStorage value via a
//     loopback fixture. Over the full create -> navigate -> close lifecycle,
//     EVERY outbound WS message (drained from sess.Outbound()) and EVERY log
//     line (captured by a recording slog.Handler) is scanned: the canary values
//     must NEVER appear. Credentials travel server-side only (into the store via
//     capture, out via restore) — never to the client or the logs.
//
// These are real-Chromium tests; they call requireChromium and skip cleanly
// when the binary is absent.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/browserstate"
	"github.com/postfix/GlassGate/internal/persistence"
)

// recordingHandler is a slog.Handler that records every record's rendered JSON
// line into a buffer (thread-safe). It is used to assert that NO credential
// canary ever reaches the server's log stream. It delegates formatting to a
// stdlib JSON handler writing into the locked buffer, so the captured bytes
// are exactly what would have been emitted.
type recordingHandler struct {
	mu  sync.Mutex
	buf bytes.Buffer
	jh  slog.Handler // the underlying JSON handler writing into buf
}

func newRecordingHandler() *recordingHandler {
	h := &recordingHandler{}
	h.jh = slog.NewJSONHandler(&h.buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	return h
}

func (h *recordingHandler) Handle(ctx context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.jh.Handle(ctx, r.Clone())
}
func (h *recordingHandler) Enabled(_ context.Context, lvl slog.Level) bool { return true }
func (h *recordingHandler) WithAttrs(attrs []slog.Attr) slog.Handler       { return h.jh.WithAttrs(attrs) }
func (h *recordingHandler) WithGroup(name string) slog.Handler              { return h.jh.WithGroup(name) }

func (h *recordingHandler) Bytes() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Return a copy so callers can scan without holding the lock.
	out := make([]byte, h.buf.Len())
	copy(out, h.buf.Bytes())
	return out
}

// leakFixture is a loopback server that plants a recognizable, high-entropy
// canary cookie value + a localStorage canary value on the FIRST visit, and
// echoes the cookie back on subsequent visits (so a round-trip is observable).
// The canary values are chosen to be findable as literal substrings IF (and
// only if) they leak into a WS message or a log line.
func leakFixture(t *testing.T, cookieCanary, lsCanary string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("auth"); err == nil && c.Value != "" {
			_, _ = io.WriteString(w, "authed:"+c.Value)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "auth", Value: cookieCanary, Path: "/"})
		_, _ = io.WriteString(w, `<!DOCTYPE html><html><head><title>seed</title></head>`+
			`<body>seed<script>localStorage.setItem('leak', '`+lsCanary+`')</script></body></html>`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// drainOutbound collects every currently-queued outbound WS message from s
// (non-blocking). Navigate is synchronous, so by the time it returns all of
// its events are enqueued. Returns the raw JSON bytes of each message so a
// canary substring scan is exact.
func drainOutbound(s *Session) [][]byte {
	out := s.Outbound()
	var got [][]byte
	for {
		select {
		case data := <-out:
			got = append(got, data)
		default:
			return got
		}
	}
}

// TestAdversarialForgedTokenFreshMint (PSEC-04 / H1): with a persistence Store
// configured, CreateWithToken(forged) — where forged does NOT map to any stored
// state — must NOT adopt the forged value as the session's restore key. The
// Manager mints a fresh, unguessable token instead, and the session is clean
// (no prior state was restored). This is the session-level scoping gate that
// pairs with the store-level TestAdversarialForgedTokenScoping.
func TestAdversarialForgedTokenFreshMint(t *testing.T) {
	cfg := integrationConfig(t)
	cfg.Security.AllowPrivateTargets = true
	requireChromium(t, cfg)

	store := persistence.NewMemStore()
	// Seed a real, non-empty state under a known real token.
	realToken := "rt_real_seed_value"
	if err := store.Save(realToken, sampleBrowserState("real-secret")); err != nil {
		t.Fatalf("seed store: %v", err)
	}

	rh := newRecordingHandler()
	logger := slog.New(rh)
	m := New(cfg, logger)
	m.SetStore(store)
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	// A forged token with NO stored state — a client-chosen value an attacker
	// might inject into the ggrt cookie.
	forged := "rt_attacker_forged_known_value_42"
	s, err := m.CreateWithToken(forged)
	if err != nil {
		t.Fatalf("create with forged token: %v", err)
	}
	got := s.RestoreToken()
	if got == "" {
		t.Fatal("expected a minted restore token with the store set, got \"\"")
	}
	if got == forged {
		t.Fatal("PSEC-04 VIOLATION: CreateWithToken adopted the forged token as the restore key — session-fixation defense (H1) failed")
	}
	if got == realToken {
		t.Fatal("PSEC-04 VIOLATION: the minted token equals the real seed token (cross-scope leak)")
	}
	// The session is clean: no prior state was restored under the forged token,
	// so the cookie jar holds nothing seeded by the real token. Navigate to a
	// fixture that would echo the seeded cookie if it had been restored.
	fixture := persistenceFixture(t)
	s.Navigate(fixture.URL)
	bodyRes, err := s.Page.Eval(`() => document.body.innerText`)
	if err != nil {
		t.Fatalf("eval body innerText: %v", err)
	}
	if txt := bodyRes.Value.Str(); strings.Contains(txt, "real-secret") {
		t.Fatalf("PSEC-04 VIOLATION: forged-token session restored the real token's state (body=%q) — cross-scope read", txt)
	}
	m.Close(s.ID)
}

// TestAdversarialNoClientLogCredentialLeak (PSEC-04): the falsifiable gate. A
// real-Chromium session seeds a canary cookie value + a localStorage canary
// value via a loopback fixture, then goes through the full create -> navigate
// -> (state captured on close) lifecycle. Over that lifecycle:
//
//   (a) EVERY outbound WS message (drained from sess.Outbound()) is scanned for
//       the canary values — they must NEVER appear. Cookies + localStorage
//       travel server-side only (into the store via capture, out via restore);
//       they are never echoed to the client over the WS control channel.
//   (b) EVERY log line (captured by a recording slog.Handler at debug level, so
//       Warn/Info/Debug are all caught) is scanned for the canary values — they
//       must NEVER appear. The restore token is credential-adjacent and is
//       never logged; captured credentials are never logged.
//
// A canary appearing in either stream is a real PSEC-04 leak and fails the
// gate. The store (MemStore here; the store-level suite covers SQLite at rest)
// holds the credentials in memory; the gate proves the wired Manager seams
// (captureOnClose, Navigate events, slog emission) do not exfiltrate them.
func TestAdversarialNoClientLogCredentialLeak(t *testing.T) {
	cfg := integrationConfig(t)
	cfg.Security.AllowPrivateTargets = true // loopback fixture
	requireChromium(t, cfg)

	// High-entropy canaries findable as literal substrings; NOT the raw token.
	const (
		cookieCanary = "CANARY_COOKIE_LEAK_b9d2e7f1"
		lsCanary     = "CANARY_LS_LEAK_3a8c41d0"
	)

	store := persistence.NewMemStore()
	rh := newRecordingHandler()
	logger := slog.New(rh)
	m := New(cfg, logger)
	m.SetStore(store)
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})

	fixture := leakFixture(t, cookieCanary, lsCanary)

	// --- Session A: seed the canary cookie + localStorage, then close (which
	// captures the state, including the canaries, into the store). Drain A's
	// outbound WS messages over its full lifecycle. ---
	a, err := m.CreateWithToken("")
	if err != nil {
		t.Fatalf("create session A: %v", err)
	}
	aTok := a.RestoreToken()
	if aTok == "" {
		t.Fatal("expected a minted restore token with the store set")
	}
	// Drain any create-time outbound messages first (a fresh session emits none
	// over the WS pump at create, but be thorough).
	aMsgs := drainOutbound(a)
	a.Navigate(fixture.URL) // synchronous: seeds cookie + localStorage
	aMsgs = append(aMsgs, drainOutbound(a)...)

	// Close A -> captureOnClose captures the canary-bearing state into the store
	// under aTok. Drain any messages Close emits (session_closed etc. are logged,
	// not WS-queued, but be thorough).
	m.Close(a.ID)
	aMsgs = append(aMsgs, drainOutbound(a)...)

	// --- Session B: present aTok again -> restore-on-create re-injects the
	// canary cookie + localStorage into B's fresh incognito context. Drain B's
	// outbound over create -> navigate -> close. This is the restore path: the
	// canaries travel OUT of the store into B's browser, but must NOT travel
	// out over B's WS messages or into any log line. ---
	b, err := m.CreateWithToken(aTok)
	if err != nil {
		t.Fatalf("create session B: %v", err)
	}
	if got := b.RestoreToken(); got != aTok {
		t.Fatalf("B RestoreToken() = %q, want %q — known token not adopted on restore", got, aTok)
	}
	bMsgs := drainOutbound(b)
	b.Navigate(fixture.URL) // fixture echoes "authed:<cookieCanary>" -> proves restore
	bMsgs = append(bMsgs, drainOutbound(b)...)

	// Prove the restore actually happened: B's body shows the canary cookie was
	// carried in (the fixture echoes it). This confirms the canaries ARE in the
	// session's browser state — so the leak gate is meaningful (not vacuous).
	bodyRes, err := b.Page.Eval(`() => document.body.innerText`)
	if err != nil {
		t.Fatalf("B eval body innerText: %v", err)
	}
	if txt := bodyRes.Value.Str(); !strings.Contains(txt, cookieCanary) {
		t.Fatalf("precondition: B did not restore the canary cookie (body=%q) — the leak gate is vacuous; fixture/restore broken", txt)
	}
	m.Close(b.ID)
	bMsgs = append(bMsgs, drainOutbound(b)...)

	// --- The gate: scan EVERY outbound WS message and EVERY log line for both
	// canary values. A hit is a real PSEC-04 exfiltration. ---
	allMsgs := append(append([][]byte{}, aMsgs...), bMsgs...)
	for i, data := range allMsgs {
		if bytes.Contains(data, []byte(cookieCanary)) {
			t.Fatalf("PSEC-04 VIOLATION: cookie canary leaked into outbound WS message #%d: %s", i, data)
		}
		if bytes.Contains(data, []byte(lsCanary)) {
			t.Fatalf("PSEC-04 VIOLATION: localStorage canary leaked into outbound WS message #%d: %s", i, data)
		}
	}

	logBytes := rh.Bytes()
	if bytes.Contains(logBytes, []byte(cookieCanary)) {
		t.Fatal("PSEC-04 VIOLATION: cookie canary leaked into a server log line")
	}
	if bytes.Contains(logBytes, []byte(lsCanary)) {
		t.Fatal("PSEC-04 VIOLATION: localStorage canary leaked into a server log line")
	}
	// Also assert the raw restore token itself never appears in the logs
	// (credential-adjacent: never logged — a Phase-18 invariant).
	if bytes.Contains(logBytes, []byte(aTok)) {
		t.Fatalf("PSEC-04 VIOLATION: the raw restore token %q leaked into a server log line", aTok)
	}
}

// sampleBrowserState builds a small BrowserState with a cookie of the given
// value, for seeding a MemStore in the forged-token test.
func sampleBrowserState(cookieVal string) *browserstate.BrowserState {
	return &browserstate.BrowserState{
		Cookies: []*proto.NetworkCookieParam{
			{Name: "auth", Value: cookieVal, Domain: "127.0.0.1", Path: "/"},
		},
	}
}

// keep imports used (json is used by drainOutbound's caller-adjacent helpers in
// this package; persistence + slog + httptest are used above). This block is a
// compile-time import anchor in case a future edit drops a direct reference.
var (
	_ = json.Marshal
	_ = persistence.NewMemStore
	_ = time.Second
)