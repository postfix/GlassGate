package server

// DOM stream-robustness regression + re-verification E2E (Phase 38, REL-03/04/05,
// requireChromium). These lock the Phase-32 LIVE robustness fixes as AUTOMATED,
// deterministic, -p 1-safe regressions against LOCAL heavy corpus fixtures — so a
// future change that reintroduces F-32-reconnect (reload → blank) or
// F-32-iframe-flood (sub-frames each recording) fails the suite. bbc.com stays a
// MANUAL smoke only (non-deterministic → never an automated dependency).
//
// ADDITIVE-ONLY / INV-11: these exercise ONLY the branch-experimental DOM tier;
// the pixel paths, the shared FrameEnvelope/writePump, and the session mailbox are
// untouched. Browser runs are strictly serial (no t.Parallel); each test reaps its
// own Chromium via the shared t.Cleanup helpers.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/dom"
)

// readCorpusFixture reads a fixture from perf/domgate/corpus (resolved relative to
// this package dir — the repo layout is fixed). Fails loudly if absent so a moved/
// renamed fixture is an obvious error, not a silently-skipped test.
func readCorpusFixture(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join("..", "..", "perf", "domgate", "corpus", name)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read corpus fixture %s: %v", p, err)
	}
	return string(b)
}

// domClientStats is the subset of window.__ggDomStats the robustness assertions read.
type domClientStats struct {
	SnapshotsApplied      int `json:"snapshotsApplied"`
	MutationsApplied      int `json:"mutationsApplied"`
	AddEventErrors        int `json:"addEventErrors"`
	DriftRecoveryRequests int `json:"driftRecoveryRequests"`
	SnapshotOverCapAborts int `json:"snapshotOverCapAborts"` // DOS-01: bounded-inflate aborts
}

func readDomClientStats(t *testing.T, page *rod.Page) domClientStats {
	t.Helper()
	res, err := page.Timeout(5 * time.Second).Eval(`() => JSON.stringify(window.__ggDomStats || {})`)
	if err != nil {
		t.Fatalf("read __ggDomStats: %v", err)
	}
	var s domClientStats
	if err := json.Unmarshal([]byte(res.Value.Str()), &s); err != nil {
		t.Fatalf("decode __ggDomStats %q: %v", res.Value.Str(), err)
	}
	return s
}

// clientJSHeap reads Chrome's performance.memory.usedJSHeapSize (0 if unavailable).
func clientJSHeap(t *testing.T, page *rod.Page) uint64 {
	t.Helper()
	res, err := page.Timeout(5 * time.Second).Eval(`() => (performance.memory ? performance.memory.usedJSHeapSize : 0)`)
	if err != nil {
		return 0
	}
	return uint64(res.Value.Num())
}

// mirrorDocPresent reports whether the reconstruction iframe's document is still
// reachable — a live, non-wedged, non-crashed session.
func mirrorDocPresent(t *testing.T, page *rod.Page) bool {
	t.Helper()
	res, err := page.Timeout(5 * time.Second).Eval(`() => { try { const d = window.__ggDomClient && window.__ggDomClient.getMirrorDoc(); return !!(d && d.body); } catch (e) { return false; } }`)
	if err != nil {
		return false
	}
	return res.Value.Bool()
}

