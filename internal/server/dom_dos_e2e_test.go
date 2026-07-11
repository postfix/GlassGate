package server

// DOS-01 (SEC-v6.1-1) end-to-end proofs (requireChromium, serial, INV-11-safe —
// only the branch-experimental DOM tier is exercised). Two halves:
//   1. SERVER over-cap → pixel fallback: a real page whose serialized DOM exceeds
//      domSnapshotMaxBytes (8 MiB) is DROPPED by the producer and the session
//      transparently degrades to the pixel transport (reason "snapshot-too-large").
//   2. CLIENT bounded inflate: a compression bomb (a tiny wire payload inflating
//      to ≫ cap) fed to the DOM client is ABORTED mid-inflate — the client heap
//      stays bounded (at most ~cap buffered), and a sub-cap payload is NOT aborted.
// Both use SELF-CONTAINED fixtures (no subresources) to avoid the pre-existing
// F-39-hijack-nil-url panic routed to Phase 41.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/dom"
)

// TestDOMSnapshotOverCapFallsBackToPixel proves the DOS-01 server path: a DOM whose
// serialized snapshot exceeds the 8 MiB cap is dropped (never shipped) and the
// Phase-39 hybrid detector degrades the session to pixel — an over-cap page is
// effectively NO-GO, not an OOM/blank. Falsifiable: without the cap+union the
// session would stay on DOM (FellBackToPixel never true) and try to ship the giant
// snapshot.
func TestDOMSnapshotOverCapFallsBackToPixel(t *testing.T) {
	// ~13 MiB of text in one node → the rrweb FullSnapshot payload exceeds 8 MiB.
	// Self-contained (no subresources).
	huge := strings.Repeat("GlassGate-over-cap-payload-", 500_000) // ~13.5 MiB
	fixture := `<!doctype html><html><head><meta charset="utf-8"></head>` +
		`<body style="margin:0"><div id="huge">` + huge + `</div></body></html>`
	ts, mgr, cfg := newDOMTransportServer(t, "shared", fixture)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "dom")

	// The over-cap snapshot is dropped; the detector swaps DOM→pixel within the dwell.
	deadline := time.Now().Add(20 * time.Second)
	for !dom.FellBackToPixel(sess.ID) {
		if time.Now().After(deadline) {
			t.Fatalf("session did not fall back to pixel after an over-cap snapshot (FellBackToPixel still false)")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if dom.HasLiveProducer(sess.ID) {
		t.Errorf("DOM producer still live after over-cap fallback (should be torn down)")
	}

	// The client saw the swap carrying the DOS-01 reason.
	var fb struct {
		Switched bool   `json:"switched"`
		To       string `json:"to"`
		Reason   string `json:"reason"`
	}
	fbDeadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(fbDeadline) {
		res, evalErr := page.Timeout(5 * time.Second).Eval(`() => JSON.stringify(window.__ggFallback || {})`)
		if evalErr == nil {
			_ = json.Unmarshal([]byte(res.Value.Str()), &fb)
			if fb.Switched {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !fb.Switched {
		t.Fatalf("client __ggFallback.switched never set after over-cap fallback")
	}
	if fb.Reason != "snapshot-too-large" {
		t.Errorf("fallback reason = %q, want %q", fb.Reason, "snapshot-too-large")
	}
	if fb.To != "ws-binary" {
		t.Errorf("fallback to = %q, want %q", fb.To, "ws-binary")
	}
}

// TestDOMDecompressionBombBounded proves the DOS-01 client bound: a compression
// bomb (a few-KB wire payload that inflates to ≫ cap) is ABORTED mid-inflate so the
// client heap cannot grow unbounded, while a sub-cap payload is NOT falsely aborted.
// The bomb is BUILT via a streaming CompressionStream (feeding small zero chunks) so
// the TEST's own memory stays tiny — only the bounded inflate under test would
// balloon if unbounded. Falsifiable: reverting inflateRaw to
// `new Response(stream).arrayBuffer()` never bumps snapshotOverCapAborts.
func TestDOMDecompressionBombBounded(t *testing.T) {
	fixture := `<!doctype html><html><head><meta charset="utf-8"></head>` +
		`<body style="margin:0"><div id="marker">GG-DOS01-CLIENT-BOUND</div></body></html>`
	ts, mgr, cfg := newDOMTransportServer(t, "shared", fixture)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "dom")
	waitDOMMirrorText(t, page, "marker", "GG-DOS01-CLIENT-BOUND", time.Now().Add(20*time.Second))

	before := readDomClientStats(t, page)

	// Build a 64 MiB-inflating deflate-raw bomb via a streaming writer (builder holds
	// only a 256 KiB zero chunk + the tiny compressed output), then feed it to the
	// DOM client's applySnapshot exactly as the WS binary-frame path would.
	res, err := page.Timeout(30 * time.Second).Eval(`async () => {
		const bombInflated = 64 * 1024 * 1024; // 64 MiB >> the 8 MiB cap
		const chunk = 256 * 1024;
		const cs = new CompressionStream("deflate-raw");
		const writer = cs.writable.getWriter();
		const reader = cs.readable.getReader();
		const zero = new Uint8Array(chunk); // all zeros → hugely compressible
		const parts = [];
		const collect = (async () => { for (;;) { const r = await reader.read(); if (r.done) break; parts.push(r.value); } })();
		let written = 0;
		while (written < bombInflated) { await writer.write(zero); written += chunk; }
		await writer.close();
		await collect;
		let len = 0; for (const p of parts) len += p.length;
		const bomb = new Uint8Array(len); let off = 0; for (const p of parts) { bomb.set(p, off); off += p.length; }
		window.__ggDomClient.applySnapshot(bomb.buffer, { enc: "deflate-raw" });
		return JSON.stringify({ compressedLen: bomb.length });
	}`)
	if err != nil {
		t.Fatalf("bomb build/feed eval: %v", err)
	}
	var built struct {
		CompressedLen int `json:"compressedLen"`
	}
	if err := json.Unmarshal([]byte(res.Value.Str()), &built); err != nil {
		t.Fatalf("decode bomb build result %q: %v", res.Value.Str(), err)
	}
	t.Logf("bomb: %d compressed bytes inflating to 64 MiB", built.CompressedLen)

	// The async inflate must ABORT (snapshotOverCapAborts increments) and NOT apply.
	deadline := time.Now().Add(15 * time.Second)
	var st domClientStats
	for time.Now().Before(deadline) {
		st = readDomClientStats(t, page)
		if st.SnapshotOverCapAborts > before.SnapshotOverCapAborts {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st.SnapshotOverCapAborts <= before.SnapshotOverCapAborts {
		t.Fatalf("bomb was NOT aborted: snapshotOverCapAborts=%d (was %d) — the inflate bound did not trip",
			st.SnapshotOverCapAborts, before.SnapshotOverCapAborts)
	}
	if st.SnapshotsApplied != before.SnapshotsApplied {
		t.Errorf("bomb snapshot was APPLIED (snapshotsApplied %d→%d) — it must be rejected, not applied",
			before.SnapshotsApplied, st.SnapshotsApplied)
	}

	// Falsifiability floor: a SUB-cap payload (2 MiB, well under 8 MiB) must NOT trip
	// the abort — the bound must not false-positive on legit large snapshots.
	afterBomb := st.SnapshotOverCapAborts
	if _, err := page.Timeout(15 * time.Second).Eval(`async () => {
		const size = 2 * 1024 * 1024; // 2 MiB < 8 MiB cap
		const chunk = 256 * 1024;
		const cs = new CompressionStream("deflate-raw");
		const writer = cs.writable.getWriter();
		const reader = cs.readable.getReader();
		const zero = new Uint8Array(chunk);
		const parts = [];
		const collect = (async () => { for (;;) { const r = await reader.read(); if (r.done) break; parts.push(r.value); } })();
		let written = 0;
		while (written < size) { await writer.write(zero); written += chunk; }
		await writer.close();
		await collect;
		let len = 0; for (const p of parts) len += p.length;
		const buf = new Uint8Array(len); let off = 0; for (const p of parts) { buf.set(p, off); off += p.length; }
		window.__ggDomClient.applySnapshot(buf.buffer, { enc: "deflate-raw" });
		return "";
	}`); err != nil {
		t.Fatalf("sub-cap feed eval: %v", err)
	}
	// Give the sub-cap inflate time to settle, then confirm no new abort fired.
	time.Sleep(1500 * time.Millisecond)
	st = readDomClientStats(t, page)
	if st.SnapshotOverCapAborts != afterBomb {
		t.Errorf("a sub-cap (2 MiB) inflate falsely tripped the abort: snapshotOverCapAborts %d→%d",
			afterBomb, st.SnapshotOverCapAborts)
	}
}
