package server

// HYBRID-01/02/03 (v7.0) browser E2E, requireChromium, -p 1-safe, strictly serial.
// These prove the LIVE end-to-end behavior the pure unit tests cannot: the CDP
// DOMSnapshot node-count divergence actually catches a serializer-blind subtree
// (incl. DECLARATIVE closed shadow DOM — the red-team F3 case an attachShadow hook
// misses), a canvas/video fixture demonstrably falls back to pixels while a
// text/article fixture demonstrably does NOT (no false-positive demotion), and the
// mid-session swap provably does NOT leak the DOM producer (HasLiveProducer==false +
// the server page's rrweb recording stopped). They also record the loopback-valid
// hand-off cost + the per-class classification matrix (the measured false-pos/neg
// evidence for the SUMMARY).
//
// ADDITIVE-ONLY / INV-11: these exercise ONLY the DOM tier + its new hybrid swap;
// the pixel FrameEnvelope/writePump/tile↔WebRTC paths are untouched. Browser runs are
// serial (no t.Parallel); each subtest reaps its own Chromium via the shared cleanups.

import (
	"testing"
	"time"

	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/dom"
	"github.com/postfix/GlassGate/internal/stream"
)

// waitFellBack polls until the session hybrid-swapped DOM→pixel, returning the wait
// duration (the hand-off cost from the call site). Fails at the deadline.
func waitFellBack(t *testing.T, sid string, deadline time.Time) time.Duration {
	t.Helper()
	start := time.Now()
	for {
		if dom.FellBackToPixel(sid) {
			return time.Since(start)
		}
		if time.Now().After(deadline) {
			t.Fatalf("session %s never fell back to pixel (NO-GO detector did not swap)", sid)
		}
		time.Sleep(60 * time.Millisecond)
	}
}

// readFallbackSwitched reads the client's out-of-band __ggFallback.switched flag.
func readFallbackSwitched(t *testing.T, page *rod.Page) bool {
	t.Helper()
	return evalServerBool(page, `() => !!(window.__ggFallback && window.__ggFallback.switched === true)`)
}

// TestHybridFallbackToPixelE2E: each NO-GO fixture (canvas — element scan; video —
// element scan; closed-shadow — CDP node-count divergence incl. the DECLARATIVE
// closed root, red-team F3) demonstrably swaps DOM→pixel mid-session, WITHOUT leaking
// the DOM producer, and the client switches surface + shows the affordance + renders
// pixel frames over the same socket. Records the hand-off cost.
func TestHybridFallbackToPixelE2E(t *testing.T) {
	cases := []struct {
		fixture    string
		wantReason dom.NoGoClass
	}{
		{"canvas.html", dom.NoGoCanvas},
		{"video.html", dom.NoGoVideo},
		{"closed-shadow.html", dom.NoGoBlindSubtree}, // DECLARATIVE + imperative closed shadow (F3)
	}
	for _, c := range cases {
		c := c
		t.Run(c.fixture, func(t *testing.T) {
			html := readCorpusFixture(t, c.fixture)
			ts, mgr, cfg := newDOMTransportServer(t, "shared", html)
			sess, err := mgr.Create()
			if err != nil {
				t.Fatalf("create session: %v", err)
			}
			br := clientBrowser(t, cfg.Browser.ChromiumPath)
			page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "dom")

			// The DOM path must be ACTIVE first: the mirror builds (rrweb serializes
			// even a canvas/video as a blank box) and a producer is live.
			waitDomSnapshotApplied(t, page, time.Now().Add(20*time.Second))
			if !dom.HasLiveProducer(sess.ID) {
				t.Fatalf("no live DOM producer before fallback — DOM path was not active")
			}
			tMirror := time.Now()

			// The NO-GO detector swaps DOM→pixel within the dwell + a couple of ticks.
			handoff := waitFellBack(t, sess.ID, tMirror.Add(20*time.Second))
			t.Logf("HANDOFF %-20s mirror→fallback = %v (dwell=%v)", c.fixture, handoff.Round(time.Millisecond), time.Duration(cfg.Streaming.DomFallbackDwell))

			// --- LEAK CHECK (HYBRID-02 / red-team F2) -------------------------
			// The DOM producer's teardown ran (it was NOT dropped by a single-slot
			// SetStreamStop overwrite): no live producer, and the server page's rrweb
			// recorder is stopped.
			if dom.HasLiveProducer(sess.ID) {
				t.Errorf("DOM producer still live after swap — leaked (F2: SetStreamStop single-slot overwrite dropped its teardown?)")
			}
			// Poll: the eager StopProducer eval is async on the server page realm.
			stopped := false
			for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
				if !evalServerBool(sess.Page, `() => window.__ggDomRecording === true`) {
					stopped = true
					break
				}
				time.Sleep(80 * time.Millisecond)
			}
			if !stopped {
				t.Errorf("server page still recording (window.__ggDomRecording === true) after swap — rrweb binding/script/ticker leaked")
			}

			// --- Pixel producer up (server-side, reliable once FellBack==true) ---
			if _, ok := sess.Sink().(*stream.WSBinarySink); !ok {
				t.Errorf("session sink = %T after swap, want *stream.WSBinarySink (pixel producer not installed)", sess.Sink())
			}
			// --- Surface switched (client-side; poll for the WS round-trip) ------
			switched := false
			for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
				if readFallbackSwitched(t, page) {
					switched = true
					break
				}
				time.Sleep(80 * time.Millisecond)
			}
			if !switched {
				t.Errorf("client __ggFallback.switched never became true (surface not switched)")
			}
			// reason/transport/affordance are set synchronously with switched in the
			// client's handleTransportFallback, so they hold once switched is observed.
			gotReason := evalStrClient(t, page, `() => (window.__ggFallback && window.__ggFallback.reason) || ""`)
			if gotReason != string(c.wantReason) {
				t.Errorf("client fallback reason = %q, want %q", gotReason, c.wantReason)
			}
			if got := evalStrClient(t, page, `() => window.__ggTransport || ""`); got != "ws-binary" {
				t.Errorf("client __ggTransport = %q after swap, want ws-binary", got)
			}
			// User-visible affordance present (fail-safe, never a silent broken mirror).
			if !evalServerBool(page, `() => { var e = document.getElementById("gg-fallback-notice"); return !!e && /pixel streaming/.test(e.textContent || ""); }`) {
				t.Errorf("fail-safe affordance (#gg-fallback-notice) missing or empty")
			}

			// --- Pixel frames actually flow over the same socket -------------
			framesFlowing := false
			for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); {
				res, err := page.Eval(`() => (window.__ggMetrics && window.__ggMetrics.length) || 0`)
				if err == nil && res.Value.Int() >= 1 {
					framesFlowing = true
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if !framesFlowing {
				t.Errorf("no pixel frames rendered after swap (window.__ggMetrics empty) — the fallback did not deliver a working page")
			}

			// The DOM mirror was genuinely built before the swap (not an instant
			// fall-back that never did DOM): __ggDomStats survives teardown.
			if st := readDomClientStats(t, page); st.SnapshotsApplied < 1 {
				t.Errorf("snapshotsApplied=%d — DOM mirror never built before the swap", st.SnapshotsApplied)
			}
			// Session stayed ALIVE (no drop / reconnect): same session id, count 1.
			if n := len(mgr.List()); n != 1 || mgr.List()[0].ID != sess.ID {
				t.Errorf("session dropped/changed across the swap: mgr.List()=%d (want 1, same id)", n)
			}
		})
	}
}

