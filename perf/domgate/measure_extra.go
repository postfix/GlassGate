package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod"

	"github.com/postfix/GlassGate/internal/dom"
	"github.com/postfix/GlassGate/internal/input"
	"github.com/postfix/GlassGate/internal/server"
	"github.com/postfix/GlassGate/internal/session"
)

// measureClass runs the steady-state metric set for one content class × transport.
func measureClass(chromium string, br *rod.Browser, class, url, transport string, warmup, window time.Duration) ClassResult {
	res := ClassResult{Class: class, Transport: transport, URL: url, WindowSec: window.Seconds()}
	rig, err := startRig(chromium, transport, url)
	if err != nil {
		res.Error = "startRig: " + err.Error()
		return res
	}
	defer rig.close()
	tCreate := time.Now()
	sess, err := rig.mgr.Create()
	if err != nil {
		res.Error = "create: " + err.Error()
		return res
	}
	// /proxy waterfall p0: captured pre-render (ProxyStatsFor is nil until the
	// first subresource fetch), so p1-p0 is the FULL per-session waterfall — the
	// subresource waterfall is a LOAD-phase metric, not steady-state. Scalars are
	// read into locals at each instant (never diff two held registry pointers).
	var pReq0, pUp0, pRed0, pDial0, pReuse0, pTLS0, pBytes0 uint64
	if ps := server.ProxyStatsFor(sess.ID); ps != nil {
		pReq0 = ps.Requests.Load()
		pUp0 = ps.UpstreamFetches.Load()
		pRed0 = ps.RedundantFetches.Load()
		pDial0 = ps.ConnDials.Load()
		pReuse0 = ps.ConnReused.Load()
		pTLS0 = ps.TLSHandshakes.Load()
		pBytes0 = ps.BytesRelayed.Load()
	}
	tOpen := time.Now()
	page, err := clientTab(br, rig.ts.URL+"/browser/"+sess.ID)
	if err != nil {
		res.Error = "clientTab: " + err.Error()
		return res
	}
	defer page.Close()
	if !waitClientRendered(page, sess, transport, 30*time.Second) {
		res.Error = "client did not render within 30s"
		return res
	}
	res.FirstPaintMs = float64(time.Since(tOpen).Milliseconds())
	res.FirstPaintCreateMs = float64(time.Since(tCreate).Milliseconds())
	waitServerFixtureReady(sess.Page, 20*time.Second)

	if transport == "dom" {
		ds := readDomStats(page)
		res.InitialSnapshotBytes = ds.BytesSnapshot
		if ds.ConnectAtMs == 0 {
			res.Notes = append(res.Notes, "dom: connectAtMs=0 → first-paint connect instants unavailable")
		} else {
			res.FirstPaintConnectMs = ds.FirstSnapshotAtMs - ds.ConnectAtMs
			res.RebuildConnectMs = ds.RebuiltAtMs - ds.ConnectAtMs
		}
	}

	time.Sleep(warmup)
	pids := serverBrowserPIDs(rig.rootDir)
	cpu0, go0 := cpuTicks(pids), selfCPUTicks()
	lt0, _ := serverLongTaskMs(sess.Page)
	prodMut0 := serverFixtureMutations(sess.Page)
	domSt0 := readDomStats(page)
	var rec0, bytes0 uint64
	if s := dom.StatsFor(sess.ID); s != nil {
		rec0 = s.MutationEvents.Load()
		bytes0 = s.MutationBytes.Load() + s.SnapshotBytes.Load()
	}
	px0 := pixelWireBytes(sess)

	time.Sleep(window)
	w := window.Seconds()

	cpu1, go1 := cpuTicks(pids), selfCPUTicks()
	lt1, ltn := serverLongTaskMs(sess.Page)
	prodMut1 := serverFixtureMutations(sess.Page)
	domSt1 := readDomStats(page)
	var rec1, bytes1 uint64
	if s := dom.StatsFor(sess.ID); s != nil {
		rec1 = s.MutationEvents.Load()
		bytes1 = s.MutationBytes.Load() + s.SnapshotBytes.Load()
	}
	px1 := pixelWireBytes(sess)
	var pReq1, pUp1, pRed1, pDial1, pReuse1, pTLS1, pBytes1 uint64
	proxyStatsSeen := false
	if ps := server.ProxyStatsFor(sess.ID); ps != nil {
		proxyStatsSeen = true
		pReq1 = ps.Requests.Load()
		pUp1 = ps.UpstreamFetches.Load()
		pRed1 = ps.RedundantFetches.Load()
		pDial1 = ps.ConnDials.Load()
		pReuse1 = ps.ConnReused.Load()
		pTLS1 = ps.TLSHandshakes.Load()
		pBytes1 = ps.BytesRelayed.Load()
	}

	res.PageMutationsPerSec = float64(prodMut1-prodMut0) / w
	res.ServerLongTasks = ltn
	res.ServerBrowserCPUMs = ticksToMS(cpu1 - cpu0)
	res.GoProcCPUMs = ticksToMS(go1 - go0)
	res.ServerBrowserRSSKB = rssKB(serverBrowserPIDs(rig.rootDir))
	res.ClientHeapBytes = clientHeapBytes(page)

	if transport == "dom" {
		res.ServerLongTaskMs = lt1 - lt0
		res.RecordsPerSec = float64(rec1-rec0) / w
		applied := domSt1.MutationsApplied - domSt0.MutationsApplied
		res.AppliedPerSec = float64(applied) / w
		res.AddEventErrors = domSt1.AddEventErrors
		res.Snapshots = domSt1.SnapshotsApplied
		res.WireBytesProduced = bytes1 - bytes0
		res.WireBytesDelivered = (domSt1.BytesSnapshot + domSt1.BytesMutation) - (domSt0.BytesSnapshot + domSt0.BytesMutation)
		res.WireBytesPerSec = float64(res.WireBytesProduced) / w
		res.DriftDrops = int64(rec1-rec0) - int64(applied)
		if proxyStatsSeen {
			res.ProxyRequests = pReq1 - pReq0
			res.ProxyUpstreamFetches = pUp1 - pUp0
			res.ProxyRedundantFetches = pRed1 - pRed0
			res.ProxyConnDials = pDial1 - pDial0
			res.ProxyConnReused = pReuse1 - pReuse0
			res.ProxyTLSHandshakes = pTLS1 - pTLS0
			res.ProxyBytesRelayed = pBytes1 - pBytes0
		} else {
			res.Notes = append(res.Notes, "dom: no /proxy waterfall stats (no absolute subresources routed through /proxy this session)")
		}
	} else {
		res.WireBytesProduced = px1 - px0
		res.WireBytesDelivered = res.WireBytesProduced
		res.WireBytesPerSec = float64(res.WireBytesProduced) / w
		res.Notes = append(res.Notes, "pixel baseline: recs/s + longtask are DOM-only; wireBytes = server BytesSentTotal delta; initSnap n/a")
	}
	if strings.HasSuffix(class, "-live") {
		res.Notes = append(res.Notes, "LIVE/qualitative: network-dependent, NOT variance-bound")
	}
	return res
}

