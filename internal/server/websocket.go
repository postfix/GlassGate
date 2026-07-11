package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/dom"
	"github.com/postfix/GlassGate/internal/input"
	applog "github.com/postfix/GlassGate/internal/log"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/internal/stream"
	"github.com/postfix/GlassGate/internal/tile"
)

// statusMessage is the SPEC §13.1 status control message pushed on connect.
type statusMessage struct {
	Type  string `json:"type"`
	State string `json:"state"`
}

// caps is the SPEC §11 / XPORT-05 capability handshake control message the
// server advertises on connect, BEFORE the status message. It tells the client
// which wire formats this server offers so the client can pick one via a
// select_transport message. It is deliberately forward-compatible: fields are
// additive and the client ignores keys it does not recognize, so a later phase
// can add webrtc:true / codec caps without a protocol bump. WebRTC is fixed
// false this phase (XPORT-05 seam only).
type caps struct {
	Type   string `json:"type"`
	Binary bool   `json:"binary"`
	Base64 bool   `json:"base64"`
	WebRTC bool   `json:"webrtc"`
	// Tile advertises the v4.0 dirty-tile transport (WIRE-03, Phase 23). Additive
	// and forward-compatible: an older client ignores it. A tile-aware client
	// selects it via select_transport{mode:"tile"} when this server offers it AND
	// the client is configured for tile (window.__ggConfig.transport === "tile").
	Tile bool `json:"tile"`
	// Clipboard advertises the v5.0 transparent clipboard bridge (CLIP-01).
	// Additive/forward-compatible (an older client ignores it). It reflects the
	// EFFECTIVE-clipboard rule (Config.ClipboardEffective: clipboard.enabled &&
	// browser.isolation=="process"), so it is true ONLY under process isolation
	// where per-session clipboard buffers are proven isolated (CLIP-04); false
	// under the default shared isolation. A conformant client gates ALL local-
	// clipboard access on this flag (folded MINOR-3 / D-27-clip04-fork Option 1).
	Clipboard bool `json:"clipboard"`
	// Dom advertises the opt-in DOM-transport tier (graduated v7.0): the
	// server serializes the page's DOM via rrweb-record and streams inert
	// snapshots+mutations for a sandboxed-iframe client rebuild, instead of pixel
	// frames. Additive/forward-compatible (an older client ignores it). It is a
	// FORCED transport (no per-frame coexistence with a pixel Sink), advertised
	// true only when the operator selected --transport dom and the session has a
	// page. A dom-configured client selects it via select_transport{mode:"dom"};
	// under any pixel transport this stays false and the client's dom rung no-ops.
	Dom bool `json:"dom"`
	// DomDeflate advertises payload-only raw-DEFLATE compression of the initial
	// dom_snapshot (LOAD-01, Phase 36). Additive/forward-compatible: an old client
	// ignores it and never acks, so it always receives uncompressed snapshots. A
	// domDeflate-capable client that can inflate 'deflate-raw' acks its support via
	// select_transport{mode:"dom",domDeflate:true}; the producer then compresses the
	// dom_snapshot PAYLOAD ONLY (before SendFrameEnvelope — never the shared
	// envelope/writePump, INV-11). Advertised true only for the dom transport when
	// the operator left cfg.Streaming.DomDeflate on (the A/B baseline + escape
	// hatch). Only read inside the client's dom rung (guarded by caps.dom).
	DomDeflate bool `json:"domDeflate"`
}

