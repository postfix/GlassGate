// Package dom is the DOM-transport producer. Introduced as the Phase-31 (v6.0)
// feasibility spike, it GRADUATED to main in v7.0 as a shipped, OPT-IN coexisting
// transport. It is the additive counterpart of internal/stream's pixel screencast
// producer: instead of shipping encoded JPEG/tile frames, it injects rrweb-record
// into the server-side page and forwards the serialized DOM (a FullSnapshot) plus
// the incremental mutation stream to the session's single-writer mailbox, which a
// client reconstructs with rrweb-replay in a sandboxed iframe.
//
// Status: SHIPPED, OPT-IN (--transport dom). ws-binary stays the default; caps.Dom
// is advertised only under the operator flag. A NO-GO content class (canvas/WebGL,
// <video>, a viewport-dominant cross-origin iframe, or a serializer-blind closed
// shadow subtree) transparently FALLS BACK to the pixel transport (detect.go +
// internal/server/hybrid_fallback.go): the DOM path fails safe to pixels, never a
// broken mirror. The pixel path stays byte-for-byte identical (INV-11).
//
// Additive-only discipline (ARCHITECTURE §3, §8): the DOM tier is a DISTINCT
// producer that reuses the TRANSPORT-AGNOSTIC half of the seam — Session.Send
// (control mailbox, cap-16 drop-oldest) and Session.SendFrameEnvelope (frames
// mailbox, cap-1 latest-wins) — and does NOT implement session.FrameSink and does
// NOT start the CDP screencast. Both mailboxes are LOSSY (correct for pixels,
// hazardous for an ordered mutation log): a dropped mutation permanently desyncs
// the mirror, so REL-01 self-heals via a periodic full re-snapshot (rrweb's
// in-page checkoutEveryNms). REL-01 proved sufficient under heavy SPAs in v6.0/v6.1
// (a dedicated reliable channel, REL-02, was evaluated and NOT needed).
//
// Injection precedent (EXACT reuse of internal/browser/clipboard.go's COPY-01
// hook): page.Expose("__ggDomEmit", …) is the JS→Go binding; a per-document
// EvalOnNewDocument bootstrap loads the vendored rrweb-record bundle and starts
// recording. The returned stop bundles unbind() + removeScript() + ticker stop,
// stored via Session.SetStreamStop and invoked by Manager.Close before the
// browser is killed (same lifecycle contract as the copy hook).
package dom

import (
	"bytes"
	"compress/flate"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/ysmood/gson"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/web"
)

// rrweb EventType numeric values (packages/types EventType enum, STACK §3).
// A recording is one FullSnapshot (preceded by its Meta) followed by a stream of
// IncrementalSnapshot events — exactly the shape a live mirror consumes.
const (
	evtFullSnapshot        = 2 // large; carries the serialized node tree → binary channel
	evtMeta                = 4 // {href,width,height}; precedes each FullSnapshot
	evtIncrementalSnapshot = 3 // mutations/input/scroll/… → JSON control channel
)

// defaultResnapshotInterval is the REL-01 periodic full re-snapshot cadence when
// the operator leaves cfg.Streaming.DomResnapshotInterval unset (0). Mirrors the
// tile transport's WIRE-05 self-heal spirit: any silent mailbox drop re-syncs
// within one interval.
const defaultResnapshotInterval = 5 * time.Second

// domSnapshotMeta is the control message that precedes a dom_snapshot binary
// payload (the {meta,payload} pair pattern the ws-binary/tile sinks use). The
// client stashes it and pairs the following MessageBinary body (the serialized
// [Meta, FullSnapshot] event group) with it — never re-encoding a multi-MB body
// through JSON-in-JSON.
type domSnapshotMeta struct {
	Type string `json:"type"` // "dom_snapshot"
	Seq  uint64 `json:"seq"`
	TS   int64  `json:"ts"`
	// Enc names the payload encoding (LOAD-01, Phase 36): "" / absent = the
	// payload is the raw UTF-8 JSON [Meta,FullSnapshot] group (the original wire
	// form, what an old client always receives); "deflate-raw" = the payload is
	// that JSON compressed with raw DEFLATE (compress/flate, no zlib/gzip wrapper)
	// so the client inflates it via DecompressionStream('deflate-raw'). Compression
	// is PAYLOAD-ONLY inside the producer, before SendFrameEnvelope — the shared
	// FrameEnvelope + writePump are untouched, so the pixel paths are byte-for-byte
	// unchanged (INV-11 / D-v6.1-compress-payload-only). omitempty keeps the
	// uncompressed meta wire-identical to the pre-Phase-36 form.
	Enc string `json:"enc,omitempty"`
}

