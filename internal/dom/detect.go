package dom

// HYBRID-01 (v7.0): the server-side NO-GO content-class detector that decides when
// a DOM-mode session must fall back to the pixel transport instead of serving a
// broken mirror. It is the correctness precondition for graduating the DOM tier to
// main (a canvas/video/DRM/opaque page opened in --transport dom must get a WORKING
// page, not a silently-incomplete reconstruction).
//
// Detection uses the SERVER's renderer-level CDP access — NOT solely an in-page
// attachShadow hook, which provably MISSES declarative closed shadow DOM
// (<template shadowrootmode="closed">), parser-created and never calling
// attachShadow (red-team F3). Two complementary signals, unioned:
//
//   1. NODE-COUNT DIVERGENCE (the F3 mechanism): the CDP DOMSnapshot.captureSnapshot
//      FLATTENED node count (renderer ground truth, incl. author closed shadow
//      subtrees + same-origin iframe docs) vs the count of nodes an in-page walk —
//      restricted to rrweb's VISIBILITY (top doc + OPEN shadow roots + same-origin
//      iframe docs; closed roots return null) — can see. A material excess of CDP
//      nodes over serializable nodes is a serializer-BLIND subtree (a closed shadow
//      root, declarative or imperative), which rrweb cannot carry -> NO-GO.
//   2. RICH-MEDIA / OPAQUE-CONTEXT element scan: <canvas>/WebGL and <video> (rrweb
//      serializes the element but never the bitmap / decoded frames -> a static or
//      blank box) and cross-origin <iframe> (SOP-opaque contentDocument -> a
//      serializer-blind nested context). These are STRUCTURAL walls (31-SUMMARY:
//      canvas/video are the pixel-fallback boundary), detected directly rather than
//      via divergence (a canvas IS serialized, just uselessly, so it shows no node
//      divergence).
//
// FAIL-SAFE posture (locked D-v7.0-fail-safe-fallback): the detector is CONSERVATIVE
// (a large divergence margin) so a GO/HYBRID page (the Wikipedia 3.6 MB baseline, a
// text article) is NEVER falsely demoted; a transient CDP error yields NoGoNone (the
// driver re-evaluates next tick), never a spurious fallback. The residual gap — a
// closed shadow subtree SMALLER than the divergence margin — is DOCUMENTED (SUMMARY):
// it is bounded (a small blind region), the periodic re-snapshot + REL-01 drift
// oracle still bound whole-page fidelity, and the sanctioned answer is that a
// suspected-but-unclassifiable blind subtree falls back to pixels with a
// user-visible affordance rather than a silent hole.

import (
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/session"
)

// NoGoClass names why a DOM-mode page cannot be faithfully reconstructed. The empty
// value (NoGoNone) means GO/HYBRID — safe to keep on the DOM transport.
type NoGoClass string

const (
	NoGoNone             NoGoClass = ""
	NoGoCanvas           NoGoClass = "canvas"              // <canvas>/WebGL: element serialized, bitmap never
	NoGoVideo            NoGoClass = "video"               // <video>: decoded frames never cross the DOM stream
	NoGoCrossOrigin      NoGoClass = "cross-origin-iframe" // SOP-opaque nested browsing context
	NoGoBlindSubtree     NoGoClass = "blind-subtree"       // CDP-vs-serializable node divergence: closed shadow DOM etc.
	NoGoSnapshotTooLarge NoGoClass = "snapshot-too-large"  // DOS-01: serialized snapshot over domSnapshotMaxBytes (drop + fall back)
)

// canvasMinArea is the minimum canvas bitmap area (px^2) that counts as a real
// drawing surface. Below it (a <=64x64 tracking/spacer canvas) is ignored so a
// benign tiny canvas on an otherwise-GO page never forces a false-positive fallback.
const canvasMinArea = 64 * 64

// blindSubtreeMargin is the CONSERVATIVE node-count divergence (CDP flattened minus
// in-page serializable) above which a serializer-blind subtree (closed shadow DOM)
// is declared. It absorbs the small structural delta between CDP's flattened count
// and the in-page walk (document/text-node bookkeeping, any UA-shadow the capture
// includes) so a GO page with no blind subtree stays well under it. Tuned against
// the perf/domgate corpus (39-SUMMARY): a text article measures a single-digit
// delta; the closed-shadow fixture's ~100-node blind roots measure far above it.
// Fail-safe bias: larger = fewer false positives, at the cost of missing a tiny
// closed root (the documented residual, still bounded by the re-snapshot self-heal).
const blindSubtreeMargin = 40

