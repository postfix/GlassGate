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
// It is realm-idempotent (window.__ggDomRecording) so a re-injection never
// double-records.
const recordBootstrapFn = `(resnapMs) => {
  if (window.__ggDomRecording) return;
  window.__ggDomRecording = true;
  if (!window.rrwebRecord || typeof window.rrwebRecord.record !== "function") return;

  // P1 signal: accumulate server main-thread long-task (>50ms) time. Read
  // out-of-band by the gate harness on THIS (server-side) page.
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

  var buf = [];
  var timer = null;
  var FLUSH_MS = 40;
  function flush() {
    timer = null;
    if (buf.length === 0) return;
    var batch = buf; buf = [];
    try { window.__ggDomEmit(JSON.stringify(batch)); } catch (e) { /* binding gone (teardown) */ }
  }
  window.rrwebRecord.record({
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
    checkoutEveryNms: resnapMs > 0 ? resnapMs : 5000,
  });
}`
