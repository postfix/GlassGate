//go:build cgo

package webrtc

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp/codecs"
	pwebrtc "github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media/samplebuilder"

	"github.com/postfix/GlassGate/internal/vp8"
)

// testW/testH are the encoder (and source JPEG) dimensions. The transcode
// requires the decoded JPEG to match them exactly, so every test JPEG is encoded
// at these dims.
const testW, testH = 64, 48

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// testJPEG encodes a solid-color JPEG at the encoder dimensions. Distinct colors
// across frames make a realistic "moving page" for the loopback test.
func testJPEG(t *testing.T, w, h int, col color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: col}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg encode: %v", err)
	}
	return buf.Bytes()
}

// movingJPEGs returns a small palette of distinct bright-color JPEGs (a moving
// page) pre-encoded so a background pusher never touches the *testing.T.
func movingJPEGs(t *testing.T) [][]byte {
	t.Helper()
	palette := []color.Color{
		color.RGBA{R: 220, G: 40, B: 40, A: 255},
		color.RGBA{R: 40, G: 200, B: 60, A: 255},
		color.RGBA{R: 50, G: 90, B: 230, A: 255},
		color.RGBA{R: 230, G: 210, B: 40, A: 255},
	}
	jpegs := make([][]byte, len(palette))
	for i, col := range palette {
		jpegs[i] = testJPEG(t, testW, testH, col)
	}
	return jpegs
}

// isVP8Keyframe reports whether a raw VP8 bitstream frame (as reassembled by the
// samplebuilder, VP8 payload descriptor already stripped) is a keyframe: the
// frame-type P bit (bit 0 of byte 0) is 0 and the 3-byte start code
// {0x9d,0x01,0x2a} sits at bytes 3..5 (RFC 6386 §9.1).
func isVP8Keyframe(data []byte) bool {
	return len(data) >= 6 && data[0]&0x01 == 0 &&
		data[3] == 0x9d && data[4] == 0x01 && data[5] == 0x2a
}

// isBlank reports whether a decoded frame is essentially all-black. It samples a
// grid and checks mean luma, so a solid bright color reads as non-blank and an
// empty/black frame reads as blank.
func isBlank(img image.Image) bool {
	b := img.Bounds()
	if b.Empty() {
		return true
	}
	stepX := b.Dx()/8 + 1
	stepY := b.Dy()/8 + 1
	var sum, n uint64
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, _ := img.At(x, y).RGBA()
			sum += uint64((r + g + bl) / 3 >> 8)
			n++
		}
	}
	return n == 0 || sum/n < 5
}

// recvFrame is one frame observed at the receiver: the raw VP8 sample bytes (for
// keyframe inspection), whether it is a keyframe, and the decoded image (nil if
// the decode failed).
type recvFrame struct {
	data []byte
	key  bool
	img  image.Image
}

// newReceiver builds a plain-default receiver PeerConnection (its default API
// already registers VP8 payload 96) and wires OnTrack -> samplebuilder ->
// vp8.Decode, publishing each reassembled frame on the returned channel. It also
// returns a sendPLI closure that requests a keyframe from the sender via RTCP.
// The PeerConnection is Closed on test cleanup.
func newReceiver(t *testing.T) (pc *pwebrtc.PeerConnection, frames <-chan recvFrame, sendPLI func() error) {
	t.Helper()
	pc, err := pwebrtc.NewPeerConnection(pwebrtc.Configuration{})
	if err != nil {
		t.Fatalf("receiver NewPeerConnection: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })

	ch := make(chan recvFrame, 256)
	var ssrc atomic.Uint32
	pc.OnTrack(func(tr *pwebrtc.TrackRemote, _ *pwebrtc.RTPReceiver) {
		ssrc.Store(uint32(tr.SSRC()))
		sb := samplebuilder.New(10, &codecs.VP8Packet{}, clockRateVP8)
		for {
			pkt, _, err := tr.ReadRTP()
			if err != nil {
				return
			}
			sb.Push(pkt)
			for {
				s := sb.Pop()
				if s == nil {
					break
				}
				fr := recvFrame{data: s.Data, key: isVP8Keyframe(s.Data)}
				if img, derr := vp8.Decode(s.Data); derr == nil {
					fr.img = img
				}
				select {
				case ch <- fr:
				default: // drop if the test isn't draining fast enough
				}
			}
		}
	})

	sendPLI = func() error {
		return pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: ssrc.Load()}})
	}
	return pc, ch, sendPLI
}

