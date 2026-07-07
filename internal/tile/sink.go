package tile

import (
	"image"
	"log/slog"
	"sync"
	"time"

	"github.com/postfix/GlassGate/internal/session"
)

// Options configures a tile Sink at construction. The zero value is the
// Phase-21 validated default: mixed stdlib PNG(<=256)/JPEG-q70(>256) encode. Set
// LossyWebP to route the lossy branch through the optional cgo libwebp encoder
// (a cgo-free build silently falls back to JPEG — see encode_nowebp.go).
type Options struct {
	// LossyWebP selects WebP for the >256-colour lossy branch instead of JPEG.
	// Ignored (JPEG fallback) in a CGO_ENABLED=0 build.
	LossyWebP bool
}

// tileUpdate is one changed tile ready for the Phase-23 wire envelope: its pixel
// rect within the frame, the encoded bytes, the format label ("png"/"jpeg"/
// "webp"), and its content hash (the change-detect + dedup key). This is the
// Phase-22/23 seam: Phase 22 proves buildFrame emits the correct, complete
// changed-tile set (a full-tile frame on an empty baseline); Phase 23 packs
// []tileUpdate into one FrameEnvelope{Meta,Payload} without reshaping the Sink.
// Data is owned by the dedup cache and MUST be treated read-only by consumers.
type tileUpdate struct {
	Rect   image.Rectangle
	Format string
	Data   []byte
	Hash   uint64
}

// Sink is the coexisting tile-transport screencast Sink (Phase 22). It plugs
// into the Phase-9 session.FrameSink seam so the screencast source drives it
// exactly like the WS/WebRTC sinks, but instead of re-encoding the whole frame
// it runs the dirty-tile pipeline (decode -> tile -> hash -> per-attach diff ->
// classify -> encode only changed tiles -> bounded dedup cache) and exposes the
// changed-tile set through buildFrame. It also implements the optional
// keyframeForcer seam (ForceKeyframe resets the diff baseline). It mirrors
// webrtc.Sink's package separation and imports internal/session, never the
// reverse.
//
// Phase 22 is server-side core + correctness only: SendFrame runs the full
// pipeline and records the honest encode metric, but does NOT pack a wire
// envelope or enqueue onto the mailbox — the per-frame N-tile envelope + client
// compositor are Phase 23. Until then a live --transport tile session captures
// near-lossless (CAP-01) and exercises the pipeline server-side; no tile frame
// reaches a client yet (there is no tile client this phase).
type Sink struct {
	sess *session.Session
	log  *slog.Logger
	opts Options

	// mu guards baseline + dedup. SendFrame runs on the single CDP event-loop
	// goroutine, but ForceKeyframe can arrive from the navigate control path (a
	// different goroutine), and the tests exercise buildFrame/ForceKeyframe
	// concurrently, so the mutable diff/cache state is serialized.
	mu sync.Mutex
	// baseline maps a tile's top-left origin to its previous-frame hash. Keyed by
	// origin (not slice index) so a resize/dimension change naturally invalidates
	// stale tiles (missing key => changed). nil => empty baseline => every tile
	// dirty => a full-tile frame (a fresh/reconnected/post-keyframe attach always
	// gets every tile, never a partial first frame — TILE-01).
	baseline map[image.Point]uint64
	dedup    *dedupCache
}

// NewSink returns a tile FrameSink bound to sess (Phase 22, D-01), mirroring
// webrtc.NewSink. The diff baseline is empty at construction, so the first frame
// is a full-tile frame.
func NewSink(sess *session.Session, log *slog.Logger, opts Options) *Sink {
	if log == nil {
		log = slog.Default()
	}
	return &Sink{
		sess:  sess,
		log:   log,
		opts:  opts,
		dedup: newDedupCache(dedupCap),
	}
}