// measureInteraction drives a real GlassGate-input click + typing and measures the
// return-path latency + echo correctness (INPUT-01 round-trip, PITFALLS P4).
func measureInteraction(chromium string, br *rod.Browser, url, transport string) InteractionResult {
	ir := InteractionResult{Transport: transport}
	rig, err := startRig(chromium, transport, url)
	if err != nil {
		ir.Notes = append(ir.Notes, "startRig: "+err.Error())
		return ir
	}
	defer rig.close()
	sess, err := rig.mgr.Create()
	if err != nil {
		ir.Notes = append(ir.Notes, "create: "+err.Error())
		return ir
	}
	page, err := clientTab(br, rig.ts.URL+"/browser/"+sess.ID)
	if err != nil {
		ir.Notes = append(ir.Notes, "clientTab: "+err.Error())
		return ir
	}
	defer page.Close()
	if !waitClientRendered(page, sess, transport, 30*time.Second) {
		ir.Notes = append(ir.Notes, "no render")
		return ir
	}
	waitServerFixtureReady(sess.Page, 20*time.Second)
	time.Sleep(1 * time.Second)

	// CLICK #gg-btn (server center 160,70) via the real client input path.
	t0 := time.Now()
	dispatchClientClick(page, 160, 70)
	if transport == "dom" {
		ir.ClickEchoCorrect = waitMirror(page, "gg-count", "clicks: 1", 6*time.Second)
	} else {
		ir.ClickEchoCorrect = waitServerText(sess.Page, "gg-count", "clicks: 1", 6*time.Second)
		ir.Notes = append(ir.Notes, "pixel: click verified via SERVER DOM (no client mirror to inspect)")
	}
	ir.ClickRoundTripMs = float64(time.Since(t0).Milliseconds())

	// TYPE into #gg-input (server center 240,160): focus, then type "hello".
	dispatchClientClick(page, 240, 160)
	time.Sleep(300 * time.Millisecond)
	word := "hello"
	ir.TypedText = "echo: " + word
	t1 := time.Now()
	for _, ch := range word {
		typeClientChar(page, string(ch))
		time.Sleep(40 * time.Millisecond)
	}
	if transport == "dom" {
		ir.TypeEchoCorrect = waitMirror(page, "gg-echo", "echo: "+word, 6*time.Second)
		ir.MirroredText = mirrorText(page, "gg-echo")
	} else {
		ir.TypeEchoCorrect = waitServerText(sess.Page, "gg-echo", "echo: "+word, 6*time.Second)
		ir.MirroredText = serverText(sess.Page, "gg-echo")
		ir.Notes = append(ir.Notes, "pixel: echo verified via SERVER DOM")
	}
	ir.TypeReturnMs = float64(time.Since(t1).Milliseconds())
	return ir
}

