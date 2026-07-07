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

	// RefreshFrames emits a full-tile refresh every N produced frames (WIRE-05,
	// D-06) and resets the diff baseline, so any invisible mailbox drop self-heals
	// within N frames. 0 disables the frame-count trigger.
	RefreshFrames int
	// RefreshInterval emits a full-tile refresh at least every T since the last
	// full frame (WIRE-05, D-06). 0 disables the time trigger. When BOTH are 0 the
	// Sink emits full frames only on connect/navigation/resize (no periodic
	// refresh, so bounded-staleness convergence relies on those events alone).
	RefreshInterval time.Duration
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

// Sink is the coexisting tile-transport screencast Sink (Phase 22 core, Phase 23
// wire). It plugs into the Phase-9 session.FrameSink seam so the screencast
// source drives it exactly like the WS/WebRTC sinks, but instead of re-encoding
// the whole frame it runs the dirty-tile pipeline (decode -> tile -> hash ->
// per-attach diff -> classify -> encode only changed tiles -> bounded dedup
// cache) exposed through buildFrame. It also implements the optional
// keyframeForcer seam (ForceKeyframe resets the diff baseline). It mirrors
// webrtc.Sink's package separation and imports internal/session, never the
// reverse.
//
// Phase 23 (WIRE-01/04/05): SendFrame now PACKS the changed-tile set into ONE
// session.FrameEnvelope{Meta,Payload} (JSON tile_frame manifest + concatenated
// tile blobs) and enqueues it on the capacity-1 latest-wins mailbox — a whole
// frame drops atomically, never mid-frame — and emits a config-tunable periodic
// full-tile refresh (RefreshFrames/RefreshInterval) so any invisible mailbox drop
// self-heals within the refresh interval. The web/client.js compositor decodes
// and draws each tile at its offset (UI-01: images only).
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
	// frameCount + lastFull drive the periodic full-tile refresh (WIRE-05, D-06),
	// guarded by mu. frameCount is the count of frames handed to SendFrame (it
	// advances even on a no-change frame, so the N-frame cadence still fires on a
	// low-churn page); lastFull is when the last full-tile frame was emitted (the
	// zero value until the first, so the T-interval trigger keys off it).
	frameCount uint64
	lastFull   time.Time
	// changedArea is an EWMA (over produced DELTA frames) of the changed-tile-area
	// fraction (changed tiles / total tiles) — the Phase-24 large-area-motion signal
	// (ADAPT-01, D-04), read via RecentChangedAreaFraction. Guarded by mu. Only
	// genuine delta frames feed it: forced full frames (fresh attach, keyframe, or
	// the periodic WIRE-05 refresh) would spike it to 1.0 without any real content
	// change, so they are excluded. It naturally FREEZES at its last value while the
	// sink is swapped out for WebRTC (video mode) — correct, since exit is then
	// driven by the settling produced-FPS, not by a stale area reading.
	changedArea    float64
	changedAreaSet bool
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
// the near-lossless frame, packs the changed tiles into ONE
// session.FrameEnvelope{Meta,Payload} (WIRE-01, D-01) and enqueues it on the
// capacity-1 latest-wins mailbox (WIRE-04, D-02 — a whole frame drops atomically,
// never mid-frame). Meta is the JSON tile_frame manifest; Payload is the
// concatenation of the changed tiles' blobs. It also records the honest
// server-side metric (changed-tile raw bytes, full meta+payload wire size, and
// the decode+hash+classify+encode+marshal CPU). A per-frame decode/encode failure
// drops the frame and keeps the stream alive (the next frame is independent),
// exactly like the WS/codec paths. It never blocks the CDP event loop beyond the
// pipeline's own CPU.
//
// A no-change delta frame (0 tiles, not a full/refresh frame) is deliberately NOT
// enqueued: an empty envelope carries no pixels but would evict a still-pending
// real frame from the latest-wins slot, so skipping it preserves the last useful
// frame. Its pipeline CPU is still recorded (0 bytes) so the metric stays honest.
func (s *Sink) SendFrame(seq uint64, ts int64, format string, w, h int, payload []byte, encodeNS int64) {
	start := time.Now()
	// Advance the periodic-refresh cadence and learn whether this frame is a
	// full-tile frame (empty baseline at entry — a refresh, keyframe, or fresh
	// attach). beginFrame resets the baseline when a refresh is due, so buildFrame
	// then emits every tile.
	full := s.beginFrame()
	updates, err := s.buildFrame(format, w, h, payload)
	pipelineNS := time.Since(start).Nanoseconds()
	if err != nil {
		s.log.Warn("tile: frame pipeline failed (frame dropped)",
			slog.String("format", format), slog.Any("err", err))
		return
	}
	if len(updates) == 0 && !full {
		// Nothing changed and not a refresh: don't enqueue an empty envelope (it
		// would drop a pending real frame). Record the pipeline CPU only. This is
		// a genuine "nothing moved" delta frame, so it feeds the changed-area
		// signal as 0.0 — the settle observation the exit detector needs.
		s.recordChangedArea(0)
		s.sess.Metrics().RecordEncoded(0, 0, encodeNS+pipelineNS)
		return
	}
	if !full {
		// A genuine delta frame: feed its changed-tile-area fraction to the EWMA
		// (ADAPT-01, D-04). Forced full frames (fresh attach / keyframe / periodic
		// refresh) are excluded — their all-tiles-changed is a retransmit, not motion.
		s.recordChangedArea(float64(len(updates)) / float64(max(tileCount(w, h), 1)))
	}
	if full {
		s.markFull()
	}
	env, err := packEnvelope(seq, ts, w, h, full, updates)
	if err != nil {
		s.log.Warn("tile: frame envelope pack failed (frame dropped)",
			slog.String("format", format), slog.Any("err", err))
		return
	}
	s.sess.SendFrameEnvelope(env)
	changedBytes := 0
	for _, u := range updates {
		changedBytes += len(u.Data)
	}
	// raw = changed-tile bytes; wire = the true envelope size (manifest meta +
	// concatenated payload, no base64 inflation on the binary Payload); CPU folds
	// the (near-zero) capture transform with this pipeline + marshal cost.
	s.sess.Metrics().RecordEncoded(changedBytes, len(env.Meta)+len(env.Payload), encodeNS+pipelineNS)
}

