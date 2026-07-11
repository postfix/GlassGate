package main

import (
	"fmt"
	"sort"
	"strings"
)

// Report is the full machine-readable gate measurement (GATE-02) written as
// domgate-results.json.
type Report struct {
	StartedAt    string              `json:"startedAt"`
	FinishedAt   string              `json:"finishedAt"`
	Config       map[string]any      `json:"config"`
	Classes      []ClassResult       `json:"classes"`
	Interactions []InteractionResult `json:"interactions"`
	IME          IMEResult           `json:"ime"`
	Storms       []StormResult       `json:"storms"`
	Memory       []MemoryResult      `json:"memory"`
	Robustness   []RobustnessResult  `json:"robustness"`

	// Phase-34 MEAS-03 baseline surface (measure-only; see 34-PLAN 34-03).
	Baseline        []BaselineClass       `json:"baseline,omitempty"`        // N-trial p50/p95 variance per GO/HYBRID class
	Reconnects      []ReconnectResult     `json:"reconnects,omitempty"`      // F-32 reconnect re-render outcome (dom + tile)
	ClipboardBefore ClipboardBeforeResult `json:"clipboardBefore,omitempty"` // Phase-37 "before": copy/paste absent in dom/shared

	// Phase-35 ASSET-04 cross-session warm-cache probe (D-35-7): baseline (cache
	// off) vs after (cache on), scored on deterministic loopback-valid COUNTS.
	WarmCache []WarmCacheResult `json:"warmCache,omitempty"`

	// Phase-36 LOAD-01/02/03 probe (D-36-5): dom_snapshot payload compression
	// baseline (DomDeflate off) vs after (on) on the article + heavy-app fixtures,
	// scored on the deterministic loopback-valid wire-byte ratio + Go-server-CPU
	// delta (gated) plus the localhost-valid first-paint/reveal timing (not gated).
	Load []LoadResult `json:"load,omitempty"`
}

// WarmCacheResult is one arm of the cross-session warm-cache probe (D-35-7): two
// sessions loading the SAME article fixture through the SAME server, with the
// global asset cache off (baseline) or on (after). Session 1 is cold (populates
// the cache); session 2 is warm. Session2UpstreamFetches is the cross-session
// redundant-upstream count the phase drives toward 0; the CookieCDPCalls fields
// show the per-origin cookie-CDP-round-trip amortization.
type WarmCacheResult struct {
	Class                   string   `json:"class"`
	CacheEnabled            bool     `json:"cacheEnabled"`
	Session1UpstreamFetches uint64   `json:"session1UpstreamFetches"` // cold: fills the cache
	Session2UpstreamFetches uint64   `json:"session2UpstreamFetches"` // warm: cross-session redundant upstream (-> 0)
	Session2CacheHits       uint64   `json:"session2CacheHits"`
	Session1CookieCDPCalls  uint64   `json:"session1CookieCdpCalls"`
	Session2CookieCDPCalls  uint64   `json:"session2CookieCdpCalls"`
	Session1Requests        uint64   `json:"session1Requests"`
	Session2Requests        uint64   `json:"session2Requests"`
	Notes                   []string `json:"notes,omitempty"`
}

// LoadResult is one arm of the Phase-36 LOAD probe (D-36-5): one content class
// (article / heavy-app) loaded over the dom transport with DomDeflate off
// (baseline) or on (after). The deterministic loopback-valid signals are the
// snapshot wire vs raw bytes (their ratio is the LOAD-01 compression win) and the
// Go-server-CPU delta; FirstPaint/Reveal are localhost-valid latency (loopback is
// bandwidth-free → they UNDERSTATE the real-network win — not variance-gated).
type LoadResult struct {
	Class               string   `json:"class"`
	DomDeflate          bool     `json:"domDeflate"`          // arm: false = baseline, true = after
	Negotiated          bool     `json:"negotiated"`          // server recorded the client's domDeflate ack
	SnapshotWireBytes   uint64   `json:"snapshotWireBytes"`   // producer WIRE bytes (compressed when on)
	SnapshotRawBytes    uint64   `json:"snapshotRawBytes"`    // pre-compression bytes of the same snapshots
	Snapshots           uint64   `json:"snapshots"`           // full snapshots produced during the load
	FirstPaintConnectMs float64  `json:"firstPaintConnectMs"` // connect → first snapshot applied
	RevealConnectMs     float64  `json:"revealConnectMs"`     // connect → first NON-BLANK reveal (LOAD-02/03 headline)
	RebuildConnectMs    float64  `json:"rebuildConnectMs"`    // connect → rrweb rebuild
	DecodeErrors        uint64   `json:"decodeErrors"`        // LOAD-01: client decode/inflate failures (must be 0)
	GoServerCPUMs       float64  `json:"goServerCpuMs"`       // Go-server-process CPU over the load (localhost-valid)
	Notes               []string `json:"notes,omitempty"`
}

