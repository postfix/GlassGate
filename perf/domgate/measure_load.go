package main

import (
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"time"

	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/dom"
	"github.com/postfix/GlassGate/internal/server"
	"github.com/postfix/GlassGate/internal/session"
)

// measure_load.go — the Phase-36 LOAD-01/02/03 probe (D-36-5). It loads a content
// class (article / heavy-app) over the dom transport twice on a fresh in-process
// server: once with Streaming.DomDeflate OFF (baseline — the 34-BASELINE
// uncompressed snapshot) and once ON (after — payload-only raw-DEFLATE). The
// deterministic loopback-valid signals are the snapshot wire vs raw bytes (their
// ratio = the LOAD-01 compression win) and the Go-server-CPU delta; the
// first-paint/reveal timings are localhost-valid latency (loopback is
// bandwidth-free → they UNDERSTATE the real-network first-paint win, so they are
// reported but NOT variance-gated, per D-v6.1-measure-first-loopback-valid).

// startRigDeflate is startRig with the LOAD-01 Streaming.DomDeflate toggle (the
// D-36-5 baseline-vs-after arm). Everything else matches harnessConfig (shared
// isolation, metrics on, loopback allowed). Grace stays 0 so a finished session's
// browser is reaped promptly across the serial arms.
func startRigDeflate(chromium, startURL string, deflate bool) (*serverRig, error) {
	rootDir, err := os.MkdirTemp("", "domgate-load-*")
	if err != nil {
		return nil, err
	}
	cfg := harnessConfig(chromium, "dom", startURL, rootDir)
	cfg.Streaming.DomDeflate = deflate
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	mgr := session.New(cfg, logger)
	srv := server.New(cfg, mgr, logger)
	ts := httptest.NewServer(srv.Handler())
	return &serverRig{cfg: cfg, mgr: mgr, ts: ts, rootDir: rootDir}, nil
}

// loadSample is one session's LOAD signal snapshot after the mirror has revealed.
type loadSample struct {
	wireBytes    uint64
	rawBytes     uint64
	snapshots    uint64
	negotiated   bool
	firstPaintMs float64
	revealMs     float64
	rebuildMs    float64
	decodeErrors uint64
	goCPUMs      float64
	err          error
}

// loadOneSession creates a session, opens its dom client, waits for the mirror to
// reveal (first non-blank paint), and reads the producer + client + Go-CPU signals.
func loadOneSession(rig *serverRig, br *rod.Browser) loadSample {
	var s loadSample
	sess, err := rig.mgr.Create()
	if err != nil {
		s.err = fmt.Errorf("create: %w", err)
		return s
	}
	cpu0 := selfCPUTicks()
	page, err := clientTab(br, rig.ts.URL+"/browser/"+sess.ID)
	if err != nil {
		s.err = fmt.Errorf("clientTab: %w", err)
		return s
	}
	defer page.Close()
	if !waitClientRendered(page, sess, "dom", 30*time.Second) {
		s.err = fmt.Errorf("client did not render within 30s")
		return s
	}
	// Settle: let the reveal fire and any REL-01 re-snapshot + relay land, so the
	// producer byte counters + reveal instant are stable before the read.
	time.Sleep(1500 * time.Millisecond)
	s.goCPUMs = ticksToMS(selfCPUTicks() - cpu0)
	if st := dom.StatsFor(sess.ID); st != nil {
		s.wireBytes = st.SnapshotBytes.Load()
		s.rawBytes = st.SnapshotBytesRaw.Load()
		s.snapshots = st.SnapshotEvents.Load()
	}
	s.negotiated = dom.DeflateNegotiatedFor(sess.ID)
	ds := readDomStats(page)
	if ds.ConnectAtMs > 0 {
		if ds.FirstSnapshotAtMs > 0 {
			s.firstPaintMs = ds.FirstSnapshotAtMs - ds.ConnectAtMs
		}
		if ds.FirstNonBlankAtMs > 0 {
			s.revealMs = ds.FirstNonBlankAtMs - ds.ConnectAtMs
		}
		if ds.RebuiltAtMs > 0 {
			s.rebuildMs = ds.RebuiltAtMs - ds.ConnectAtMs
		}
	}
	s.decodeErrors = ds.SnapshotDecodeErrors
	return s
}

// measureLoad runs both arms (DomDeflate off = baseline, on = after) SERIALLY for
// each fixture, one fresh session + server per arm.
func measureLoad(chromium string, br *rod.Browser, fixtures []struct{ name, url string }) []LoadResult {
	var out []LoadResult
	for _, fx := range fixtures {
		for _, on := range []bool{false, true} {
			lr := LoadResult{Class: fx.name, DomDeflate: on}
			rig, err := startRigDeflate(chromium, fx.url, on)
			if err != nil {
				lr.Notes = append(lr.Notes, "startRig: "+err.Error())
				out = append(out, lr)
				continue
			}
			smp := loadOneSession(rig, br)
			rig.close()
			if smp.err != nil {
				lr.Notes = append(lr.Notes, smp.err.Error())
			}
			lr.Negotiated = smp.negotiated
			lr.SnapshotWireBytes = smp.wireBytes
			lr.SnapshotRawBytes = smp.rawBytes
			lr.Snapshots = smp.snapshots
			lr.FirstPaintConnectMs = smp.firstPaintMs
			lr.RevealConnectMs = smp.revealMs
			lr.RebuildConnectMs = smp.rebuildMs
			lr.DecodeErrors = smp.decodeErrors
			lr.GoServerCPUMs = smp.goCPUMs
			if on && !smp.negotiated {
				lr.Notes = append(lr.Notes, "WARN: DomDeflate on but client never acked (uncompressed)")
			}
			out = append(out, lr)
		}
	}
	return out
}

// loadWireRatios pairs the baseline vs after arm per class and returns the
// deterministic LOAD-01 wire-byte ratio (after wire / baseline wire) plus the
// within-after compressed/raw ratio. 0 when a denominator is 0 (surfaced as a
// note in the summary).
func loadWireRatios(load []LoadResult) map[string]float64 {
	base := map[string]uint64{} // class → baseline wire bytes
	for _, lr := range load {
		if !lr.DomDeflate {
			base[lr.Class] = lr.SnapshotWireBytes
		}
	}
	ratios := map[string]float64{}
	for _, lr := range load {
		if !lr.DomDeflate {
			continue
		}
		if b := base[lr.Class]; b > 0 {
			ratios[lr.Class+" after/baseline wire"] = float64(lr.SnapshotWireBytes) / float64(b)
		}
		if lr.SnapshotRawBytes > 0 {
			ratios[lr.Class+" compressed/raw"] = float64(lr.SnapshotWireBytes) / float64(lr.SnapshotRawBytes)
		}
	}
	return ratios
}
