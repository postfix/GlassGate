// Package dom is the Phase-31 (v6.0) EXPERIMENTAL, THROWAWAY DOM-transport
// producer. It is the additive counterpart of internal/stream's pixel screencast
// producer: instead of shipping encoded JPEG/tile frames, it injects rrweb-record
// into the server-side page and forwards the serialized DOM (a FullSnapshot) plus
// the incremental mutation stream to the session's single-writer mailbox, which a
// client reconstructs with rrweb-replay in a sandboxed iframe.
//
// It exists ONLY to MEASURE the DOM-transport feasibility gate (GATE-01/02/03);
// it is built to the shortest trustworthy-measurement path, not to ship. On a
// NO-GO decision the whole spike branch is dropped.
//
// Additive-only discipline (ARCHITECTURE §3, §8): the DOM tier is a DISTINCT
// producer that reuses the TRANSPORT-AGNOSTIC half of the seam — Session.Send
// (control mailbox, cap-16 drop-oldest) and Session.SendFrameEnvelope (frames
// mailbox, cap-1 latest-wins) — and does NOT implement session.FrameSink and does
// NOT start the CDP screencast. Both mailboxes are LOSSY (correct for pixels,
// hazardous for an ordered mutation log): a dropped mutation permanently desyncs
// the mirror, so REL-01 self-heals via a periodic full re-snapshot (rrweb's
// in-page checkoutEveryNms). The measured question is whether that is sufficient
// under a heavy SPA or whether a dedicated reliable channel (REL-02) is required.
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
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-rod/rod"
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

// Stats is the producer's throwaway, atomic instrumentation for the Phase-31
// harness (GATE-02). Read out-of-band via the accessor returned by Start; never
// on the hot path beyond a bump. It counts what the SERVER produced, so the
// harness can compare against what the CLIENT applied (the P2 drop/backlog
// signal) and size the snapshot vs mutation byte split (P1).
type Stats struct {
	SnapshotEvents atomic.Uint64 // FullSnapshot groups emitted (initial + re-snapshots)
	MutationEvents atomic.Uint64 // incremental events forwarded
	SnapshotBytes  atomic.Uint64 // wire bytes of dom_snapshot payloads
	MutationBytes  atomic.Uint64 // wire bytes of dom_mutation control messages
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
				group := []json.RawMessage{ev}
				if pendingMeta != nil {
					group = []json.RawMessage{pendingMeta, ev}
					pendingMeta = nil
				}
				payload, mErr := json.Marshal(group)
				if mErr != nil {
					continue
				}
				n := seq.Add(1)
				meta, _ := json.Marshal(domSnapshotMeta{Type: "dom_snapshot", Seq: n, TS: time.Now().UnixMilli()})
				sess.SendFrameEnvelope(session.FrameEnvelope{Meta: meta, Payload: payload})
				stats.SnapshotEvents.Add(1)
				stats.SnapshotBytes.Add(uint64(len(meta) + len(payload)))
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
		e := removeScript()
		u := unbind()
		if log != nil && (e != nil || u != nil) {
			log.Warn("dom producer stop had errors", slog.String("session_id", sid),
				slog.Any("remove_script", e), slog.Any("unbind", u))
		}
	}
	return stop, stats, nil
}

// StatsFor is the session→Stats registry the in-process gate harness reads. The
// server records a producer's Stats under the session id on Start; the harness
// looks it up. Throwaway measurement plumbing only — not used by the production
// pixel path.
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
// event to the per-session /proxy route (ASSET-01), so the client fetches
// subresources THROUGH GlassGate and never contacts the target origin directly.
// It is a minimal, structural rewrite (throwaway): it walks the decoded event and
// rewrites element attributes src/href/srcset/xlink:href and CSS url() inside
// style attributes / <style> text. It short-circuits (no decode) when the raw
// bytes carry no "http (the common no-URL mutation), keeping the storm path cheap.
func rewriteAssetURLs(ev json.RawMessage, sid string) json.RawMessage {
	if !bytes.Contains(ev, []byte(`http`)) {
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

// walkRewrite recursively rewrites resource URLs in a decoded rrweb node/event.
func walkRewrite(v any, sid string) {
	switch t := v.(type) {
	case map[string]any:
		if attrs, ok := t["attributes"].(map[string]any); ok {
			for k, val := range attrs {
				s, ok := val.(string)
				if !ok {
					continue
				}
				switch {
				case k == "srcset":
					attrs[k] = rewriteSrcset(s, sid)
				case k == "style":
					attrs[k] = rewriteCSSURLs(s, sid)
				default:
					if _, isURL := urlAttrs[k]; isURL {
						attrs[k] = proxyURL(s, sid)
					}
				}
			}
		}
		// Inline <style> CSS lives in a text child's textContent.
		if tc, ok := t["textContent"].(string); ok && strings.Contains(tc, "url(") {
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

// rewriteCSSURLs rewrites every url(...) occurrence in a CSS string to the proxy.
func rewriteCSSURLs(css, sid string) string {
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
