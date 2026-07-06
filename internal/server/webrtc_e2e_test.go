//go:build cgo

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/pion/rtp/codecs"
	pwebrtc "github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media/samplebuilder"

	"github.com/postfix/GlassGate/internal/vp8"
)

// clockRateVP8Test is the VP8 RTP clock rate (RFC 7741, 90 kHz), matching the
// server's track so the receiver's samplebuilder reassembles correctly.
const clockRateVP8Test = 90000

// readForType reads control messages until one of type want arrives (returning
// its raw bytes) or timeout elapses (t.Fatal). Non-text frames and other
// message types are skipped, so a stray screencast frame never trips the wait.
func readForType(t *testing.T, c *websocket.Conn, want string, timeout time.Duration) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	for {
		typ, raw, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("waiting for %q message: %v", want, err)
		}
		if typ != websocket.MessageText {
			continue
		}
		var m wireType
		if json.Unmarshal(raw, &m) == nil && m.Type == want {
			return raw
		}
	}
}

// serverTestJPEG encodes a solid-color JPEG at w×h. A bright color decodes back
// to a non-blank VP8 frame, distinguishing a real decoded frame from a blank.
func serverTestJPEG(t *testing.T, w, h int, col color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: col}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg encode: %v", err)
	}
	return buf.Bytes()
}

// isVP8Key reports whether a reassembled VP8 frame (payload descriptor stripped
// by the samplebuilder) is a keyframe: frame-type P bit clear + the RFC 6386
// §9.1 start code {0x9d,0x01,0x2a} at bytes 3..5.
func isVP8Key(data []byte) bool {
	return len(data) >= 6 && data[0]&0x01 == 0 &&
		data[3] == 0x9d && data[4] == 0x01 && data[5] == 0x2a
}

