// Package perf holds GlassGate's Phase 8 measurement machinery for the current
// base64-JPEG-over-WebSocket render path: a `tc netem` loopback-shaping helper
// (network-honesty for bandwidth claims) and a client-timing extraction helper
// that turns the browser's window.__ggMetrics ring into decode/latency
// percentiles. Both are scaffolding the 08-03 workload runner composes; they add
// nothing to the live render hot path.
//
// Network honesty (PERF-05): every metric this package reports is grouped either
// localhost_valid (CPU/latency — meaningful on loopback) or network_dependent
// (bandwidth — only honest over a real link, hence measured under netem), the
// same grouping the internal/metrics Snapshot uses.
package perf

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// loopbackDev is the network device this helper shapes. netem is applied to the
// loopback so the single-host Phase-8 harness can inject delay/loss/rate between
// the co-located client and server without touching a real NIC.
const loopbackDev = "lo"

// Profile is a loopback netem shaping profile. A zero-value field means "leave
// that dimension unshaped": Delay 0 = no added latency, Loss 0 = no loss, Rate
// "" = no rate cap. It is JSON-serializable so a harness report can record
// exactly which link conditions produced a bandwidth number.
type Profile struct {
	// Delay is the added one-way latency (e.g. 50ms). Rendered as netem's
	// `delay <d>` using time.Duration formatting.
	Delay time.Duration `json:"delayMs,omitempty"`
	// Loss is the packet-loss percentage in [0,100] (e.g. 1 => "loss 1%").
	Loss float64 `json:"lossPercent,omitempty"`
	// Rate is a netem rate token (e.g. "10mbit", "1gbit"); empty = uncapped.
	Rate string `json:"rate,omitempty"`
}

// MarshalJSON renders Delay as an integer millisecond count (netem's natural
// unit) rather than time.Duration's nanosecond integer, so a recorded profile
// reads "delayMs":50 not "delayMs":50000000.
func (p Profile) MarshalJSON() ([]byte, error) {
	type alias struct {
		DelayMs     int64   `json:"delayMs,omitempty"`
		LossPercent float64 `json:"lossPercent,omitempty"`
		Rate        string  `json:"rate,omitempty"`
	}
	return json.Marshal(alias{
		DelayMs:     p.Delay.Milliseconds(),
		LossPercent: p.Loss,
		Rate:        p.Rate,
	})
}