// domMutation is the JSON control message carrying one incremental rrweb event
// (mutation/input/scroll/media/…). Small → the cap-16 control mailbox. The Event
// is the raw rrweb eventWithTime, forwarded verbatim (after URL rewrite) so the
// client's Replayer.addEvent applies it directly.
type domMutation struct {
	Type  string          `json:"type"` // "dom_mutation"
	Seq   uint64          `json:"seq"`
	Event json.RawMessage `json:"event"`
}

// Stats is the producer's atomic instrumentation: shipped diagnostics for the
// perf/domgate harness (GATE-02, retained per D-43-plumbing-retain). Read
// out-of-band via the accessor returned by Start; never
// on the hot path beyond a bump. It counts what the SERVER produced, so the
// harness can compare against what the CLIENT applied (the P2 drop/backlog
// signal) and size the snapshot vs mutation byte split (P1).
type Stats struct {
	SnapshotEvents     atomic.Uint64 // FullSnapshot groups emitted (initial + re-snapshots)
	MutationEvents     atomic.Uint64 // incremental events forwarded
	SnapshotBytes      atomic.Uint64 // WIRE bytes of dom_snapshot payloads (compressed when LOAD-01 deflate applied)
	SnapshotBytesRaw   atomic.Uint64 // pre-compression bytes of the same payloads (== SnapshotBytes when uncompressed); LOAD-01 wire-byte-ratio numerator/denominator
	MutationBytes      atomic.Uint64 // wire bytes of dom_mutation control messages
	SnapshotsCoalesced atomic.Uint64 // FullSnapshots skipped by the min-interval floor
	SnapshotsOverCap   atomic.Uint64 // DOS-01: over-cap FullSnapshots DROPPED (degrade to pixel fallback)
}

