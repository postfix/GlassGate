package main

import (
	"fmt"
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
	WindowSec            float64 `json:"windowSec"`
	PageMutationsPerSec  float64 `json:"pageMutationsPerSec"`  // fixture DOM ops/sec (ground truth)
	RecordsPerSec        float64 `json:"recordsPerSec"`        // rrweb events enqueued/sec (dom)
	AppliedPerSec        float64 `json:"appliedPerSec"`        // rrweb events applied on client/sec (dom)
	ServerLongTaskMs     float64 `json:"serverLongTaskMs"`     // dom P1: server-main-thread longtask in window
	ServerLongTasks      uint64  `json:"serverLongTasks"`
	ServerBrowserCPUMs   float64 `json:"serverBrowserCpuMs"`   // server chromium tree CPU in window
	GoProcCPUMs          float64 `json:"goProcCpuMs"`          // harness Go process CPU in window
	ServerBrowserRSSKB   uint64  `json:"serverBrowserRssKb"`   // end-of-window server chromium RSS
	ClientHeapBytes      uint64  `json:"clientHeapBytes"`      // dom: client usedJSHeapSize
	AddEventErrors       uint64  `json:"addEventErrors"`       // dom: rrweb applyMutation throws (#1414 drift)
	DriftDrops           int64   `json:"driftDrops"`           // dom: records enqueued − applied (mailbox drops)
	Snapshots            uint64  `json:"snapshots"`            // dom: full snapshots applied (initial + REL-01)

	// network-dependent (raw wire bytes; honest only over a real link)
	WireBytesProduced  uint64  `json:"wireBytesProduced"`  // dom: snap+mut produced; pixel: BytesSentTotal delta
	WireBytesDelivered uint64  `json:"wireBytesDelivered"` // dom: client-received
	WireBytesPerSec    float64 `json:"wireBytesPerSec"`    // produced bytes/sec

	Notes []string `json:"notes,omitempty"`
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
	Transport     string          `json:"transport"`
	RSSByN        map[int]uint64  `json:"rssByN"`        // sessions → server chromium RSS kB
	ClientHeapByN map[int]uint64  `json:"clientHeapByN"` // sessions → summed client heap bytes
	PerSessionKB  float64         `json:"perSessionKb"`  // (rss@N − rss@1)/(N−1)
	Notes         []string        `json:"notes,omitempty"`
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
	return b.String()
}
