package server

// websocket_watchdog_test.go exercises navigateWithWatchdog (websocket.go): the
// outer, best-effort observability net around the connect-time (and reconnect-
// time) kiosk navigate. It does not fix or reproduce the unpinned root cause
// that motivated it (see websocket.go's doc comment) — it only proves the
// watchdog's OWN race logic:
//
//   - TestNavigateWatchdogFiresOnOverrun: it logs a Warn once sess.Navigate has
//     not completed within browser.NavTimeout + Server.navigateOverrunGrace.
//   - TestNavigateWatchdogSilentOnTimelyNavigate: it stays silent (no false
//     positive) when Navigate completes normally, well inside that budget.
//
// Both drive REAL Chromium through the REAL handleWS connect path — the only
// way navigateWithWatchdog is reachable, since it is unexported and internal
// to that path, and handleWS only calls it when sess.Page != nil (a real
// *rod.Page, not the fakeLaunch stand-in used by the transport-level tests in
// this package). Gated by requireChromium like the other real-Chromium tests
// here (metrics_test.go, indicator_integration_test.go).
//
// TestNavigateWatchdogFiresOnOverrun cannot force an overrun by defeating
// browser.Navigate's own internal ctx-bound timeout (SPEC §7): that mechanism
// is deliberately proven correct (websocket.go's doc comment — several
// controlled repro attempts, including the exact /never-hang page used below,
// all recovered around browser.NavTimeout) and reliably returns at ~NavTimeout
// even against a page whose window.onload never fires. Racing the watchdog's
// budget against that same ~NavTimeout floor via a tiny positive grace would
// make the outcome depend on microsecond-scale goroutine-scheduling jitter —
// flaky in either direction. Instead the test sets navigateOverrunGrace
// NEGATIVE, landing the watchdog's budget (NavTimeout+grace) comfortably BELOW
// NavTimeout itself: sess.Navigate, bounded at ~NavTimeout by the (proven-
// correct) internal timeout, cannot possibly return before the budget elapses,
// by a margin (hundreds of ms) that swamps ordinary scheduling jitter. That is
// a legitimate configuration of two independently-tunable knobs — it exercises
// the exact production code path and the exact log line deterministically,
// without touching navigateWithWatchdog or browser.Navigate.

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// navigateOverrunMsg is the exact watchdog Warn message (websocket.go); tests
// scan for it as a literal substring rather than reconstructing/guessing it.
const navigateOverrunMsg = "connect-time navigate exceeded its timeout budget with no completion; session is likely stuck"

// watchdogRecorder is a thread-safe slog.Handler that records every record's
// rendered JSON line, mirroring internal/session's recordingHandler pattern
// (persistence_adversarial_test.go): the watchdog warns from a background
// goroutine racing the test, so assertions must poll a lock-guarded snapshot
// rather than read a plain io.Writer racily.
type watchdogRecorder struct {
	mu  sync.Mutex
	buf bytes.Buffer
	jh  slog.Handler
}

func newWatchdogRecorder() *watchdogRecorder {
	r := &watchdogRecorder{}
	r.jh = slog.NewJSONHandler(&r.buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	return r
}

func (r *watchdogRecorder) Handle(ctx context.Context, rec slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.jh.Handle(ctx, rec.Clone())
}
func (r *watchdogRecorder) Enabled(_ context.Context, _ slog.Level) bool { return true }
func (r *watchdogRecorder) WithAttrs(attrs []slog.Attr) slog.Handler     { return r.jh.WithAttrs(attrs) }
func (r *watchdogRecorder) WithGroup(name string) slog.Handler           { return r.jh.WithGroup(name) }

// Bytes returns a copy of the captured log so callers can scan it without
// holding the lock.
func (r *watchdogRecorder) Bytes() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]byte, r.buf.Len())
	copy(out, r.buf.Bytes())
	return out
}