// Start injects rrweb-record into page and streams its serialized DOM + mutation
// events to sess. It mirrors stream.Start's contract: a nil page yields a no-op
// stop and no error; the returned stop is idempotent and MUST run before the page
// is torn down (it removes the injected script + JS→Go binding + reaps the
// bindingCalled pump goroutine + stops the re-snapshot ticker). The *Stats is the
// live producer instrumentation for the gate harness.
func Start(page *rod.Page, sess *session.Session, cfg config.Config, log *slog.Logger) (func(), *Stats, error) {
	stats := &Stats{}
	if page == nil {
		return func() {}, stats, nil
	}

	recordBundle, err := web.FS.ReadFile("vendor/rrweb/record.min.js")
	if err != nil {
		return nil, stats, fmt.Errorf("dom: read vendored rrweb-record bundle: %w", err)
	}

	resnapMs := time.Duration(cfg.Streaming.DomResnapshotInterval)
	if resnapMs <= 0 {
		resnapMs = defaultResnapshotInterval
	}

	var seq atomic.Uint64
	sid := sess.ID

	// pendingMeta holds a Meta event until its FullSnapshot arrives, so the pair
	// travels together on the binary channel and the client can size + rebuild in
	// one shot. Only the forwarding goroutine (go-rod's bindingCalled pump)
	// touches it, so no lock is needed — but the binding may be invoked
	// concurrently for re-injected frames, so guard defensively.
	var mu sync.Mutex
	var pendingMeta json.RawMessage
	var lastSnapHash uint64 // REL-01: fnv64a of the last FullSnapshot payload SENT (0 = none yet)

	// forward is the JS→Go sink: each __ggDomEmit(batchJSON) delivers a JSON array
	// of rrweb events. Route FullSnapshot (with its Meta) to the binary frame
	// mailbox; everything else to the control mailbox. URL-rewrite resource URLs
	// to /proxy first (ASSET-01).
	forward := func(batchJSON string) {
		if sess.Closed.Load() {
			return
		}
		var batch []json.RawMessage
		if err := json.Unmarshal([]byte(batchJSON), &batch); err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, ev := range batch {
			ev = rewriteAssetURLs(ev, sid)
			switch eventType(ev) {
			case evtMeta:
				pendingMeta = ev
			case evtFullSnapshot:
				// Build the [Meta, FullSnapshot] group first so its serialized
				// bytes can be content-hashed for the REL-01 dedup below.
				group := []json.RawMessage{ev}
				if pendingMeta != nil {
					group = []json.RawMessage{pendingMeta, ev}
					pendingMeta = nil
				}
				payload, mErr := json.Marshal(group)
				if mErr != nil {
					continue
				}
				// DOS-01 (SEC-v6.1-1): bound the SERVER snapshot build. A hostile
				// target DOM (deeply nested / hugely repetitive) can serialize to
				// an unbounded payload; a compression-bomb DOM additionally
				// amplifies a small wire body into a huge client heap on inflate.
				// Cap the UNCOMPRESSED payload at domSnapshotMaxBytes (>= the
				// Wikipedia 3.6 MB baseline + margin) BEFORE deflate/send: an
				// over-cap snapshot is DROPPED (the marshaled bytes fall out of
				// scope — never deflated, never shipped) and a per-session over-cap
				// flag is raised. In the DEFAULT (fail-safe) posture the Phase-39
				// hybrid detector reads that flag and degrades the session to the
				// pixel fallback (an over-cap page is effectively NO-GO); under the
				// --insecure DOM-only profile the detector never runs, so the over-
				// cap snapshot is simply DROPPED and the session stays on DOM
				// (degraded, never rendered) — the heap bound holds either way, no
				// bare error/OOM. The REL-01 dedup hash is
				// left un-advanced (we sent nothing).
				if snapshotOverCap(payload) {
					overCapFlag(sid).Store(true)
					stats.SnapshotsOverCap.Add(1)
					if log != nil {
						msg := "dom snapshot over cap; degrading to pixel fallback (DOS-01)"
						if cfg.Insecure {
							msg = "dom snapshot over cap; DROPPED, session kept on DOM (--insecure, no pixel fallback) (DOS-01)"
						}
						log.Debug(msg,
							slog.String("session_id", sid),
							slog.Int("bytes", len(payload)),
							slog.Int("cap", domSnapshotMaxBytes))
					}
					continue
				}
				// REL-01 dedup: coalesce (drop) a FullSnapshot byte-identical to
				// the last one SENT. This bounds a pathological identical-re-
				// snapshot storm (the P31 anti-instrument drove 88 near-identical
				// multi-MB snapshots) WITHOUT ever dropping a content-changing
				// snapshot: the empty about:blank→loaded transition, a SPA route
				// change, and any real mutation-driven re-snapshot all serialize
				// differently and pass. Dropping a re-snapshot identical to the
				// client's current state is safe for self-heal — no missed
				// mutation could change the DOM without changing the bytes.
				h := fnv.New64a()
				_, _ = h.Write(payload)
				sum := h.Sum64()
				if shouldCoalesceSnapshot(sum, lastSnapHash) {
					stats.SnapshotsCoalesced.Add(1)
					continue
				}
				lastSnapHash = sum
				n := seq.Add(1)
				// LOAD-01 (Phase 36): compress the PAYLOAD ONLY, here, before
				// SendFrameEnvelope — never the envelope or the shared writePump
				// (INV-11). Gated on the per-session negotiated caps.domDeflate
				// (deflateFlag): false until THIS connection's client acks, so an
				// old client always gets uncompressed. The dedup hash above stays
				// on the UNCOMPRESSED payload (content identity), so compression
				// never perturbs REL-01.
				env, _, rawLen := buildSnapshotFrame(n, payload, deflateFlag(sid).Load())
				sess.SendFrameEnvelope(env)
				stats.SnapshotEvents.Add(1)
				stats.SnapshotBytes.Add(uint64(len(env.Meta) + len(env.Payload)))
				stats.SnapshotBytesRaw.Add(uint64(len(env.Meta) + rawLen))
			default:
				n := seq.Add(1)
				msg, mErr := json.Marshal(domMutation{Type: "dom_mutation", Seq: n, Event: ev})
				if mErr != nil {
					continue
				}
				sess.Send(json.RawMessage(msg))
				stats.MutationEvents.Add(1)
				stats.MutationBytes.Add(uint64(len(msg)))
			}
		}
	}

	unbind, err := page.Expose("__ggDomEmit", func(arg gson.JSON) (interface{}, error) {
		forward(arg.Str())
		return nil, nil
	})
	if err != nil {
		return nil, stats, fmt.Errorf("dom: expose emit binding: %w", err)
	}

	// Inject rrweb-record + the recording bootstrap on every future document so it
	// survives the kiosk navigation and SPA route changes (EvalOnNewDocument
	// precedent). checkoutEveryNms drives REL-01's in-page periodic re-snapshot.
	bootstrap := string(recordBundle) + "\n;(" + recordBootstrapFn + ")(" + fmt.Sprintf("%d", resnapMs.Milliseconds()) + ");"
	removeScript, err := page.EvalOnNewDocument(bootstrap)
	if err != nil {
		_ = unbind()
		return nil, stats, fmt.Errorf("dom: inject rrweb-record: %w", err)
	}
	// Also install on the current document (best-effort; about:blank has nothing
	// to record, and the new-document injection covers the kiosk nav regardless).
	_, _ = page.Eval(bootstrap)

	if log != nil {
		log.Info("dom transport producer started (EXPERIMENTAL spike)",
			slog.String("session_id", sid),
			slog.Duration("resnapshot_interval", resnapMs))
	}

	stop := func() {
		liveProducers.Delete(sid)
		domDeflateNegotiated.Delete(sid) // LOAD-01 per-session negotiated-deflate flag
		domSnapshotOverCap.Delete(sid)   // DOS-01 per-session over-cap flag
		// Stop the in-page rrweb recorder + reset the realm flags. Best-effort:
		// the page may already be gone (crash teardown) — ignore the error.
		_, _ = page.Eval(`() => { try { if (window.__ggDomRecStop) { window.__ggDomRecStop(); window.__ggDomRecStop = null; } } catch (e) {} window.__ggDomRecording = false; }`)
		e := removeScript()
		u := unbind()
		if log != nil && (e != nil || u != nil) {
			log.Warn("dom producer stop had errors", slog.String("session_id", sid),
				slog.Any("remove_script", e), slog.Any("unbind", u))
		}
	}
	// Register the live producer so a WS reconnect can force a fresh FullSnapshot
	// to the new client through the WARM binding (Resync) rather than re-injecting:
	// the producer outlives a disconnect (grace window), and a re-Expose would race
	// the new binding's event listener against the immediate snapshot and lose it.
	liveProducers.Store(sid, &liveProducer{
		resetDedup: func() { mu.Lock(); lastSnapHash = 0; mu.Unlock() },
		reinvoke: func() {
			_, _ = page.Eval("(" + recordBootstrapFn + ")(" + fmt.Sprintf("%d", resnapMs.Milliseconds()) + ");")
		},
		stop: stop,
	})
	return stop, stats, nil
}