// handleWS upgrades the connection for a known session and runs the two
// per-connection goroutines: a read loop (this goroutine) and the single write
// pump. On a client disconnect it arms the disconnect-grace window instead of
// immediately closing the session — the sweeper reaps the session if no client
// reconnects within DisconnectGrace (Phase 7). A reconnect within the grace
// window clears the grace deadline and resumes the session.
func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("session_id")
	sess, ok := s.mgr.Get(id)
	if !ok || sess.Closed.Load() {
		// Reject: the session is gone or already closing. Close deregisters on
		// teardown, so a missing session is the normal "closed/gone" case.
		http.NotFound(w, r)
		return
	}

	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// Localhost / trusted-network POC: permit dev cross-origin and Go
		// clients (which send no Origin header). Not a production setting.
		InsecureSkipVerify: true,
	})
	if err != nil {
		s.log.Error("websocket accept failed", "session_id", id, "err", err)
		return
	}
	defer func() { _ = c.CloseNow() }()
	// Bound the messages the SERVER reads FROM the client (uplink: input, control,
	// frame acks); coder/websocket's default read limit is 32 KB. This does NOT
	// bound the frames the server WRITES to the client (downlink) — a browser
	// WebSocket enforces no application read limit. The downlink per-frame wire
	// budget is a separate contract (the tile full-frame size — see finding O26-B;
	// the Go measurement clients mirror this 1 MB cap to model a well-behaved
	// client). 1 MB is ample for POC uplink messages.
	c.SetReadLimit(1 << 20) // 1 MB

	// Reconnect handling (Phase 7): a client connecting within the disconnect-
	// grace window clears the grace deadline and resumes the session. The
	// per-connection goroutines are bound to the session's lifecycle context
	// (sess.Context()), NOT a fresh context.Background(), so Manager.Close
	// cancels them all at teardown. The per-connection cancel here only ends
	// THIS connection's read/write goroutines on disconnect; the session
	// context outlives it until Close (or the sweeper) tears the session down.
	sess.ClearGraceDeadline()
	ctx, cancel := context.WithCancel(sess.Context())
	defer cancel()

	applog.Event(s.log, "client_connected", slog.String("session_id", id))

	// Advertise capabilities BEFORE the status message (XPORT-05, T1/WIRE-03): the
	// client learns which wire formats this server offers (binary + base64 always;
	// tile always — the pipeline is pure-Go; webrtc when cfg.WebRTC.Enabled —
	// RTC-04) and may select one via select_transport. Enqueued first so it is the
	// first frame on connect. WebRTC is suppressed when the tile transport is
	// forced: tile IS the chosen path this phase and the video-mode handoff is
	// Phase 24 (ADAPT-01), so advertising webrtc alongside forced tile would let
	// the video path steal the screen from the tile compositor.
	// --insecure (DOM-ONLY kiosk profile): advertise NO non-DOM transport, so the
	// client has no pixel mode to select and the session commits to DOM (there is
	// no fallback path). Otherwise the pixel caps are advertised as before (a DOM
	// session still lists them — the client ignores them, but the hybrid fallback
	// can swap to ws-binary). pixelCaps is the single gate.
	pixelCaps := !s.cfg.Insecure
	sess.Send(caps{
		Type:      "caps",
		Binary:    pixelCaps,
		Base64:    pixelCaps,
		Tile:      pixelCaps,
		WebRTC:    pixelCaps && s.cfg.WebRTC.Enabled && s.cfg.Streaming.Transport != "tile",
		Clipboard: s.cfg.ClipboardEffective(),
		// DOM transport (forced only, opt-in): advertised
		// when the operator selected --transport dom and the session has a page.
		Dom: s.cfg.Streaming.Transport == "dom" && sess.Page != nil,
		// LOAD-01 (Phase 36): advertise payload-only dom_snapshot compression for
		// the dom transport when the operator left it on. A domDeflate-capable
		// client acks via select_transport{mode:"dom",domDeflate:true}; only then
		// does the producer compress. Meaningful only alongside Dom (the client
		// reads it inside the dom rung); harmless when Dom is false.
		DomDeflate: s.cfg.Streaming.Transport == "dom" && s.cfg.Streaming.DomDeflate,
	})

	// Resolve the active screencast Sink from the negotiated transport mode (T3),
	// BEFORE stream.Start so its base64-fallback default never overrides a forced
	// mode. ws-binary and tile are forced from connect; auto and ws-base64 both
	// start on base64 (the safe, always-working default) — auto upgrades to binary
	// only when the client proves it can decode via select_transport (readLoop).
	// On a reconnect this re-establishes the sink so a new client re-negotiates
	// from scratch. The atomic SetSink is race-safe against the frame producer.
	//
	// tile (v4.0) is the coexisting dirty-tile transport: forced from connect, it
	// pairs with the CAP-01 near-lossless capture in stream.Start and (Phase 23)
	// packs each frame's changed tiles into one FrameEnvelope the client composites.
	var tileSink *tile.Sink
	switch s.cfg.Streaming.Transport {
	case "ws-binary":
		sess.SetSink(stream.NewWSBinarySink(sess))
	case "tile":
		tileSink = s.newTileSink(sess)
		sess.SetSink(tileSink)
	case "dom":
		// Opt-in DOM transport (--transport dom): NO pixel
		// Sink. The DOM producer (dom.Start, below) is a DISTINCT, ADDITIVE-ONLY
		// producer that enqueues rrweb snapshots/mutations directly onto the
		// transport-agnostic mailbox; it does NOT implement FrameSink and does NOT
		// drive the CDP screencast, so the pixel transports are untouched.
		//
		// LOAD-01 (Phase 36): reset the per-session negotiated-deflate flag to
		// false for THIS (re)connect. The producer sends uncompressed until this
		// connection's client acks caps.domDeflate (readLoop), so an old client is
		// never sent an un-inflatable payload, and a reconnect's immediate Resync
		// snapshot goes uncompressed (safe for any client) until the new client
		// re-acks. Runs before dom.Start / dom.Resync below.
		dom.SetDeflateNegotiated(id, false)
	default:
		sess.SetSink(stream.NewWSBase64Sink(sess))
	}

	// Enqueue the connect status BEFORE the pump starts, so it is the first
	// frame the client receives (SPEC §13.1).
	sess.Send(statusMessage{Type: "status", State: "connected"})

	// The write pump is the ONLY goroutine that ever writes this connection.
	pumpDone := make(chan struct{})
	go func() {
		defer close(pumpDone)
		s.writePump(ctx, c, sess)
	}()

	// Start the CDP screencast now that a client is watching. Frames flow to the
	// session's latest-wins mailbox, which the pump above drains alongside control
	// messages (single writer preserved). The stop func is stored on the session
	// and invoked by Manager.Close before the browser is killed (Pitfall 2). A
	// start failure is logged but non-fatal: control/navigation still work.
	// firstResize is closed by readLoop when the client's first viewport (resize)
	// is applied, so the kiosk navigation below waits for the real window size
	// instead of loading at the default viewport (the wrong-size-until-resize bug).
	// Per-connection (reconnect gets a fresh channel).
	firstResize := make(chan struct{})
	if sess.Page != nil {
		// Start the screencast on about:blank (the page's initial state), THEN
		// navigate to the start URL (kiosk mode, SPEC §2). Starting the cast
		// before navigation ensures the frame-ack loop is running when the
		// navigation triggers repaints — frames flow from the first paint.
		domFirstConnect := false
		if s.cfg.Streaming.Transport == "dom" {
			// Opt-in DOM producer: inject rrweb-record and
			// stream serialized DOM + mutations onto the mailbox INSTEAD of the CDP
			// screencast (ADDITIVE-ONLY — the pixel path is unchanged). Reuses the
			// SetStreamStop teardown seam (invoked by Manager.Close before the
			// browser is killed, exactly like the screencast + copy-hook stops).
			// Reconnect-safe: the DOM producer outlives a WS disconnect (grace
			// window), so a reload reconnects to a still-running producer. Force a
			// fresh FullSnapshot to the new client through the WARM binding (Resync
			// resets the REL-01 dedup + re-runs the in-page recorder) rather than
			// re-injecting — a re-Expose races the fresh binding's event listener
			// against the immediate snapshot and loses it (blank mirror). Only the
			// first connect starts the producer + registers its teardown stop.
			if dom.FellBackToPixel(id) {
				// HYBRID-02: this session already swapped DOM→pixel on a NO-GO
				// detection; a reconnect RESUMES on the pixel transport (never
				// re-injects a DOM producer onto the NO-GO content). Set the
				// ws-binary sink + screencast (like a fresh pixel connect) and tell
				// the reconnected client to show the canvas.
				sess.SetSink(stream.NewWSBinarySink(sess))
				if stop, err := stream.Start(sess.Page, sess, s.cfg, s.log); err != nil {
					s.log.Error("dom fallback screencast start failed", slog.String("session_id", id), slog.String("err", err.Error()))
				} else {
					sess.SetStreamStop(func() { stop(); dom.ForgetFellBack(id) })
				}
				sess.Send(hybridFallbackMsg{Type: "transport_fallback", To: "ws-binary", Reason: "reconnect"})
			} else if !dom.Resync(sess) {
				domFirstConnect = true
				if stop, stats, err := dom.Start(sess.Page, sess, s.cfg, s.log); err != nil {
					s.log.Error("dom producer start failed", slog.String("session_id", id), slog.String("err", err.Error()))
				} else {
					dom.RegisterStats(sess.ID, stats)
					sess.SetStreamStop(stop)
					// HYBRID-01/02/03: start the per-connection NO-GO detector that
					// transparently swaps DOM→pixel if this page hits a structural wall.
					s.startHybridDetector(ctx, sess, sess.Page)
				}
			} else {
				// Reconnect to a warm DOM producer: (re)start the NO-GO detector for
				// THIS connection (the prior connection's detector ended with its ctx).
				s.startHybridDetector(ctx, sess, sess.Page)
			}
		} else if stop, err := stream.Start(sess.Page, sess, s.cfg, s.log); err != nil {
			s.log.Error("screencast start failed", slog.String("session_id", id), slog.String("err", err.Error()))
		} else {
			sess.SetStreamStop(stop)
		}
		// Kiosk navigation (default https://www.bbc.com). DEFERRED until the
		// client's first viewport (resize) is applied so the page lays out at the
		// real window size from the FIRST paint. Runs on every PIXEL connect. For
		// the DOM transport it runs ONLY on the first connect: a reconnect reuses
		// the already-loaded page (dom.Resync re-syncs the new client to it), so
		// re-navigating would reload the page and the resync would capture the
		// blank transitional state as the client's FIRST snapshot — which rrweb
		// liveMode will not rebuild away from (a permanently blank reloaded mirror).
		domReconnect := s.cfg.Streaming.Transport == "dom" && !domFirstConnect
		if s.cfg.Server.StartURL != "" && s.cfg.Server.StartURL != "about:blank" && !domReconnect {
			const connectNavResizeGrace = 750 * time.Millisecond
			go func() {
				select {
				case <-firstResize:
				case <-time.After(connectNavResizeGrace):
				case <-ctx.Done():
					return
				}
				s.navigateWithWatchdog(sess, id, s.cfg.Server.StartURL)
			}()
		}
	}

	// Read loop owns reading; it returns when the client closes or errors. The
	// per-connection WebRTC signaler (Phase 13) is created here so its lifetime
	// matches the connection; readLoop dispatches offer/answer/ice to it.
	sig := newWebRTCSignaler(s, sess)

	// Adaptive video-mode detector (Phase 24, ADAPT-01): on a forced-tile session
	// with WebRTC enabled, run a per-connection detector that hands off to WebRTC
	// on detected video and reverts on settle. Server-INITIATED only (D-01/D-02):
	// it triggers sig.start() directly — never a client select_transport, which
	// readLoop rejects for a forced-tile session. Bound to ctx, so it stops when
	// the connection ends. No-op unless tile is the forced transport (tileSink !=
	// nil) and WebRTC is enabled; when WebRTC is off there is no hand-off to make.
	if tileSink != nil && s.cfg.WebRTC.Enabled {
		s.startVideoModeDetector(ctx, sess, sig, tileSink.RecentChangedAreaFraction)
	}
	s.readLoop(ctx, c, sess, sig, firstResize)

	// Teardown: stop the pump and wait for it to exit (guaranteeing no in-flight
	// write) before the graceful close. We do NOT call mgr.Close here — instead
	// we arm the disconnect-grace window (Phase 7): if no client reconnects
	// within DisconnectGrace the sweeper closes the session; a reconnect in
	// that window clears the deadline and resumes.
	cancel()
	<-pumpDone
	_ = c.Close(websocket.StatusNormalClosure, "session closed")

	// Close this connection's WebRTC engine on disconnect: release its cap slot +
	// goroutines promptly, and prevent a reconnect (which builds a fresh signaler
	// and re-negotiates a NEW Conn) from orphaning this one. Nil-safe/idempotent —
	// Manager.Close's StopWebRTC is then a no-op. The WS/screencast path survives
	// the grace window unchanged; a reconnecting client re-negotiates WebRTC fresh.
	sess.StopWebRTC()

	applog.Event(s.log, "client_disconnected", slog.String("session_id", id))
	if grace := time.Duration(s.cfg.Sessions.DisconnectGrace); grace > 0 {
		sess.SetGraceDeadline(time.Now().Add(grace))
	} else {
		// No grace configured: close immediately (legacy Phase 2 behavior).
		s.mgr.Close(id)
	}
}