// newServerConnWith builds a server Conn at the test dimensions with the given
// keyframe/keepalive cadences (short so tests are fast). Closed on cleanup.
func newServerConnWith(t *testing.T, keyframeInterval, keepalive time.Duration) *Conn {
	t.Helper()
	c, err := New(Options{
		Width:            testW,
		Height:           testH,
		BitrateKbps:      2000,
		FPS:              15,
		Keepalive:        keepalive,
		KeyframeInterval: keyframeInterval,
		Log:              testLogger(),
	}, func() {})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(c.Close)
	return c
}

// newServerConn is the default fast-cadence server Conn.
func newServerConn(t *testing.T) *Conn {
	t.Helper()
	return newServerConnWith(t, 500*time.Millisecond, 200*time.Millisecond)
}

// negotiate runs a full loopback SDP exchange WITHOUT trickle ICE: offerer is the
// server Conn.PC() (sendonly VP8 track), answerer is the receiver (auto-fires
// OnTrack). All in-process on localhost, so gathering completes in well under a
// second.
func negotiate(t *testing.T, offerer, answerer *pwebrtc.PeerConnection) {
	t.Helper()
	offer, err := offerer.CreateOffer(nil)
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}
	if err := offerer.SetLocalDescription(offer); err != nil {
		t.Fatalf("offerer SetLocalDescription: %v", err)
	}
	<-pwebrtc.GatheringCompletePromise(offerer)
	if err := answerer.SetRemoteDescription(*offerer.LocalDescription()); err != nil {
		t.Fatalf("answerer SetRemoteDescription: %v", err)
	}
	answer, err := answerer.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("CreateAnswer: %v", err)
	}
	if err := answerer.SetLocalDescription(answer); err != nil {
		t.Fatalf("answerer SetLocalDescription: %v", err)
	}
	<-pwebrtc.GatheringCompletePromise(answerer)
	if err := offerer.SetRemoteDescription(*answerer.LocalDescription()); err != nil {
		t.Fatalf("offerer SetRemoteDescription: %v", err)
	}
}

// waitConnected polls Conn.Connected until true or a generous deadline (never a
// fixed sleep for correctness). WriteSample is gated on Connected, so tests push
// frames only after this returns.
func waitConnected(t *testing.T, c *Conn) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		if c.Connected() {
			return
		}
		select {
		case <-deadline:
			t.Fatal("Conn did not reach Connected within 5s")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// startPusher feeds jpegs to c in a background loop at interval until the test
// ends; it is stopped and joined via t.Cleanup so no pusher goroutine outlives
// the test (which would pollute the goroutine-leak baseline).
func startPusher(t *testing.T, c *Conn, jpegs [][]byte, interval time.Duration) {
	t.Helper()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tk := time.NewTicker(interval)
		defer tk.Stop()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-tk.C:
				c.PushFrame(jpegs[i%len(jpegs)])
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		wg.Wait()
	})
}