// TestHybridFallbackNoFalsePositiveE2E: a GO text page (static-doc, 427 nodes, zero
// divergence, no rich media — the Wikipedia-baseline analog) is NEVER demoted. Over a
// window well past the dwell + several detector ticks, the session stays on DOM: no
// fallback, producer still live, mirror text present, client not switched. This is the
// forbidden-false-positive guard (a false fallback is a fidelity regression).
func TestHybridFallbackNoFalsePositiveE2E(t *testing.T) {
	html := readCorpusFixture(t, "static-doc.html")
	ts, mgr, cfg := newDOMTransportServer(t, "shared", html)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "dom")
	waitDomSnapshotApplied(t, page, time.Now().Add(20*time.Second))

	// Watch for a WRONG fallback across a window = dwell + margin (~4s > 1.5s dwell +
	// several 500ms ticks). The detector must classify GO every tick and never latch.
	watch := time.Duration(cfg.Streaming.DomFallbackDwell) + 4*time.Second
	deadline := time.Now().Add(watch)
	for time.Now().Before(deadline) {
		if dom.FellBackToPixel(sess.ID) {
			t.Fatalf("GO page (static-doc) FALSELY demoted to pixel — forbidden false-positive fallback")
		}
		time.Sleep(100 * time.Millisecond)
	}

	// The DOM path is intact: producer live, mirror non-blank, client not switched.
	if !dom.HasLiveProducer(sess.ID) {
		t.Errorf("DOM producer torn down on a GO page (unexpected teardown)")
	}
	if _, ok := sess.Sink().(*stream.WSBinarySink); ok {
		t.Errorf("pixel sink installed on a GO page — a false-positive swap fired")
	}
	if readFallbackSwitched(t, page) {
		t.Errorf("client __ggFallback.switched == true on a GO page — false-positive demotion")
	}
	if st := readDomClientStats(t, page); st.SnapshotsApplied < 1 {
		t.Errorf("GO page never built a mirror (snapshotsApplied=%d)", st.SnapshotsApplied)
	}
	t.Logf("NO-FALSE-POSITIVE static-doc held DOM for %v (dwell=%v) — no demotion", watch, time.Duration(cfg.Streaming.DomFallbackDwell))
}