// navigateWithWatchdog runs sess.Navigate(url) in its own goroutine — exactly
// the fire-and-forget `go sess.Navigate(url)` it replaces — and races it
// against a timer set to browser.NavTimeout + s.navigateOverrunGrace.
// browser.Navigate already bounds its own CDP work internally (SPEC §7); this
// is a purely OUTER, observational watchdog for the case where that internal
// bound is never reached at all. During UAT a connect-triggered navigate was
// observed stuck showing "navigating" for 7+ minutes while the server emitted
// NOT ONE log line, making the hang invisible to an operator (session.Navigate
// only pushes WS status messages; it never logs). Go cannot force-cancel a
// goroutine blocked inside a foreign call, so this does NOT un-stick
// Navigate — it only guarantees a future hang leaves an operator-visible
// trace instead of a session that silently stops updating forever.
func (s *Server) navigateWithWatchdog(sess *session.Session, sessionID, url string) {
	start := time.Now()
	// Snapshot the navigate budget synchronously here (on the connect goroutine),
	// rather than reading the mutable browser.NavTimeout global from INSIDE the
	// watchdog goroutine below. That goroutine can outlive its spawn by the whole
	// budget, so reading the global there races any concurrent write to NavTimeout
	// — a live config change, or the watchdog tests' t.Cleanup restore (a
	// pre-existing -race data race, surfaced by the Phase-22 -race acceptance run).
	// Capturing it once at spawn kills that race at the root; the value is
	// identical, so behavior is unchanged.
	budget := browser.NavTimeout + s.navigateOverrunGrace
	done := make(chan struct{})
	go func() {
		defer close(done)
		sess.Navigate(url)
	}()
	go func() {
		select {
		case <-done:
		case <-time.After(budget):
			s.log.Warn("connect-time navigate exceeded its timeout budget with no completion; session is likely stuck",
				slog.String("session_id", sessionID),
				slog.String("url", url),
				slog.Duration("elapsed", time.Since(start)))
		}
	}()
}

