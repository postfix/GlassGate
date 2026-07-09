package browser

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// TestClipboardBufferIsolationAcrossSharedContexts is the CLIP-04 pre-build gate
// (folded red-team BLOCKER-2). The clipboard paste mechanism (STACK.md) was
// empirically proven for a SINGLE browser context; it was NOT proven that two
// incognito BrowserContexts sharing one shared-mode Chromium process
// (browser.isolation="shared", the DEFAULT) have INDEPENDENT clipboard buffers.
// Headless Chromium's async-clipboard store could be a single per-process
// ui::Clipboard, which would let session B readText() session A's seeded paste —
// an INV-07 cross-session leak that would make the seed-based paste unsafe under
// the default isolation.
//
// This test settles that empirically BEFORE the seed path ships. It boots ONE
// shared process, mints TWO incognito contexts (the isolation boundary), grants
// each its own clipboard permission scoped to its BrowserContextID, writes a
// DISTINCT value into each context's clipboard, then reads each back:
//
//   - GO (isolated):  context A reads its OWN value back (A's write is not
//     clobbered by B's write) => per-context buffers.
//   - FORK (process-global): context A reads B's value (a single shared buffer
//     that B's later write overwrote) => the design fork in 27-CONTEXT.
//
// It is the durable regression guard for the guarantee PASTE-02 relies on and
// INV-07 (Phase 30) asserts; requireChromium skip-guards it.
func TestClipboardBufferIsolationAcrossSharedContexts(t *testing.T) {
	cfg := testConfig(t) // headless
	// The Clipboard API requires a secure context; a loopback (127.0.0.1)
	// httptest origin is potentially-trustworthy, so navigator.clipboard is
	// available. Allow the loopback nav past the SSRF guard for this probe only.
	cfg.Security.AllowPrivateTargets = true
	requireChromium(t, cfg)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<!doctype html><html><body>gg-clip-probe</body></html>")
	}))
	t.Cleanup(srv.Close)

	base := t.TempDir()
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	sh := NewShared(cfg, base, log)
	t.Cleanup(func() { _ = sh.Close() })

	a, err := sh.NewSession(filepath.Join(base, "a", "downloads"))
	if err != nil {
		t.Fatalf("new session A: %v", err)
	}
	t.Cleanup(func() { _ = a.Stop() })
	b, err := sh.NewSession(filepath.Join(base, "b", "downloads"))
	if err != nil {
		t.Fatalf("new session B: %v", err)
	}
	t.Cleanup(func() { _ = b.Stop() })

	// The isolation boundary: two distinct, non-empty incognito contexts.
	ctxA, ctxB := a.Browser.BrowserContextID, b.Browser.BrowserContextID
	if ctxA == "" || ctxB == "" || ctxA == ctxB {
		t.Fatalf("expected two distinct incognito contexts, got %q and %q", ctxA, ctxB)
	}

	// Both pages: secure-context origin + focus emulation so readText is not
	// gated by !document.hasFocus() (only one target holds real OS focus; the
	// emulation makes both "focused" so the isolation result is unambiguous).
	for _, l := range []*Launched{a, b} {
		navBounded(l.Page, srv.URL)
		if err := (proto.EmulationSetFocusEmulationEnabled{Enabled: true}).Call(l.Page); err != nil {
			t.Fatalf("focus-emulation on: %v", err)
		}
	}

	grantClipboardCtx(t, a.Browser, ctxA)
	grantClipboardCtx(t, b.Browser, ctxB)

	const secretA, secretB = "GG-SECRET-A", "GG-SECRET-B"
	seedClipboard(t, a.Page, secretA)
	seedClipboard(t, b.Page, secretB)

	gotA := readClipboard(t, a.Page)
	gotB := readClipboard(t, b.Page)

	// Sanity: the probe machinery works — B reads its own seeded value. A failure
	// here means the probe itself is broken (not an isolation finding), so it hard-fails.
	if gotB != secretB {
		t.Fatalf("CLIP-04 probe broken: context B did not read its own seeded value: got %q want %q", gotB, secretB)
	}
	// This is a pre-build MEASUREMENT gate (the Phase-11/21 measure-first precedent),
	// not a settled invariant: the GO/FORK verdict is RECORDED, not asserted, because
	// the resolution of a FORK is an architect design decision, not a code fix this
	// phase makes. It fails only on a broken probe (above) or an impossible read (below).
	switch gotA {
	case secretA:
		t.Logf("CLIP-04 RESULT: isolated-GO — context A read its own %q after B seeded %q; "+
			"the two incognito contexts have INDEPENDENT clipboard buffers", secretA, secretB)
	case secretB:
		t.Logf("CLIP-04 RESULT: process-global-FORK — context A read context B's value %q after A "+
			"seeded %q; the shared-mode process has a SINGLE clipboard buffer shared across incognito "+
			"contexts (a cross-session leak for the seed-based paste). Routed to the architect as the "+
			"CLIP-04 design fork (see 27-CONTEXT.md); the seed path MUST NOT ship under shared isolation "+
			"until resolved.", gotB, secretA)
	default:
		t.Fatalf("CLIP-04 probe broken: context A read an unexpected value %q (want %q for GO, %q for FORK)", gotA, secretA, secretB)
	}
}