// ClassResult is the steady-state metric set for one content class × transport.
type ClassResult struct {
	Class     string `json:"class"`
	Transport string `json:"transport"`
	URL       string `json:"url"`
	Error     string `json:"error,omitempty"`

	// localhost-valid (CPU/latency/sizes)
	InitialSnapshotBytes uint64  `json:"initialSnapshotBytes"` // dom: first snapshot payload; pixel: 0 (see notes)
	FirstPaintMs         float64 `json:"firstPaintMs"`         // wallclock tab-open → first visible render
	FirstPaintConnectMs  float64 `json:"firstPaintConnectMs"`  // dom: WS-connect → first non-blank snapshot (LOAD-03 headline)
	RebuildConnectMs     float64 `json:"rebuildConnectMs"`     // dom: WS-connect → rrweb reveal (rebuilt)
	FirstPaintCreateMs   float64 `json:"firstPaintCreateMs"`   // session-create → first render (server-render-inclusive)
	WindowSec            float64 `json:"windowSec"`
	PageMutationsPerSec  float64 `json:"pageMutationsPerSec"` // fixture DOM ops/sec (ground truth)
	RecordsPerSec        float64 `json:"recordsPerSec"`       // rrweb events enqueued/sec (dom)
	AppliedPerSec        float64 `json:"appliedPerSec"`       // rrweb events applied on client/sec (dom)
	ServerLongTaskMs     float64 `json:"serverLongTaskMs"`    // dom P1: server-main-thread longtask in window
	ServerLongTasks      uint64  `json:"serverLongTasks"`
	ServerBrowserCPUMs   float64 `json:"serverBrowserCpuMs"` // server chromium tree CPU in window
	GoProcCPUMs          float64 `json:"goProcCpuMs"`        // harness Go process CPU in window
	ServerBrowserRSSKB   uint64  `json:"serverBrowserRssKb"` // end-of-window server chromium RSS
	ClientHeapBytes      uint64  `json:"clientHeapBytes"`    // dom: client usedJSHeapSize
	AddEventErrors       uint64  `json:"addEventErrors"`     // dom: rrweb applyMutation throws (#1414 drift)
	DriftDrops           int64   `json:"driftDrops"`         // dom: records enqueued − applied (mailbox drops)
	Snapshots            uint64  `json:"snapshots"`          // dom: full snapshots applied (initial + REL-01)

	// subresource /proxy waterfall (dom only; MEAS-03 D-34-2). Per-session deltas
	// over the full session (load-phase metric), nil-safe (0 if no /proxy usage).
	ProxyRequests         uint64 `json:"proxyRequests"`
	ProxyUpstreamFetches  uint64 `json:"proxyUpstreamFetches"`
	ProxyRedundantFetches uint64 `json:"proxyRedundantFetches"`
	ProxyConnDials        uint64 `json:"proxyConnDials"`
	ProxyConnReused       uint64 `json:"proxyConnReused"`
	ProxyTLSHandshakes    uint64 `json:"proxyTlsHandshakes"`
	ProxyBytesRelayed     uint64 `json:"proxyBytesRelayed"`

	// network-dependent (raw wire bytes; honest only over a real link)
	WireBytesProduced  uint64  `json:"wireBytesProduced"`  // dom: snap+mut produced; pixel: BytesSentTotal delta
	WireBytesDelivered uint64  `json:"wireBytesDelivered"` // dom: client-received
	WireBytesPerSec    float64 `json:"wireBytesPerSec"`    // produced bytes/sec

	Notes []string `json:"notes,omitempty"`
}

