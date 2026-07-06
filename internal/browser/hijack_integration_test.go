package browser

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
)

// These tests are the HARD-BAR adversarial proof for Phase 3: they drive a REAL
// headless Chromium through the Rod hijack guard and use an httptest.Server —
// which binds 127.0.0.1, a loopback (blocked-by-default) target — as the probe.
// The guard must block loopback/metadata/hostname/redirect vectors by default
// and allow them only with the private-targets override, proving it is a live
// interceptor and not a no-op.

func testConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.Defaults()
	cfg.Browser.Headless = true
	return cfg
}

func requireChromium(t *testing.T, cfg config.Config) {
	t.Helper()
	if info, err := os.Stat(cfg.Browser.ChromiumPath); err != nil || info.IsDir() {
		t.Skipf("chromium not available at %q; skipping browser integration test", cfg.Browser.ChromiumPath)
	}
}

// launchForTest launches a headless browser rooted at a temp dir and registers
// teardown (kills the process tree, removes dirs).
func launchForTest(t *testing.T, cfg config.Config) *Launched {
	t.Helper()
	base := t.TempDir()
	l, err := Launch(cfg,
		filepath.Join(base, "profile"),
		filepath.Join(base, "downloads"),
		slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("launch chromium: %v", err)
	}
	t.Cleanup(func() { _ = l.Stop() })
	return l
}

// newGuardedPage opens a FRESH tab (so it does not collide with the production
// guard Launch installs on l.Page) and installs a hijack guard with the given
// check + onBlock, registering teardown.
func newGuardedPage(t *testing.T, l *Launched, check requestCheck, onBlock func(string, string)) *rod.Page {
	t.Helper()
	page, err := l.Browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		t.Fatalf("open page: %v", err)
	}
	t.Cleanup(func() { _ = page.Close() })
	router := installGuard(page, check, onBlock, nil)
	t.Cleanup(func() { _ = router.Stop() })
	return page
}

// blockLog records onBlock invocations from the (concurrent) hijack handler.
type blockLog struct {
	mu      sync.Mutex
	entries []string
}

func (b *blockLog) record(reqURL, reason string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entries = append(b.entries, reqURL+" :: "+reason)
}

func (b *blockLog) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.entries)
}

func (b *blockLog) contains(sub string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, e := range b.entries {
		if strings.Contains(e, sub) {
			return true
		}
	}
	return false
}

func (b *blockLog) all() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.entries...)
}

// eventually polls cond until true or the deadline, tolerating the async hijack
// handler goroutine.
func eventually(d time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return cond()
}

// navBounded navigates with a short bound so a blocked (non-connecting)
// navigation cannot stall the test; the returned error is intentionally ignored.
func navBounded(page *rod.Page, rawURL string) {
	_ = page.Timeout(6 * time.Second).Navigate(rawURL)
}

func mustPort(t *testing.T, rawURL string) string {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse %q: %v", rawURL, err)
	}
	return u.Port()
}

// Case 1: default (allow_private_targets=false) — navigating to the test
// server's 127.0.0.1:PORT URL is BLOCKED; the server never serves the request.
func TestGuardBlocksLoopbackByDefault(t *testing.T) {
	cfg := testConfig(t)
	requireChromium(t, cfg)
	l := launchForTest(t, cfg)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "<html><head><title>SECRET</title></head><body>secret-body</body></html>")
	}))
	defer srv.Close()

	var blocks blockLog
	page := newGuardedPage(t, l, securityCheck(false), blocks.record)

	navBounded(page, srv.URL) // srv.URL == http://127.0.0.1:PORT

	if !eventually(3*time.Second, func() bool { return blocks.contains("127.0.0.1") }) {
		t.Errorf("expected onBlock for 127.0.0.1; got %v", blocks.all())
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("loopback target was served %d times; guard failed to block it", got)
	}
}

