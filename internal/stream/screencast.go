// Package stream owns GlassGate's CDP screencast pipeline: it turns a live Rod
// page into a flow of base64-JPEG frames delivered to a session's write pump.
//
// The pipeline is built around the two halves of CDP screencast flow control
// (research/PITFALLS Pitfall 2 / SPEC §9, §14.5):
//
//   - MANDATORY ack: Chromium will not emit frame N+1 until frame N is
//     acknowledged, so every received Page.screencastFrame is acked FIRST, before
//     anything else in the handler. Omitting it stalls the stream at ~1 frame.
//   - Bounded, non-blocking delivery: frames are handed to the session's active
//     Sink (Phase 9), which enqueues onto the 1-slot latest-wins mailbox
//     (session.SendFrameEnvelope), so a slow socket only ever drops stale frames
//     and never blocks the CDP event loop or OOMs the process.
//
// One goroutine per session owns the CDP event loop (page.EachEvent); the ack
// and the mailbox swap both happen inside that single callback.
package stream

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/codec"
	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// nativeFPS is Chromium's approximate un-throttled screencast rate. The FPS cap
// is applied at the source by asking Chromium to emit only every n-th frame,
// where n ≈ nativeFPS / MaxFPS.
const nativeFPS = 60

// everyNthFrame derives Chromium's EveryNthFrame throttle from the configured
// MaxFPS: at ~60fps native, skipping to every n-th frame approximates the cap.
// It never returns < 1 (0 or negative MaxFPS means "no throttle": every frame).
func everyNthFrame(maxFPS int) int {
	if maxFPS <= 0 {
		return 1
	}
	return max(1, nativeFPS/maxFPS)
}