// Percentile is the N-trial variance summary for one deterministic signal
// (MEAS-03). CVPct = 100·stddev/mean; VarianceOK = CVPct < 10 OR the signal is
// integer-exact across trials (Min==Max, byte/count signals).
type Percentile struct {
	P50        float64 `json:"p50"`
	P95        float64 `json:"p95"`
	Min        float64 `json:"min"`
	Max        float64 `json:"max"`
	CVPct      float64 `json:"cvPct"`
	N          int     `json:"n"`
	VarianceOK bool    `json:"varianceOk"`
}

// SignalStats aggregates the deterministic per-trial signals for one transport.
type SignalStats struct {
	FirstPaintConnectMs   Percentile `json:"firstPaintConnectMs"`
	ServerBrowserCPUMs    Percentile `json:"serverBrowserCpuMs"`
	WireBytesProduced     Percentile `json:"wireBytesProduced"`
	InitialSnapshotBytes  Percentile `json:"initialSnapshotBytes"`
	ProxyUpstreamFetches  Percentile `json:"proxyUpstreamFetches"`
	ProxyRedundantFetches Percentile `json:"proxyRedundantFetches"`
}

// BaselineClass pairs the dom vs tile N-trial variance for one GO/HYBRID class.
type BaselineClass struct {
	Class string      `json:"class"`
	Dom   SignalStats `json:"dom"`
	Tile  SignalStats `json:"tile"`
}

// ReconnectResult is the F-32 reconnect re-render verdict for one transport
// (D-34-4): after a client reload, does the mirror re-render non-blank?
type ReconnectResult struct {
	Transport                 string   `json:"transport"`
	Outcome                   string   `json:"outcome"` // "pass" | "fail"
	Blank                     bool     `json:"blank"`
	ReSnapshots               uint64   `json:"reSnapshots"`               // dom: snapshots applied after reconnect
	ReconnectRedundantFetches uint64   `json:"reconnectRedundantFetches"` // /proxy redundant re-fetches on reconnect (ASSET/Phase-35 lever)
	AddEventErrors            uint64   `json:"addEventErrors"`
	Notes                     []string `json:"notes,omitempty"`
}

// ClipboardBeforeResult is the honest Phase-37 "before": in dom/shared mode the
// mirror is a sandboxed rebuild with no clipboard bridge (D-34-4).
type ClipboardBeforeResult struct {
	CopyOutWorks bool     `json:"copyOutWorks"`
	PasteInWorks bool     `json:"pasteInWorks"`
	Method       string   `json:"method"` // "structural" | "behavioral"
	Notes        []string `json:"notes,omitempty"`
}

// wireByteRatios pairs Baseline dom-vs-tile entries per class: steady =
// dom steady wire bytes / tile steady wire bytes; snapshot = dom initial-snapshot
// bytes / tile steady wire bytes (tile has no snapshot; its cost is the stream).
// 0 when the tile denominator is 0 (surfaced in summary + the baseline doc).
func (r *Report) wireByteRatios() map[string]float64 {
	div := func(a, b float64) float64 {
		if b == 0 {
			return 0
		}
		return a / b
	}
	ratios := make(map[string]float64, len(r.Baseline)*2)
	for _, bc := range r.Baseline {
		tileSteady := bc.Tile.WireBytesProduced.P50
		ratios[bc.Class+" steady dom/tile"] = div(bc.Dom.WireBytesProduced.P50, tileSteady)
		ratios[bc.Class+" snapshot dom/tile"] = div(bc.Dom.InitialSnapshotBytes.P50, tileSteady)
	}
	return ratios
}

// InteractionResult is the INPUT-01 round-trip + echo probe on interactive.html.
type InteractionResult struct {
	Transport        string   `json:"transport"`
	ClickRoundTripMs float64  `json:"clickRoundTripMs"` // client dispatch → mirror #gg-count changed (dom) / wallclock (pixel n/a)
	ClickEchoCorrect bool     `json:"clickEchoCorrect"`
	TypeReturnMs     float64  `json:"typeReturnMs"` // per-char return path → mirror #gg-echo
	TypeEchoCorrect  bool     `json:"typeEchoCorrect"`
	TypedText        string   `json:"typedText"`
	MirroredText     string   `json:"mirroredText"`
	Notes            []string `json:"notes,omitempty"`
}

