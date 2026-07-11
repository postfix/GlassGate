package server

// HYBRID-02/03 (v7.0): the server-side machinery that swaps a DOM-mode session to
// the pixel transport mid-session when the NO-GO detector (internal/dom.ClassifyNoGo)
// fires, WITHOUT dropping the session or forcing a client reconnect — the correctness
// precondition for graduating the DOM tier to main. It is ADDITIVE-ONLY: it runs only
// for a --transport dom session, reuses the transport-agnostic session seam
// (SetSink/SetStreamStop/Send) and the shipped pixel producer (stream.Start), and
// NEVER touches the pixel FrameEnvelope / writePump / tile↔WebRTC video_mode.go
// (INV-11 — the pixel path stays byte-for-byte identical).

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/dom"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/internal/stream"
)

// hybridFallbackMsg is the HYBRID-02 server→client surface-switch control message
// (single-writer WS, mirroring videoModeMsg). It tells the DOM client to tear down
// its rrweb Replayer mirror and reveal the pixel #viewport canvas — a mid-session
// transport swap with no dropped session and no client reconnect. Reason names the
// NO-GO class for the user-visible "reconstruction incomplete → pixel fallback"
// affordance (fail-safe: never a silent broken mirror).
type hybridFallbackMsg struct {
	Type   string `json:"type"`   // "transport_fallback"
	To     string `json:"to"`     // "ws-binary" (the pixel transport the session swaps to)
	Reason string `json:"reason"` // the NO-GO class (canvas/video/cross-origin-iframe/blind-subtree/reconnect)
}

// contentGate is the signal-agnostic hysteresis CORE of the HYBRID-03 fallback: the
// enter-dwell + latch + no-flap discipline DISTILLED from the v4.0 videoModeController,
// but driven by a single BOOLEAN content-class signal + its OWN dwell — NOT
// videoModeController's (fps, area) observe or the motion-typed, unconditionally-
// validated video_mode_* config (red-team F8).
//
// It is a ONE-WAY latch within a page: once the NO-GO signal holds continuously for
// dwell it fires onLatch exactly once and STAYS latched (NO-GO content is sticky — a
// <canvas>/<video>/closed-shadow subtree does not leave the page, so there is no
// mid-page re-evaluation and no flap). A GO sample before the dwell completes re-arms
// the dwell, so a transient blip never latches. rearm() clears the latch + dwell: the
// pixel→DOM re-evaluation happens ON NAVIGATION only (a freshly loaded page is
// classified from scratch).
//
// It is a distilled RE-EXPRESSION of videoModeController's proven logic rather than a
// literal in-place refactor of internal/server/video_mode.go — DELIBERATELY: that
// file is pixel-path production (the tile↔WebRTC hand-off), and editing it would
// break the milestone ADDITIVE-ONLY / INV-11 guardrail (the pixel path must stay
// byte-for-byte identical, its git-diff empty). So the core is re-expressed additively
// here for the boolean content signal (D-39-hysteresis-core).
//
// Concurrency mirrors videoModeController: mu serializes the state; onLatch is invoked
// WITHOUT the lock held (it drives the swap, which must not re-enter the gate) so a
// swap that synchronously touches session state never deadlocks. observe runs on the
// detector goroutine; rearm may run on the navigation-event goroutine.
type contentGate struct {
	dwell   time.Duration
	onLatch func()

	mu      sync.Mutex
	latched bool
	since   time.Time // when the NO-GO signal first held continuously (zero = not held)
}

// newContentGate builds an un-latched gate with the given enter-dwell.
func newContentGate(dwell time.Duration, onLatch func()) *contentGate {
	return &contentGate{dwell: dwell, onLatch: onLatch}
}

// observe feeds one boolean NO-GO sample observed at now. When the signal has held
// true continuously for >= dwell it latches (once) and fires onLatch. A GO sample
// before the dwell completes restarts the dwell (a transient blip → no latch).
func (g *contentGate) observe(now time.Time, noGo bool) {
	g.mu.Lock()
	if g.latched {
		g.mu.Unlock()
		return
	}
	fire := false
	if noGo {
		if g.since.IsZero() {
			g.since = now
		}
		if now.Sub(g.since) >= g.dwell {
			g.latched = true
			fire = true
		}
	} else {
		g.since = time.Time{} // GO sample: restart the dwell
	}
	g.mu.Unlock()
	if fire && g.onLatch != nil {
		g.onLatch()
	}
}

