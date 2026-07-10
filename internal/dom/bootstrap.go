package dom

// recordBootstrapFn is the per-document IIFE injected AFTER the rrweb-record
// bundle (which defines window.rrwebRecord). It starts recording and funnels
// every rrweb event to the Go binding window.__ggDomEmit, mirroring the
// clipboard COPY-01 hook's inject-then-emit shape.
//
// Three throwaway-measurement design choices, all load-bearing for the gate:
//
//   - In-page BATCHING before emit. rrweb fires emit() once per event; a chatty
//     SPA emits many events/sec. Batching into a JSON array flushed on a short
//     timer (or immediately for a FullSnapshot / a full buffer) bounds the
//     Runtime.bindingCalled IPC rate (STACK "per-event bindingCalled has IPC
//     overhead; batching in the injected JS is the mitigation").
//   - checkoutEveryNms drives the REL-01 in-page periodic full re-snapshot: a
//     silently-dropped mutation over the lossy control mailbox re-syncs within
//     one interval. This is the tile WIRE-05 self-heal discipline, done cheaply
//     in the page instead of via a Go-driven CDP re-capture.
//   - A PerformanceObserver for 'longtask' accumulates the SERVER main-thread
//     long-task time (window.__ggDomServerLongTaskMs) — the P1 CRITICAL signal
//     (rrweb serialization stalling the server renderer). The gate harness reads
//     it out-of-band off the SERVER page (like __ggMetrics), so the mutation-storm
//     crossover is measured, not assumed.
//
// It is RE-INJECTABLE (a WS reconnect re-runs it to force a fresh FullSnapshot for
// the newly connected client): it stops any recorder from a prior injection first,
// then (re)records, and stores the recorder stop as window.__ggDomRecStop so the Go
// teardown can halt recording and reset window.__ggDomRecording.
const recordBootstrapFn = `(resnapMs) => {
  // TOP-FRAME ONLY. EvalOnNewDocument (CDP addScriptToEvaluateOnNewDocument) injects
  // into EVERY document including sub-frames; a heavy site (BBC) loads many ad/
  // tracking iframes, each of which would otherwise start its OWN recorder and flood
  // the shared __ggDomEmit binding with FullSnapshots for the WRONG document —
  // thrashing the client's single-page Replayer into a flickering blank. rrweb on the
  // top frame already serializes same-origin iframe content inline; cross-origin ad
  // iframes are inert placeholders either way.
  if (window.self !== window.top) return;
  // Reconnect-safe restart: stop any recorder left by a prior injection, then
  // (re)record — so a reload/reconnect emits a fresh FullSnapshot for the new
  // client instead of a running-but-silent recorder leaving a blank mirror.
  if (window.__ggDomRecStop) { try { window.__ggDomRecStop(); } catch (e) {} window.__ggDomRecStop = null; }
  window.__ggDomRecording = true;
  if (!window.rrwebRecord || typeof window.rrwebRecord.record !== "function") { window.__ggDomRecording = false; return; }

  // Install the P1 long-task observer ONCE per realm (a reconnect re-runs this
  // IIFE; a second observer would double-count).
  if (!window.__ggDomLongtaskInstalled) {
    window.__ggDomLongtaskInstalled = true;
    window.__ggDomServerLongTaskMs = 0;
    window.__ggDomServerLongTasks = 0;
    try {
      var po = new PerformanceObserver(function (list) {
        var e = list.getEntries();
        for (var i = 0; i < e.length; i++) {
          window.__ggDomServerLongTaskMs += e[i].duration;
          window.__ggDomServerLongTasks += 1;
        }
      });
      po.observe({ entryTypes: ["longtask"] });
    } catch (e) { /* longtask API unavailable: leave counters at 0 */ }
  }

  var buf = [];
  var timer = null;
  var FLUSH_MS = 40;
  function flush() {
    timer = null;
    if (buf.length === 0) return;
    var batch = buf; buf = [];
    try { window.__ggDomEmit(JSON.stringify(batch)); } catch (e) { /* binding gone (teardown) */ }
  }
  window.__ggDomRecStop = window.rrwebRecord.record({
    emit: function (event) {
      buf.push(event);
      // A FullSnapshot (type 2) must lead the stream and is large → flush now.
      // A large buffer flushes now to bound memory + IPC batch size. Otherwise
      // coalesce on a short timer.
      if (event.type === 2 || buf.length >= 250) {
        if (timer) { clearTimeout(timer); timer = null; }
        flush();
      } else if (!timer) {
        timer = setTimeout(flush, FLUSH_MS);
      }
    },
    recordCanvas: false,
    collectFonts: false,
    // slimDOM drops comment nodes + head metadata noise (meta description/
    // keywords/social/robots/verification/authorship/pinterest) — a fidelity-
    // neutral heavy-snapshot size reduction. inlineStylesheet is left at its
    // default TRUE: flipping it would break cross-origin CSS in the sandboxed
    // rebuild (the stylesheet-proxy lever is measured separately, not flipped
    // blindly here).
    slimDOMOptions: {
      comment: true,
      headWhitespace: true,
      headMetaDescKeywords: true,
      headMetaSocial: true,
      headMetaRobots: true,
      headMetaVerification: true,
      headMetaAuthorship: true,
      headMetaPinterest: true,
    },
    checkoutEveryNms: resnapMs > 0 ? resnapMs : 5000,
  });
}`
