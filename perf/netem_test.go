package perf

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestProfileNetemArgs checks the shaping tokens are rendered in netem's order
// and only for the dimensions the profile actually sets.
func TestProfileNetemArgs(t *testing.T) {
	full := Profile{Delay: 50 * time.Millisecond, Loss: 1.5, Rate: "10mbit"}
	got := full.addArgs("lo")
	want := []string{"qdisc", "add", "dev", "lo", "root", "netem", "delay", "50ms", "loss", "1.5%", "rate", "10mbit"}
	if !equalStrings(got, want) {
		t.Errorf("addArgs = %v, want %v", got, want)
	}

	// An empty profile is a valid no-op netem qdisc (no shaping tokens).
	empty := Profile{}.addArgs("lo")
	if wantEmpty := []string{"qdisc", "add", "dev", "lo", "root", "netem"}; !equalStrings(empty, wantEmpty) {
		t.Errorf("empty addArgs = %v, want %v", empty, wantEmpty)
	}

	// Only-delay must not emit loss/rate tokens.
	onlyDelay := Profile{Delay: 100 * time.Millisecond}.addArgs("lo")
	if want := []string{"qdisc", "add", "dev", "lo", "root", "netem", "delay", "100ms"}; !equalStrings(onlyDelay, want) {
		t.Errorf("only-delay addArgs = %v, want %v", onlyDelay, want)
	}
}

// TestCommandStrings checks the operator-facing manual command lines.
func TestCommandStrings(t *testing.T) {
	p := Profile{Delay: 50 * time.Millisecond, Loss: 1, Rate: "5mbit"}
	add := commandString(p.addArgs("lo"))
	del := commandString(delArgs("lo"))
	if add != "tc qdisc add dev lo root netem delay 50ms loss 1% rate 5mbit" {
		t.Errorf("add command = %q", add)
	}
	if del != "tc qdisc del dev lo root netem" {
		t.Errorf("del command = %q", del)
	}
}

// TestProfileJSONDelayMillis proves Delay serializes as an integer millisecond
// count (not time.Duration's nanosecond integer), so a recorded profile is
// human-diffable.
func TestProfileJSONDelayMillis(t *testing.T) {
	b, err := json.Marshal(Profile{Delay: 50 * time.Millisecond, Loss: 1, Rate: "10mbit"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if got := string(b); !strings.Contains(got, `"delayMs":50`) {
		t.Errorf("profile JSON = %s, want delayMs:50", got)
	}
	// A zero profile omits every shaping field.
	if b, _ := json.Marshal(Profile{}); string(b) != `{}` {
		t.Errorf("zero profile JSON = %s, want {}", b)
	}
}

// TestApplyDegradesGracefully is the environment-honest core of T3: where tc is
// absent or the process is unprivileged (the case in this CI / dev box), Apply
// MUST NOT panic or fail — it returns Applied:false with a reason and the exact
// manual commands, prints them, and yields a safe no-op teardown. On a
// netem-capable host (root + tc) the degradation path is not reachable, so the
// destructive assertions are skipped rather than actually shaping loopback.
func TestApplyDegradesGracefully(t *testing.T) {
	if capable, _ := preflight(); capable {
		t.Skip("environment is netem-capable (root + tc); degradation path not exercised, and applying real netem in a unit test is unsafe")
	}

	var out bytes.Buffer
	profile := Profile{Delay: 50 * time.Millisecond, Loss: 1, Rate: "10mbit"}
	status, teardown, err := Apply(&out, profile)
	if err != nil {
		t.Fatalf("Apply returned error on the degradation path: %v", err)
	}
	if status.Applied {
		t.Fatal("status.Applied = true, want false in a tc-absent/non-root env")
	}
	if status.Reason == "" {
		t.Error("status.Reason is empty; want a graceful-degradation cause")
	}
	if status.Reason != "not root" && status.Reason != "tc not found" {
		t.Errorf("status.Reason = %q, want \"not root\" or \"tc not found\"", status.Reason)
	}
	if len(status.ManualCommands) != 2 {
		t.Fatalf("ManualCommands = %v, want 2 entries (add + del)", status.ManualCommands)
	}
	if !strings.HasPrefix(status.ManualCommands[0], "tc qdisc add dev lo root netem") {
		t.Errorf("ManualCommands[0] = %q, want the add line", status.ManualCommands[0])
	}
	if status.ManualCommands[1] != "tc qdisc del dev lo root netem" {
		t.Errorf("ManualCommands[1] = %q, want the del line", status.ManualCommands[1])
	}
	if status.Profile != profile {
		t.Errorf("status.Profile = %+v, want %+v", status.Profile, profile)
	}

	// The exact commands must be printed for the operator.
	printed := out.String()
	if !strings.Contains(printed, "netem unavailable") {
		t.Errorf("printed output missing degradation notice: %q", printed)
	}
	for _, c := range status.ManualCommands {
		if !strings.Contains(printed, c) {
			t.Errorf("printed output missing command %q; got: %q", c, printed)
		}
	}
	t.Logf("netem status: %+v\nprinted:\n%s", status, printed)

	// The no-op teardown is safe to defer and returns nil.
	if teardown == nil {
		t.Fatal("teardown is nil; want a safe no-op")
	}
	if err := teardown(); err != nil {
		t.Errorf("no-op teardown returned error: %v", err)
	}

	// A nil writer must not panic and still yields a safe teardown.
	if _, td, err := Apply(nil, profile); err != nil || td == nil {
		t.Errorf("Apply(nil, ...) returned err=%v, teardown nil=%v; want (nil err, non-nil teardown)", err, td == nil)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