// measureIME drives a CJK commit through the reliable insert_text path and checks
// the reconstructed mirror shows the exact committed text (CJK return-path fidelity).
func measureIME(chromium string, br *rod.Browser, url string) IMEResult {
	res := IMEResult{}
	rig, err := startRig(chromium, "dom", url)
	if err != nil {
		res.Notes = append(res.Notes, "startRig: "+err.Error())
		return res
	}
	defer rig.close()
	sess, err := rig.mgr.Create()
	if err != nil {
		res.Notes = append(res.Notes, "create: "+err.Error())
		return res
	}
	page, err := clientTab(br, rig.ts.URL+"/browser/"+sess.ID)
	if err != nil {
		res.Notes = append(res.Notes, "clientTab: "+err.Error())
		return res
	}
	defer page.Close()
	if !waitClientRendered(page, sess, "dom", 30*time.Second) {
		res.Notes = append(res.Notes, "no render")
		return res
	}
	waitServerFixtureReady(sess.Page, 20*time.Second)
	time.Sleep(1 * time.Second)

	// Focus the CJK input (server center ~290,62) via the client input path.
	dispatchClientClick(page, 290, 62)
	time.Sleep(400 * time.Millisecond)
	cjk := "你好世界"
	res.Sent = cjk
	t0 := time.Now()
	// The POC client does NOT forward IME composition (an enumerated gap); drive
	// the committed text via insert_text — what a complete client would send — to
	// isolate the DOM-transport CJK RETURN-path fidelity from client IME capture.
	_ = sess.Input(input.Event{Type: "insert_text", Text: cjk})
	res.Correct = waitMirror(page, "gg-echo", "echo: "+cjk, 6*time.Second)
	res.CommitReturnMs = float64(time.Since(t0).Milliseconds())
	res.Mirrored = mirrorText(page, "gg-echo")
	res.Notes = append(res.Notes, "client-side IME composition forwarding NOT implemented in the POC client; insert_text drives the return-path probe (Phase-32 client work)")
	return res
}