// liveProducer is the per-session handle a WS reconnect uses to re-sync a newly
// connected client WITHOUT re-injecting (which would race the fresh binding's
// event listener against the immediate snapshot and lose it). Populated by Start,
// removed by its stop.
type liveProducer struct {
	resetDedup func() // zero the REL-01 dedup so the forced snapshot is not coalesced
	reinvoke   func() // re-run the in-page recorder bootstrap → fresh FullSnapshot via the warm binding
	stop       func() // the producer's own idempotent teardown (rrweb binding/script/ticker) — the HYBRID-02 swap's OUTGOING stop
}

var liveProducers sync.Map // map[string]*liveProducer (session id → live producer)

// Resync forces the running DOM producer for sess to emit a fresh FullSnapshot to
// a newly (re)connected client, resetting the REL-01 dedup so it is not coalesced
// against what the prior client already received. Returns false when no producer
// is running for sess (the first connect — the caller starts one). The producer
// outlives a WS disconnect (grace window), so a reload reconnects to a warm
// binding; forcing a snapshot through it avoids the re-Expose race that leaves the
// reloaded mirror blank.
func Resync(sess *session.Session) bool {
	v, ok := liveProducers.Load(sess.ID)
	if !ok {
		return false
	}
	lp := v.(*liveProducer)
	lp.resetDedup()
	lp.reinvoke()
	return true
}

// shouldCoalesceSnapshot is the pure REL-01 dedup decision extracted for test:
// it reports whether a FullSnapshot whose serialized payload hashes to newHash
// should be coalesced (dropped), given the hash of the last snapshot that was
// SENT. The first snapshot (lastHash zero) always passes; thereafter a snapshot
// byte-identical to the last one sent is coalesced (the pathological identical-
// re-snapshot storm), while any content-changing snapshot (different bytes →
// different hash) always passes.
func shouldCoalesceSnapshot(newHash, lastHash uint64) bool {
	return lastHash != 0 && newHash == lastHash
}

// domSnapshotMaxBytes is the DOS-01 (SEC-v6.1-1) CONCRETE cap on the UNCOMPRESSED
// dom_snapshot payload the server builds and ships. 8 MiB sits comfortably above
// the measured Wikipedia 3.6 MB baseline (the one live public HYBRID proof, which
// MUST still pass — a false-positive fallback is forbidden) plus margin, and far
// below a heap-threatening size. A snapshot over this cap is DROPPED (never
// deflated/sent) and the session degrades to the pixel fallback (an over-cap page
// is effectively NO-GO), so a hostile compression-bomb DOM cannot amplify a small
// wire body into an unbounded server build or client heap. It is a CONSTANT, not a
// config knob, so it can never diverge from the client's DOM_SNAPSHOT_MAX_BYTES
// (web/dom-client.js) — an operator raising a server-only knob above a hardcoded
// client bound would false-abort legit at-cap snapshots. Keep the two in sync.
const domSnapshotMaxBytes = 8 << 20 // 8 MiB