// writePump is the single-writer goroutine — the ONLY code that ever calls
// c.Write or c.Ping on this connection (the Pitfall 3 single-writer discipline
// and the §14.5 backpressure seam). It selects over three producers — the
// control mailbox (session.Send), the latest-wins screencast frame mailbox
// (session.SendFrameEnvelope), and the ping ticker — and is still the single
// writer: a frame's {meta,payload} pair goes out back-to-back in ONE select
// case (MessageText meta, then MessageBinary payload when present), no write
// interleaved. Frames use the latest-wins channel, so a slow socket drops stale
// frames without ever blocking
// or starving control. It exits on context cancellation or the first write/ping
// error.
func (s *Server) writePump(ctx context.Context, c *websocket.Conn, sess *session.Session) {
	ticker := time.NewTicker(s.pingInterval)
	defer ticker.Stop()

	out := sess.Outbound()
	frames := sess.Frames()
	for {
		select {
		case <-ctx.Done():
			return
		case data := <-out:
			wctx, wcancel := context.WithTimeout(ctx, s.writeTimeout)
			err := c.Write(wctx, websocket.MessageText, data)
			wcancel()
			if err != nil {
				return
			}
		case env := <-frames:
			// Single-writer dual-write (XPORT-04): the {meta,payload} pair goes
			// out back-to-back within THIS one select case — MessageText meta then,
			// if present, MessageBinary payload — no other write interleaved. The
			// mailbox drops the pair atomically, so a client never sees a lone
			// meta. Base64 mode leaves Payload nil → exactly one text write (the
			// pre-Phase-9 behavior). Both writes are timed as one delivered frame.
			writeStart := time.Now()
			mctx, mcancel := context.WithTimeout(ctx, s.writeTimeout)
			err := c.Write(mctx, websocket.MessageText, env.Meta)
			mcancel()
			if err != nil {
				return
			}
			if env.Payload != nil {
				bctx, bcancel := context.WithTimeout(ctx, s.writeTimeout)
				err = c.Write(bctx, websocket.MessageBinary, env.Payload)
				bcancel()
				if err != nil {
					return
				}
			}
			sendNS := time.Since(writeStart).Nanoseconds()
			// One delivered frame per pair (PERF-01/02): recorded only after both
			// writes succeed, counting both writes' bytes for bandwidth. This pump
			// stays the single writer — timing only, no new writer.
			sess.Metrics().RecordSent(len(env.Meta)+len(env.Payload), sendNS)
		case <-ticker.C:
			pctx, pcancel := context.WithTimeout(ctx, s.pingTimeout)
			err := c.Ping(pctx)
			pcancel()
			if err != nil {
				return
			}
		}
	}
}