// beginFrame advances the periodic-refresh counter and, when a refresh is due
// (RefreshFrames produced frames, or RefreshInterval elapsed since the last full
// frame), resets the diff baseline so this frame becomes a full-tile refresh
// (WIRE-05, D-06). It returns whether this frame will be a full-tile frame — an
// empty baseline at entry, i.e. a fresh/reconnected/post-keyframe attach or a
// refresh — which the envelope carries as full:true. Guarded by mu (the same
// lock buildFrame takes), so the reset and the full determination are coherent.
func (s *Sink) beginFrame() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frameCount++
	due := (s.opts.RefreshFrames > 0 && s.frameCount%uint64(s.opts.RefreshFrames) == 0) ||
		(s.opts.RefreshInterval > 0 && !s.lastFull.IsZero() && time.Since(s.lastFull) >= s.opts.RefreshInterval)
	if due {
		s.baseline = nil
	}
	return len(s.baseline) == 0
}

// markFull records that a full-tile frame was just emitted, arming the
// RefreshInterval timer for the next periodic refresh.
func (s *Sink) markFull() {
	s.mu.Lock()
	s.lastFull = time.Now()
	s.mu.Unlock()
}

// areaWindowAlpha is the EWMA weight on the newest delta frame's changed-area
// fraction (ADAPT-01, D-04). 0.3 gives a ~1 s effective window at the default
// 15 fps cap — matching the metrics recent-FPS window — so a lone low-change
// frame in a video stream doesn't collapse the signal, while the state machine's
// enter/exit dwell times remain the actual anti-flap mechanism.
const areaWindowAlpha = 0.3

// recordChangedArea folds one delta frame's changed-tile-area fraction into the
// EWMA (ADAPT-01, D-04). Guarded by mu (the same lock buildFrame takes) so it is
// coherent with the diff state and race-safe against RecentChangedAreaFraction.
func (s *Sink) recordChangedArea(frac float64) {
	s.mu.Lock()
	if !s.changedAreaSet {
		s.changedArea = frac
		s.changedAreaSet = true
	} else {
		s.changedArea += areaWindowAlpha * (frac - s.changedArea)
	}
	s.mu.Unlock()
}

// RecentChangedAreaFraction returns the recent-window (EWMA) changed-tile-area
// fraction in [0,1] — the Phase-24 large-area-motion signal (ADAPT-01, D-04)
// the video-mode detector reads alongside the recent produced-FPS. 0 before any
// delta frame has been observed. Safe to call from the detector goroutine.
func (s *Sink) RecentChangedAreaFraction() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changedArea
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