// UnmarshalJSON is the inverse of MarshalJSON: delayMs is read as a millisecond
// count back into Delay, so a Profile round-trips through JSON (a committed
// harness baseline reads back the exact link conditions it recorded).
func (p *Profile) UnmarshalJSON(b []byte) error {
	var a struct {
		DelayMs     int64   `json:"delayMs"`
		LossPercent float64 `json:"lossPercent"`
		Rate        string  `json:"rate"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	p.Delay = time.Duration(a.DelayMs) * time.Millisecond
	p.Loss = a.LossPercent
	p.Rate = a.Rate
	return nil
}

// netemArgs renders the profile's shaping dimensions as the trailing tokens of a
// `tc ... netem` command ([]string{"delay","50ms","loss","1%","rate","10mbit"}).
// An empty profile yields no tokens (a plain, no-op netem qdisc).
func (p Profile) netemArgs() []string {
	var args []string
	if p.Delay > 0 {
		args = append(args, "delay", p.Delay.String())
	}
	if p.Loss > 0 {
		args = append(args, "loss", strconv.FormatFloat(p.Loss, 'g', -1, 64)+"%")
	}
	if p.Rate != "" {
		args = append(args, "rate", p.Rate)
	}
	return args
}

// addArgs is the argv (after "tc") that installs this profile on dev.
func (p Profile) addArgs(dev string) []string {
	return append([]string{"qdisc", "add", "dev", dev, "root", "netem"}, p.netemArgs()...)
}

// delArgs is the argv (after "tc") that removes any netem qdisc from dev.
func delArgs(dev string) []string {
	return []string{"qdisc", "del", "dev", dev, "root", "netem"}
}

// commandString joins "tc" + argv into the exact shell line an operator would run.
func commandString(argv []string) string {
	return "tc " + strings.Join(argv, " ")
}

// NetemStatus reports the outcome of an Apply attempt. It is the network_dependent
// provenance record: a bandwidth number is only trustworthy alongside the netem
// profile (or the reason none could be applied) that produced it.
type NetemStatus struct {
	// Applied is true only when the netem qdisc was actually installed on the
	// device. When false, Reason explains why and the caller's link is unshaped.
	Applied bool `json:"applied"`
	// Reason is the graceful-degradation cause when Applied is false
	// ("tc not found", "not root", or an exec error); empty when Applied.
	Reason string `json:"reason,omitempty"`
	// Device is the shaped (or would-be-shaped) network device.
	Device string `json:"device"`
	// Profile is the requested shaping profile.
	Profile Profile `json:"profile"`
	// ManualCommands are the exact `tc` lines an operator can run by hand to
	// reproduce (add) and undo (del) the profile. Always populated so a
	// degraded run still documents how to measure network-dependent numbers.
	ManualCommands []string `json:"manualCommands"`
}

// preflight reports whether this process can apply netem and, if not, why. It is
// side-effect free (LookPath + Geteuid only) so callers and tests can probe
// capability without mutating any qdisc.
func preflight() (ok bool, reason string) {
	// Root first: in an unprivileged environment this short-circuits before we
	// ever consider executing tc, so Apply is guaranteed side-effect free there.
	if os.Geteuid() != 0 {
		return false, "not root"
	}
	if _, err := exec.LookPath("tc"); err != nil {
		return false, "tc not found"
	}
	return true, ""
}

// Apply installs the netem profile on the loopback device and returns a status
// plus a teardown function that removes it. It degrades gracefully: when tc is
// absent or the process is not root it applies nothing, returns
// {Applied:false, Reason:..., ManualCommands:[...]}, prints the manual commands
// to w (if non-nil), and yields a no-op teardown — it never panics and never
// fails the caller. A nil error means "handled" (applied OR cleanly degraded);
// a non-nil error is returned only when tc was present and privileged yet the
// add command itself failed. The returned teardown is always non-nil and safe
// to defer.
func Apply(w io.Writer, p Profile) (NetemStatus, func() error, error) {
	dev := loopbackDev
	add := p.addArgs(dev)
	del := delArgs(dev)
	status := NetemStatus{
		Device:  dev,
		Profile: p,
		ManualCommands: []string{
			commandString(add),
			commandString(del),
		},
	}

	noop := func() error { return nil }

	if ok, reason := preflight(); !ok {
		status.Reason = reason
		printDegraded(w, status)
		return status, noop, nil
	}

	if err := exec.Command("tc", add...).Run(); err != nil {
		status.Reason = fmt.Sprintf("tc add failed: %v", err)
		printDegraded(w, status)
		return status, noop, fmt.Errorf("apply netem on %s: %w", dev, err)
	}

	status.Applied = true
	teardown := func() error {
		if err := exec.Command("tc", del...).Run(); err != nil {
			return fmt.Errorf("teardown netem on %s: %w", dev, err)
		}
		return nil
	}
	return status, teardown, nil
}

// printDegraded writes a short, actionable notice + the exact manual commands so
// an operator sees precisely how to reproduce the shaping by hand. It is a no-op
// when w is nil.
func printDegraded(w io.Writer, status NetemStatus) {
	if w == nil {
		return
	}
	fmt.Fprintf(w, "netem unavailable (%s); network_dependent metrics are UNSHAPED. Run manually as root:\n", status.Reason)
	for _, c := range status.ManualCommands {
		fmt.Fprintf(w, "  %s\n", c)
	}
}