// controlMessage is the decoded envelope for the SPEC §12 client→server control
// messages this phase dispatches: navigation commands (navigate/back/forward/
// reload/stop/close_session, §12.1/§12.10) and Phase 5 input events
// (mouse_move/mouse_down/mouse_up/wheel/key_down/key_up/insert_text/resize,
// §12.2-§12.5). Unknown types are logged and ignored.
type controlMessage struct {
	Type string `json:"type"`
	URL  string `json:"url"`

	// Mouse (§12.2). X/Y are CSS pixels in the remote viewport.
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Button     string  `json:"button"`
	ClickCount int     `json:"click_count"`

	// Wheel (§12.2). CSS-pixel deltas.
	DeltaX float64 `json:"delta_x"`
	DeltaY float64 `json:"delta_y"`

	// Keyboard (§12.3/§12.4). Key is the DOM key, Code the DOM code.
	Key   string `json:"key"`
	Code  string `json:"code"`
	Ctrl  bool   `json:"ctrl"`
	Alt   bool   `json:"alt"`
	Shift bool   `json:"shift"`
	Meta  bool   `json:"meta"`
	Text  string `json:"text"`

	// Resize (§12.5). DeviceScaleFactor is pinned to 1 by the dispatcher.
	Width             int     `json:"width"`
	Height            int     `json:"height"`
	DeviceScaleFactor float64 `json:"device_scale_factor"`

	// Transport selection (§11 / XPORT-05). Mode is the client's requested wire
	// format on a select_transport message ("ws-binary" or "ws-base64"). An
	// unrecognized value is tolerated (forward-compat) — see selectTransport.
	Mode string `json:"mode"`
	// DomDeflate is the client's LOAD-01 ack on a select_transport{mode:"dom"}: it
	// reports whether the client can inflate a "deflate-raw" dom_snapshot payload
	// (it feature-detected DecompressionStream). Only read for mode=="dom"; an old
	// client omits it (defaults false → the server sends uncompressed).
	DomDeflate bool `json:"domDeflate"`

	// WebRTC signaling (§11 / RTC-04). SDP carries the offer/answer body;
	// Candidate is one trickle ICE candidate (opaque RTCIceCandidateInit JSON)
	// on a webrtc_ice message. Additive to the forward-compatible envelope.
	SDP       string          `json:"sdp"`
	Candidate json.RawMessage `json:"candidate"`
}

