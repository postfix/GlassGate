"use strict";

// GlassGate DOM-transport client glue (opt-in --transport dom, graduated v7.0).
//
// Reconstructs the server page's DOM from the rrweb snapshot+mutation stream
// (dom_snapshot binary FrameEnvelope + dom_mutation JSON control messages) using
// rrweb-replay in LIVE MODE. It exposes window.__ggDomClient for client.js's
// additive handleCaps/handleMessage arms and window.__ggDomStats for the gate
// harness to read out-of-band (UI-01-safe: no DOM injection into the top-level
// document beyond the Replayer's own sandboxed iframe).
//
// UI-02 posture (mandatory day-one): rebuild happens INSIDE rrweb's Replayer
// iframe, created with sandbox="allow-same-origin" and NO allow-scripts — the
// rebuildIntoSandboxedIframe posture rrweb's README requires for untrusted data.
// Target-site JavaScript never executes on the client.
//
// INPUT-01/INPUT-02 (minimal): the existing #viewport canvas stays on TOP of the
// iframe as a TRANSPARENT input-capture overlay. Every existing canvas input
// handler (mouse/wheel; keyboard on document) forwards RAW viewport coords to the
// server UNCHANGED (INPUT-01). Because the overlay intercepts pointer events, the
// rebuilt <a>/<form> never navigates the client (INPUT-02 by construction). The
// reconstruction is a display + hit-test target only; the server's real page owns
// behavior and streams the resulting mutations back.