// waitDomTransport re-blocks until the client (re-)selects the dom transport
// (window.__ggTransport) — used after a client reload, when openClient's one-shot
// wait has already returned for the prior connection.
func waitDomTransport(t *testing.T, page *rod.Page, deadline time.Time) {
	t.Helper()
	for {
		res, err := page.Eval(`() => window.__ggTransport || ""`)
		if err == nil && res.Value.Str() == "dom" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("client did not (re)select dom transport")
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// waitDomSnapshotApplied blocks until the client applied its first snapshot
// (mirror built) — the render signal for fixtures without a known #id text node.
func waitDomSnapshotApplied(t *testing.T, page *rod.Page, deadline time.Time) {
	t.Helper()
	for {
		res, err := page.Eval(`() => (window.__ggDomStats && window.__ggDomStats.snapshotsApplied) || 0`)
		if err == nil && res.Value.Int() >= 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("client never applied a snapshot (mirror never built)")
		}
		time.Sleep(80 * time.Millisecond)
	}
}

// evalServerBool evaluates a boolean predicate in a SERVER-page frame realm,
// returning false on any error (a cross-origin OOPIF whose realm rod cannot reach).
func evalServerBool(fr *rod.Page, js string) bool {
	res, err := fr.Timeout(5 * time.Second).Eval(js)
	if err != nil {
		return false
	}
	return res.Value.Bool()
}

// TestDOMStreamRobustnessRegression is the REL-03 headline lock: an automated,
// deterministic regression against the LOCAL heavy iframe fixture that reproduces
// + locks BOTH F-32 conditions.
//
//   - F-32-iframe-flood: the top-frame-only bootstrap guard (window.self !== top)
//     holds — the SERVER page has many sub-frames (srcdoc same-origin + genuinely
//     cross-origin) into which EvalOnNewDocument injects the recorder bootstrap,
//     yet only the TOP frame records, so dom.Stats.SnapshotEvents stays ~1 (not
//     ~1+N). Removing the guard makes each sub-frame emit a distinct FullSnapshot
//     → the count explodes → this fails.
//   - F-32-reconnect: a client reload re-syncs to a fresh NON-BLANK snapshot every
//     time (dom.Resync forces a snapshot through the warm binding; the client
//     drains pending on Replayer build), with no apply-error spike and no session/
//     browser accumulation across cycles.
func TestDOMStreamRobustnessRegression(t *testing.T) {
	// A SECOND loopback origin (different port ⇒ genuinely cross-origin) for the
	// "ad" sub-frames — the faithful F-32 scenario. srcdoc frames additionally
	// exercise the (origin-agnostic) guard in-process.
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><body>cross-origin ad frame "+r.URL.Path)
	}))
	defer subSrv.Close()

	fixture := strings.ReplaceAll(readCorpusFixture(t, "reconnect-iframe-heavy.html"), "%SUBFRAME_BASE%", subSrv.URL)

	ts, mgr, cfg := newDOMTransportServer(t, "shared", fixture)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "dom")

	const hdr = "GG-REL03-RECONNECT-OK"
	waitDOMMirrorText(t, page, "hdr", hdr, time.Now().Add(30*time.Second))

	// --- F-32-iframe-flood lock -------------------------------------------
	// Server-side snapshot count: on a static heavy page the producer emits exactly
	// one FullSnapshot; identical periodic re-snapshots coalesce (fnv64a dedup). If
	// the top-frame-only guard were removed, each of the 8 sub-frames would emit a
	// distinct snapshot → SnapshotEvents ≈ 9. Sample over a bounded window.
	stats := dom.StatsFor(sess.ID)
	if stats == nil {
		t.Fatalf("no producer stats for session %s", sess.ID)
	}
	deadline := time.Now().Add(3 * time.Second)
	var maxSnaps uint64
	for time.Now().Before(deadline) {
		if n := stats.SnapshotEvents.Load(); n > maxSnaps {
			maxSnaps = n
		}
		time.Sleep(150 * time.Millisecond)
	}
	if maxSnaps > 3 {
		t.Errorf("F-32-iframe-flood regression: SnapshotEvents=%d over the window (want <=3; a sub-frame recorder flood?)", maxSnaps)
	}

	// Server-page corroboration: the top frame records; every sub-frame that got the
	// bootstrap injected did NOT record (the guard returned early). This proves the
	// low snapshot count is the GUARD holding, not merely an absence of sub-frames.
	if !evalServerBool(sess.Page, `() => window.__ggDomRecording === true`) {
		t.Errorf("top frame is not recording (window.__ggDomRecording !== true)")
	}
	iframes, err := sess.Page.Elements("iframe")
	if err != nil {
		t.Fatalf("enumerate server iframes: %v", err)
	}
	injected, recording := 0, 0
	for _, ifr := range iframes {
		fr, err := ifr.Frame()
		if err != nil {
			continue // cross-origin OOPIF realm not reachable by rod — covered by the count lock above
		}
		if evalServerBool(fr, `() => !!window.rrwebRecord`) {
			injected++
		}
		if evalServerBool(fr, `() => window.__ggDomRecording === true`) {
			recording++
		}
	}
	if recording != 0 {
		t.Errorf("F-32-iframe-flood regression: %d sub-frame(s) are recording (top-frame-only guard removed?)", recording)
	}
	t.Logf("iframe-flood corroboration: %d server iframes, %d with rrweb bootstrap injected, %d recording (want 0); SnapshotEvents=%d", len(iframes), injected, recording, maxSnaps)

	// drift=0 sustained on this (HYBRID, static) class: no apply-error over the window.
	if st := readDomClientStats(t, page); st.AddEventErrors != 0 {
		t.Errorf("drift on a static page: addEventErrors=%d, want 0", st.AddEventErrors)
	}

	// --- F-32-reconnect lock ----------------------------------------------
	// Reload the client repeatedly; each reconnect must re-render a fresh NON-BLANK
	// mirror with no apply-error spike and no session/browser accumulation.
	for cycle := 1; cycle <= 3; cycle++ {
		if err := page.Reload(); err != nil {
			t.Fatalf("reconnect cycle %d: reload: %v", cycle, err)
		}
		waitDomTransport(t, page, time.Now().Add(20*time.Second))
		waitDOMMirrorText(t, page, "hdr", hdr, time.Now().Add(30*time.Second))

		st := readDomClientStats(t, page)
		if st.SnapshotsApplied < 1 {
			t.Errorf("reconnect cycle %d: snapshotsApplied=%d (blank mirror — F-32-reconnect regression)", cycle, st.SnapshotsApplied)
		}
		if st.AddEventErrors != 0 {
			t.Errorf("reconnect cycle %d: addEventErrors=%d (apply-error spike after reconnect)", cycle, st.AddEventErrors)
		}
		if n := len(mgr.List()); n != 1 {
			t.Errorf("reconnect cycle %d: mgr.List()=%d, want 1 (session/browser accumulation)", cycle, n)
		}
		if live := mgr.List(); len(live) == 1 && live[0].ID != sess.ID {
			t.Errorf("reconnect cycle %d: session id changed %s -> %s (a reconnect must reuse the session)", cycle, sess.ID, live[0].ID)
		}
	}
}