// clipboardMaxBytes is the hard clipboard payload cap (CLIP-02), enforced on the
// inbound clipboard_paste text server-side (a conformant client enforces the same
// cap before send). 256 KiB: ample for real text pastes and comfortably within
// the 1 MiB uplink SetReadLimit(1<<20) even after JSON string escaping. The
// Phase-28 clipboard_content copy push obeys the same cap (internal/session's
// clipboardMaxBytes mirrors this value); NORM-01 (Phase 29) makes any truncation
// rune-safe.
const clipboardMaxBytes = 256 << 10 // 256 KiB

// readLoop is the single reader. It decodes each inbound control message and
// dispatches navigation/history commands to the session (which drives the page
// and emits url/title/status/navigation_error via the write pump). It never
// writes the connection. A dead peer is detected by the pump's ping failing,
// which cancels the context and unblocks this Read.
//
// Navigation commands run in their own goroutine so a slow navigation cannot
// block the read loop from processing a subsequent stop/close_session. session
// methods are safe to call concurrently and no-op after Close.
func (s *Server) readLoop(ctx context.Context, c *websocket.Conn, sess *session.Session, sig *webrtcSignaler, firstResize chan struct{}) {
	// resizeSignaled closes firstResize at most once — on the client's first
	// applied resize — to unblock the deferred kiosk navigation (handleWS) so the
	// page lays out at the real window size from its first paint.
	resizeSignaled := false
	// DOS-02: per-connection NON-BLOCKING token-bucket limiter for the client-driven
	// dom_resnapshot -> dom.Resync recovery path (the "dom_resnapshot" case below).
	// Refills one token per resnapshot interval (or the 5s default). Cheap + inert
	// unless the client sends dom_resnapshot (a pixel transport never does).
	resnapRefill := time.Duration(s.cfg.Streaming.DomResnapshotInterval)
	if resnapRefill <= 0 {
		resnapRefill = defaultDomResnapshotRefill
	}
	resnapLimiter := newResnapshotLimiter(s.cfg.Streaming.DomResnapshotBurst, resnapRefill)
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			continue
		}
		var msg controlMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			s.log.Debug("ws control decode failed",
				slog.String("session_id", sess.ID),
				slog.String("err", err.Error()))
			continue
		}
		switch msg.Type {
		case "navigate":
			go sess.Navigate(msg.URL)
		case "back":
			go sess.Back()
		case "forward":
			go sess.Forward()
		case "reload":
			go sess.Reload()
		case "stop":
			go sess.Stop()
		case "close_session":
			applog.Event(s.log, "session_close_requested", slog.String("session_id", sess.ID))
			return
		case "mouse_move", "mouse_down", "mouse_up", "wheel",
			"key_down", "key_up", "insert_text", "resize":
			// Phase 5 input (§12.2-§12.5). Dispatch in this goroutine: each
			// CDP call is fast and synchronous relative to the read loop, and
			// ordering must be preserved (a mouse_up must follow its
			// mouse_down in arrival order). Input never writes the WS conn,
			// so the single-writer invariant holds. sess.Input is a no-op
			// after Close and nil-safe on a missing page.
			ev := input.Event{
				Type:              msg.Type,
				X:                 msg.X,
				Y:                 msg.Y,
				Button:            msg.Button,
				ClickCount:        msg.ClickCount,
				DeltaX:            msg.DeltaX,
				DeltaY:            msg.DeltaY,
				Key:               msg.Key,
				Code:              msg.Code,
				Ctrl:              msg.Ctrl,
				Alt:               msg.Alt,
				Shift:             msg.Shift,
				Meta:              msg.Meta,
				Text:              msg.Text,
				Width:             msg.Width,
				Height:            msg.Height,
				DeviceScaleFactor: msg.DeviceScaleFactor,
			}
			if err := sess.Input(ev); err != nil {
				s.log.Debug("ws input dispatch failed",
					slog.String("session_id", sess.ID),
					slog.String("msg_type", msg.Type),
					slog.String("err", err.Error()))
			}
			// Unblock the deferred kiosk navigation once the first viewport lands.
			if msg.Type == "resize" && !resizeSignaled && firstResize != nil {
				resizeSignaled = true
				close(firstResize)
			}
		case "clipboard_paste":
			// Local->remote paste. Server-side payload bound (CLIP-02), defensive
			// against a client that ignores the same cap: an over-cap paste is DROPPED
			// (never truncated into a partial secret, never wedges the socket — the
			// whole message already fits SetReadLimit(1<<20)). Neither dispatch path
			// below writes the WS conn (read-side only), so the single-writer
			// invariant #1 holds.
			if len(msg.Text) > clipboardMaxBytes {
				s.log.Debug("clipboard_paste dropped: over payload cap",
					slog.String("session_id", sess.ID),
					slog.Int("len", len(msg.Text)),
					slog.Int("cap", clipboardMaxBytes))
				break
			}
			pasteText := msg.Text
			// DOM transport paste works under EITHER isolation. When clipboard is not
			// effective (the default shared isolation), route the text through
			// insert_text (CDP Input.insertText into the server page's focused field):
			// it touches NO per-process clipboard buffer, so nothing leaks across
			// sessions (INV-07 holds) and no --isolation process is required. Trade-off
			// vs the process path: the target's own `paste` event does not fire
			// isTrusted (a plain typed insertion). insert_text is one fast CDP call, so
			// (unlike the seed->Ctrl+V round-trip) it is safe inline on the read loop;
			// sess.Input is a no-op on a closed/nil-page session.
			if s.cfg.Streaming.Transport == "dom" && !s.cfg.ClipboardEffective() {
				if err := sess.Input(input.Event{Type: "insert_text", Text: pasteText}); err != nil {
					s.log.Debug("ws dom clipboard paste (insert_text) failed",
						slog.String("session_id", sess.ID),
						slog.String("err", err.Error()))
				}
				break
			}
			// Effective-clipboard path (process isolation, incl. DOM+process): grant +
			// seed + a REAL dedicated Ctrl+V so the site's own paste handler fires
			// isTrusted. Dispatched OFF the read loop because that CDP round-trip can be
			// slow on a heavy page; it never writes the socket, so invariant #1 holds,
			// and ClipboardPaste bounds itself with clipboardPasteTimeout. Gated on
			// effective-clipboard: the DOM+shared case is handled above, so this gate
			// now only drops an ineffective PIXEL-transport paste (INV-07).
			if !s.cfg.ClipboardEffective() {
				s.log.Debug("clipboard_paste ignored: clipboard not effective (needs clipboard.enabled && browser.isolation=process)",
					slog.String("session_id", sess.ID))
				break
			}
			go func() {
				if err := sess.ClipboardPaste(pasteText); err != nil {
					s.log.Debug("ws clipboard paste dispatch failed",
						slog.String("session_id", sess.ID),
						slog.String("err", err.Error()))
				}
			}()
		case "select_transport":
			// Wire-format selection (T3 / RTC-04). "webrtc" opts into the
			// negotiated WebRTC path (server-offer, Phase 13); other modes swap
			// the WS sink. start() is fast (build PC + create offer + enqueue)
			// and control-plane only (no direct WS write), so it stays inline
			// like input — single-writer invariant preserved.
			if msg.Mode == "webrtc" {
				// D-02: on a forced-tile session the video path is SERVER-DRIVEN
				// only (the Phase-24 detector triggers it on detected video). A
				// client must NOT be able to manually steal the screen to video, so
				// its select_transport{webrtc} is rejected here — the tile session
				// stays on tile until the server-side detector decides otherwise.
				if s.cfg.Streaming.Transport == "tile" {
					s.log.Debug("select_transport webrtc ignored on forced-tile session (server-driven only, D-02)",
						slog.String("session_id", sess.ID))
				} else {
					sig.start()
				}
			} else if msg.Mode == "dom" {
				// LOAD-01 (Phase 36): the dom client's caps.domDeflate ack. No sink
				// swap (dom is a forced, pixel-exclusive transport with no Sink) —
				// this only records whether the client can inflate a "deflate-raw"
				// dom_snapshot payload, which the producer gates payload compression
				// on. An old client never sends this → the flag stays false (reset
				// on connect) → uncompressed (INV-11 backward-compat).
				dom.SetDeflateNegotiated(sess.ID, msg.DomDeflate)
				s.log.Debug("dom transport deflate negotiated",
					slog.String("session_id", sess.ID), slog.Bool("domDeflate", msg.DomDeflate))
			} else {
				s.selectTransport(sess, msg.Mode)
			}
		case "webrtc_answer":
			sig.onAnswer(msg.SDP)
		case "webrtc_ice":
			sig.onRemoteICE(msg.Candidate)
		case "dom_resnapshot":
			// REL-05 (Phase 38): the DOM client's BOUNDED drift-recovery request.
			// On a client-side rrweb drift-throw (addEvent throws — the #1414
			// desync signature) the dom client asks — debounced + capped, so an
			// adversarial continuously-drifting page cannot storm this — for a
			// fresh FullSnapshot. Reuse the SHIPPED reconnect recovery path:
			// dom.Resync re-syncs the mirror through the WARM binding (resets the
			// REL-01 dedup + re-runs the in-page recorder). It is the event-driven
			// complement to the time-driven periodic re-snapshot (REL-01, 5s) —
			// it heals faster than waiting up to a full interval. A session with
			// no live DOM producer (a pixel transport, or a producer-less/nil-page
			// session) is a safe no-op: Resync returns false and nothing runs, so
			// this is additive + forward-compatible and never touches a pixel path
			// (INV-11). Control-plane only (no WS write), so the single-writer
			// invariant holds.
			// DOS-02 (SEC-v6.1-2): gate the Resync on the per-connection NON-BLOCKING
			// limiter. The Phase-38 debounce is CLIENT-side (untrusted); a hostile
			// client can bypass it and spam dom_resnapshot to storm expensive full
			// re-snapshots (the §22 PLI-flood analog). Over-budget → DROP the Resync
			// (debug-log) and keep reading; the limiter NEVER blocks/sleeps the
			// readLoop, which also serves select_transport/input/resize/webrtc-
			// signaling (a blocking limiter would self-DoS all control+input under
			// flood, red-team F7). The legit REL-05 bounded/debounced recovery stays
			// well under the burst so a real client is never limited.
			if !resnapLimiter.allow() {
				s.log.Debug("dom_resnapshot rate-limited; dropped (DOS-02)",
					slog.String("session_id", sess.ID))
				continue
			}
			if dom.Resync(sess) {
				s.log.Debug("dom drift recovery re-snapshot",
					slog.String("session_id", sess.ID))
			}
		default:
			s.log.Debug("ws control ignored",
				slog.String("session_id", sess.ID),
				slog.String("msg_type", msg.Type))
		}
	}
}

