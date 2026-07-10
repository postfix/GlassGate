"use strict";

// GlassGate EXPERIMENTAL Phase-31 (v6.0) DOM-transport client glue — THROWAWAY.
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
    rebuiltAtMs: 0, // Replayer 'fullsnapshot-rebuilded' fired (true first paint)
    snapshotsApplied: 0, // full snapshots (initial + REL-01 re-snapshots)
    mutationsApplied: 0, // incremental events fed to addEvent
    mutationsBuffered: 0, // events queued before the first snapshot
    bytesSnapshot: 0, // wire bytes of dom_snapshot payloads received
    bytesMutation: 0, // wire bytes of dom_mutation control messages received
    addEventErrors: 0, // addEvent threw (rrweb #1414 drift signature)
    lastEventAppliedAtMs: 0, // performance.now of the last applied event
  };
  window.__ggDomStats = stats;

  var replayer = null;
  var started = false;
  var pending = []; // mutation events arriving before the first snapshot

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
      "#gg-dom-root{position:fixed;inset:0;z-index:1;background:#fff;overflow:hidden}" +
      "#gg-dom-root .replayer-wrapper{transform:none!important;width:100%!important;height:100%!important}" +
      "#gg-dom-root iframe{width:100%!important;height:100%!important;border:0}" +
      "#gg-dom-root .replayer-mouse,#gg-dom-root .replayer-mouse-tail{display:none!important}";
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
    var guardTimer = setInterval(function () { if (guardMirrorFocus()) clearInterval(guardTimer); }, 80);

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
        });
      } catch (e) {
        /* older/newer emitter shape; non-fatal */
      }
      window.__ggDomReplayer = replayer;
      // Drain anything that raced ahead of the Replayer build. A reconnect can
      // deliver the FullSnapshot before replay.min.js finishes loading; feed()
      // buffered it (replayer was null). Apply in arrival order now that the
      // Replayer exists, else the reconnected mirror stays blank.
      if (pending.length) {
        var q = pending;
        pending = [];
        for (var i = 0; i < q.length; i++) feed(q[i]);
      }
    });
  }

  // feed applies one rrweb event to the live Replayer, counting a drift-throw
  // (rrweb #1414) instead of letting it crash the mirror.
  function feed(event) {
    if (!replayer) {
      pending.push(event);
      stats.mutationsBuffered += 1;
      return;
    }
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
    }
  }

  // applySnapshot decodes a dom_snapshot binary payload (the [Meta, FullSnapshot]
  // event group) and feeds it. On the first snapshot it drains any mutations that
  // arrived before it (cross-channel ordering guard).
  function applySnapshot(buf, meta) {
    var text;
    try {
      text = new TextDecoder("utf-8").decode(buf);
    } catch (e) {
      return;
    }
    stats.bytesSnapshot += buf.byteLength || 0;
    var events;
    try {
      events = JSON.parse(text);
    } catch (e) {
      return;
    }
    if (!Array.isArray(events)) events = [events];
    var wasFirst = stats.snapshotsApplied === 0;
    for (var i = 0; i < events.length; i++) feed(events[i]);
    stats.snapshotsApplied += 1;
    if (wasFirst) {
      stats.firstSnapshotAtMs = performance.now();
      // Flush any buffered mutations that raced ahead of the snapshot.
      var q = pending;
      pending = [];
      for (var j = 0; j < q.length; j++) feed(q[j]);
    }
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

  window.__ggDomClient = {
    start: start,
    applySnapshot: applySnapshot,
    mutation: mutation,
    getMirrorDoc: getMirrorDoc,
  };
})();