(function () {
  var stats = {
    connectAtMs: 0, // performance.now at start()
    firstSnapshotAtMs: 0, // first dom_snapshot applied (glass-to-first-paint proxy)
    firstNonBlankAtMs: 0, // LOAD-02: mirror revealed on the first NON-BLANK snapshot (reveal instant)
    rebuiltAtMs: 0, // Replayer 'fullsnapshot-rebuilded' fired (true first paint)
    snapshotsApplied: 0, // full snapshots (initial + REL-01 re-snapshots)
    mutationsApplied: 0, // incremental events fed to addEvent
    mutationsBuffered: 0, // events queued before the first snapshot
    bytesSnapshot: 0, // wire bytes of dom_snapshot payloads received (compressed when LOAD-01 deflate applied)
    bytesMutation: 0, // wire bytes of dom_mutation control messages received
    addEventErrors: 0, // addEvent threw (rrweb #1414 drift signature)
    driftRecoveryRequests: 0, // REL-05: bounded dom_resnapshot recovery requests sent on drift
    snapshotDecodeErrors: 0, // LOAD-01: a dom_snapshot failed to decode/inflate
    snapshotOverCapAborts: 0, // DOS-01: a dom_snapshot inflate exceeded DOM_SNAPSHOT_MAX_BYTES and was aborted
    lastEventAppliedAtMs: 0, // performance.now of the last applied event
  };
  window.__ggDomStats = stats;

  var replayer = null;
  var started = false;
  var pending = []; // mutation events arriving before the first snapshot
  var decodingSnapshots = 0; // LOAD-01: dom_snapshot payload decodes in flight (async DecompressionStream); gates mutations so snapshot-before-mutation order survives
  var revealed = false; // LOAD-02: the mirror has been revealed (first non-blank paint)
  var loadingEl = null; // LOAD-02: the loading-state overlay element (trusted top-level document, not the sandboxed iframe)
  var revealTimer = null; // LOAD-02: last-resort reveal so a degenerate page never wedges on the spinner
  var guardTimer = null; // HYBRID-02: the mirror focus-guard poller (cleared on fallback teardown)

  // REL-05 (Phase 38): BOUNDED client-side drift recovery. A rrweb addEvent throw
  // (the #1414 desync signature, caught in feedEvent) requests a fresh server
  // FullSnapshot via resnapshotRequester (client.js wires it to a dom_resnapshot
  // WS control message → the server's dom.Resync). It is the event-driven
  // complement to the time-driven REL-01 periodic re-snapshot (heals faster than
  // waiting up to a full interval) and is bounded so a continuously-drifting
  // adversarial page can NEVER storm the server: DEBOUNCED (>= DRIFT_DEBOUNCE_MS
  // between requests) and CAPPED (<= DRIFT_MAX_PER_WINDOW per rolling
  // DRIFT_WINDOW_MS); the budget resets on a clean fullsnapshot-rebuilded (drift
  // healed). requestResnapshot stays null on a client that never wires it (no-op).
  var resnapshotRequester = null;
  var DRIFT_DEBOUNCE_MS = 1500;
  var DRIFT_WINDOW_MS = 30000;
  var DRIFT_MAX_PER_WINDOW = 4;
  var driftLastRequestAt = -Infinity; // performance.now of the last request; -Infinity = never (debounce passes)
  var driftReqTimestamps = []; // request instants inside the rolling window (cap)

  // ensureReplayCss injects the rrweb replay stylesheet once (rewrites :hover
  // etc. so the mirror looks right without client-side JS).
  var cssInjected = false;
  function ensureReplayCss() {
    if (cssInjected) return;
    cssInjected = true;
    var link = document.createElement("link");
    link.rel = "stylesheet";
    link.href = "/static/vendor/rrweb/replay.min.css";
    document.head.appendChild(link);
    // Force a 1:1 fill of the reconstruction iframe (server viewport ≈ client
    // viewport, so no scaling is desired for coordinate fidelity).
    var style = document.createElement("style");
    style.textContent =
      // LOAD-02: the mirror root starts HIDDEN (visibility:hidden — the iframe
      // still builds, so rrweb writes into it and harness probes read it; it just
      // is not painted) and is revealed only on the first non-blank snapshot,
      // replacing the blank-then-pop. visibility:visible is set on reveal().
      "#gg-dom-root{position:fixed;inset:0;z-index:1;background:#fff;overflow:hidden;visibility:hidden}" +
      "#gg-dom-root.gg-revealed{visibility:visible}" +
      "#gg-dom-root .replayer-wrapper{transform:none!important;width:100%!important;height:100%!important}" +
      "#gg-dom-root iframe{width:100%!important;height:100%!important;border:0}" +
      "#gg-dom-root .replayer-mouse,#gg-dom-root .replayer-mouse-tail{display:none!important}" +
      // LOAD-02: the loading-state overlay (trusted top-level document chrome, NOT
      // inside the sandboxed reconstruction iframe, NOT target JS — UI-02). A
      // lightweight centered spinner over a neutral backdrop, shown connect→reveal.
      "#gg-dom-loading{position:fixed;inset:0;z-index:2;background:#f6f7f9;display:flex;" +
      "align-items:center;justify-content:center}" +
      "#gg-dom-loading .gg-spinner{width:38px;height:38px;border:4px solid #d3d8de;" +
      "border-top-color:#5b6b7f;border-radius:50%;animation:gg-spin 0.9s linear infinite}" +
      "@keyframes gg-spin{to{transform:rotate(360deg)}}";
    document.head.appendChild(style);
  }

  // makeCanvasOverlay turns the (frame-less) #viewport canvas into a transparent
  // input-capture overlay sitting ON TOP of the reconstruction iframe.
  function makeCanvasOverlay() {
    var canvas = document.getElementById("viewport");
    if (!canvas) return;
    canvas.style.position = "fixed";
    canvas.style.inset = "0";
    canvas.style.zIndex = "3";
    // opacity:0 (NOT background:transparent) — an untouched <canvas> still
    // composites as an occluding layer over the iframe, so making it transparent
    // is not enough; opacity:0 makes it visually absent WHILE staying in the
    // hit-test tree (unlike visibility:hidden/display:none), so it keeps
    // capturing pointer input for INPUT-01 and suppressing native interaction on
    // the rebuilt DOM (INPUT-02) by construction.
    canvas.style.opacity = "0";
    canvas.style.background = "transparent";
    canvas.style.pointerEvents = "auto"; // capture all pointer input
    canvas.tabIndex = -1; // focusable so the overlay can HOLD keyboard focus
    // CLIP-05 copy-out: track pointer gestures on the overlay to drive a
    // PROGRAMMATIC selection of the inert mirror doc (read on Ctrl/Cmd-C). These
    // are ADDITIVE listeners that only READ event coords — the existing INPUT-01
    // mouse forwarding on this same canvas is unaffected (no preventDefault /
    // stopPropagation here, no layer relaxed).
    canvas.addEventListener("mousedown", onSelectStart);
    canvas.addEventListener("mousemove", onSelectMove);
    canvas.addEventListener("mouseup", onSelectEnd);
  }

  // loadScript loads a script and resolves via cb on load.
  function loadScript(src, cb) {
    var s = document.createElement("script");
    s.src = src;
    s.onload = cb;
    s.onerror = function () {
      console.error("GlassGate DOM: failed to load " + src);
    };
    document.head.appendChild(s);
  }

  // start builds the reconstruction surface and loads rrweb-replay. Idempotent.
  function start() {
    if (started) return;
    started = true;
    stats.connectAtMs = performance.now();
    ensureReplayCss();
    makeCanvasOverlay();

    var root = document.getElementById("gg-dom-root");
    if (!root) {
      root = document.createElement("div");
      root.id = "gg-dom-root";
      document.body.appendChild(root);
    }
    window.__ggDomRoot = root;

    // LOAD-02: show the loading state from connect until the first non-blank
    // paint. The overlay lives in the TRUSTED top-level document (GlassGate's own
    // chrome) — NOT inside the sandboxed reconstruction iframe, and it is NOT
    // target-site JS (UI-02). It is removed by reveal() on the first non-blank
    // snapshot; a last-resort timer reveals unconditionally so a degenerate page
    // never wedges on the spinner.
    if (!loadingEl) {
      loadingEl = document.getElementById("gg-dom-loading");
      if (!loadingEl) {
        loadingEl = document.createElement("div");
        loadingEl.id = "gg-dom-loading";
        loadingEl.setAttribute("aria-label", "Loading");
        var spinner = document.createElement("div");
        spinner.className = "gg-spinner";
        loadingEl.appendChild(spinner);
        document.body.appendChild(loadingEl);
      }
    }
    revealTimer = setTimeout(function () { reveal(); }, 8000);

    // Keep keyboard focus on the top-document overlay, NOT inside the
    // reconstruction iframe. rrweb replays the SERVER's focus by calling
    // input.focus() INSIDE the iframe — but (a) keydown events fired inside an
    // iframe do NOT bubble to the top document's keyboard forwarder, and (b) a
    // parent-window focusin listener never fires for focus moving INTO the iframe.
    // So mark the reconstruction iframe `inert` the moment rrweb creates it: inert
    // makes the whole nested browsing context non-focusable (rrweb's .focus()
    // becomes a no-op) while STILL allowing rrweb to mutate it programmatically
    // from the parent realm (inert blocks focus/interaction, not DOM writes).
    // Keyboard focus then stays on the overlay and every keystroke forwards to the
    // server (Phase-31 UAT fix). Cosmetic tradeoff: the mirrored field shows no
    // focus ring — the SERVER field is the one really focused; the client mirror
    // is display-only.
    var vp = document.getElementById("viewport");
    if (vp) vp.focus({ preventScroll: true });
    // Keep the reconstruction from swallowing keyboard input. rrweb replays the
    // SERVER's focus INTO the mirror iframe, and keydown/keyup fired inside that
    // iframe never reach client.js's top-document forwarder (events don't cross the
    // frame boundary). Using same-origin (allow-same-origin) access to the mirror
    // doc, forward those keys to the server — re-dispatch on the TOP document so
    // the existing client.js listener sends key_down/key_up — and preventDefault so
    // nothing types into the inert mirror. Handlers are defined ONCE so
    // addEventListener de-dups per document; guardMirrorFocus is re-called after
    // EVERY applied event because rrweb RECREATES the mirror document on each full
    // re-snapshot (which would otherwise orphan the listeners — the Phase-31 UAT
    // bug: only the first keystroke forwarded, the rest typed into a dead mirror).
    function onMirrorKey(e) {
      e.preventDefault();
      document.dispatchEvent(new KeyboardEvent(e.type, {
        key: e.key, code: e.code, ctrlKey: e.ctrlKey, altKey: e.altKey,
        shiftKey: e.shiftKey, metaKey: e.metaKey, bubbles: true,
      }));
    }
    function onMirrorFocusIn() {
      setTimeout(function () { if (vp) vp.focus({ preventScroll: true }); }, 0);
    }
    // INPUT-02 watertight suppression: inside the mirror doc, cancel the full
    // native-interaction set (capture-phase) so a rebuilt <a href>/<form>/
    // <button> can NEVER navigate, submit, or otherwise act on the CLIENT page.
    // Input still round-trips to the SERVER via the unchanged top-document
    // overlay (INPUT-01 untouched). Defined ONCE at closure scope so
    // addEventListener de-dups per doc across the rrweb rebuilds that re-invoke
    // guardMirrorFocus (same pattern as onMirrorKey).
    var MIRROR_SUPPRESS_EVENTS = [
      "click", "auxclick", "dblclick", "mousedown", "mouseup", "submit",
      "keypress", "contextmenu", "wheel", "dragstart", "drag", "drop",
      "beforeinput", "paste", "cut",
    ];
    function onMirrorSuppress(e) {
      e.preventDefault();
      e.stopPropagation();
    }
    function guardMirrorFocus() {
      var ifr = root.querySelector("iframe");
      if (!ifr || !ifr.contentDocument) return false;
      var idoc = ifr.contentDocument;
      idoc.addEventListener("keydown", onMirrorKey, true);
      idoc.addEventListener("keyup", onMirrorKey, true);
      idoc.addEventListener("focusin", onMirrorFocusIn, true);
      for (var si = 0; si < MIRROR_SUPPRESS_EVENTS.length; si++) {
        idoc.addEventListener(MIRROR_SUPPRESS_EVENTS[si], onMirrorSuppress, true);
      }
      return true;
    }
    window.__ggGuardMirrorFocus = guardMirrorFocus;
    guardTimer = setInterval(function () { if (guardMirrorFocus()) clearInterval(guardTimer); }, 80);

    loadScript("/static/vendor/rrweb/replay.min.js", function () {
      // Empty live-mode Replayer; events (snapshot first) feed via addEvent.
      // liveMode uses rrweb's default sandbox="allow-same-origin" iframe (no
      // allow-scripts) — UI-02.
      replayer = new window.rrwebReplay.Replayer([], {
        liveMode: true,
        root: root,
        mouseTail: false,
        UNSAFE_replayCanvas: false, // keep the no-allow-scripts sandbox
      });
      try {
        replayer.on("fullsnapshot-rebuilded", function () {
          if (stats.rebuiltAtMs === 0) stats.rebuiltAtMs = performance.now();
          guardMirrorFocus(); // re-attach the focus guard if rrweb rebuilt the doc
          // LOAD-02: reveal ONLY when the rebuilt mirror is non-blank (kills the
          // blank-then-pop). A blank about:blank rebuild leaves the body empty →
          // stay hidden; the next real snapshot's rebuild reveals.
          if (mirrorHasContent()) reveal();
          resetDriftBudget(); // REL-05: a clean rebuild == the mirror re-synced → drift healed
        });
      } catch (e) {
        /* older/newer emitter shape; non-fatal */
      }
      window.__ggDomReplayer = replayer;
      // Drain anything that raced ahead of the Replayer build. A reconnect can
      // deliver the FullSnapshot before replay.min.js finishes loading; feed()
      // buffered it (replayer was null). Apply in arrival order now that the
      // Replayer exists, else the reconnected mirror stays blank.
      drainPending();
    });
  }

  // feedEvent applies one rrweb event to the live Replayer (replayer assumed set),
  // counting a drift-throw (rrweb #1414) instead of letting it crash the mirror.
  function feedEvent(event) {
    // On the very first event, start the live clock at its timestamp so events
    // apply promptly (no artificial buffer lag for the measurement).
    if (!replayer.__ggLiveStarted) {
      replayer.__ggLiveStarted = true;
      try {
        replayer.startLive(event.timestamp);
      } catch (e) {
        try {
          replayer.startLive();
        } catch (e2) {
          /* ignore */
        }
      }
    }
    try {
      replayer.addEvent(event);
      stats.lastEventAppliedAtMs = performance.now();
      if (window.__ggGuardMirrorFocus) window.__ggGuardMirrorFocus();
    } catch (e) {
      stats.addEventErrors += 1;
      // REL-05: a drift-throw (rrweb #1414) — the mirror desynced. Ask the server
      // for a fresh snapshot (bounded), instead of silently degrading.
      maybeRequestResnapshot();
    }
  }

  // feed routes one INCREMENTAL event: buffer it when the Replayer is not built
  // yet OR a dom_snapshot payload decode is in flight (LOAD-01: the async
  // DecompressionStream must not let a mutation apply before its preceding
  // snapshot), else apply it now. Snapshot events bypass this gate via feedEvent.
  function feed(event) {
    if (!replayer || decodingSnapshots > 0) {
      pending.push(event);
      stats.mutationsBuffered += 1;
      return;
    }
    feedEvent(event);
  }

  // drainPending flushes buffered events in arrival order once the Replayer exists
  // and no snapshot decode is in flight. Idempotent (no-op when gated or empty).
  function drainPending() {
    if (!replayer || decodingSnapshots > 0 || !pending.length) return;
    var q = pending;
    pending = [];
    for (var i = 0; i < q.length; i++) feedEvent(q[i]);
  }

  // resetDriftBudget clears the debounce + rolling-window budget after a clean
  // rebuild (the mirror re-synced) so normal operation is never permanently
  // rate-limited by an earlier transient drift episode.
  function resetDriftBudget() {
    driftLastRequestAt = -Infinity;
    driftReqTimestamps = [];
  }

  // maybeRequestResnapshot is the BOUNDED (REL-05) drift-recovery gate. On a
  // drift-throw it asks the server (via the wired resnapshotRequester) for a fresh
  // FullSnapshot, but only if BOTH the debounce (>= DRIFT_DEBOUNCE_MS since the
  // last request — coalesces a burst of throws into one request) AND the rolling
  // cap (<= DRIFT_MAX_PER_WINDOW in the last DRIFT_WINDOW_MS — bounds a
  // continuously-drifting adversarial page) allow it. A capped-out page stops
  // requesting (bounded, not silent: it already emitted up to the cap + the REL-01
  // periodic re-snapshot still runs). No-op when no requester is wired.
  function maybeRequestResnapshot() {
    if (typeof resnapshotRequester !== "function") return;
    var now = performance.now();
    if (now - driftLastRequestAt < DRIFT_DEBOUNCE_MS) return; // debounce
    // Prune the rolling window, then enforce the cap.
    var cutoff = now - DRIFT_WINDOW_MS;
    var kept = [];
    for (var i = 0; i < driftReqTimestamps.length; i++) {
      if (driftReqTimestamps[i] >= cutoff) kept.push(driftReqTimestamps[i]);
    }
    driftReqTimestamps = kept;
    if (driftReqTimestamps.length >= DRIFT_MAX_PER_WINDOW) return; // capped
    driftLastRequestAt = now;
    driftReqTimestamps.push(now);
    stats.driftRecoveryRequests += 1;
    try {
      resnapshotRequester();
    } catch (e) {
      /* requester failed (WS closed): the REL-01 periodic re-snapshot still self-heals */
    }
  }

  // canDecompress feature-detects DecompressionStream('deflate-raw') — the LOAD-01
  // decode path. Constructing it throws when the codec is unsupported, so the try
  // is the detection. The dom client acks this to the server (client.js handleCaps)
  // so the producer only compresses when the client can inflate.
  function canDecompress() {
    try {
      // eslint-disable-next-line no-new
      new DecompressionStream("deflate-raw");
      return true;
    } catch (e) {
      return false;
    }
  }

  // DOM_SNAPSHOT_MAX_BYTES bounds the INFLATED output of a compressed dom_snapshot
  // (DOS-01 / SEC-v6.1-1). A hostile target DOM is highly compressible, so a few-KB
  // wire payload can inflate to hundreds of MB and exhaust the client heap. It
  // MIRRORS internal/dom.domSnapshotMaxBytes (8 MiB): the server bounds the
  // UNCOMPRESSED snapshot to the same cap BEFORE shipping (degrading an over-cap
  // page to the pixel fallback), so a legit at-cap snapshot never trips THIS bound;
  // this client-side bound is defense-in-depth on the client heap. Keep in sync.
  var DOM_SNAPSHOT_MAX_BYTES = 8 * 1024 * 1024; // 8 MiB

  // inflateRaw inflates a raw-DEFLATE (no zlib/gzip wrapper) ArrayBuffer/TypedArray
  // via the native DecompressionStream — the LOAD-01 counterpart of the server's
  // compress/flate. Returns a Promise<ArrayBuffer> of the original JSON bytes. It
  // pulls the decompressed stream chunk-by-chunk and tracks CUMULATIVE inflated
  // bytes: the instant the total exceeds DOM_SNAPSHOT_MAX_BYTES it CANCELS the
  // reader (stops DecompressionStream pulling more) and REJECTS — so at most
  // ~cap+one-chunk is ever buffered (DOS-01: a compression bomb cannot grow the
  // client heap unbounded). The reject flows to applySnapshot's .catch
  // (snapshotDecodeErrors); the over-cap abort also bumps a distinct counter.
  function inflateRaw(buf) {
    var reader = new Response(buf).body.pipeThrough(new DecompressionStream("deflate-raw")).getReader();
    var chunks = [];
    var total = 0;
    return (function pump() {
      return reader.read().then(function (res) {
        if (res.done) {
          var out = new Uint8Array(total);
          var off = 0;
          for (var i = 0; i < chunks.length; i++) {
            out.set(chunks[i], off);
            off += chunks[i].length;
          }
          return out.buffer;
        }
        total += res.value.length;
        if (total > DOM_SNAPSHOT_MAX_BYTES) {
          stats.snapshotOverCapAborts += 1;
          try { reader.cancel(); } catch (e) { /* stream already closing */ }
          throw new Error("gg-inflate-over-cap");
        }
        chunks.push(res.value);
        return pump();
      });
    })();
  }

  // applySnapshot decodes a dom_snapshot binary payload (the [Meta, FullSnapshot]
  // event group) and feeds it. meta.enc selects the decode: "deflate-raw" →
  // inflate first (async, LOAD-01), else the payload is the raw UTF-8 JSON. While
  // an async inflate is in flight, incoming mutations buffer (decodingSnapshots
  // gate in feed) so snapshot-before-mutation order survives the async boundary.
  function applySnapshot(buf, meta) {
    stats.bytesSnapshot += (buf && buf.byteLength) || 0; // WIRE bytes (compressed when deflated)
    var enc = meta && meta.enc ? String(meta.enc) : "";
    if (enc === "deflate-raw") {
      if (typeof DecompressionStream !== "function") {
        // Defensive dead branch: the server only compresses when we acked support,
        // so this should never fire — but never crash the mirror if it does.
        stats.snapshotDecodeErrors += 1;
        return;
      }
      decodingSnapshots += 1;
      inflateRaw(buf)
        .then(function (bytes) {
          applyDecodedSnapshot(bytes);
        })
        .catch(function () {
          stats.snapshotDecodeErrors += 1;
        })
        .finally(function () {
          decodingSnapshots -= 1;
          drainPending();
        });
      return;
    }
    applyDecodedSnapshot(buf); // uncompressed: buf is the raw UTF-8 JSON bytes
    drainPending();
  }

  // applyDecodedSnapshot parses the decoded [Meta,FullSnapshot] JSON bytes and
  // feeds them to the Replayer. The snapshot events bypass the mutation gate
  // (feedEvent) so they are never re-buffered behind their own decode; when the
  // Replayer is not built yet they go to the FRONT of pending, ahead of any
  // mutations that queued while decoding, preserving snapshot-first order.
  function applyDecodedSnapshot(bytes) {
    var text;
    try {
      text = new TextDecoder("utf-8").decode(bytes);
    } catch (e) {
      stats.snapshotDecodeErrors += 1;
      return;
    }
    var events;
    try {
      events = JSON.parse(text);
    } catch (e) {
      stats.snapshotDecodeErrors += 1;
      return;
    }
    if (!Array.isArray(events)) events = [events];
    var wasFirst = stats.snapshotsApplied === 0;
    if (replayer) {
      for (var i = 0; i < events.length; i++) feedEvent(events[i]);
    } else {
      pending = events.concat(pending); // snapshot ahead of queued mutations
    }
    stats.snapshotsApplied += 1;
    if (wasFirst) stats.firstSnapshotAtMs = performance.now();
  }

  // mirrorHasContent reports whether the rebuilt mirror is NON-BLANK — the LOAD-02
  // reveal criterion. A blank about:blank rebuild has an empty body; a real page
  // has element children or non-whitespace text.
  function mirrorHasContent() {
    var doc = getMirrorDoc();
    if (!doc || !doc.body) return false;
    if (doc.body.children && doc.body.children.length > 0) return true;
    var t = doc.body.textContent || "";
    return t.trim().length > 0;
  }

  // reveal shows the reconstructed mirror and removes the loading overlay (LOAD-02
  // first non-blank paint). Idempotent; records the reveal instant for the harness.
  function reveal() {
    if (revealed) return;
    revealed = true;
    stats.firstNonBlankAtMs = performance.now();
    if (revealTimer) {
      clearTimeout(revealTimer);
      revealTimer = null;
    }
    if (window.__ggDomRoot) window.__ggDomRoot.classList.add("gg-revealed");
    if (loadingEl) loadingEl.style.display = "none";
  }

  // mutation applies one dom_mutation control message.
  function mutation(msg) {
    if (!msg || !msg.event) return;
    try {
      stats.bytesMutation += JSON.stringify(msg).length;
    } catch (e) {
      /* size best-effort */
    }
    feed(msg.event);
    stats.mutationsApplied += 1;
  }

  // getMirrorDoc returns the reconstruction iframe's document (harness fidelity /
  // input-echo probe). Accessible because the sandbox includes allow-same-origin.
  function getMirrorDoc() {
    if (!replayer) return null;
    try {
      return replayer.iframe.contentDocument || null;
    } catch (e) {
      return null;
    }
  }

  // --- CLIP-05 copy-out: programmatic selection of the inert mirror ----------
  // Native selection AND clipboard are blocked by construction (the opacity:0
  // input-capture overlay on top + the mirror-iframe inert posture + the
  // capture-phase suppress handlers). Copy-out is instead PROGRAMMATIC: the
  // TRUSTED parent realm (allow-same-origin access to the mirror doc) builds a
  // Range from the overlay's pointer gestures via caretRangeFromPoint and reads it
  // through the mirror doc's own Selection. NO layer is relaxed — the parent only
  // READS inert text (UI-02: no target JS runs, the sandbox keeps NO allow-scripts,
  // the overlay/inert/suppress are untouched; INPUT-02 preserved). It is purely
  // client-side (no server clipboard buffer), so client.js gates it on caps.dom
  // (the DOM transport being active), under EITHER isolation.
  var selecting = false; // a copy-out drag is in progress on the overlay
  var selAnchor = null; // {x,y} client CSS px at pointer-down

  // mirrorCaret maps a parent-realm client point to a caret Range in the mirror
  // doc. Client CSS px == mirror-iframe viewport coords (the iframe fills the root
  // at inset:0, transform:none, 1:1) so the overlay coordinate passes straight
  // through. Returns null when the mirror / the API / the point is unavailable.
  function mirrorCaret(x, y) {
    var d = getMirrorDoc();
    if (!d || typeof d.caretRangeFromPoint !== "function") return null;
    try {
      return d.caretRangeFromPoint(x, y);
    } catch (e) {
      return null;
    }
  }

  // setMirrorSelection selects anchor->focus in the mirror doc. setBaseAndExtent is
  // direction-agnostic (a backward drag selects the same text). Silent on stale
  // nodes (a rebuild between the gesture and the read just leaves it empty).
  function setMirrorSelection(a, b) {
    var d = getMirrorDoc();
    if (!d || !d.getSelection) return;
    var ra = mirrorCaret(a.x, a.y);
    var rb = mirrorCaret(b.x, b.y);
    if (!ra || !rb) return;
    var sel = d.getSelection();
    if (!sel) return;
    try {
      sel.removeAllRanges();
      sel.setBaseAndExtent(ra.startContainer, ra.startOffset, rb.startContainer, rb.startOffset);
    } catch (e) {
      /* stale range after a rebuild; leave the selection empty */
    }
  }

  // clearMirrorSelection drops any prior programmatic selection (on pointer-down).
  function clearMirrorSelection() {
    var d = getMirrorDoc();
    if (!d || !d.getSelection) return;
    var sel = d.getSelection();
    if (!sel) return;
    try {
      sel.removeAllRanges();
    } catch (e) {
      /* ignore */
    }
  }

  // Overlay gesture handlers. A bare down+up selects anchor->up even WITHOUT an
  // intervening move (robust for real drags and the E2E's discrete CDP gestures).
  function onSelectStart(e) {
    if (e.button !== 0) return; // left button only
    selecting = true;
    selAnchor = { x: e.clientX, y: e.clientY };
    clearMirrorSelection();
  }
  function onSelectMove(e) {
    if (!selecting || !selAnchor) return;
    setMirrorSelection(selAnchor, { x: e.clientX, y: e.clientY });
  }
  function onSelectEnd(e) {
    if (!selecting || !selAnchor) return;
    setMirrorSelection(selAnchor, { x: e.clientX, y: e.clientY });
    selecting = false;
  }

  // getSelectionText returns the LIVE mirror-doc selection as a string ("" when
  // absent). client.js's DOM copy-out arm reads it at Ctrl/Cmd-C time; a stale or
  // empty selection yields "" so client.js no-ops (never clobbers the clipboard).
  function getSelectionText() {
    var d = getMirrorDoc();
    var sel = d && d.getSelection ? d.getSelection() : null;
    return sel ? String(sel.toString()) : "";
  }

  // teardownForFallback dismantles the DOM reconstruction surface when the server
  // swaps this session DOM→pixel mid-session (HYBRID-02). It stops the focus/reveal
  // pollers, removes the sandboxed Replayer mirror iframe (inside #gg-dom-root) and
  // the loading overlay, drops the CLIP-05 selection listeners, and RESTORES the
  // #viewport canvas from the transparent input-overlay (opacity:0) to a normal
  // opaque pixel surface so the shipped binary-frame renderer paints into it. It is
  // idempotent (safe if never started / already torn down) and never throws. After
  // it runs, an incoming dom_mutation/dom_snapshot is a no-op (replayer is null,
  // started is false).
  function teardownForFallback() {
    if (guardTimer) { clearInterval(guardTimer); guardTimer = null; }
    if (revealTimer) { clearTimeout(revealTimer); revealTimer = null; }
    var root = window.__ggDomRoot || document.getElementById("gg-dom-root");
    if (root && root.parentNode) root.parentNode.removeChild(root);
    window.__ggDomRoot = null;
    if (loadingEl && loadingEl.parentNode) loadingEl.parentNode.removeChild(loadingEl);
    loadingEl = null;
    replayer = null;
    started = false;
    revealed = false;
    pending = [];
    var canvas = document.getElementById("viewport");
    if (canvas) {
      canvas.removeEventListener("mousedown", onSelectStart);
      canvas.removeEventListener("mousemove", onSelectMove);
      canvas.removeEventListener("mouseup", onSelectEnd);
      // Restore the pixel surface: opaque + visible (was opacity:0 as the DOM-mode
      // input overlay). client.js's drawBinaryFrame owns width/height + drawing.
      canvas.style.opacity = "1";
      canvas.style.background = "";
      canvas.style.display = "block";
    }
  }

  window.__ggDomClient = {
    start: start,
    applySnapshot: applySnapshot,
    mutation: mutation,
    getMirrorDoc: getMirrorDoc,
    getSelectionText: getSelectionText, // CLIP-05: live mirror selection for copy-out
    canDecompress: canDecompress, // LOAD-01: client acks this to the server
    // REL-05 (Phase 38): client.js wires this to send a dom_resnapshot control
    // message; the bounded drift-recovery gate invokes it on an rrweb drift-throw.
    setResnapshotRequester: function (fn) { resnapshotRequester = fn; },
    // HYBRID-02 (v7.0): client.js calls this on a server transport_fallback message
    // to dismantle the DOM mirror + restore the pixel canvas (mid-session swap).
    teardownForFallback: teardownForFallback,
  };
})();