// rearm resets the gate on NAVIGATION (HYBRID-03: pixel→DOM re-evaluation is
// nav-only; NO-GO is sticky within a page). It clears the latch and dwell so the
// freshly navigated page is classified from scratch.
func (g *contentGate) rearm() {
	g.mu.Lock()
	g.latched = false
	g.since = time.Time{}
	g.mu.Unlock()
}

// isLatched reports whether the gate has latched (driver/test introspection).
func (g *contentGate) isLatched() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.latched
}

// runHybridSwap performs the HYBRID-02 producer swap in the F2-SAFE order and is
// extracted as a pure orchestration so the ordering + composed-teardown contract are
// unit-testable without a browser:
//
//  1. stop the OUTGOING (DOM) producer FIRST — its own teardown, NOT via the
//     Session.SetStreamStop single slot (red-team F2: a second SetStreamStop
//     overwrites the one field and silently DROPS the DOM producer's teardown →
//     rrweb binding/script/ticker leak + two producers on one mailbox).
//  2. start the INCOMING (pixel) producer, capturing its stop.
//  3. record a COMPOSED teardown (stop incoming AND outgoing) via setStop — so a
//     later session Close tears down BOTH; both stops are idempotent, so the
//     already-invoked outgoing stop is a safe no-op.
//  4. notify the client to switch surface.
func runHybridSwap(stopOutgoing func(), startIncoming func() func(), setStop func(func()), notify func()) {
	stopOutgoing()
	stopIncoming := startIncoming()
	setStop(func() {
		stopIncoming()
		stopOutgoing()
	})
	notify()
}

// swapDomToPixel is the live HYBRID-02 swap: it tears the DOM producer down and
// brings the ws-binary pixel producer up on the same session/page, records the swap
// (so a reconnect resumes on pixel), and tells the client to switch surface. ws-binary
// is the byte-identical default pixel transport and needs no client compositor beyond
// the shipped binary-frame path. Runs on the detector goroutine (via the gate latch).
func (s *Server) swapDomToPixel(sess *session.Session, page *rod.Page, reason dom.NoGoClass) {
	sid := sess.ID
	runHybridSwap(
		func() { dom.StopProducer(sess) }, // OUTGOING: the DOM producer's own teardown (F2)
		func() func() { // INCOMING: the ws-binary pixel producer
			sess.SetSink(stream.NewWSBinarySink(sess)) // set BEFORE Start so its base64 default never wins
			stop, err := stream.Start(page, sess, s.cfg, s.log)
			if err != nil {
				s.log.Error("hybrid fallback: pixel screencast start failed",
					slog.String("session_id", sid), slog.String("err", err.Error()))
				return func() {}
			}
			// Nudge one compositor repaint so the freshly-started screencast emits an
			// INITIAL frame even on a STATIC NO-GO page (an animating canvas/video
			// repaints on its own; a static page with a closed-shadow widget would
			// otherwise show a blank canvas until the next interaction). A transient,
			// visually-identical <html> opacity toggle forces a paint then reverts it;
			// benign on the server-isolated page (the DOM producer is already stopped).
			_, _ = page.Eval(`() => { var d = document.documentElement; d.style.opacity = "0.9999"; requestAnimationFrame(function () { d.style.opacity = ""; }); }`)
			return stop
		},
		func(stop func()) { // COMPOSED teardown on the session (NOT a bare overwrite dropping the DOM stop)
			sess.SetStreamStop(func() {
				stop()
				dom.ForgetFellBack(sid)
			})
		},
		func() { // notify the client to switch surface (single-writer WS)
			sess.Send(hybridFallbackMsg{Type: "transport_fallback", To: "ws-binary", Reason: string(reason)})
		},
	)
	// Reconnect guard set AFTER the swap completes: FellBackToPixel==true now
	// reliably implies the pixel producer is installed. A reconnect (a full WS
	// disconnect+reconnect, always far later than this sub-second swap) resumes on
	// pixel rather than re-injecting a DOM producer onto NO-GO content.
	dom.SetFellBack(sid, true)
	s.log.Info("hybrid DOM→pixel fallback (NO-GO detected)",
		slog.String("session_id", sid), slog.String("reason", string(reason)))
}