// crossOriginViewportFrac is the fraction of the viewport a CROSS-ORIGIN iframe
// must cover to count as NO-GO. A page whose PRIMARY content is a cross-origin
// embed (a viewport-dominating app the SOP makes serializer-opaque) cannot be
// reconstructed. But peripheral cross-origin AD iframes (300x250, 728x90, …) are
// "inert placeholders either way" (31-SUMMARY) — the mirror shows them blank, which
// is ACCEPTABLE; demoting an ad-laden article to pixels for them would be a
// forbidden false-positive fidelity regression (locked NO-FALSE-POSITIVE). So only
// a cross-origin iframe covering >= this fraction of the viewport trips the class.
const crossOriginViewportFrac = 0.5

// NoGoResult is one detector pass over the server page. Class is the classification;
// the counts are retained for the harness/logs (the measured false-positive/negative
// evidence) and for the driver's debug logging.
type NoGoResult struct {
	Class              NoGoClass
	ServerNodes        int // CDP DOMSnapshot flattened node count (renderer ground truth)
	SerializableNodes  int // nodes an rrweb-visibility in-page walk can see
	Divergence         int // ServerNodes - SerializableNodes (blind-subtree signal)
	Canvas             int // real (>= canvasMinArea) <canvas> elements
	Video              int // <video> elements
	CrossOriginIframes int // SOP-opaque <iframe> (contentDocument unreachable)
}

// IsNoGo reports whether this classification demands a pixel fallback.
func (r NoGoResult) IsNoGo() bool { return r.Class != NoGoNone }

// classifyCounts is the PURE classification decision, extracted from the live-page
// capture so the class boundaries (rich-media precedence, the divergence margin, the
// GO case) are unit-testable without a browser. Precedence: an explicit rich-media /
// opaque-context element wins over the divergence heuristic (it is the more specific,
// more certain signal); the blind-subtree divergence is the catch-all for the
// serializer-invisible classes an element scan cannot name.
func classifyCounts(serverNodes, serializableNodes, canvas, video, crossOrigin int) NoGoResult {
	r := NoGoResult{
		ServerNodes:        serverNodes,
		SerializableNodes:  serializableNodes,
		Divergence:         serverNodes - serializableNodes,
		Canvas:             canvas,
		Video:              video,
		CrossOriginIframes: crossOrigin,
	}
	switch {
	case canvas > 0:
		r.Class = NoGoCanvas
	case video > 0:
		r.Class = NoGoVideo
	case crossOrigin > 0:
		r.Class = NoGoCrossOrigin
	case r.Divergence >= blindSubtreeMargin:
		r.Class = NoGoBlindSubtree
	default:
		r.Class = NoGoNone
	}
	return r
}

// domScanJS is the in-page rrweb-VISIBILITY node walk + rich-media/opaque scan. It
// counts every node reachable the way rrweb serializes — descending OPEN shadow roots
// (a closed root's .shadowRoot is null, exactly rrweb's blindness) and SAME-ORIGIN
// iframe documents (rrweb inlines them; a cross-origin one throws/returns null and is
// tallied as an opaque context) — and tallies real canvases, videos, and opaque
// iframes. It is a READ-ONLY measurement (no DOM injection into the target realm
// beyond evaluation), off the hot path (the driver ticks it, never `forward`).
var domScanJS = `() => {
  var canvas = 0, video = 0, xo = 0;
  var vpArea = (window.innerWidth || 1) * (window.innerHeight || 1);
  function visit(node) {
    var n = 1; // count this node (any type: element/text/comment/doctype/document)
    if (node.nodeType === 1) {
      var tag = node.tagName;
      if (tag === "CANVAS") {
        if (((node.width | 0) * (node.height | 0)) >= ` + fmt.Sprintf("%d", canvasMinArea) + `) canvas++;
      } else if (tag === "VIDEO") {
        video++;
      } else if (tag === "IFRAME") {
        var idoc = null;
        try { idoc = node.contentDocument; } catch (e) { idoc = null; }
        if (idoc) {
          n += visit(idoc); // same-origin: rrweb inlines it
        } else {
          // Cross-origin/opaque nested context. Only a VIEWPORT-DOMINATING embed is
          // NO-GO; peripheral ad iframes are acceptably-blank (see crossOriginViewportFrac).
          var r = node.getBoundingClientRect();
          if ((r.width * r.height) >= ` + fmt.Sprintf("%v", crossOriginViewportFrac) + ` * vpArea) xo++;
        }
      }
      if (node.shadowRoot) { n += visit(node.shadowRoot); } // OPEN shadow only; closed -> null (blind)
    }
    var kids = node.childNodes;
    for (var i = 0; i < kids.length; i++) n += visit(kids[i]);
    return n;
  }
  var serializable = visit(document);
  return JSON.stringify({ serializable: serializable, canvas: canvas, video: video, xo: xo });
}`