// measureStorm captures the 60 s-storm ordered-delivery signal (P2): does the
// produced/delivered gap plateau (steady) or grow monotonically?
func measureStorm(chromium string, br *rod.Browser, url, transport string, warmup, storm time.Duration) StormResult {
	sr := StormResult{Transport: transport, DurationSec: storm.Seconds()}
	rig, err := startRig(chromium, transport, url)
	if err != nil {
		sr.Notes = append(sr.Notes, "startRig: "+err.Error())
		return sr
	}
	defer rig.close()
	sess, err := rig.mgr.Create()
	if err != nil {
		sr.Notes = append(sr.Notes, "create: "+err.Error())
		return sr
	}
	page, err := clientTab(br, rig.ts.URL+"/browser/"+sess.ID)
	if err != nil {
		sr.Notes = append(sr.Notes, "clientTab: "+err.Error())
		return sr
	}
	defer page.Close()
	if !waitClientRendered(page, sess, transport, 30*time.Second) {
		sr.Notes = append(sr.Notes, "no render")
		return sr
	}
	waitServerFixtureReady(sess.Page, 20*time.Second)
	time.Sleep(warmup)

	base := time.Now()
	next := base
	for time.Since(base) < storm {
		now := time.Now()
		if now.Before(next) {
			time.Sleep(next.Sub(now))
		}
		next = next.Add(1 * time.Second)
		var produced, applied, snaps uint64
		if s := dom.StatsFor(sess.ID); s != nil {
			produced = s.MutationEvents.Load()
		}
		st := readDomStats(page)
		applied = st.MutationsApplied
		snaps = st.SnapshotsApplied
		lt, _ := serverLongTaskMs(sess.Page)
		sr.Samples = append(sr.Samples, StormSample{
			TSec:       time.Since(base).Seconds(),
			Produced:   produced,
			Applied:    applied,
			Backlog:    int64(produced) - int64(applied),
			LongTaskMs: lt,
			RSSKB:      rssKB(serverBrowserPIDs(rig.rootDir)),
			Snapshots:  snaps,
		})
	}

	if transport != "dom" {
		sr.Verdict = "n/a (pixel: latest-wins frames are self-correcting; no ordered mutation log)"
		if n := len(sr.Samples); n > 0 {
			sr.ServerLongTaskMs = sr.Samples[n-1].LongTaskMs
		}
		return sr
	}
	if n := len(sr.Samples); n >= 2 {
		first, last := sr.Samples[0], sr.Samples[n-1]
		dt := last.TSec - first.TSec
		if dt > 0 {
			sr.ProducedRatePerSec = float64(last.Produced-first.Produced) / dt
			sr.DeliveredRatePerSec = float64(last.Applied-first.Applied) / dt
		}
		sr.BacklogSlopePerSec = backlogSlope(sr.Samples)
		sr.FinalBacklog = last.Backlog
		sr.ServerLongTaskMs = last.LongTaskMs - first.LongTaskMs
		// Pre-registered verdict rule (see 31-RUBRIC.md): a sustained backlog slope
		// above the threshold with produced clearly outrunning delivered = the
		// mailbox cannot keep up → an ordered lossless queue would grow without
		// bound (monotonic). Otherwise the gap plateaus (steady, REL-01-sufficient).
		if sr.BacklogSlopePerSec > 10 && sr.ProducedRatePerSec > sr.DeliveredRatePerSec*1.15 {
			sr.Verdict = "monotonic-growth"
		} else {
			sr.Verdict = "steady"
		}
	}
	return sr
}