// waitFrame consumes frames until pred is satisfied or timeout elapses.
func waitFrame(t *testing.T, frames <-chan recvFrame, pred func(recvFrame) bool, timeout time.Duration) bool {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case fr := <-frames:
			if pred(fr) {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

// drainFor discards frames for d (used to move past the initial post-connect
// keyframe into steady interframe state).
func drainFor(frames <-chan recvFrame, d time.Duration) {
	deadline := time.After(d)
	for {
		select {
		case <-frames:
		case <-deadline:
			return
		}
	}
}

// TestLoopbackDecodesMovingFrames proves the full pipeline: JPEG in ->
// JPEG->I420->VP8 transcode -> pion track -> receiver reassembly -> VP8 decode.
// The first delivered frame must be the post-connect keyframe, and at least one
// frame must decode to a non-blank image.
func TestLoopbackDecodesMovingFrames(t *testing.T) {
	c := newServerConn(t)
	recvPC, frames, _ := newReceiver(t)
	negotiate(t, c.PC(), recvPC)
	waitConnected(t, c)

	startPusher(t, c, movingJPEGs(t), 50*time.Millisecond)

	deadline := time.After(5 * time.Second)
	var first *recvFrame
	sawNonBlank := false
	for !sawNonBlank {
		select {
		case fr := <-frames:
			if first == nil {
				f := fr
				first = &f
			}
			if fr.img != nil && !isBlank(fr.img) {
				sawNonBlank = true
			}
		case <-deadline:
			t.Fatal("no non-blank frame decoded within 5s")
		}
	}
	if first == nil || !first.key {
		t.Errorf("first delivered frame keyframe = %v, want true (first post-connect frame is a keyframe)",
			first != nil && first.key)
	}
}

// TestKeepaliveStaticPage proves the idle-keepalive re-encode: after a single
// push the source goes idle, yet the receiver keeps decoding frames, because the
// keepalive ticker re-encodes the last frame so a static page's RTP flow stays
// alive.
func TestKeepaliveStaticPage(t *testing.T) {
	c := newServerConn(t)
	recvPC, frames, _ := newReceiver(t)
	negotiate(t, c.PC(), recvPC)
	waitConnected(t, c)

	// One push, then go idle forever.
	c.PushFrame(testJPEG(t, testW, testH, color.RGBA{R: 200, G: 60, B: 60, A: 255}))

	// Drain the frames from the single push plus the first keepalive ticks, then
	// mark the idle boundary.
	drainFor(frames, 600*time.Millisecond)

	// After the source is idle, keepalive re-encodes must keep frames flowing.
	got := 0
	window := time.After(1 * time.Second)
collect:
	for {
		select {
		case fr := <-frames:
			if fr.img != nil {
				got++
			}
		case <-window:
			break collect
		}
	}
	if got == 0 {
		t.Fatal("no frames decoded after the source went idle; keepalive re-encode not working")
	}
}

// TestForcedPLIYieldsKeyframe proves an RTCP PLI from the receiver forces a
// keyframe. KeyframeInterval is set long (30s) so no periodic keyframe can mask
// the PLI-driven one: after the initial keyframe + interframe steady state, the
// only subsequent keyframe is the PLI response.
func TestForcedPLIYieldsKeyframe(t *testing.T) {
	c := newServerConnWith(t, 30*time.Second, 200*time.Millisecond)
	recvPC, frames, sendPLI := newReceiver(t)
	negotiate(t, c.PC(), recvPC)
	waitConnected(t, c)

	startPusher(t, c, movingJPEGs(t), 50*time.Millisecond)

	// Reach steady state: consume the initial post-connect keyframe, then drain
	// interframes so the next keyframe we see can only be PLI-driven.
	if !waitFrame(t, frames, func(fr recvFrame) bool { return fr.key }, 5*time.Second) {
		t.Fatal("never saw the initial post-connect keyframe")
	}
	drainFor(frames, 400*time.Millisecond)

	if err := sendPLI(); err != nil {
		t.Fatalf("WriteRTCP PLI: %v", err)
	}
	if !waitFrame(t, frames, func(fr recvFrame) bool { return fr.key }, 5*time.Second) {
		t.Fatal("no keyframe decoded after PLI within 5s")
	}
}

// TestWriteSampleGatedBeforeConnected proves pushing frames BEFORE negotiation is
// safe: emit() is gated on Connected, so pre-connect pushes neither panic nor
// deliver frames; after negotiation frames flow normally.
func TestWriteSampleGatedBeforeConnected(t *testing.T) {
	c := newServerConn(t)
	recvPC, frames, _ := newReceiver(t)

	// Push before any negotiation — must be a safe no-op.
	pre := testJPEG(t, testW, testH, color.RGBA{R: 100, G: 100, B: 100, A: 255})
	for range 5 {
		c.PushFrame(pre)
		time.Sleep(20 * time.Millisecond)
	}
	if c.Connected() {
		t.Fatal("Conn reports Connected before negotiation")
	}
	select {
	case fr := <-frames:
		t.Fatalf("received a frame before negotiation (key=%v), want none", fr.key)
	case <-time.After(200 * time.Millisecond):
	}

	// Now negotiate: frames must flow.
	negotiate(t, c.PC(), recvPC)
	waitConnected(t, c)
	startPusher(t, c, movingJPEGs(t), 50*time.Millisecond)
	if !waitFrame(t, frames, func(fr recvFrame) bool { return fr.img != nil && !isBlank(fr.img) }, 5*time.Second) {
		t.Fatal("no non-blank frame decoded after negotiation")
	}
}

// settle runs a few GC + sleep cycles so lazily-started and just-stopped pion
// goroutines are quiescent before a NumGoroutine snapshot.
func settle() {
	for range 3 {
		runtime.GC()
		time.Sleep(150 * time.Millisecond)
	}
}

// oneLeakCycle runs a full create -> negotiate -> connect -> push -> Close cycle
// that fully tears itself down within the call (no t.Cleanup accumulation), so
// the goroutine-leak loop measures per-iteration goroutine growth.
func oneLeakCycle(t *testing.T, release func()) {
	t.Helper()
	c, err := New(Options{
		Width:            testW,
		Height:           testH,
		BitrateKbps:      2000,
		FPS:              15,
		Keepalive:        200 * time.Millisecond,
		KeyframeInterval: 500 * time.Millisecond,
		Log:              testLogger(),
	}, release)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	recvPC, err := pwebrtc.NewPeerConnection(pwebrtc.Configuration{})
	if err != nil {
		c.Close()
		t.Fatalf("receiver NewPeerConnection: %v", err)
	}
	// Drain the remote track so pion's RTP reader goroutine has a consumer.
	recvPC.OnTrack(func(tr *pwebrtc.TrackRemote, _ *pwebrtc.RTPReceiver) {
		for {
			if _, _, err := tr.ReadRTP(); err != nil {
				return
			}
		}
	})
	negotiate(t, c.PC(), recvPC)

	deadline := time.After(5 * time.Second)
	for !c.Connected() {
		select {
		case <-deadline:
			c.Close()
			_ = recvPC.Close()
			t.Fatal("not connected within 5s")
		case <-time.After(10 * time.Millisecond):
		}
	}
	c.PushFrame(testJPEG(t, testW, testH, color.RGBA{R: 123, G: 200, B: 90, A: 255}))
	time.Sleep(30 * time.Millisecond) // let the encode goroutine deliver one sample
	c.Close()
	_ = recvPC.Close()
}

// TestConnCloseNoGoroutineLeak proves Close fully tears down the per-Conn
// goroutines (encode + RTCP loops, pion internals): after a warm-up (to start
// lazy pion/interceptor globals) the goroutine count returns near baseline across
// many create/close cycles. It also proves the Manager gate returns to zero live
// after every Conn is closed (no capacity leak).
//
// This is the Phase-14 leak matrix's real-Conn goroutine baseline across
// teardown cycles: internal/session's TestAllTriggersReleaseWebRTC proves each
// of the six teardown triggers reaches Manager.Close -> stopWebRTC (the hook
// that invokes this Conn.Close), and this test proves that Close leaks no
// goroutine or cap slot across ~15 create/negotiate/close cycles. No separate
// per-trigger goroutine-baseline test is needed — every trigger funnels here.
func TestConnCloseNoGoroutineLeak(t *testing.T) {
	// Warm-up so lazy globals are up before the baseline snapshot.
	oneLeakCycle(t, func() {})

	settle()
	base := runtime.NumGoroutine()

	const iters = 15
	for range iters {
		oneLeakCycle(t, func() {})
	}

	settle()
	final := runtime.NumGoroutine()

	const delta = 8
	if final > base+delta {
		t.Errorf("goroutines leaked across %d cycles: base=%d final=%d (delta > %d)",
			iters, base, final, delta)
	}

	// Manager path: TryStart mints Conns bound to the gate's Release; after Close
	// the live count must be zero.
	mgr := NewManager(4)
	for range 2 {
		c, err := mgr.TryStart(Options{
			Width:            testW,
			Height:           testH,
			BitrateKbps:      2000,
			FPS:              15,
			Keepalive:        200 * time.Millisecond,
			KeyframeInterval: 500 * time.Millisecond,
			Log:              testLogger(),
		})
		if err != nil {
			t.Fatalf("TryStart: %v", err)
		}
		recvPC, err := pwebrtc.NewPeerConnection(pwebrtc.Configuration{})
		if err != nil {
			c.Close()
			t.Fatalf("receiver NewPeerConnection: %v", err)
		}
		recvPC.OnTrack(func(tr *pwebrtc.TrackRemote, _ *pwebrtc.RTPReceiver) {
			for {
				if _, _, err := tr.ReadRTP(); err != nil {
					return
				}
			}
		})
		negotiate(t, c.PC(), recvPC)
		c.Close()
		_ = recvPC.Close()
	}
	if got := mgr.Gate().Live(); got != 0 {
		t.Errorf("gate Live() = %d after all Conns closed, want 0 (no capacity leak)", got)
	}
}

// TestNewClosesOnEncoderErr proves New fails fast (and leaks nothing) when the
// cgo VP8 encoder cannot be constructed. The encoder is built FIRST, before any
// pion resource, so bad dimensions (0x0) return an error with no PeerConnection
// and no goroutines started.
func TestNewClosesOnEncoderErr(t *testing.T) {
	settle()
	base := runtime.NumGoroutine()

	c, err := New(Options{Width: 0, Height: 0, Log: testLogger()}, func() {})
	if err == nil {
		if c != nil {
			c.Close()
		}
		t.Fatal("New with 0x0 dimensions: want error, got nil")
	}
	if c != nil {
		t.Fatalf("New returned a non-nil Conn (%v) alongside an error", c)
	}

	settle()
	if final := runtime.NumGoroutine(); final > base+2 {
		t.Errorf("New encoder-error path leaked goroutines: base=%d final=%d", base, final)
	}
}

// TestEncoderAdaptsToFrameSize proves the adaptive VP8 encoder recreates itself
// when a pushed frame's dimensions differ from the Options default — the exact
// bug the Phase-13 smoke caught (a Conn opened at 1366×768 fed a 1365×768 frame
// produced a blank stream because the encoder was pinned to the Options size).
// A Conn opened at 1366×768 must still deliver a decodable NON-BLANK frame at
// 1365×768 (encoder recreated + forced keyframe), and again when fed the
// original 1366×768 (encoder recreated a second time). The dimension check on
// the decoded frame is what proves the recreate: a pinned encoder could never
// produce a decodable frame at the off-size.
func TestEncoderAdaptsToFrameSize(t *testing.T) {
	const (
		wA, hA = 1366, 768 // Options (initial encoder) size
		wB, hB = 1365, 768 // off-size frame — odd width, the real smoke case
	)
	c, err := New(Options{
		Width:            wA,
		Height:           hA,
		BitrateKbps:      2000,
		FPS:              15,
		Keepalive:        200 * time.Millisecond,
		KeyframeInterval: 500 * time.Millisecond,
		Log:              testLogger(),
	}, func() {})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(c.Close)

	recvPC, frames, _ := newReceiver(t)
	negotiate(t, c.PC(), recvPC)
	waitConnected(t, c)

	jpegB := testJPEG(t, wB, hB, color.RGBA{R: 40, G: 200, B: 60, A: 255})
	jpegA := testJPEG(t, wA, hA, color.RGBA{R: 220, G: 40, B: 40, A: 255})

	// decodeAt re-pushes payload on a 50ms cadence (latest-wins, so a single
	// push could be superseded by a keepalive re-encode) and returns once the
	// receiver decodes a NON-BLANK frame whose bounds are exactly w×h. The size
	// match rejects frames still buffered from the previous encoder size, so a
	// pass genuinely means the encoder was (re)created at w×h.
	decodeAt := func(payload []byte, w, h int) {
		t.Helper()
		push := time.NewTicker(50 * time.Millisecond)
		defer push.Stop()
		deadline := time.After(10 * time.Second)
		c.PushFrame(payload)
		for {
			select {
			case fr := <-frames:
				if fr.img != nil && !isBlank(fr.img) {
					b := fr.img.Bounds()
					if b.Dx() == w && b.Dy() == h {
						return
					}
				}
			case <-push.C:
				c.PushFrame(payload)
			case <-deadline:
				t.Fatalf("no non-blank %dx%d frame decoded within 10s (encoder did not adapt)", w, h)
			}
		}
	}

	// Off-size first: the encoder must abandon the 1366×768 Options size and
	// recreate at 1365×768.
	decodeAt(jpegB, wB, hB)
	// Back to the Options size: the encoder recreates once more at 1366×768,
	// proving the adaptation is not a one-way latch.
	decodeAt(jpegA, wA, hA)
}