// snapshotOverCap reports whether a serialized [Meta,FullSnapshot] payload exceeds
// the DOS-01 cap. Extracted as a pure predicate so the boundary (Wikipedia passes,
// a bomb is rejected) is unit-testable without a live page.
func snapshotOverCap(payload []byte) bool { return len(payload) > domSnapshotMaxBytes }

// domSnapshotOverCap records, per session id, whether the producer has DROPPED an
// over-cap snapshot (DOS-01). The Phase-39 hybrid detector reads it and treats an
// over-cap session as NO-GO (NoGoSnapshotTooLarge) → the DOM→pixel swap. Same
// per-session sync.Map pattern as domDeflateNegotiated; deleted by the producer stop.
var domSnapshotOverCap sync.Map // map[string]*atomic.Bool

// overCapFlag returns the per-session over-cap flag, creating it on first use.
func overCapFlag(sid string) *atomic.Bool {
	v, _ := domSnapshotOverCap.LoadOrStore(sid, new(atomic.Bool))
	return v.(*atomic.Bool)
}

// SnapshotOverCap reports whether session sid has DROPPED an over-cap snapshot
// (DOS-01). The hybrid detector unions this into its NO-GO decision so an over-cap
// page degrades to pixel. Default false (never stored). Sticky until the producer
// stop (a page that produced an over-cap snapshot keeps producing them).
func SnapshotOverCap(sid string) bool { return overCapFlag(sid).Load() }

// ForgetSnapshotOverCap drops the per-session over-cap flag (harness/test cleanup;
// the producer stop also deletes the map entry).
func ForgetSnapshotOverCap(sid string) { domSnapshotOverCap.Delete(sid) }

// domDeflateMinBytes is the min dom_snapshot payload worth compressing (LOAD-01,
// D-36-3): below this the raw-DEFLATE minimum overhead is not worth the CPU and
// could even grow the wire. The real targets are far above it (34-BASELINE §1:
// article 33 KB, heavy-app 307 KB); a near-blank about:blank snapshot falls below
// and is sent verbatim.
const domDeflateMinBytes = 1024

// domDeflateNegotiated is the per-session flag recording whether THIS session's
// client acked caps.domDeflate (can inflate a "deflate-raw" payload). It mirrors
// the statsRegistry / liveProducers sync.Map pattern. Default (never stored) is
// false, so an old client that never acks always receives uncompressed snapshots
// (INV-11 backward-compat). The server resets it to false on every WS (re)connect
// and sets it true on the client's select_transport{mode:"dom",domDeflate:true}.
var domDeflateNegotiated sync.Map // map[string]*atomic.Bool

// deflateFlag returns the per-session negotiated-deflate flag, creating it on
// first use. Callers read/store the *atomic.Bool.
func deflateFlag(sid string) *atomic.Bool {
	v, _ := domDeflateNegotiated.LoadOrStore(sid, new(atomic.Bool))
	return v.(*atomic.Bool)
}

// SetDeflateNegotiated records whether the client on session sid negotiated
// caps.domDeflate. Server-package plumbing (readLoop calls it on the client's ack;
// handleWS resets it to false on connect). The producer gates payload compression
// on this flag.
func SetDeflateNegotiated(sid string, ok bool) { deflateFlag(sid).Store(ok) }

// DeflateNegotiatedFor reports the current per-session negotiated-deflate flag
// (harness/test introspection, mirroring StatsFor). Default false.
func DeflateNegotiatedFor(sid string) bool { return deflateFlag(sid).Load() }