// measureMemory measures server browser RSS + summed client heap at 1..N
// concurrent sessions under shared isolation (P6).
func measureMemory(chromium string, br *rod.Browser, url, transport string, maxN int) MemoryResult {
	mr := MemoryResult{Transport: transport, RSSByN: map[int]uint64{}, ClientHeapByN: map[int]uint64{}}
	rig, err := startRig(chromium, transport, url)
	if err != nil {
		mr.Notes = append(mr.Notes, "startRig: "+err.Error())
		return mr
	}
	defer rig.close()
	var pages []*rod.Page
	defer func() {
		for _, p := range pages {
			_ = p.Close()
		}
	}()
	for n := 1; n <= maxN; n++ {
		sess, err := rig.mgr.Create()
		if err != nil {
			mr.Notes = append(mr.Notes, fmt.Sprintf("create #%d: %v", n, err))
			break
		}
		page, err := clientTab(br, rig.ts.URL+"/browser/"+sess.ID)
		if err != nil {
			mr.Notes = append(mr.Notes, fmt.Sprintf("tab #%d: %v", n, err))
			break
		}
		pages = append(pages, page)
		waitClientRendered(page, sess, transport, 30*time.Second)
		time.Sleep(3 * time.Second) // build the heavy DOM + a few re-renders
		mr.RSSByN[n] = rssKB(serverBrowserPIDs(rig.rootDir))
		var heap uint64
		for _, p := range pages {
			heap += clientHeapBytes(p)
		}
		mr.ClientHeapByN[n] = heap
	}
	if maxN > 1 && mr.RSSByN[maxN] > 0 && mr.RSSByN[1] > 0 {
		mr.PerSessionKB = float64(int64(mr.RSSByN[maxN])-int64(mr.RSSByN[1])) / float64(maxN-1)
	}
	return mr
}

// measureRobustness runs an adversarial/heavy page in dom mode and classifies
// whether rrweb captured, was disabled, or threw (MAJOR-2).
func measureRobustness(chromium string, br *rod.Browser, url, pageName string) RobustnessResult {
	rr := RobustnessResult{Page: pageName}
	rig, err := startRig(chromium, "dom", url)
	if err != nil {
		rr.Verdict = "error"
		rr.Notes = append(rr.Notes, "startRig: "+err.Error())
		return rr
	}
	defer rig.close()
	sess, err := rig.mgr.Create()
	if err != nil {
		rr.Verdict = "error"
		rr.Notes = append(rr.Notes, "create: "+err.Error())
		return rr
	}
	page, err := clientTab(br, rig.ts.URL+"/browser/"+sess.ID)
	if err != nil {
		rr.Verdict = "error"
		rr.Notes = append(rr.Notes, "clientTab: "+err.Error())
		return rr
	}
	defer page.Close()
	if !waitClientRendered(page, sess, "dom", 30*time.Second) {
		rr.Verdict = "disabled"
		rr.Notes = append(rr.Notes, "no render within 30s")
		return rr
	}
	waitServerFixtureReady(sess.Page, 20*time.Second)
	time.Sleep(7 * time.Second) // let mutations flow + a REL-01 re-snapshot (5s)

	st := readDomStats(page)
	rr.AppliedMutations = st.MutationsApplied
	rr.Snapshots = st.SnapshotsApplied
	rr.AddEventErrors = st.AddEventErrors
	rr.ServerMutations = serverFixtureMutations(sess.Page)
	switch {
	case st.AddEventErrors > 0 && st.MutationsApplied == 0:
		rr.Verdict = "threw"
	case st.MutationsApplied > 0:
		rr.Verdict = "captured"
	default:
		rr.Verdict = "disabled"
	}
	if rr.Snapshots > 1 {
		rr.Notes = append(rr.Notes, "REL-01 periodic re-snapshot fired (self-heal available)")
	}
	if rr.ServerMutations > 0 && rr.AppliedMutations == 0 {
		rr.Notes = append(rr.Notes, "server page mutated but client applied nothing → capture defeated")
	}
	return rr
}