// Start begins a CDP screencast on page and streams its frames to sess as base64
// JPEG (SPEC §11 Option A). It caps the frame rate at cfg.Streaming.MaxFPS via
// EveryNthFrame and JPEG quality at cfg.Streaming.Quality, subscribes to
// Page.screencastFrame in a dedicated goroutine that ACKS every frame FIRST
// (Pitfall 2) then hands it to the session's latest-wins mailbox, and returns a
// stop function that unsubscribes and issues Page.stopScreencast.
//
// The returned stop is idempotent and safe to call once the session is closing;
// it must run before the browser page is torn down. A nil page yields a no-op
// stop and no error (the caller need not special-case a session without a page).
func Start(page *rod.Page, sess *session.Session, cfg config.Config, log *slog.Logger) (func(), error) {
	if page == nil {
		return func() {}, nil
	}

	// Resolve the configured frame codec once (CODEC-01): "jpeg" is an identity
	// passthrough (render hot path unchanged); "webp" transcodes via cgo libwebp.
	// The codec set is validated at config load, so a miss here is a build/config
	// mismatch — fail loud rather than silently stream the wrong format.
	frameCodec, ok := codec.Lookup(cfg.Streaming.Format)
	if !ok {
		return nil, fmt.Errorf("stream: frame codec %q unavailable in this build", cfg.Streaming.Format)
	}

	// CAP-01 capture coupling: when the tile transport is the active transport,
	// the screencast captures NEAR-LOSSLESS (png, or jpeg at ~q95) so the tile
	// Sink's <=256-colour classifier + lossless PNG path see crisp pixels — a
	// q70-precompressed capture recovers no crispness and misroutes text to
	// lossy. WS-base64/WS-binary/WebRTC capture is UNCHANGED (q70 jpeg). The
	// whole-frame codec.Transform is NOT used in tile mode: the tile Sink owns
	// per-tile (re)encode, so the raw near-lossless CDP bytes are handed to it
	// verbatim with their true format label. Resolved here from the configured
	// transport (the common connect-time path); a live runtime swap TO tile on an
	// already-running screencast would need a restart with this format (a
	// Phase-24 concern, not this path).
	tileMode := cfg.Streaming.Transport == "tile"

	// Omit EveryNthFrame (set to nil = emit on every repaint). With EveryNthFrame>1
	// a static page (e.g. example.com) repaints once on load then stops — the Nth-
	// frame throttle skips that single repaint and NO frames are emitted, which
	// breaks the POC for any non-animated page. Instead, emit on every compositor
	// repaint and cap throughput with a time-based rate limiter below (MaxFPS).
	// The 1-slot latest-wins mailbox + the WS write rate naturally bound output.
	quality := cfg.Streaming.Quality
	var start proto.PageStartScreencast
	tileCaptureLabel := "jpeg"
	switch {
	case tileMode && cfg.Streaming.TileCaptureFormat == "png":
		// PNG capture is truly lossless (Quality is ignored by CDP for png).
		start = proto.PageStartScreencast{Format: proto.PageStartScreencastFormatPng}
		tileCaptureLabel = "png"
	case tileMode:
		// Near-lossless JPEG capture (the CAP-01 acceptable fallback, ~q95).
		tileQ := cfg.Streaming.TileCaptureQuality
		start = proto.PageStartScreencast{Format: proto.PageStartScreencastFormatJpeg, Quality: &tileQ}
		tileCaptureLabel = "jpeg"
	default:
		start = proto.PageStartScreencast{Format: proto.PageStartScreencastFormatJpeg, Quality: &quality}
	}
	if err := start.Call(page); err != nil {
		return nil, fmt.Errorf("start screencast: %w", err)
	}

	// Use a fresh context (NOT page.GetContext()) for the event subscription.
	// page.GetContext() can return a context tied to a Timeout() call or a
	// goroutine that has exited (the launcher), causing EachEvent to receive no
	// events. A background context with our own cancel is robust against that.
	ctx, cancel := context.WithCancel(context.Background())
	evPage := page.Context(ctx)

	var seq atomic.Uint64
	// Time-based FPS cap: the minimum interval between delivered frames. With
	// EveryNthFrame omitted (every repaint emits), this limiter caps throughput
	// at MaxFPS while still delivering the first frame of a static page. A zero
	// or negative MaxFPS disables the cap.
	var minInterval time.Duration
	if cfg.Streaming.MaxFPS > 0 {
		minInterval = time.Second / time.Duration(cfg.Streaming.MaxFPS)
	}
	var lastSend atomic.Int64 // unixNano of the last delivered frame
	// Default the session's active Sink to Option A / base64 so the existing
	// client renders unchanged (Phase 9 keeps base64 the default; 09-02 may set a
	// WSBinarySink at connect before Start). Never overwrite a sink the server
	// already installed.
	if sess.Sink() == nil {
		sess.SetSink(NewWSBase64Sink(sess))
	}
	wait := evPage.EachEvent(func(e *proto.PageScreencastFrame) {
		// 1) ACK FIRST — mandatory. Without this Chromium stops emitting frames
		//    after the first one (Pitfall 2). A failed ack means the page/session
		//    is going away; stop delivering this frame.
		if err := (proto.PageScreencastFrameAck{SessionID: e.SessionID}.Call(page)); err != nil {
			return
		}

		// Count every acked frame as produced (PERF-01). The ack above means
		// Chromium handed us a real frame; what happens to it after (rate-limit
		// skip, mailbox drop, or delivery) is tracked separately.
		sess.Metrics().RecordProduced()

		// 2) Time-based rate limit: skip this frame if it arrived too soon after
		//    the last delivered one. The first frame always passes (lastSend=0).
		//    Always ack (above) even when skipping, so Chromium keeps emitting.
		if minInterval > 0 {
			now := time.Now().UnixNano()
			last := lastSend.Load()
			if now-last < int64(minInterval) {
				sess.Metrics().RecordDropped() // rate-limit skip is a drop (PERF-02)
				return                         // too soon; the latest-wins mailbox keeps the newest
			}
			lastSend.Store(now)
		}

		// 3) Hand the frame to the session's active Sink (Phase 9 seam). The Sink
		//    marshals the wire form (base64 "frame" text, or frame_meta + binary
		//    JPEG), records the PERF-01 encode metric, and enqueues the resulting
		//    latest-wins envelope — never blocking the CDP event loop (§14.5). It
		//    is loaded per frame so a 09-02 transport swap stays race-safe. The
		//    frame image is at device resolution, so device dims are the canvas
		//    dims; metadata is present for real frames, guard anyway.
		var w, h int
		if e.Metadata != nil {
			w = int(e.Metadata.DeviceWidth)
			h = int(e.Metadata.DeviceHeight)
		}
		// Codec transform (CODEC-01): jpeg = identity passthrough (~0 CPU); webp =
		// decode+encode. Time it so the encode-CPU metric folds the transcode cost.
		// In tile mode the whole-frame codec is BYPASSED — the near-lossless CDP
		// bytes go to the tile Sink verbatim with their true capture-format label
		// (the tile Sink owns per-tile (re)encode); its own SendFrame folds the
		// tiling/hash/classify/encode CPU into the metric.
		var payload []byte
		var format string
		var encodeNS int64
		if tileMode {
			payload, format = e.Data, tileCaptureLabel
		} else {
			tStart := time.Now()
			p, f, err := frameCodec.Transform(e.Data, quality)
			encodeNS = time.Since(tStart).Nanoseconds()
			if err != nil {
				// A per-frame transform failure (e.g. a corrupt CDP JPEG) drops this
				// frame and keeps the stream alive; the next frame is independent.
				sess.Metrics().RecordDropped()
				log.Warn("frame codec transform failed", slog.String("format", cfg.Streaming.Format), slog.Any("err", err))
				return
			}
			payload, format = p, f
		}
		// Cache this frame on the session before delivering it, so a Sink
		// installed later (a transport swap — e.g. WebRTC connecting on a static
		// page that has stopped repainting) is seeded with it via SetSink and the
		// stream never stays blank after the swap (Phase 13).
		sq := seq.Add(1)
		ts := time.Now().UnixMilli()
		sess.CacheFrame(sq, ts, format, w, h, payload, encodeNS)
		sess.Sink().SendFrame(sq, ts, format, w, h, payload, encodeNS)
	}, func(e *proto.PageFrameNavigated) {
		// Main-frame navigation (a link click, form submit, JS redirect, or an
		// explicit navigate command — ALL of them, not just the WS-control ones)
		// replaces the entire visible page at once. Tell the active Sink to make
		// its next frame a full keyframe instead of a delta against the stale
		// pre-navigation reference. This is the actual fix for the live-UAT
		// finding that WebRTC navigation looked blockier / slower-to-settle than
		// the WS JPEG-stills fallback: in the kiosk UI there is no URL bar, so
		// real navigation is almost always a link click that never touches
		// session.Navigate — this CDP event is the only place that path is
		// observable. sess.ForceKeyframe is a no-op for WS sinks (they already
		// send complete independent stills), so this only affects the WebRTC
		// path. Sub-frame (ad/iframe) navigations carry a ParentID and are
		// ignored — they do not replace the whole viewport.
		if e.Frame != nil && e.Frame.ParentID == "" {
			sess.ForceKeyframe()
		}
	})
	go wait()

	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel() // unblocks the EachEvent wait goroutine
			_ = proto.PageStopScreencast{}.Call(page)
		})
	}
	return stop, nil
}