// IMEResult is the CJK/IME committed-text return-path fidelity probe (dom).
type IMEResult struct {
	Sent           string   `json:"sent"`
	Mirrored       string   `json:"mirrored"`
	Correct        bool     `json:"correct"`
	CommitReturnMs float64  `json:"commitReturnMs"`
	Notes          []string `json:"notes,omitempty"`
}

// StormSample is one 1 Hz sample of the P2 ordered-delivery signal.
type StormSample struct {
	TSec       float64 `json:"tSec"`
	Produced   uint64  `json:"produced"`   // rrweb events enqueued (server)
	Applied    uint64  `json:"applied"`    // rrweb events applied (client)
	Backlog    int64   `json:"backlog"`    // produced − applied
	LongTaskMs float64 `json:"longTaskMs"` // cumulative server longtask
	RSSKB      uint64  `json:"rssKb"`
	Snapshots  uint64  `json:"snapshots"`
}

// StormResult is the 60 s-storm ordered-delivery verdict (P2) for a transport.
type StormResult struct {
	Transport           string        `json:"transport"`
	DurationSec         float64       `json:"durationSec"`
	Samples             []StormSample `json:"samples"`
	ProducedRatePerSec  float64       `json:"producedRatePerSec"`
	DeliveredRatePerSec float64       `json:"deliveredRatePerSec"`
	BacklogSlopePerSec  float64       `json:"backlogSlopePerSec"` // linear fit of backlog vs time
	FinalBacklog        int64         `json:"finalBacklog"`
	ServerLongTaskMs    float64       `json:"serverLongTaskMs"`
	Verdict             string        `json:"verdict"` // "steady" | "monotonic-growth" | "n/a"
	Notes               []string      `json:"notes,omitempty"`
}

// MemoryResult is the memory×N probe under shared isolation (P6).
type MemoryResult struct {
	Transport     string         `json:"transport"`
	RSSByN        map[int]uint64 `json:"rssByN"`        // sessions → server chromium RSS kB
	ClientHeapByN map[int]uint64 `json:"clientHeapByN"` // sessions → summed client heap bytes
	PerSessionKB  float64        `json:"perSessionKb"`  // (rss@N − rss@1)/(N−1)
	Notes         []string       `json:"notes,omitempty"`
}

// RobustnessResult is the rrweb-capture verdict on an adversarial/heavy page.
type RobustnessResult struct {
	Page             string   `json:"page"`
	AppliedMutations uint64   `json:"appliedMutations"`
	ServerMutations  uint64   `json:"serverMutations"`
	Snapshots        uint64   `json:"snapshots"`
	AddEventErrors   uint64   `json:"addEventErrors"`
	Verdict          string   `json:"verdict"` // "captured" | "disabled" | "threw"
	Notes            []string `json:"notes,omitempty"`
}