// isBlankImg reports whether a decoded frame is essentially all-black: it grid-
// samples mean luma so a solid bright color reads non-blank and an empty frame
// reads blank.
func isBlankImg(img image.Image) bool {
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

// recvFrameSrv is one frame observed at the pion receiver: whether the raw VP8
// sample is a keyframe and the decoded image (nil on a decode failure).
type recvFrameSrv struct {
	key bool
	img image.Image
}

// answerWire is the client→server SDP answer control message (dispatched by the
// server readLoop to sig.onAnswer).
type answerWire struct {
	Type string `json:"type"`
	SDP  string `json:"sdp"`
}

// sigClient serializes writes to a WS control connection: coder/websocket
// forbids concurrent writers, and both the reader goroutine (answer) and pion's
// ICE callback (trickle candidates) write here.
type sigClient struct {
	c  *websocket.Conn
	mu sync.Mutex
}

func (s *sigClient) send(ctx context.Context, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.c.Write(ctx, websocket.MessageText, raw)
}

// TestSelectWebRTCProducesOffer proves the server-offer signaling path (RTC-04):
// a client that opts in with select_transport{mode:"webrtc"} receives a
// webrtc_offer whose SDP is a non-empty VP8 video offer, over the existing WS
// control channel (no second socket). cgo-tagged: minting the Conn builds the
// libvpx VP8 encoder.
func TestSelectWebRTCProducesOffer(t *testing.T) {
	ts, mgr := newWebRTCServer(t, true)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := dialAndDrainStatus(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	writeCtl(t, ctx, c, `{"type":"select_transport","mode":"webrtc"}`)

	raw := readForType(t, c, "webrtc_offer", 10*time.Second)
	var off webrtcOfferMsg
	if err := json.Unmarshal(raw, &off); err != nil {
		t.Fatalf("unmarshal webrtc_offer: %v; raw=%s", err, raw)
	}
	if off.SDP == "" {
		t.Fatal("webrtc_offer carried an empty SDP")
	}
	if !strings.Contains(off.SDP, "m=video") {
		t.Errorf("offer SDP missing m=video line:\n%s", off.SDP)
	}
	if !strings.Contains(off.SDP, "VP8") {
		t.Errorf("offer SDP does not advertise VP8:\n%s", off.SDP)
	}
}

// TestWebRTCEndToEndDecodesFrame is the browser-free end-to-end proof of the
// whole Phase-13 path: a real Go WS control client drives full WebRTC
// negotiation with a pion answerer, and once the PeerConnection connects the
// test feeds JPEGs through sess.Sink() — which the server has swapped to the
// WebRTC sink on Connected. The pion receiver must reassemble the VP8 track and
// decode at least one NON-BLANK frame within 10s, and the first delivered frame
// must be a keyframe. This exercises server signaling → Conn → Connected-gated
// sink swap → JPEG→VP8 transcode → RTP over the real WS, no Chromium.
func TestWebRTCEndToEndDecodesFrame(t *testing.T) {
	ts, mgr := newWebRTCServer(t, true)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	t.Cleanup(func() { mgr.Close(sess.ID) })

	dialCtx, dialCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer dialCancel()
	c := dialAndDrainStatus(t, dialCtx, ts, sess.ID)
	client := &sigClient{c: c}
	t.Cleanup(func() { _ = c.CloseNow() })

	// Long-lived context for the reader goroutine and outbound ICE/answer sends.
	ctx, cancel := context.WithCancel(context.Background())

	// pion answerer.
	pc, err := pwebrtc.NewPeerConnection(pwebrtc.Configuration{})
	if err != nil {
		t.Fatalf("pion NewPeerConnection: %v", err)
	}
	t.Cleanup(func() { _ = pc.Close() })

	// Decoded frames off the received VP8 track.
	frames := make(chan recvFrameSrv, 256)
	pc.OnTrack(func(tr *pwebrtc.TrackRemote, _ *pwebrtc.RTPReceiver) {
		sb := samplebuilder.New(10, &codecs.VP8Packet{}, clockRateVP8Test)
		for {
			pkt, _, rerr := tr.ReadRTP()
			if rerr != nil {
				return
			}
			sb.Push(pkt)
			for {
				smp := sb.Pop()
				if smp == nil {
					break
				}
				fr := recvFrameSrv{key: isVP8Key(smp.Data)}
				if img, derr := vp8.Decode(smp.Data); derr == nil {
					fr.img = img
				}
				select {
				case frames <- fr:
				default: // test not draining fast enough: drop
				}
			}
		}
	})

	// Trickle our locally-gathered ICE to the server over the WS.
	pc.OnICECandidate(func(cand *pwebrtc.ICECandidate) {
		if cand == nil {
			return // gathering complete
		}
		_ = client.send(ctx, webrtcICEMsg{Type: "webrtc_ice", Candidate: cand.ToJSON()})
	})

	// Signal the first Connected transition.
	connected := make(chan struct{})
	var once sync.Once
	pc.OnConnectionStateChange(func(st pwebrtc.PeerConnectionState) {
		if st == pwebrtc.PeerConnectionStateConnected {
			once.Do(func() { close(connected) })
		}
	})

	// Reader goroutine: dispatch the server's offer + trickle ICE. Runs until
	// the context is cancelled (cleanup) or the WS read errors.
	var readerWG sync.WaitGroup
	readerWG.Add(1)
	go func() {
		defer readerWG.Done()
		for {
			typ, raw, rerr := c.Read(ctx)
			if rerr != nil {
				return
			}
			if typ != websocket.MessageText {
				continue
			}
			var env struct {
				Type      string          `json:"type"`
				SDP       string          `json:"sdp"`
				Candidate json.RawMessage `json:"candidate"`
			}
			if json.Unmarshal(raw, &env) != nil {
				continue
			}
			switch env.Type {
			case "webrtc_offer":
				if serr := pc.SetRemoteDescription(pwebrtc.SessionDescription{Type: pwebrtc.SDPTypeOffer, SDP: env.SDP}); serr != nil {
					t.Errorf("SetRemoteDescription(offer): %v", serr)
					return
				}
				answer, aerr := pc.CreateAnswer(nil)
				if aerr != nil {
					t.Errorf("CreateAnswer: %v", aerr)
					return
				}
				if serr := pc.SetLocalDescription(answer); serr != nil {
					t.Errorf("SetLocalDescription(answer): %v", serr)
					return
				}
				if serr := client.send(ctx, answerWire{Type: "webrtc_answer", SDP: answer.SDP}); serr != nil {
					return
				}
			case "webrtc_ice":
				if len(env.Candidate) == 0 {
					continue
				}
				var init pwebrtc.ICECandidateInit
				if json.Unmarshal(env.Candidate, &init) != nil {
					continue
				}
				// The offer is dispatched before any ICE (ordered mailbox), so
				// the remote description is already set; a benign error is logged.
				if aerr := pc.AddICECandidate(init); aerr != nil {
					t.Logf("AddICECandidate: %v", aerr)
				}
			}
		}
	}()
	t.Cleanup(func() { cancel(); readerWG.Wait() })

	// Opt into WebRTC — kicks off the server offer.
	writeCtl(t, ctx, c, `{"type":"select_transport","mode":"webrtc"}`)

	// Wait for the negotiated PeerConnection to connect (localhost host
	// candidates connect in well under a second).
	select {
	case <-connected:
	case <-time.After(10 * time.Second):
		t.Fatal("pion PeerConnection did not reach Connected within 10s")
	}

	// Feed JPEGs at the session's dimensions. After the server's Connected-gated
	// swap, sess.Sink() is the WebRTC sink so these transcode to VP8; any that
	// slip through before the swap hit the WS sink harmlessly (skipped by the
	// reader). sess.Sink() is reloaded each iteration to pick up the swap.
	frame := serverTestJPEG(t, sess.Width, sess.Height, color.RGBA{R: 30, G: 180, B: 220, A: 255})
	feedStop := make(chan struct{})
	var feedWG sync.WaitGroup
	feedWG.Add(1)
	go func() {
		defer feedWG.Done()
		tk := time.NewTicker(50 * time.Millisecond)
		defer tk.Stop()
		var seq uint64
		for {
			select {
			case <-feedStop:
				return
			case <-tk.C:
				if sink := sess.Sink(); sink != nil {
					seq++
					sink.SendFrame(seq, time.Now().UnixMilli(), "jpeg", sess.Width, sess.Height, frame, 0)
				}
			}
		}
	}()
	t.Cleanup(func() { close(feedStop); feedWG.Wait() })

	// Assert the receiver decodes a non-blank frame, and the first VP8 sample it
	// saw was a keyframe (the forced post-connect keyframe).
	deadline := time.After(10 * time.Second)
	var first *recvFrameSrv
	sawNonBlank := false
	for !sawNonBlank {
		select {
		case fr := <-frames:
			if first == nil {
				f := fr
				first = &f
			}
			if fr.img != nil && !isBlankImg(fr.img) {
				sawNonBlank = true
			}
		case <-deadline:
			t.Fatal("no non-blank VP8 frame decoded over the WS-negotiated WebRTC path within 10s")
		}
	}
	if first == nil || !first.key {
		t.Errorf("first delivered frame keyframe = %v, want true (first post-connect frame is a keyframe)",
			first != nil && first.key)
	}
}
