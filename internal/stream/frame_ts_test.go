package stream

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestFrameMessageCarriesSeqAndTS proves the SPEC §11 Option A frame envelope
// carries the PERF-04 latency-hook metadata: a monotonic seq and a server
// Unix-milli stamp (ts). It marshals a representative frame the way Start does
// and checks both fields are present in — and round-trip out of — the wire JSON
// the client parses. This is the transport-agnostic seq/ts pair the client
// echoes into window.__ggMetrics.
func TestFrameMessageCarriesSeqAndTS(t *testing.T) {
	ts := time.Now().UnixMilli()
	msg := frameMessage{
		Type:   "frame",
		Seq:    42,
		TS:     ts,
		Format: "jpeg",
		Width:  640,
		Height: 480,
		Data:   []byte{0xff, 0xd8, 0xff, 0xe0}, // JPEG magic bytes
	}
	b, err := json.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal frame: %v", err)
	}
	got := string(b)
	t.Logf("frame envelope JSON: %s", got)

	for _, want := range []string{`"type":"frame"`, `"seq":42`, `"ts":`} {
		if !strings.Contains(got, want) {
			t.Errorf("frame JSON missing %q; got %s", want, got)
		}
	}

	// Round-trip the metadata the client reads off each frame.
	var back struct {
		Seq uint64 `json:"seq"`
		TS  int64  `json:"ts"`
	}
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.Seq != 42 {
		t.Errorf("seq = %d, want 42", back.Seq)
	}
	if back.TS != ts {
		t.Errorf("ts = %d, want %d (server stamp lost)", back.TS, ts)
	}
}