// hybridDetectInterval is the NO-GO detector's sampling cadence — the granularity at
// which DomFallbackDwell is checked. 500ms gives ~3 samples across the default 1.5s
// dwell while keeping the (heavier-than-video-mode) CDP DOMSnapshot capture off the
// hot path and infrequent. A constant, like videoModeTickInterval.
const hybridDetectInterval = 500 * time.Millisecond

// startHybridDetector wires + starts the per-connection HYBRID NO-GO detector for a
// DOM-transport session. The opt-in --transport dom flag arms it; the automatic
// content-class swap is further gated by --dom-fallback (default on; red-team F10).
// It is a no-op on a nil page, a session that already fell back (a reconnect
// resumes on pixel), or the --insecure DOM-only kiosk profile (which has NO pixel
// path to fall back to: no content-class swap AND no DOS-01 over-cap swap — an
// over-cap DOM is simply DROPPED by the producer, the 8 MiB heap bound still held).
// The detector goroutine is bound to ctx, so it ends with the connection.
func (s *Server) startHybridDetector(ctx context.Context, sess *session.Session, page *rod.Page) {
	if page == nil || dom.FellBackToPixel(sess.ID) {
		return
	}
	if s.cfg.Insecure {
		return // DOM-only kiosk profile: no pixel transport exists to swap to.
	}
	go s.runHybridDetector(ctx, sess, page, time.Duration(s.cfg.Streaming.DomFallbackDwell))
}

// runHybridDetector is the detector goroutine: it builds the boolean content-gate
// (HYBRID-03, own dwell) wired to the DOM→pixel swap (HYBRID-02), re-arms the gate on
// a top-frame navigation (nav-only revert), and samples dom.ClassifyNoGo on a ticker.
// A transient classify error is fail-safe (skip + re-evaluate next tick, never a
// spurious demotion). Once the gate latches (a swap fired), the loop returns: NO-GO is
// sticky, so there is no mid-page re-evaluation.
func (s *Server) runHybridDetector(ctx context.Context, sess *session.Session, page *rod.Page, dwell time.Duration) {
	detectCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var reason dom.NoGoClass
	gate := newContentGate(dwell, func() { s.swapDomToPixel(sess, page, reason) })

	// Nav-only revert (HYBRID-03): re-arm the gate on a TOP-frame navigation so the
	// freshly loaded page is classified from scratch. Sub-frame (ad) navigations carry
	// a ParentID and are ignored. Bound to detectCtx so it ends when the loop returns.
	go page.Context(detectCtx).EachEvent(func(e *proto.PageFrameNavigated) {
		if e.Frame != nil && e.Frame.ParentID == "" {
			gate.rearm()
		}
	})()

	tick := time.NewTicker(hybridDetectInterval)
	defer tick.Stop()
	for {
		select {
		case <-detectCtx.Done():
			return
		case now := <-tick.C:
			if gate.isLatched() {
				return // swapped to pixel; NO-GO is sticky (no mid-page re-evaluation)
			}
			// DOS-01: an over-cap snapshot (the producer DROPPED it) is effectively
			// NO-GO — degrade to pixel. Checked BEFORE the (heavy) CDP ClassifyNoGo:
			// the flag is cheap + sticky, so it feeds the same contentGate dwell/latch
			// → swapDomToPixel (one F2-safe swap path), with a distinct reason.
			if dom.SnapshotOverCap(sess.ID) {
				reason = dom.NoGoSnapshotTooLarge
				gate.observe(now, true)
				continue
			}
			// Operator opt-out (--dom-fallback=false): keep this DOM session on the
			// DOM tier even on a NO-GO content-class — skip the classifier entirely so
			// no content-driven swap fires (and the heavy CDP ClassifyNoGo never runs).
			// The DOS-01 over-cap guard above is intentionally NOT gated: it is a
			// heap/DoS bound, not a fidelity choice, so an over-cap page still swaps.
			if !s.cfg.Streaming.DomFallback {
				continue
			}
			res, err := dom.ClassifyNoGo(page)
			if err != nil {
				s.log.Debug("hybrid detector classify error (fail-safe, re-eval next tick)",
					slog.String("session_id", sess.ID), slog.String("err", err.Error()))
				continue
			}
			if res.IsNoGo() {
				reason = res.Class
			}
			gate.observe(now, res.IsNoGo())
		}
	}
}