// domScan is the decoded result of domScanJS.
type domScan struct {
	Serializable int `json:"serializable"`
	Canvas       int `json:"canvas"`
	Video        int `json:"video"`
	XO           int `json:"xo"`
}

// ClassifyNoGo runs one detector pass over the SERVER page: it captures the CDP
// flattened node count (DriftCheck — the renderer ground truth) and the in-page
// rrweb-visibility scan, then classifies. A nil page or a CDP/eval error yields
// NoGoNone with the error, so the driver treats a transient failure as "keep DOM,
// re-evaluate next tick" (fail-safe: an error is never a spurious demotion). It is
// on-demand only (the hybrid driver's ticker), NEVER on the mutation hot path.
func ClassifyNoGo(page *rod.Page) (NoGoResult, error) {
	if page == nil {
		return NoGoResult{}, fmt.Errorf("dom: ClassifyNoGo: nil page")
	}
	serverNodes, err := DriftCheck(page)
	if err != nil {
		return NoGoResult{}, err
	}
	res, err := page.Eval(domScanJS)
	if err != nil {
		return NoGoResult{}, fmt.Errorf("dom: ClassifyNoGo scan: %w", err)
	}
	var scan domScan
	if err := json.Unmarshal([]byte(res.Value.Str()), &scan); err != nil {
		return NoGoResult{}, fmt.Errorf("dom: ClassifyNoGo decode scan: %w", err)
	}
	return classifyCounts(serverNodes, scan.Serializable, scan.Canvas, scan.Video, scan.XO), nil
}

// --- HYBRID-02 swap plumbing ------------------------------------------------
// These reuse the established per-session sync.Map pattern (liveProducers /
// statsRegistry / domDeflateNegotiated) so the server package can drive the
// mid-session DOM→pixel swap WITHOUT threading producer handles through handleWS
// and WITHOUT adding a DOM field to the transport-agnostic session.Session.

// HasLiveProducer reports whether a DOM producer is currently running for sid
// (test/leak-check introspection: after a swap it must be false — the producer's
// rrweb binding/script/ticker were torn down, not leaked). Mirrors StatsFor.
func HasLiveProducer(sid string) bool {
	_, ok := liveProducers.Load(sid)
	return ok
}

// StopProducer invokes the running DOM producer's own idempotent teardown for
// sess (rrweb binding + injected script + re-snapshot ticker) and returns false
// when none is running. It is the HYBRID-02 swap's OUTGOING stop: the swap calls
// it BEFORE starting the pixel producer, and NOT through Session.SetStreamStop's
// single overwriting slot (a second SetStreamStop would silently drop this
// teardown → a leak, red-team F2). Idempotent: the producer's stop deletes its
// liveProducers entry, so a second call is a no-op.
func StopProducer(sess *session.Session) bool {
	v, ok := liveProducers.Load(sess.ID)
	if !ok {
		return false
	}
	v.(*liveProducer).stop()
	return true
}

// hybridFellBack records, per session id, whether the session has already
// hybrid-swapped DOM→pixel. It is consulted on a WS (re)connect so a client
// reconnecting to an already-fallen-back session resumes on PIXEL (never
// re-injects a DOM producer). Same sync.Map pattern as domDeflateNegotiated.
var hybridFellBack sync.Map // map[string]*atomic.Bool

func fellBackFlag(sid string) *atomic.Bool {
	v, _ := hybridFellBack.LoadOrStore(sid, new(atomic.Bool))
	return v.(*atomic.Bool)
}

// SetFellBack records that session sid has swapped to the pixel fallback.
func SetFellBack(sid string, v bool) { fellBackFlag(sid).Store(v) }

// FellBackToPixel reports whether session sid has hybrid-swapped to pixel. Default
// false (never stored) — a fresh DOM session starts eligible for reconstruction.
func FellBackToPixel(sid string) bool { return fellBackFlag(sid).Load() }

// ForgetFellBack drops the per-session fell-back flag (called from the composed
// teardown at session Close so the map does not retain dead sessions).
func ForgetFellBack(sid string) { hybridFellBack.Delete(sid) }