// measureReconnect drives the F-32 client-reconnect path (D-34-4): render, then
// reload the client so it re-attaches to the SAME server session, and verify the
// mirror re-renders non-blank without an apply-error spike. Records the reconnect
// /proxy redundant-fetch count (the ASSET/Phase-35 lever: a warm cache drives it
// toward 0). reload resets the client's __ggDomStats, so the post-reconnect
// counters are fresh (measured from 0).
func measureReconnect(chromium string, br *rod.Browser, url, transport string) ReconnectResult {
	res := ReconnectResult{Transport: transport, Outcome: "fail"}
	rig, err := startRigGrace(chromium, transport, url, 30*time.Second)
	if err != nil {
		res.Notes = append(res.Notes, "startRig: "+err.Error())
		return res
	}
	defer rig.close()
	sess, err := rig.mgr.Create()
	if err != nil {
		res.Notes = append(res.Notes, "create: "+err.Error())
		return res
	}
	page, err := clientTab(br, rig.ts.URL+"/browser/"+sess.ID)
	if err != nil {
		res.Notes = append(res.Notes, "clientTab: "+err.Error())
		return res
	}
	defer page.Close()
	if !waitClientRendered(page, sess, transport, 30*time.Second) {
		res.Blank = true
		res.Notes = append(res.Notes, "no first render within 30s")
		return res
	}
	waitServerFixtureReady(sess.Page, 20*time.Second)
	time.Sleep(1 * time.Second)
	res.Notes = append(res.Notes, "grace=30s production default (real reconnect scenario); harness steady-state default 0 would tear the session down on the reload WS drop")

	snap0 := readDomStats(page).SnapshotsApplied
	var pr0 uint64
	if ps := server.ProxyStatsFor(sess.ID); ps != nil {
		pr0 = ps.RedundantFetches.Load()
	}

	// Reconnect: reload the client tab → the WS reconnects to the SAME session
	// and the server re-renders (F-32 reconnect fix).
	if err := page.Reload(); err != nil {
		res.Notes = append(res.Notes, "reload: "+err.Error())
		return res
	}
	rendered := waitClientRendered(page, sess, transport, 30*time.Second)
	res.Blank = !rendered

	ds1 := readDomStats(page)
	snap1 := ds1.SnapshotsApplied
	ae1 := ds1.AddEventErrors
	var pr1 uint64
	if ps := server.ProxyStatsFor(sess.ID); ps != nil {
		pr1 = ps.RedundantFetches.Load()
	}

	// reload resets the client counter, so snap1 (from 0) IS the re-render
	// snapshot count; snap0 is the pre-reload count, kept for the record.
	res.ReSnapshots = snap1
	res.Notes = append(res.Notes, fmt.Sprintf("preReloadSnapshots=%d postReconnectSnapshots=%d (reload resets client __ggDomStats)", snap0, snap1))
	if pr1 >= pr0 {
		res.ReconnectRedundantFetches = pr1 - pr0
	}
	res.AddEventErrors = ae1

	if transport == "dom" {
		if rendered && res.ReSnapshots >= 1 && ae1 == 0 {
			res.Outcome = "pass"
		}
		if ae1 > 0 {
			res.Notes = append(res.Notes, "apply-error spike after reconnect")
		}
	} else {
		// tile: no client snapshots; re-render == a frame re-delivered.
		if rendered {
			res.Outcome = "pass"
		}
		res.Notes = append(res.Notes, "tile: reSnapshots/addEventErrors are dom-only; outcome = frame re-delivered after reconnect")
	}
	return res
}