// TestDOMResnapshotControlNoProducer proves the REL-05 dom_resnapshot control
// message is a SAFE no-op on a session with no live DOM producer (a nil-Page
// fake-launcher session): dom.Resync returns false, nothing runs, and the read
// loop keeps processing subsequent control messages. It ALSO proves the DOS-02
// limiter is NON-BLOCKING in the WIRED path: a raw FLOOD of dom_resnapshot (far
// past the burst, so the limiter drops most) never wedges the readLoop — a
// following select_transport is still applied promptly. A blocking/sleeping
// limiter (red-team F7) would stall the readLoop and starve this control message.
// No Chromium needed.
func TestDOMResnapshotControlNoProducer(t *testing.T) {
	ts, mgr := newDomDeflateServer(t, "dom", true) // fakeLaunch → sess.Page == nil
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { dom.SetDeflateNegotiated(sess.ID, false) })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn := dialRaw(t, ctx, ts, sess.ID)
	defer conn.Close(1000, "done")
	_ = readCapsMsg(t, ctx, conn)

	// A FLOOD of dom_resnapshot (50 ≫ the default burst 8) must neither crash nor
	// WEDGE the read loop: the non-blocking DOS-02 limiter drops the over-budget
	// ones without sleeping, and each Resync is a no-op (no producer) regardless.
	for range 50 {
		writeCtl(t, ctx, conn, `{"type":"dom_resnapshot"}`)
	}
	// The loop is still alive AND responsive: a following select_transport is still
	// applied (would time out if the flood had blocked the readLoop).
	writeCtl(t, ctx, conn, `{"type":"select_transport","mode":"dom","domDeflate":true}`)
	waitDeflate(t, sess.ID, true)
}