// SendFrame implements session.FrameSink: it runs the dirty-tile pipeline over
// the near-lossless frame and records the honest server-side encode metric (the
// changed-tile bytes and the decode+hash+classify+encode CPU). It does NOT pack
// a wire envelope or enqueue onto the mailbox — that is Phase 23 (WIRE-01). A
// per-frame decode/encode failure drops the frame and keeps the stream alive
// (the next frame is independent), exactly like the WS/codec paths. It never
// blocks the CDP event loop beyond the pipeline's own CPU.
func (s *Sink) SendFrame(seq uint64, ts int64, format string, w, h int, payload []byte, encodeNS int64) {
	start := time.Now()
	updates, err := s.buildFrame(format, w, h, payload)
	pipelineNS := time.Since(start).Nanoseconds()
	if err != nil {
		s.log.Warn("tile: frame pipeline failed (frame dropped)",
			slog.String("format", format), slog.Any("err", err))
		return
	}
	changedBytes := 0
	for _, u := range updates {
		changedBytes += len(u.Data)
	}
	// Record the changed-tile bytes as both raw and wire size: Phase 22 has no
	// envelope, so there is no manifest/base64 inflation to separate yet (Phase
	// 23 adds the meta). encodeNS folds the (near-zero) capture-side transform
	// cost with this pipeline's real decode+hash+classify+encode CPU, keeping the
	// PERF-01 metric honest for the tile transport.
	s.sess.Metrics().RecordEncoded(changedBytes, changedBytes, encodeNS+pipelineNS)
}

// ForceKeyframe implements internal/session's optional keyframeForcer seam
// (TILE-01, D-04): Session.ForceKeyframe type-asserts the active Sink against
// this method and calls it after connect/reconnect/resize/navigation, so the
// next frame is a full-tile frame instead of a delta against stale
// pre-navigation content. It resets the diff baseline; the dedup cache is
// content-addressed and intentionally survives (its bytes stay valid to reuse).
func (s *Sink) ForceKeyframe() {
	s.mu.Lock()
	s.baseline = nil
	s.mu.Unlock()
}

// buildFrame decodes the frame once, diffs each tile against the per-attach
// baseline, and returns the changed tiles (rect + encoded bytes + format +
// hash), updating the baseline and the dedup cache. It is the testable
// Phase-22/23 seam (D-09): unit + corpus tests assert the changed-tile SET is
// correct; Phase 23 packs the returned []tileUpdate into the wire envelope.
//
// An empty (nil) baseline makes every tile changed (a full-tile frame). On a
// changed tile whose content hash is already in the dedup cache, the cached
// encoded bytes are reused (re-encode skipped — TILE-03); otherwise the tile is
// classified + encoded and the result cached. The baseline is rebuilt from the
// current frame's full tile set each call, so it always reflects the complete
// latest frame and cannot accumulate stale entries.
func (s *Sink) buildFrame(format string, w, h int, payload []byte) ([]tileUpdate, error) {
	img, err := decodeFrame(format, w, h, payload)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	rects := tileRects(b.Dx(), b.Dy())

	s.mu.Lock()
	defer s.mu.Unlock()

	prev := s.baseline
	next := make(map[image.Point]uint64, len(rects))
	var updates []tileUpdate
	for _, r := range rects {
		hash := tileHash(img, r)
		origin := r.Min
		next[origin] = hash
		if prevHash, ok := prev[origin]; ok && prevHash == hash {
			continue // unchanged tile — not retransmitted
		}
		if cached, hit := s.dedup.get(hash); hit {
			updates = append(updates, tileUpdate{Rect: r, Format: cached.format, Data: cached.data, Hash: hash})
			continue
		}
		data, tfmt, err := encodeTile(img, r, s.opts.LossyWebP)
		if err != nil {
			return nil, err
		}
		s.dedup.put(hash, cacheEntry{format: tfmt, data: data})
		updates = append(updates, tileUpdate{Rect: r, Format: tfmt, Data: data, Hash: hash})
	}
	s.baseline = next
	return updates, nil
}

// Compile-time proof the tile Sink satisfies the Phase-9 seam. (The optional
// keyframeForcer is verified by session.ForceKeyframe's type assertion; it has
// no exported interface to assert against here, exactly like webrtc.Sink.)
var _ session.FrameSink = (*Sink)(nil)