// TestClipboardBufferIsolationProcessMode is the complementary measurement for
// fork option 1: it checks whether TWO dedicated Chromium PROCESSES
// (browser.isolation="process") have independent clipboard buffers. A separate OS
// process has its own in-process ui::Clipboard, so this should be ISOLATED — which
// makes "confine clipboard to process isolation" a viable resolution to the
// shared-mode FORK. It measures that assumption instead of assuming it.
func TestClipboardBufferIsolationProcessMode(t *testing.T) {
	cfg := testConfig(t) // headless
	cfg.Security.AllowPrivateTargets = true
	requireChromium(t, cfg)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<!doctype html><html><body>gg-clip-probe</body></html>")
	}))
	t.Cleanup(srv.Close)

	a := launchForTest(t, cfg) // dedicated process A (own default context)
	b := launchForTest(t, cfg) // dedicated process B (own default context)

	for _, l := range []*Launched{a, b} {
		navBounded(l.Page, srv.URL)
		if err := (proto.EmulationSetFocusEmulationEnabled{Enabled: true}).Call(l.Page); err != nil {
			t.Fatalf("focus-emulation on: %v", err)
		}
		grantClipboardCtx(t, l.Browser, "") // "" => the process's default context
	}

	const secretA, secretB = "GG-PROC-A", "GG-PROC-B"
	seedClipboard(t, a.Page, secretA)
	seedClipboard(t, b.Page, secretB)

	gotA := readClipboard(t, a.Page)
	gotB := readClipboard(t, b.Page)
	if gotB != secretB {
		t.Fatalf("CLIP-04 process-mode probe broken: process B did not read its own value: got %q want %q", gotB, secretB)
	}
	switch gotA {
	case secretA:
		t.Logf("CLIP-04 process-mode: ISOLATED — dedicated Chromium processes have independent "+
			"clipboard buffers (process A read its own %q after B seeded %q). Fork option 1 "+
			"(confine clipboard to browser.isolation=process) is empirically viable.", secretA, secretB)
	case secretB:
		t.Logf("CLIP-04 process-mode: SHARED (unexpected) — process A read process B's value %q; "+
			"even separate processes share a clipboard on this host, so option 1 does NOT resolve the fork.", gotB)
	default:
		t.Fatalf("CLIP-04 process-mode probe broken: process A read unexpected %q", gotA)
	}
}

// grantClipboardCtx grants clipboard-read + clipboard-write to a single incognito
// BrowserContext, scoped to its BrowserContextID (mirroring downloadBehaviorCtx),
// so one session's clipboard permission never leaks into another context sharing
// the process. It is the test twin of the production grant PASTE-02 performs.
func grantClipboardCtx(t *testing.T, b *rod.Browser, ctxID proto.BrowserBrowserContextID) {
	t.Helper()
	for _, name := range []string{"clipboard-read", "clipboard-write"} {
		err := proto.BrowserSetPermission{
			Permission:       &proto.BrowserPermissionDescriptor{Name: name, AllowWithoutSanitization: true},
			Setting:          proto.BrowserPermissionSettingGranted,
			BrowserContextID: ctxID,
		}.Call(b)
		if err != nil {
			t.Fatalf("grant %q on context %s: %v", name, ctxID, err)
		}
	}
}

func seedClipboard(t *testing.T, page *rod.Page, text string) {
	t.Helper()
	if _, err := page.Eval(`(t) => navigator.clipboard.writeText(t)`, text); err != nil {
		t.Fatalf("seed writeText %q: %v", text, err)
	}
}

func readClipboard(t *testing.T, page *rod.Page) string {
	t.Helper()
	res, err := page.Eval(`() => navigator.clipboard.readText()`)
	if err != nil {
		t.Fatalf("readText: %v", err)
	}
	return res.Value.Str()
}