// TestDOMDriftRecoveryBounded proves the REL-05 client-side bounded drift recovery
// end-to-end: a burst of rrweb addEvent throws (the #1414 desync signature,
// simulated by monkeypatching the Replayer's addEvent to throw) triggers a
// DEBOUNCED dom_resnapshot request — at most a couple, not one per throw — which
// reaches the server and drives a BOUNDED dom.Resync (fresh snapshots), never a
// per-throw storm.
func TestDOMDriftRecoveryBounded(t *testing.T) {
	fixture := strings.ReplaceAll(readCorpusFixture(t, "reconnect-iframe-heavy.html"), "%SUBFRAME_BASE%", "http://127.0.0.1:0")
	ts, mgr, cfg := newDOMTransportServer(t, "shared", fixture)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "dom")
	waitDOMMirrorText(t, page, "hdr", "GG-REL03-RECONNECT-OK", time.Now().Add(30*time.Second))

	stats := dom.StatsFor(sess.ID)
	if stats == nil {
		t.Fatalf("no producer stats")
	}
	baseSnaps := stats.SnapshotEvents.Load()

	// Force a burst of drift throws synchronously (all within one debounce window):
	// each addEvent throw fires the recovery gate, which must coalesce them.
	res, err := page.Timeout(10 * time.Second).Eval(`() => {
		const c = window.__ggDomClient, r = window.__ggDomReplayer;
		if (!c || !r) return JSON.stringify({err: "no dom client"});
		const orig = r.addEvent.bind(r);
		r.addEvent = function () { throw new Error("gg-forced-drift"); };
		window.__ggDomStats.addEventErrors = 0;
		window.__ggDomStats.driftRecoveryRequests = 0;
		for (let i = 0; i < 15; i++) {
			c.mutation({ event: { type: 3, timestamp: Date.now() + i, data: { source: 0 } } });
		}
		r.addEvent = orig; // restore so the recovery snapshot applies cleanly
		return JSON.stringify({ ae: window.__ggDomStats.addEventErrors, dr: window.__ggDomStats.driftRecoveryRequests });
	}`)
	if err != nil {
		t.Fatalf("drift burst eval: %v", err)
	}
	var out struct {
		Err string `json:"err"`
		AE  int    `json:"ae"`
		DR  int    `json:"dr"`
	}
	if err := json.Unmarshal([]byte(res.Value.Str()), &out); err != nil {
		t.Fatalf("decode drift result %q: %v", res.Value.Str(), err)
	}
	if out.Err != "" {
		t.Fatalf("drift burst: %s", out.Err)
	}
	if out.AE < 15 {
		t.Errorf("addEventErrors=%d after 15 forced throws, want >=15 (the throw path did not run)", out.AE)
	}
	if out.DR < 1 {
		t.Errorf("driftRecoveryRequests=%d, want >=1 (a drift throw must request recovery)", out.DR)
	}
	if out.DR > 2 {
		t.Errorf("driftRecoveryRequests=%d for a synchronous burst, want <=2 (debounce must coalesce a burst)", out.DR)
	}

	// The bounded request reached the server and drove a bounded Resync (not 15).
	recoverDeadline := time.Now().Add(3 * time.Second)
	var delta uint64
	for time.Now().Before(recoverDeadline) {
		delta = stats.SnapshotEvents.Load() - baseSnaps
		if delta >= 1 {
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if delta < 1 {
		t.Errorf("server SnapshotEvents did not advance after a drift-recovery request (delta=%d) — the dom_resnapshot loop is not wired", delta)
	}
	if delta > 4 {
		t.Errorf("server produced %d re-snapshots after a debounced drift burst, want <=4 (bounded recovery)", delta)
	}
	t.Logf("drift recovery: addEventErrors=%d driftRecoveryRequests=%d serverResnapshots=%d", out.AE, out.DR, delta)
}

// TestDOMStormGracefulDegradation is the REL-04 lock: under a sustained JS-driven
// mutation storm (a NO-GO/pixel-fallback class), the DOM session DEGRADES
// GRACEFULLY — it never crashes or wedges. The cap-16 drop-oldest control mailbox
// bounds delivery, the producer keeps producing, the client mirror stays live and
// its heap stays bounded. The bar is survival, not fidelity.
func TestDOMStormGracefulDegradation(t *testing.T) {
	fixture := readCorpusFixture(t, "storm.html")
	ts, mgr, cfg := newDOMTransportServer(t, "shared", fixture)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "dom")
	waitDomSnapshotApplied(t, page, time.Now().Add(30*time.Second))

	// Bounded storm window (the storm fixture mutates 200 nodes every rAF, uncapped).
	time.Sleep(3 * time.Second)

	st := readDomClientStats(t, page)
	if st.SnapshotsApplied < 1 {
		t.Fatalf("no snapshot applied — mirror never built under storm")
	}
	// Still alive (not wedged / crashed).
	if !mirrorDocPresent(t, page) {
		t.Errorf("mirror document unreachable after the storm — session wedged")
	}
	if n := len(mgr.List()); n != 1 {
		t.Errorf("session count %d after storm, want 1 (a storm must not tear the session down)", n)
	}
	// The producer reached the storm and kept producing (mutations forwarded).
	if s := dom.StatsFor(sess.ID); s == nil || s.MutationEvents.Load() == 0 {
		t.Errorf("producer forwarded no mutations under storm (storm never reached the producer)")
	}
	// Client resource bounded — the cap-16 mailbox prevents an unbounded backlog
	// from ballooning the client heap.
	if heap := clientJSHeap(t, page); heap > 256<<20 {
		t.Errorf("client JS heap %d B exceeds the 256 MiB ceiling under storm (unbounded backlog)", heap)
	}
	// A storm is a pixel-fallback class: drift + bounded recovery are EXPECTED, not
	// a failure — record them, do not assert 0.
	t.Logf("storm degradation: snapshotsApplied=%d mutationsApplied=%d addEventErrors=%d driftRecoveryRequests=%d heap=%dB",
		st.SnapshotsApplied, st.MutationsApplied, st.AddEventErrors, st.DriftRecoveryRequests, clientJSHeap(t, page))
}