// deflateRaw compresses b with raw DEFLATE — NO zlib/gzip wrapper — so the client
// inflates it with DecompressionStream('deflate-raw') (LOAD-01 / D-36-1). Pure Go
// (compress/flate), so it compiles on BOTH build legs.
func deflateRaw(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(b); err != nil {
		_ = w.Close()
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// buildSnapshotFrame constructs the {meta,payload} FrameEnvelope for one
// serialized [Meta,FullSnapshot] group. When the client negotiated caps.domDeflate
// (negotiated) AND the payload is worth compressing (>= domDeflateMinBytes) AND
// raw DEFLATE actually shrinks it, it compresses the PAYLOAD ONLY and marks
// meta.enc="deflate-raw"; otherwise it sends the payload verbatim (enc empty).
// Returns the envelope, the chosen enc, and the RAW (pre-compression) payload
// length (for the LOAD-01 wire-byte-ratio stat). Extracted from the forward
// closure so the caps-gating + threshold + never-inflate-the-wire + enc-marking
// contract is unit-testable without a live page. It NEVER touches the FrameEnvelope
// shape or the shared writePump — pixel bytes are unaffected (INV-11).
func buildSnapshotFrame(seq uint64, payload []byte, negotiated bool) (session.FrameEnvelope, string, int) {
	enc := ""
	wire := payload
	if negotiated && len(payload) >= domDeflateMinBytes {
		if cz, err := deflateRaw(payload); err == nil && len(cz) < len(payload) {
			wire = cz
			enc = "deflate-raw"
		}
	}
	meta, _ := json.Marshal(domSnapshotMeta{Type: "dom_snapshot", Seq: seq, TS: time.Now().UnixMilli(), Enc: enc})
	return session.FrameEnvelope{Meta: meta, Payload: wire}, enc, len(payload)
}

// DriftCheck captures the SERVER page's live DOM node count via CDP
// (DOMSnapshot.captureSnapshot) — the renderer ground truth. It is PRODUCTION: the
// Phase-39 hybrid NO-GO detector (internal/dom/detect.go ClassifyNoGo) reuses it to
// find serializer-blind subtrees (a flattened-vs-serializable node-count divergence
// pierces closed shadow DOM), and a harness/test can compare it against the CLIENT
// mirror's reconstructed count to detect a silent desync (a dropped mutation over
// the lossy control mailbox). It is deliberately OFF the hot path — on-demand only,
// NEVER called from forward — because a full DOM snapshot capture is far too heavy
// to run per event; it complements (not replaces) the periodic re-snapshot self-heal.
func DriftCheck(page *rod.Page) (serverNodes int, err error) {
	if page == nil {
		return 0, fmt.Errorf("dom: DriftCheck: nil page")
	}
	res, err := (proto.DOMSnapshotCaptureSnapshot{ComputedStyles: []string{}}).Call(page)
	if err != nil {
		return 0, fmt.Errorf("dom: DriftCheck capture snapshot: %w", err)
	}
	// captureSnapshot returns a flattened array of documents (main + iframes);
	// each document's Nodes.NodeName has one entry per node, so its length is the
	// per-document node count. Sum across documents for the whole tree.
	for _, doc := range res.Documents {
		if doc == nil || doc.Nodes == nil {
			continue
		}
		serverNodes += len(doc.Nodes.NodeName)
	}
	return serverNodes, nil
}

// statsRegistry is the session→Stats registry the perf/domgate harness reads. The
// server records a producer's Stats under the session id on Start; the harness
// looks it up. Shipped DOM-tier diagnostics (retained per D-43-plumbing-retain);
// the pixel transports never touch it.
var statsRegistry sync.Map // map[string]*Stats

// RegisterStats records stats for sid (harness plumbing). Overwrites any prior.
func RegisterStats(sid string, s *Stats) { statsRegistry.Store(sid, s) }

// StatsFor returns the producer stats for sid, or nil if none (harness plumbing).
func StatsFor(sid string) *Stats {
	if v, ok := statsRegistry.Load(sid); ok {
		return v.(*Stats)
	}
	return nil
}

// eventType extracts the numeric rrweb EventType from a raw event without a full
// decode (only the "type" field), keeping the storm path cheap.
func eventType(ev json.RawMessage) int {
	var probe struct {
		Type int `json:"type"`
	}
	if err := json.Unmarshal(ev, &probe); err != nil {
		return -1
	}
	return probe.Type
}

// rewriteAssetURLs rewrites absolute http(s) resource URLs in a serialized rrweb
// event to the per-session /proxy route (ASSET-01) AND applies the INV-10 (v7.0)
// producer-side sanitization: it strips on* inline event-handler attributes,
// neutralizes javascript:/vbscript: URL schemes, drops <meta http-equiv=refresh>
// and <base href>, and routes CSS url()/@import (incl. rrweb's inlined _cssText)
// through /proxy — so the client fetches subresources THROUGH GlassGate and never
// contacts the target origin directly.
//
// This producer sanitization is DEFENSE-IN-DEPTH, layered under the two always-on
// boundaries that are the primary INV-10 mitigations: the no-allow-scripts mirror
// sandbox (UI-02 — neutralizes on*/javascript:/meta-refresh/SVG-script/form-submit)
// and the reconstruction-iframe CSP (web/browser.html — blocks every cross-origin
// subresource/beacon/@import/frame/object/form-action egress at the network layer,
// regardless of markup form). A sanitize decode-failure therefore degrades to those
// boundaries (never a hole); the CSP still blocks the un-rewritten egress in the
// mirror. It short-circuits (no decode) only when the raw bytes carry NONE of the
// sanitize triggers (the common no-URL/no-handler mouse/scroll/input mutation),
// keeping the storm path cheap.
func rewriteAssetURLs(ev json.RawMessage, sid string) json.RawMessage {
	if !bytes.Contains(ev, []byte(`http`)) &&
		!bytes.Contains(ev, []byte(`"on`)) &&
		!bytes.Contains(ev, []byte(`script:`)) && // javascript:/vbscript: incl. java\tscript:
		!bytes.Contains(ev, []byte(`@import`)) &&
		!bytes.Contains(ev, []byte(`_cssText`)) {
		return ev
	}
	var v any
	if err := json.Unmarshal(ev, &v); err != nil {
		return ev
	}
	walkRewrite(v, sid)
	out, err := json.Marshal(v)
	if err != nil {
		return ev
	}
	return out
}

// urlAttrs are the element attribute keys whose values are single resource URLs.
var urlAttrs = map[string]struct{}{
	"src": {}, "href": {}, "xlink:href": {}, "poster": {}, "data-src": {},
}

// walkRewrite recursively rewrites resource URLs AND sanitizes a decoded rrweb
// node/event: it routes asset URLs through /proxy, strips on* handler attributes,
// neutralizes javascript:/vbscript: schemes, and drops <meta http-equiv=refresh>
// / <base href> (INV-10 producer defense-in-depth; the mirror sandbox + CSP are
// the primary boundaries).
func walkRewrite(v any, sid string) {
	switch t := v.(type) {
	case map[string]any:
		if attrs, ok := t["attributes"].(map[string]any); ok {
			tag, _ := t["tagName"].(string)
			sanitizeAttrs(tag, attrs, sid)
		}
		// Inline <style> CSS lives in a text child's textContent (url() + @import).
		if tc, ok := t["textContent"].(string); ok && (strings.Contains(tc, "url(") || strings.Contains(tc, "@import")) {
			t["textContent"] = rewriteCSSURLs(tc, sid)
		}
		for _, val := range t {
			walkRewrite(val, sid)
		}
	case []any:
		for _, e := range t {
			walkRewrite(e, sid)
		}
	}
}

// sanitizeAttrs rewrites/neutralizes one element's serialized attribute map in
// place (INV-10). It is fidelity-neutral: on* handlers, javascript:/vbscript:
// URLs, <meta refresh> and <base href> never contribute to a faithful passive
// reconstruction (they are script/navigation controls the mirror must not honor),
// so removing them cannot regress GO/HYBRID rendering.
func sanitizeAttrs(tag string, attrs map[string]any, sid string) {
	// <meta http-equiv=refresh> auto-navigates the mirror. The no-allow-scripts
	// sandbox already blocks it (sandboxed automatic-features flag), but neutralize
	// at the source too — CSP cannot cover a frame self-navigation, and the mirror
	// is a passive display target (the SERVER drives navigation).
	if strings.EqualFold(tag, "meta") {
		if hev, ok := attrs["http-equiv"].(string); ok && strings.EqualFold(strings.TrimSpace(hev), "refresh") {
			delete(attrs, "http-equiv")
			delete(attrs, "content")
		}
	}
	// <base href> rewrites relative-URL resolution for the whole mirror doc. CSP
	// base-uri 'none' is the backstop; drop it here too (fidelity-neutral — every
	// serialized subresource URL is already absolute and /proxy-rewritten).
	if strings.EqualFold(tag, "base") {
		delete(attrs, "href")
	}
	for k, val := range attrs {
		// Strip on* inline event-handler attributes. They never execute in the
		// no-allow-scripts mirror (UI-02); removing them is fidelity-neutral
		// defense-in-depth vs a sandbox-escape / mXSS handler reconstitution.
		if len(k) >= 3 && (k[0] == 'o' || k[0] == 'O') && (k[1] == 'n' || k[1] == 'N') {
			delete(attrs, k)
			continue
		}
		s, ok := val.(string)
		if !ok {
			continue
		}
		switch {
		case k == "srcset":
			attrs[k] = rewriteSrcset(s, sid)
		case k == "style" || k == "_cssText":
			// _cssText is rrweb's inlined external stylesheet text (inlineStylesheet
			// default) — route its url()/@import through /proxy like inline <style>.
			attrs[k] = rewriteCSSURLs(s, sid)
		default:
			if _, isURL := urlAttrs[k]; isURL {
				attrs[k] = sanitizeURLAttr(s, sid)
			}
		}
	}
}

// sanitizeURLAttr neutralizes a dangerous-scheme URL attribute (javascript:/
// vbscript: → inert "#") else routes it through /proxy. data:/blob:/relative are
// left to proxyURL (data: images are self-contained/no-egress, CSP-allowed).
func sanitizeURLAttr(raw, sid string) string {
	if dangerousURLScheme(raw) {
		return "#"
	}
	return proxyURL(raw, sid)
}

// dangerousURLScheme reports whether raw's URL scheme is javascript: or vbscript:,
// parsing the scheme the way a browser does — ignoring leading/embedded ASCII
// whitespace and control chars (so java\tscript: / " javascript:" are caught).
func dangerousURLScheme(raw string) bool {
	var b strings.Builder
	for _, r := range raw {
		switch r {
		case ' ', '\t', '\n', '\r', '\f', 0:
			continue
		case ':':
			scheme := strings.ToLower(b.String())
			return scheme == "javascript" || scheme == "vbscript"
		}
		if r == '/' || r == '?' || r == '#' {
			return false // scheme cannot contain these; not a scheme-bearing URL
		}
		b.WriteRune(r)
	}
	return false
}

// proxyURL maps one absolute http(s) URL to /proxy/{sid}?u=<escaped>. A
// non-absolute or non-http URL (data:, blob:, relative, javascript:) is left
// untouched — the client cannot fetch it via the proxy and the POC does not try.
func proxyURL(raw, sid string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return raw
	}
	return "/proxy/" + sid + "?u=" + url.QueryEscape(raw)
}

// rewriteSrcset rewrites each URL in a srcset ("url1 1x, url2 2x") value.
func rewriteSrcset(s, sid string) string {
	parts := strings.Split(s, ",")
	for i, p := range parts {
		fields := strings.Fields(strings.TrimSpace(p))
		if len(fields) == 0 {
			continue
		}
		fields[0] = proxyURL(fields[0], sid)
		parts[i] = strings.Join(fields, " ")
	}
	return strings.Join(parts, ", ")
}

// rewriteCSSURLs rewrites every url(...) occurrence AND every bare-string
// @import "..." in a CSS string to the /proxy route (INV-10: a CSS-exfil/@import
// beacon inside inline style / <style> / _cssText routes through GlassGate, not the
// target origin; the reconstruction CSP is the network backstop).
func rewriteCSSURLs(css, sid string) string {
	css = rewriteCSSImports(css, sid)
	var b strings.Builder
	for {
		i := strings.Index(css, "url(")
		if i < 0 {
			b.WriteString(css)
			break
		}
		b.WriteString(css[:i+4])
		css = css[i+4:]
		j := strings.Index(css, ")")
		if j < 0 {
			b.WriteString(css)
			break
		}
		inner := strings.TrimSpace(css[:j])
		quote := ""
		if len(inner) >= 2 && (inner[0] == '\'' || inner[0] == '"') {
			quote = string(inner[0])
			inner = strings.Trim(inner, quote)
		}
		b.WriteString(quote + proxyURL(inner, sid) + quote)
		css = css[j:]
	}
	return b.String()
}

// rewriteCSSImports rewrites the bare-string @import form (@import "url" /
// @import 'url') to /proxy. The @import url(...) form is handled by the url() loop
// in rewriteCSSURLs, so this covers only the quoted-string variant it would miss.
func rewriteCSSImports(css, sid string) string {
	const kw = "@import"
	var b strings.Builder
	for {
		i := strings.Index(css, kw)
		if i < 0 {
			b.WriteString(css)
			break
		}
		b.WriteString(css[:i+len(kw)])
		css = css[i+len(kw):]
		// Copy inter-token whitespace verbatim.
		w := 0
		for w < len(css) && (css[w] == ' ' || css[w] == '\t' || css[w] == '\n' || css[w] == '\r' || css[w] == '\f') {
			w++
		}
		b.WriteString(css[:w])
		css = css[w:]
		// Only the quoted-string form here; @import url(...) is left for the url() loop.
		if len(css) == 0 || (css[0] != '"' && css[0] != '\'') {
			continue
		}
		q := css[0]
		end := strings.IndexByte(css[1:], q)
		if end < 0 {
			b.WriteString(css)
			css = ""
			break
		}
		inner := css[1 : 1+end]
		b.WriteByte(q)
		b.WriteString(proxyURL(inner, sid))
		b.WriteByte(q)
		css = css[1+end+1:]
	}
	return b.String()
}