// TestHybridFallbackDisabledStaysDOM proves --dom-fallback=false (Streaming.DomFallback
// off) keeps a --transport dom session on the DOM tier even on a NO-GO content-class
// page: a canvas fixture that WOULD swap under the default is held on DOM across a
// window well past the dwell + several detector ticks — producer stays live, no pixel
// sink installed, client never switched. The DOS-01 over-cap memory guard is a SEPARATE
// path intentionally NOT gated by this flag (TestDOMSnapshotOverCapFallsBackToPixel).
// Falsifiable: without the DomFallback gate the canvas swaps within dwell + a few ticks.
func TestHybridFallbackDisabledStaysDOM(t *testing.T) {
	html := readCorpusFixture(t, "canvas.html")
	ts, mgr, cfg := newDOMTransportServerCfg(t, "shared", html, func(c *config.Config) {
		c.Streaming.DomFallback = false
	})
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "dom")
	waitDomSnapshotApplied(t, page, time.Now().Add(20*time.Second))

	// A canvas page is NO-GO: with fallback ON it swaps within dwell + ticks. With
	// fallback OFF the detector must NEVER latch. Watch past the dwell + margin.
	watch := time.Duration(cfg.Streaming.DomFallbackDwell) + 4*time.Second
	deadline := time.Now().Add(watch)
	for time.Now().Before(deadline) {
		if dom.FellBackToPixel(sess.ID) {
			t.Fatalf("canvas swapped to pixel with --dom-fallback=false — the flag did not disable the content-class fallback")
		}
		time.Sleep(100 * time.Millisecond)
	}

	// The DOM path is intact: producer live, no pixel sink, client not switched.
	if !dom.HasLiveProducer(sess.ID) {
		t.Errorf("DOM producer torn down with fallback disabled (unexpected teardown)")
	}
	if _, ok := sess.Sink().(*stream.WSBinarySink); ok {
		t.Errorf("pixel sink installed with fallback disabled — a swap fired")
	}
	if readFallbackSwitched(t, page) {
		t.Errorf("client __ggFallback.switched == true with fallback disabled")
	}
	t.Logf("--dom-fallback=false held canvas on DOM for %v (dwell=%v) — no demotion", watch, time.Duration(cfg.Streaming.DomFallbackDwell))
}

// TestInsecureProfileNoFallbackStaysDOM proves the --insecure DOM-ONLY kiosk profile
// keeps a NO-GO (canvas) page on the DOM tier with NO pixel fallback AT ALL. Unlike
// --dom-fallback=false (which still swaps on the DOS-01 over-cap), --insecure never
// even STARTS the hybrid detector, so neither the content-class swap NOR the over-cap
// swap can fire (dom.SnapshotOverCap is read ONLY inside the detector, so a dropped
// over-cap snapshot degrades in-DOM rather than swapping). The mirror builds (degraded
// — a canvas is a blank box), the producer stays live, no pixel sink is installed, and
// the client stays on the dom transport and never switches surface. Falsifiable:
// without the Insecure gate in startHybridDetector the canvas swaps within dwell + a
// few ticks (TestHybridFallbackToPixelE2E).
func TestInsecureProfileNoFallbackStaysDOM(t *testing.T) {
	html := readCorpusFixture(t, "canvas.html")
	ts, mgr, cfg := newDOMTransportServerCfg(t, "shared", html, func(c *config.Config) {
		c.Insecure = true
	})
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "dom")
	waitDomSnapshotApplied(t, page, time.Now().Add(20*time.Second))

	// A canvas page is NO-GO: with fallback ON it swaps within dwell + ticks. Under
	// --insecure the detector never starts, so it must NEVER latch. Watch past the
	// (now-inert) dwell + margin.
	watch := time.Duration(cfg.Streaming.DomFallbackDwell) + 4*time.Second
	deadline := time.Now().Add(watch)
	for time.Now().Before(deadline) {
		if dom.FellBackToPixel(sess.ID) {
			t.Fatalf("canvas swapped to pixel under --insecure — the DOM-only profile must have NO pixel fallback")
		}
		time.Sleep(100 * time.Millisecond)
	}

	// The DOM path is intact: producer live, no pixel sink, client not switched.
	if !dom.HasLiveProducer(sess.ID) {
		t.Errorf("DOM producer torn down under --insecure (unexpected teardown)")
	}
	if _, ok := sess.Sink().(*stream.WSBinarySink); ok {
		t.Errorf("pixel sink installed under --insecure — a swap fired")
	}
	if readFallbackSwitched(t, page) {
		t.Errorf("client __ggFallback.switched == true under --insecure")
	}
	if got := evalStrClient(t, page, `() => String(window.__ggTransport || "")`); got != "dom" {
		t.Errorf("client __ggTransport = %q under --insecure, want dom (no pixel transport advertised)", got)
	}
	t.Logf("--insecure held canvas on DOM for %v (detector never started, no fallback) — DOM-only kiosk profile", watch)
}