// selectTransport applies a client's select_transport wire-format request (T3)
// by swapping the session's active Sink through sess.SetSink — an atomic store,
// so the swap is race-safe against the screencast producer that loads the Sink
// per frame (acceptance #4). It honors the forward-compatible-handshake
// discipline:
//
//   - A forced transport mode (config ws-base64 or ws-binary) pins the wire
//     format at connect and IGNORES any select — the operator's choice wins.
//   - In auto mode the server starts on base64 and upgrades to binary only on an
//     explicit select_transport: ws-binary (the client proving it can decode),
//     and honors a downgrade back to ws-base64.
//   - An unrecognized mode is ignored (the session keeps its current Sink —
//     base64 by default), so a future peer selecting a mode this server does not
//     offer degrades to the working fallback instead of hard-failing; no protocol
//     bump is needed to add modes later.
func (s *Server) selectTransport(sess *session.Session, mode string) {
	if s.cfg.Streaming.Transport != "auto" {
		s.log.Debug("select_transport ignored (transport forced by config)",
			slog.String("session_id", sess.ID),
			slog.String("configured", s.cfg.Streaming.Transport),
			slog.String("requested", mode))
		return
	}
	switch mode {
	case "ws-binary":
		sess.SetSink(stream.NewWSBinarySink(sess))
		s.log.Debug("transport switched to ws-binary", slog.String("session_id", sess.ID))
	case "ws-base64":
		sess.SetSink(stream.NewWSBase64Sink(sess))
		s.log.Debug("transport switched to ws-base64", slog.String("session_id", sess.ID))
	case "tile":
		// Client opted into the dirty-tile transport (WIRE-03). Only reachable in
		// auto mode (forced modes returned above); the tile Sink packs each frame's
		// changed tiles into one FrameEnvelope the client compositor renders.
		sess.SetSink(s.newTileSink(sess))
		s.log.Debug("transport switched to tile", slog.String("session_id", sess.ID))
	default:
		s.log.Debug("select_transport unknown mode ignored (stays on current sink)",
			slog.String("session_id", sess.ID),
			slog.String("requested", mode))
	}
}

// newTileSink builds the tile-transport Sink from the operator's config: the
// per-tile lossy encoder (TILE-04) and the periodic full-tile refresh cadence
// (WIRE-05, RefreshFrames/RefreshInterval). Shared by the connect-time forced-
// tile install and the auto-mode select_transport:tile path so both honor the
// same config.
func (s *Server) newTileSink(sess *session.Session) *tile.Sink {
	return tile.NewSink(sess, s.log, tile.Options{
		LossyWebP:       s.cfg.Streaming.TileLossyFormat == "webp",
		RefreshFrames:   s.cfg.Streaming.TileRefreshFrames,
		RefreshInterval: time.Duration(s.cfg.Streaming.TileRefreshInterval),
	})
}