// summary renders a compact human-readable digest (domgate-summary.txt).
func (r *Report) summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "GlassGate Phase-31 DOM-transport gate measurements\n")
	fmt.Fprintf(&b, "started=%s finished=%s\n", r.StartedAt, r.FinishedAt)
	fmt.Fprintf(&b, "config=%v\n\n", r.Config)

	fmt.Fprintf(&b, "== STEADY-STATE (per class × transport) ==\n")
	fmt.Fprintf(&b, "%-16s %-4s %10s %8s %8s %9s %9s %8s %8s %6s\n",
		"class", "xport", "initSnapB", "paintMs", "recs/s", "wireB/s", "longtsk", "srvCPU", "rssKB", "drift")
	for _, c := range r.Classes {
		if c.Error != "" {
			fmt.Fprintf(&b, "%-16s %-4s  ERROR: %s\n", c.Class, c.Transport, c.Error)
			continue
		}
		fmt.Fprintf(&b, "%-16s %-4s %10d %8.0f %8.0f %9.0f %9.0f %8.0f %8d %6d\n",
			c.Class, c.Transport, c.InitialSnapshotBytes, c.FirstPaintMs, c.RecordsPerSec,
			c.WireBytesPerSec, c.ServerLongTaskMs, c.ServerBrowserCPUMs, c.ServerBrowserRSSKB, c.DriftDrops)
	}

	fmt.Fprintf(&b, "\n== INTERACTION ==\n")
	for _, i := range r.Interactions {
		fmt.Fprintf(&b, "%-4s click rt=%.0fms echo=%v | type rt=%.0fms typed=%q mirrored=%q correct=%v %v\n",
			i.Transport, i.ClickRoundTripMs, i.ClickEchoCorrect, i.TypeReturnMs, i.TypedText, i.MirroredText, i.TypeEchoCorrect, i.Notes)
	}
	fmt.Fprintf(&b, "\n== IME (CJK return-path, dom) ==\nsent=%q mirrored=%q correct=%v rt=%.0fms %v\n",
		r.IME.Sent, r.IME.Mirrored, r.IME.Correct, r.IME.CommitReturnMs, r.IME.Notes)

	fmt.Fprintf(&b, "\n== STORM (P2 ordered-delivery) ==\n")
	for _, s := range r.Storms {
		fmt.Fprintf(&b, "%-4s verdict=%s producedRate=%.0f/s deliveredRate=%.0f/s backlogSlope=%.2f/s finalBacklog=%d longtask=%.0fms\n",
			s.Transport, s.Verdict, s.ProducedRatePerSec, s.DeliveredRatePerSec, s.BacklogSlopePerSec, s.FinalBacklog, s.ServerLongTaskMs)
	}

	fmt.Fprintf(&b, "\n== MEMORY ×N (shared isolation) ==\n")
	for _, m := range r.Memory {
		fmt.Fprintf(&b, "%-4s ", m.Transport)
		for _, n := range sortedKeys(m.RSSByN) {
			fmt.Fprintf(&b, "rss@%d=%dkB ", n, m.RSSByN[n])
		}
		fmt.Fprintf(&b, "perSession=%.0fkB\n", m.PerSessionKB)
	}

	fmt.Fprintf(&b, "\n== ROBUSTNESS (adversarial/heavy, dom) ==\n")
	for _, rr := range r.Robustness {
		fmt.Fprintf(&b, "%-22s verdict=%s applied=%d serverMut=%d snapshots=%d errors=%d %v\n",
			rr.Page, rr.Verdict, rr.AppliedMutations, rr.ServerMutations, rr.Snapshots, rr.AddEventErrors, rr.Notes)
	}
	fmt.Fprintf(&b, "\n== BASELINE (N-trial p50/p95 variance, GO/HYBRID classes) ==\n")
	ps := func(name string, p Percentile) {
		fmt.Fprintf(&b, "    %-22s p50=%9.1f p95=%9.1f cv=%5.1f%% varOK=%-5v (min=%.1f max=%.1f n=%d)\n",
			name, p.P50, p.P95, p.CVPct, p.VarianceOK, p.Min, p.Max, p.N)
	}
	sig := func(label string, s SignalStats) {
		fmt.Fprintf(&b, "  %s\n", label)
		ps("firstPaintConnectMs", s.FirstPaintConnectMs)
		ps("serverBrowserCpuMs", s.ServerBrowserCPUMs)
		ps("wireBytesProduced", s.WireBytesProduced)
		ps("initialSnapshotBytes", s.InitialSnapshotBytes)
		ps("proxyUpstreamFetches", s.ProxyUpstreamFetches)
		ps("proxyRedundantFetches", s.ProxyRedundantFetches)
	}
	for _, bc := range r.Baseline {
		fmt.Fprintf(&b, "%s\n", bc.Class)
		sig("dom", bc.Dom)
		sig("tile", bc.Tile)
	}

	fmt.Fprintf(&b, "\n== WIRE-BYTE RATIOS (dom vs tile, from baseline p50) ==\n")
	ratios := r.wireByteRatios()
	rkeys := make([]string, 0, len(ratios))
	for k := range ratios {
		rkeys = append(rkeys, k)
	}
	sort.Strings(rkeys)
	for _, k := range rkeys {
		fmt.Fprintf(&b, "    %-32s %.3f\n", k, ratios[k])
	}

	fmt.Fprintf(&b, "\n== SUBRESOURCE WATERFALL (/proxy, dom classes) ==\n")
	fmt.Fprintf(&b, "%-16s %8s %8s %9s %6s %6s %5s %10s\n",
		"class", "requests", "upstream", "redundant", "dials", "reused", "tls", "bytesRelay")
	for _, c := range r.Classes {
		if c.Transport != "dom" || c.Error != "" {
			continue
		}
		if c.ProxyRequests == 0 && c.ProxyUpstreamFetches == 0 && c.ProxyBytesRelayed == 0 {
			continue
		}
		fmt.Fprintf(&b, "%-16s %8d %8d %9d %6d %6d %5d %10d\n",
			c.Class, c.ProxyRequests, c.ProxyUpstreamFetches, c.ProxyRedundantFetches,
			c.ProxyConnDials, c.ProxyConnReused, c.ProxyTLSHandshakes, c.ProxyBytesRelayed)
	}

	fmt.Fprintf(&b, "\n== RECONNECT (F-32 re-render outcome) ==\n")
	for _, rc := range r.Reconnects {
		fmt.Fprintf(&b, "%-4s outcome=%s blank=%v reSnapshots=%d reconnectRedundant=%d addEventErrors=%d %v\n",
			rc.Transport, rc.Outcome, rc.Blank, rc.ReSnapshots, rc.ReconnectRedundantFetches, rc.AddEventErrors, rc.Notes)
	}

	fmt.Fprintf(&b, "\n== CLIPBOARD-BEFORE (dom/shared; Phase-37 baseline) ==\n")
	fmt.Fprintf(&b, "copyOutWorks=%v pasteInWorks=%v method=%s %v\n",
		r.ClipboardBefore.CopyOutWorks, r.ClipboardBefore.PasteInWorks, r.ClipboardBefore.Method, r.ClipboardBefore.Notes)

	if len(r.WarmCache) > 0 {
		fmt.Fprintf(&b, "\n== WARM-CACHE (Phase-35 ASSET-04 cross-session, D-35-7) ==\n")
		fmt.Fprintf(&b, "%-13s %8s %8s %10s %8s %8s %10s\n",
			"cacheEnabled", "s1_up", "s1_cdp", "s2_up(X)", "s2_hits", "s2_cdp", "s2_req")
		for _, wc := range r.WarmCache {
			fmt.Fprintf(&b, "%-13v %8d %8d %10d %8d %8d %10d %v\n",
				wc.CacheEnabled, wc.Session1UpstreamFetches, wc.Session1CookieCDPCalls,
				wc.Session2UpstreamFetches, wc.Session2CacheHits, wc.Session2CookieCDPCalls, wc.Session2Requests, wc.Notes)
		}
		fmt.Fprintf(&b, "s2_up(X) = cross-session redundant upstream (target: cache-off N -> cache-on 0)\n")
	}

	if len(r.Load) > 0 {
		fmt.Fprintf(&b, "\n== LOAD (Phase-36 LOAD-01/02/03 dom_snapshot deflate A/B, D-36-5) ==\n")
		fmt.Fprintf(&b, "%-10s %7s %5s %11s %11s %6s %10s %8s %7s %6s\n",
			"class", "deflate", "neg", "wireB", "rawB", "ratio", "firstPaint", "reveal", "goCPU", "decErr")
		for _, lr := range r.Load {
			ratio := 0.0
			if lr.SnapshotRawBytes > 0 {
				ratio = float64(lr.SnapshotWireBytes) / float64(lr.SnapshotRawBytes)
			}
			fmt.Fprintf(&b, "%-10s %7v %5v %11d %11d %6.3f %8.0fms %6.0fms %5.0fms %6d %v\n",
				lr.Class, lr.DomDeflate, lr.Negotiated, lr.SnapshotWireBytes, lr.SnapshotRawBytes, ratio,
				lr.FirstPaintConnectMs, lr.RevealConnectMs, lr.GoServerCPUMs, lr.DecodeErrors, lr.Notes)
		}
		fmt.Fprintf(&b, "wire-byte ratios (LOAD-01, deterministic loopback-valid):\n")
		for k, v := range loadWireRatios(r.Load) {
			fmt.Fprintf(&b, "  %-30s %.4f\n", k, v)
		}
		fmt.Fprintf(&b, "reveal = connect->first NON-BLANK paint (LOAD-02/03, localhost-valid latency, understates real-network win)\n")
	}

	return b.String()
}