// waitForSubstring polls r's captured log for substr every 5ms, returning true
// as soon as it appears, or false if it never does before deadline elapses.
// Polling (not a single long sleep) makes the common case fast.
func waitForSubstring(r *watchdogRecorder, substr string, deadline time.Duration) bool {
	end := time.Now().Add(deadline)
	for {
		if bytes.Contains(r.Bytes(), []byte(substr)) {
			return true
		}
		if time.Now().After(end) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitAbsent polls r's captured log for substr every 10ms across the full
// deadline window, returning false the instant substr appears (fast failure)
// or true once the window elapses with no match (the expected outcome for a
// timely navigate).
func waitAbsent(r *watchdogRecorder, substr string, deadline time.Duration) bool {
	end := time.Now().Add(deadline)
	for time.Now().Before(end) {
		if bytes.Contains(r.Bytes(), []byte(substr)) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return !bytes.Contains(r.Bytes(), []byte(substr))
}

// hangForeverPage serves a page whose window.onload never fires: its
// <img src="/never"> sub-resource handler blocks on <-r.Context().Done() and
// never writes a response, so the browser's image fetch stays pending until
// the connection is forcibly closed at test teardown. This is the manually-
// verified repro from UAT: at production NavTimeout (30s) it reliably recovers
// via browser.Navigate's own internal ctx bound; used here it just guarantees
// sess.Navigate cannot return early via a real page load finishing.
func hangForeverPage(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/never" {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><html><body><img src="/never"></body></html>`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fastPage serves a trivial page with no sub-resources, so window.onload
// fires almost immediately — the negative (no-false-positive) case's target.
func fastPage(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><html><body>ok</body></html>`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// newWatchdogTestServer builds a real-Chromium server+manager (no
// SetLauncher: sess.Page must be a real *rod.Page for navigateWithWatchdog to
// be reachable at all — handleWS only calls it when sess.Page != nil) wired to
// a watchdogRecorder logger, with cfg.Server.StartURL pointed at startURL. It
// mirrors newMetricsServer/TestMetricsIntegrationChromium's real-launcher
// wiring.
func newWatchdogTestServer(t *testing.T, startURL string) (*Server, *httptest.Server, *watchdogRecorder) {
	t.Helper()
	rh := newWatchdogRecorder()
	logger := slog.New(rh)
	cfg := config.Defaults()
	cfg.Browser.Headless = true
	cfg.Security.AllowPrivateTargets = true // loopback httptest target
	cfg.Server.StartURL = startURL
	cfg.Sessions.RootDir = t.TempDir()
	requireChromium(t, cfg)

	mgr := session.New(cfg, logger) // real browser.Launch (no SetLauncher)
	t.Cleanup(mgr.Shutdown)
	t.Cleanup(func() {
		for _, s := range mgr.List() {
			mgr.Close(s.ID)
		}
	})
	srv := New(cfg, mgr, logger)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts, rh
}

// connectAndDrain dials id's WS endpoint — triggering the real handleWS
// connect path, including the connect-time kiosk navigate + watchdog — drains
// the caps+status preamble, and keeps draining in the background so the write
// pump never blocks on a full socket buffer while the test's assertions run.
func connectAndDrain(t *testing.T, ts *httptest.Server, id string) {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/" + id
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	c, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		cancel()
		t.Fatalf("ws dial: %v", err)
	}
	t.Cleanup(func() {
		_ = c.CloseNow()
		cancel()
	})
	c.SetReadLimit(1 << 20)
	if _, _, err := c.Read(ctx); err != nil { // caps
		t.Fatalf("read caps: %v", err)
	}
	if _, _, err := c.Read(ctx); err != nil { // status
		t.Fatalf("read status: %v", err)
	}
	go func() {
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()
}

// TestNavigateWatchdogFiresOnOverrun proves navigateWithWatchdog logs the
// overrun Warn once sess.Navigate has not completed within
// browser.NavTimeout + Server.navigateOverrunGrace, driving the real
// connect-time kiosk navigate against a page that never fires window.onload.
func TestNavigateWatchdogFiresOnOverrun(t *testing.T) {
	hang := hangForeverPage(t)

	origNavTimeout := browser.NavTimeout
	browser.NavTimeout = 500 * time.Millisecond
	t.Cleanup(func() { browser.NavTimeout = origNavTimeout })

	srv, ts, rh := newWatchdogTestServer(t, hang.URL)
	// Budget (NavTimeout+grace) = 100ms, comfortably BELOW the ~500ms floor
	// sess.Navigate is bound to internally — see the file doc comment for why
	// this (not a tiny positive grace) is the deterministic way to force an
	// overrun without racing scheduler jitter.
	srv.navigateOverrunGrace = -400 * time.Millisecond

	id := mintSession(t, ts)
	connectAndDrain(t, ts, id)

	if !waitForSubstring(rh, navigateOverrunMsg, 3*time.Second) {
		t.Fatalf("watchdog did not log an overrun warning within 3s; log = %s", rh.Bytes())
	}
	if !bytes.Contains(rh.Bytes(), []byte(id)) {
		t.Errorf("overrun warning missing session_id %q; log = %s", id, rh.Bytes())
	}
}

// TestNavigateWatchdogSilentOnTimelyNavigate proves navigateWithWatchdog logs
// NOTHING when sess.Navigate completes normally, well inside its budget — a
// negative-case guard against false positives on every ordinary connect.
func TestNavigateWatchdogSilentOnTimelyNavigate(t *testing.T) {
	fast := fastPage(t)

	origNavTimeout := browser.NavTimeout
	browser.NavTimeout = 300 * time.Millisecond
	t.Cleanup(func() { browser.NavTimeout = origNavTimeout })

	srv, ts, rh := newWatchdogTestServer(t, fast.URL)
	srv.navigateOverrunGrace = 300 * time.Millisecond // budget = 600ms

	id := mintSession(t, ts)
	connectAndDrain(t, ts, id)

	// fastPage's window.onload fires within low-single-digit ms locally, well
	// under the 600ms budget; wait out the full budget + margin polling for an
	// early (failing) false-positive rather than sleeping once.
	if !waitAbsent(rh, navigateOverrunMsg, 900*time.Millisecond) {
		t.Errorf("watchdog false-fired on a timely navigate; log = %s", rh.Bytes())
	}
}