// measureClipboardAbsent records the honest Phase-37 "before" (D-34-4): in
// dom/shared mode the mirror is a sandboxed rrweb rebuild with NO clipboard
// bridge — caps.clipboard is false, the dom glue exposes no copy/paste/writeText,
// and a native Ctrl+C on the inert overlay cannot populate the local clipboard.
func measureClipboardAbsent(chromium string, br *rod.Browser, url string) ClipboardBeforeResult {
	res := ClipboardBeforeResult{CopyOutWorks: false, PasteInWorks: false, Method: "structural"}
	rig, err := startRig(chromium, "dom", url)
	if err != nil {
		res.Notes = append(res.Notes, "startRig: "+err.Error())
		return res
	}
	defer rig.close()
	sess, err := rig.mgr.Create()
	if err != nil {
		res.Notes = append(res.Notes, "create: "+err.Error())
		return res
	}
	page, err := clientTab(br, rig.ts.URL+"/browser/"+sess.ID)
	if err != nil {
		res.Notes = append(res.Notes, "clientTab: "+err.Error())
		return res
	}
	defer page.Close()
	if !waitClientRendered(page, sess, "dom", 30*time.Second) {
		res.Notes = append(res.Notes, "no render within 30s; structural clipboard-absent asserted by default")
		return res
	}
	waitServerFixtureReady(sess.Page, 20*time.Second)
	time.Sleep(1 * time.Second)

	// Structural: caps.clipboard false (client telemetry) + no dom-glue clip API.
	capsClipEnabled := evalBool(page, "() => !!(window.__ggClipboard && window.__ggClipboard.enabled)")
	domGlueNoClip := evalBool(page, "() => { const c = window.__ggDomClient || {}; return typeof c.copy !== 'function' && typeof c.paste !== 'function' && typeof c.writeText !== 'function'; }")
	if capsClipEnabled {
		res.Notes = append(res.Notes, "UNEXPECTED: caps.clipboard enabled in dom/shared mode")
	} else {
		res.Notes = append(res.Notes, "structural: caps.clipboard=false (client __ggClipboard.enabled=false) in dom/shared mode")
	}
	if domGlueNoClip {
		res.Notes = append(res.Notes, "structural: __ggDomClient exposes no copy/paste/writeText method")
	} else {
		res.Notes = append(res.Notes, "UNEXPECTED: __ggDomClient exposes a clipboard method")
	}

	// Best-effort behavioral copy check: Ctrl+C on the inert overlay, then read
	// the local clipboard. readText() is wrapped so a headless permission block
	// degrades to the structural assertion (Method stays "structural").
	_, _ = page.Timeout(5 * time.Second).Eval(`() => {
      const c = document.getElementById('viewport') || document.body;
      const opt = {key:'c', code:'KeyC', ctrlKey:true, bubbles:true, cancelable:true};
      if (c) c.dispatchEvent(new KeyboardEvent('keydown', opt));
      document.dispatchEvent(new KeyboardEvent('keydown', opt));
    }`)
	time.Sleep(200 * time.Millisecond)
	var clip struct {
		OK   bool   `json:"ok"`
		Text string `json:"text"`
	}
	rerr := evalJSON(page, `() => (async () => {
      try {
        if (!navigator.clipboard || !navigator.clipboard.readText) return JSON.stringify({ok:false,text:""});
        const t = await navigator.clipboard.readText();
        return JSON.stringify({ok:true, text:(t||"")});
      } catch(e) { return JSON.stringify({ok:false, text:""}); }
    })()`, &clip)
	if rerr == nil && clip.OK {
		res.Method = "behavioral"
		res.CopyOutWorks = clip.Text != ""
		res.Notes = append(res.Notes, fmt.Sprintf("behavioral: navigator.clipboard.readText() after Ctrl+C = %q (empty ⇒ copy-out absent)", clip.Text))
	} else {
		res.Method = "structural"
		res.Notes = append(res.Notes, "behavioral: navigator.clipboard.readText() unavailable/permission-blocked in headless; structural assertion stands")
	}
	return res
}

// --- small helpers -------------------------------------------------------

// backlogSlope fits a least-squares line to backlog-vs-time and returns the slope
// (records/sec). Positive sustained slope = monotonic growth.
func backlogSlope(s []StormSample) float64 {
	n := float64(len(s))
	if n < 2 {
		return 0
	}
	var sx, sy, sxx, sxy float64
	for _, p := range s {
		x, y := p.TSec, float64(p.Backlog)
		sx += x
		sy += y
		sxx += x * x
		sxy += x * y
	}
	den := n*sxx - sx*sx
	if den == 0 {
		return 0
	}
	return (n*sxy - sx*sy) / den
}

// waitMirror polls the client mirror doc until element id's text contains want.
func waitMirror(page *rod.Page, id, want string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(mirrorText(page, id), want) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// serverText reads a server-page element's textContent.
func serverText(spage *rod.Page, id string) string {
	return evalStr(spage, fmt.Sprintf(`() => { const e=document.getElementById(%q); return e ? (e.textContent||"") : ""; }`, id))
}

// waitServerText polls the SERVER page until element id's text contains want.
func waitServerText(spage *rod.Page, id, want string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(serverText(spage, id), want) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

var _ = session.Session{}