// Case 2: allow_private_targets=true — the SAME navigation SUCCEEDS (title/body
// observed). Proves the guard is real (not a no-op) and the override works.
func TestGuardAllowsLoopbackWithFlag(t *testing.T) {
	cfg := testConfig(t)
	requireChromium(t, cfg)
	l := launchForTest(t, cfg)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "<html><head><title>SECRET</title></head><body>secret-body</body></html>")
	}))
	defer srv.Close()

	var blocks blockLog
	page := newGuardedPage(t, l, securityCheck(true), blocks.record) // allowPrivate=true

	p := page.Timeout(15 * time.Second)
	if err := p.Navigate(srv.URL); err != nil {
		t.Fatalf("navigate (allow-private) failed: %v", err)
	}
	if err := p.WaitLoad(); err != nil {
		t.Fatalf("wait load (allow-private) failed: %v", err)
	}
	info, err := page.Info()
	if err != nil {
		t.Fatalf("page info: %v", err)
	}

	if hits.Load() == 0 {
		t.Errorf("server was never served despite allow_private_targets=true; guard wrongly blocked")
	}
	if !strings.Contains(info.Title, "SECRET") {
		t.Errorf("page title = %q, want it to contain SECRET (real body not loaded)", info.Title)
	}
	if n := blocks.count(); n != 0 {
		t.Errorf("unexpected blocks with allow flag: %v", blocks.all())
	}
}

// Case 3: http://169.254.169.254/ (cloud metadata) blocked by default.
func TestGuardBlocksMetadataByDefault(t *testing.T) {
	cfg := testConfig(t)
	requireChromium(t, cfg)
	l := launchForTest(t, cfg)

	var blocks blockLog
	page := newGuardedPage(t, l, securityCheck(false), blocks.record)

	navBounded(page, "http://169.254.169.254/")

	if !eventually(3*time.Second, func() bool { return blocks.contains("169.254.169.254") }) {
		t.Errorf("expected onBlock for metadata IP 169.254.169.254; got %v", blocks.all())
	}
}

// Case 4: http://localhost:PORT/ (hostname → loopback) blocked by default —
// defeats hostname indirection.
func TestGuardBlocksLocalhostHostname(t *testing.T) {
	cfg := testConfig(t)
	requireChromium(t, cfg)

	if _, err := net.LookupIP("localhost"); err != nil {
		t.Skipf("localhost does not resolve on this host: %v", err)
	}
	l := launchForTest(t, cfg)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "loopback via hostname")
	}))
	defer srv.Close()

	localhostURL := "http://localhost:" + mustPort(t, srv.URL) + "/"

	var blocks blockLog
	page := newGuardedPage(t, l, securityCheck(false), blocks.record)

	navBounded(page, localhostURL)

	if !eventually(3*time.Second, func() bool { return blocks.contains("localhost") }) {
		t.Errorf("expected onBlock for localhost hostname; got %v", blocks.all())
	}
	if got := hits.Load(); got != 0 {
		t.Errorf("localhost target was served %d times; hostname indirection not blocked", got)
	}
}

// Case 5: redirect-to-private — a request that 302s to a blocked target has the
// REDIRECT request blocked. Both servers are loopback (httptest), so a custom
// predicate allows the source and blocks the target's port; this proves the
// wildcard hijack re-enters on redirect hops in real Chromium and fails them
// (the all-or-nothing production flag cannot host an "allowed" origin and a
// "blocked" target on loopback at once).
func TestGuardBlocksRedirectHop(t *testing.T) {
	cfg := testConfig(t)
	requireChromium(t, cfg)
	l := launchForTest(t, cfg)

	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		_, _ = io.WriteString(w, "REDIRECT-TARGET-BODY")
	}))
	defer target.Close()

	var srcHits atomic.Int32
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srcHits.Add(1)
		http.Redirect(w, r, target.URL+"/private", http.StatusFound)
	}))
	defer src.Close()

	targetPort := mustPort(t, target.URL)
	check := func(u *url.URL) (bool, string) {
		if u.Port() == targetPort {
			return true, "redirect target blocked"
		}
		return false, ""
	}

	var blocks blockLog
	page := newGuardedPage(t, l, check, blocks.record)

	navBounded(page, src.URL)

	if srcHits.Load() == 0 {
		t.Fatalf("source (redirecting) server was never reached; test setup failed")
	}
	if !eventually(3*time.Second, func() bool { return blocks.contains("redirect target blocked") }) {
		t.Errorf("expected the redirect hop to be blocked; got %v", blocks.all())
	}
	if got := targetHits.Load(); got != 0 {
		t.Errorf("redirect target was served %d times; the redirect hop was not blocked", got)
	}
}
