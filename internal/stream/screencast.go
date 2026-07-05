// Package stream owns GlassGate's CDP screencast pipeline: it turns a live Rod
// page into a flow of base64-JPEG frames delivered to a session's write pump.
//
// The pipeline is built around the two halves of CDP screencast flow control
// (research/PITFALLS Pitfall 2 / SPEC §9, §14.5):
//
//   - MANDATORY ack: Chromium will not emit frame N+1 until frame N is
//     acknowledged, so every received Page.screencastFrame is acked FIRST, before
//     anything else in the handler. Omitting it stalls the stream at ~1 frame.
//   - Bounded, non-blocking delivery: frames are handed to the session's 1-slot
//     latest-wins mailbox (session.SendFrame), so a slow socket only ever drops
//     stale frames and never blocks the CDP event loop or OOMs the process.
//
// One goroutine per session owns the CDP event loop (page.EachEvent); the ack
// and the mailbox swap both happen inside that single callback.
package stream

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
)

// nativeFPS is Chromium's approximate un-throttled screencast rate. The FPS cap
// is applied at the source by asking Chromium to emit only every n-th frame,
// where n ≈ nativeFPS / MaxFPS.
const nativeFPS = 60

// frameMessage is the SPEC §11 Option A frame envelope sent as WebSocket text.
// Data is typed []byte deliberately: rod already base64-DECODES the CDP wire
// string into raw JPEG bytes when it unmarshals PageScreencastFrame, so encoding
// this []byte field back to JSON re-emits it as the base64 the client expects —
// no manual (double) encoding. The client renders it via
// "data:image/jpeg;base64," + data.
type frameMessage struct {
	Type   string `json:"type"`
	Seq    uint64 `json:"seq"`
	Format string `json:"format"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Data   []byte `json:"data"`
}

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

	everyNth := everyNthFrame(cfg.Streaming.MaxFPS)
	quality := cfg.Streaming.Quality
	start := proto.PageStartScreencast{
		Format:        proto.PageStartScreencastFormatJpeg,
		Quality:       &quality,
		EveryNthFrame: &everyNth,
	}
	if err := start.Call(page); err != nil {
		return nil, fmt.Errorf("start screencast: %w", err)
	}

	// A cancelable context derived from the page's own context binds the event
	// subscription's lifetime: stop() cancels it (unblocking EachEvent's wait),
	// and browser teardown cancels the parent too. The ack/stop calls use the
	// original page so an in-flight ack is never cut short by our cancel.
	ctx, cancel := context.WithCancel(page.GetContext())
	evPage := page.Context(ctx)

	var seq atomic.Uint64
	wait := evPage.EachEvent(func(e *proto.PageScreencastFrame) {
		// 1) ACK FIRST — mandatory. Without this Chromium stops emitting frames
		//    after the first one (Pitfall 2). A failed ack means the page/session
		//    is going away; stop delivering this frame.
		if err := (proto.PageScreencastFrameAck{SessionID: e.SessionID}).Call(page); err != nil {
			return
		}

		// 2) Build the Option A frame envelope. The frame image is at device
		//    resolution (no MaxWidth/MaxHeight downscale), so the device dims are
		//    the canvas dims. Metadata is present for real frames; guard anyway.
		var w, h int
		if e.Metadata != nil {
			w = int(e.Metadata.DeviceWidth)
			h = int(e.Metadata.DeviceHeight)
		}
		msg := frameMessage{
			Type:   "frame",
			Seq:    seq.Add(1),
			Format: "jpeg",
			Width:  w,
			Height: h,
			Data:   e.Data,
		}
		b, err := json.Marshal(msg)
		if err != nil {
			log.Warn("screencast frame marshal failed", slog.String("err", err.Error()))
			return
		}

		// 3) Latest-wins hand-off — never blocks the CDP event loop (§14.5).
		sess.SendFrame(b)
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
