"use strict";

// GlassGate thin client (Phase 4).
//
// Responsibility: open the session WebSocket, render server-sent STATUS updates,
// and draw CDP screencast frames into the canvas. Per UI-01 the client renders
// image frames + status ONLY and NEVER injects remote page HTML into the DOM
// (all text goes through textContent; frames are decoded as images, never HTML).
// Input capture is stubbed here; later phases wire mouse/keyboard/wheel/resize.

(function () {
  // Session id is the last segment of the /browser/{session_id} path.
  const parts = window.location.pathname.split("/").filter(Boolean);
  const sessionId =
    parts.length >= 2 && parts[0] === "browser" ? parts[1] : null;

  const statusEl = document.getElementById("status");
  const canvas = document.getElementById("viewport");
  const ctx = canvas.getContext("2d");
  const video = document.getElementById("rtcvideo");

  // Server-injected UI config (window.__ggConfig; see browser.html). The
  // connection indicator (#status overlay) shows by default and is hidden only
  // when the operator sets ui.show_connection_indicator: false in the config.
  const uiConfig = window.__ggConfig || {};
  const showConnectionIndicator = uiConfig.showConnectionIndicator !== false;
  if (statusEl && !showConnectionIndicator) {
    statusEl.style.display = "none";
  }

  function setStatus(text) {
    if (!statusEl || !showConnectionIndicator) return;
    // textContent (never innerHTML): no remote or derived HTML is injected.
    statusEl.textContent = text;
  }

  if (!sessionId) {
    setStatus("error: no session id in URL");
    return;
  }

  // --- Viewport ------------------------------------------------------------
  // Mirror the client's BROWSER-WINDOW viewport (not the whole monitor) so the
  // server-side Chromium lays out the page exactly as a local browser would.
  // window.innerWidth/innerHeight are CSS pixels and already reflect browser
  // zoom and window size — sending the full monitor resolution (screen.width)
  // makes wide sites like BBC render their content in a huge viewport and
  // centre it with big empty margins. devicePixelRatio is sent as the device
  // scale factor so Chromium renders at the client's physical pixel density
  // (crisp on HiDPI) without changing the CSS layout width.
  function viewportSize() {
    return {
      width: Math.max(1, Math.floor(window.innerWidth)),
      height: Math.max(1, Math.floor(window.innerHeight)),
      dpr: window.devicePixelRatio || 1,
    };
  }

  const initVP = viewportSize();
  // Canvas backing store starts at the CSS viewport; drawFrame resizes it to the
  // server frame's actual (device-pixel) dimensions once frames arrive.
  canvas.width = initVP.width;
  canvas.height = initVP.height;
  ctx.fillStyle = "#1e1e1e";
  ctx.fillRect(0, 0, canvas.width, canvas.height);

  // --- Passive latency hook (Phase 8, PERF-04) ------------------------------
  // A bounded in-page ring the perf harness reads OUT-OF-BAND via
  // page.Eval("() => window.__ggMetrics"). Per frame it records the server
  // stamp (msg.ts) plus the client arrival + rendered performance.now()
  // readings, so the decode+draw proxy (rendered - arrival) and glass-to-glass
  // latency (rendered - serverTS, once the harness aligns clocks) are
  // recoverable. It adds NO WebSocket traffic and injects no DOM markup
  // (UI-01): read-only telemetry. Capped so a long session never grows it
  // without bound (oldest dropped first).
  const GG_METRICS_CAP = 2000;
  const ggMetrics = [];
  window.__ggMetrics = ggMetrics;
  function recordFrameTiming(seq, serverTS, arrival, rendered) {
    ggMetrics.push({
      seq: seq,
      serverTS: serverTS,
      arrival: arrival,
      rendered: rendered,
    });
    if (ggMetrics.length > GG_METRICS_CAP) {
      ggMetrics.shift(); // drop oldest
    }
  }

  // --- Binary-decode CPU aggregate (Phase 9, F8 floor-robust) --------------
  // The __ggMetrics per-frame decode timings sit at the ~0.1ms performance.now()
  // resolution floor (finding F8). For the ws-binary path we ALSO keep a running
  // sum of decode wall-time + a frame count, so the harness can report a
  // FLOOR-ROBUST aggregate (totalMs / count): averaging many quantized samples
  // recovers a sub-floor mean. Two scalars — never grows unbounded. Read
  // out-of-band like __ggMetrics; injects no DOM (UI-01).
  const ggDecodeAgg = { totalMs: 0, count: 0 };
  window.__ggDecodeAgg = ggDecodeAgg;
  function recordDecode(ms) {
    ggDecodeAgg.totalMs += ms;
    ggDecodeAgg.count += 1;
  }
  // bytesToBase64 converts a raw byte buffer to a base64 string for the
  // ws-binary decode path (UAT finding, 2026-07-07 — see docs/benches.md
  // "Client decode cost"): decoding via a data: URI + Image measures ~14x
  // faster end-to-end than createImageBitmap(Blob) for a typical ~16KB frame
  // (0.2ms vs ~3ms, INCLUDING this encode step), because data: URIs are
  // parsed inline by the renderer while Blob/blob:-URL-based decode (whether
  // via createImageBitmap OR Image+createObjectURL — both measured equally
  // slow) routes through Chromium's Blob-registry/URL-loader machinery. This
  // trades createImageBitmap's off-main-thread decode for a fast on-main-
  // thread one; at ~0.2ms/frame @15fps (~3ms/sec of main-thread time) that is
  // a clear net win. Chunked (32K chars) to stay well under
  // String.fromCharCode.apply's call-stack argument limit for larger frames.
  const B64_CHUNK = 0x8000;
  function bytesToBase64(bytes) {
    let binary = "";
    for (let i = 0; i < bytes.length; i += B64_CHUNK) {
      binary += String.fromCharCode.apply(null, bytes.subarray(i, i + B64_CHUNK));
    }
    return btoa(binary);
  }
  // The wire format this client negotiated (read out-of-band by the harness to
  // prove the caps handshake): null until caps arrives, then "ws-binary" or
  // "ws-base64" (the fallback). UI-01-safe: read-only telemetry, no DOM
  // injection.

  // --- WebSocket ------------------------------------------------------------
  const wsProto = window.location.protocol === "https:" ? "wss:" : "ws:";
  const wsURL = `${wsProto}//${window.location.host}/ws/${sessionId}`;

  const ws = new WebSocket(wsURL);
  ws.binaryType = "arraybuffer";

  ws.addEventListener("open", () => {
    setStatus("connected");
    // Send the browser-window viewport (CSS px) + DPR immediately so the server
    // sets the Chromium viewport to match BEFORE the first frame — the page
    // renders at the same size it would in a local browser window.
    send({
      type: "resize",
      width: initVP.width,
      height: initVP.height,
      device_scale_factor: 1,
    });
  });
  ws.addEventListener("close", () => setStatus("disconnected"));
  ws.addEventListener("error", () => setStatus("connection error"));

  ws.addEventListener("message", (ev) => {
    // Stamp arrival as early as possible (before parse/decode) so the decode
    // proxy measures client work only, not transport (Phase 8 latency hook).
    const arrival = performance.now();
    // Two wire formats coexist (XPORT-05): JSON text messages (SPEC §11 Option A
    // base64 frames + the caps/frame_meta controls) and raw-JPEG MessageBinary
    // payloads (Option B). Route by data type; a binary body pairs with the
    // frame_meta text message that immediately preceded it on the single writer.
    if (typeof ev.data === "string") {
      let msg;
      try {
        msg = JSON.parse(ev.data);
      } catch {
        return;
      }
      handleMessage(msg, arrival);
      return;
    }
    if (ev.data instanceof ArrayBuffer) {
      handleBinaryFrame(ev.data);
      return;
    }
    // Any other binary kind (Blob) is unexpected (binaryType="arraybuffer");
    // ignore defensively rather than mis-decode.
  });

  function handleMessage(msg, arrival) {
    switch (msg.type) {
      case "caps":
        handleCaps(msg);
        break;
      case "frame_meta":
        stashFrameMeta(msg, arrival);
        break;
      case "tile_frame":
        stashTileFrame(msg, arrival);
        break;
      case "status":
        setStatus(`status: ${msg.state}`);
        break;
      case "frame":
        drawFrame(msg, arrival);
        break;
      case "download_captured":
        renderDownload(msg);
        break;
      case "download_blocked":
        renderDownloadBlocked(msg);
        break;
      case "webrtc_offer":
        handleWebRTCOffer(msg);
        break;
      case "webrtc_ice":
        handleWebRTCICE(msg);
        break;
      case "video_mode":
        handleVideoMode(msg);
        break;
      case "dom_snapshot":
        // DOM transport (opt-in): this text control message is the
        // meta for the MessageBinary payload (the serialized [Meta,FullSnapshot]
        // group) the pump sends immediately after. Stash it so handleBinaryFrame
        // pairs the binary body with it — the same {meta,payload} pattern the
        // ws-binary/tile sinks use.
        stashDomSnapshot(msg, arrival);
        break;
      case "dom_mutation":
        // Incremental rrweb event (mutation/input/scroll/…) → feed the live
        // Replayer. No-op if the dom glue is absent (a non-dom client).
        if (window.__ggDomClient) window.__ggDomClient.mutation(msg);
        break;
      case "transport_fallback":
        // HYBRID-02 (v7.0): the server detected a NO-GO content class (canvas/
        // WebGL/video/opaque-iframe/closed-shadow) and swapped this session
        // DOM→pixel mid-session. Tear down the DOM mirror, reveal the pixel canvas,
        // and show a user-visible affordance (fail-safe: never a silent broken
        // mirror). Pixel frames then arrive over the SAME socket via the shipped
        // ws-binary path (frame_meta + binary → drawBinaryFrame). No reconnect.
        handleTransportFallback(msg);
        break;
      case "clipboard_content":
        // Remote->local copy (COPY-02): the isolated page pushed copied text;
        // write it to the LOCAL clipboard. Gated on caps.clipboard inside the
        // handler; treated as an opaque string written via writeText only (UI-01).
        writeLocalClipboard(msg.text);
        break;
      // url / title / navigation_error / browser_crashed are handled in later
      // phases.
      default:
        break;
    }
  }

  // ggFallback is the out-of-band HYBRID-02 telemetry (read like ggVideoMode /
  // __ggDomStats, no DOM injection into a target realm — UI-01): the harness/test
  // asserts a NO-GO fixture switched (with the reason) and a GO fixture did NOT.
  window.__ggFallback = { switched: false, to: "", reason: "" };

  // handleTransportFallback reacts to the server's HYBRID-02 DOM→pixel swap. It
  // dismantles the DOM mirror (window.__ggDomClient.teardownForFallback), reveals
  // the opaque #viewport pixel canvas, flips the live transport, and shows the
  // user-visible "reconstruction incomplete → pixel fallback" affordance. Frames
  // then arrive over the same socket via the shipped ws-binary path.
  function handleTransportFallback(msg) {
    const to = (msg && typeof msg.to === "string" && msg.to) || "ws-binary";
    const reason = (msg && typeof msg.reason === "string") ? msg.reason : "";
    if (window.__ggDomClient && typeof window.__ggDomClient.teardownForFallback === "function") {
      window.__ggDomClient.teardownForFallback();
    }
    if (canvas) {
      canvas.style.opacity = "1";
      canvas.style.display = "block";
    }
    window.__ggTransport = to;
    window.__ggFallback = { switched: true, to: to, reason: reason };
    showFallbackNotice(reason);
    setStatus("connected (pixel fallback)");
  }

  // showFallbackNotice renders the fail-safe user-visible affordance: a brief,
  // dismissible banner in GlassGate's OWN top-level chrome (NOT the sandboxed
  // reconstruction iframe, NOT target JS — UI-01/UI-02). textContent only. On a
  // "reconnect" reason (a reconnect to an already-fallen-back session) it is quieter.
  function showFallbackNotice(reason) {
    let el = document.getElementById("gg-fallback-notice");
    if (!el) {
      el = document.createElement("div");
      el.id = "gg-fallback-notice";
      el.style.cssText =
        "position:fixed;top:12px;left:50%;transform:translateX(-50%);z-index:2147483647;" +
        "max-width:80%;padding:10px 16px;border-radius:8px;background:rgba(20,20,20,0.92);" +
        "color:#fff;font:14px/1.4 system-ui,sans-serif;box-shadow:0 2px 12px rgba(0,0,0,0.35);" +
        "text-align:center;pointer-events:none";
      document.body.appendChild(el);
    }
    const label = reason && reason !== "reconnect" ? " (" + reason + ")" : "";
    // textContent only: the reason is a server-controlled enum string, never HTML.
    el.textContent = "This page can't be fully reconstructed" + label +
      " — switched to pixel streaming.";
    el.style.display = "block";
    setTimeout(function () { if (el) el.style.display = "none"; }, 6000);
  }

  // drawFrame renders a base64 JPEG screencast frame into the canvas. The frame
  // is decoded as an image (never injected as HTML). The canvas backing store
  // stays at the display resolution; the frame is drawn scaled to fill it, so
  // a smaller server frame (before the resize takes effect) is stretched to
  // fill the screen rather than leaving the page centered/letterboxed. Once the
  // server viewport matches the display resolution (after the initial resize),
  // the frame is 1:1 and crisp. Frames arriving out of order are dropped.
  let lastSeq = -1;
  function drawFrame(msg, arrival) {
    if (typeof msg.seq === "number" && msg.seq <= lastSeq) {
      return; // stale frame; a newer one already rendered
    }
    if (typeof msg.seq === "number") {
      lastSeq = msg.seq;
    }
    // If the frame dimensions differ from the canvas backing store, update the
    // backing store to match the frame — but ONLY if the frame is larger (the
    // server viewport grew). This keeps the 1:1 mapping when the server resizes
    // to the display resolution, while not shrinking on the first small frame.
    if (msg.width > 0 && msg.height > 0) {
      if (msg.width > canvas.width || msg.height > canvas.height) {
        canvas.width = msg.width;
        canvas.height = msg.height;
      }
    }
    const img = new Image();
    img.onload = () => {
      // Draw inside a rAF so 'rendered' tracks the browser's paint cadence; the
      // frame still draws every time (behavior unchanged, just paint-aligned).
      // decodeMs = rendered - arrival is the client decode+draw proxy (PERF-03).
      requestAnimationFrame(() => {
        // Draw the frame scaled to fill the entire canvas backing store. This
        // covers the case where the server viewport hasn't matched the display
        // resolution yet (small frame → stretched to fill, slightly blurry) and
        // the normal case (1:1 when they match, crisp).
        ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
        const rendered = performance.now();
        recordFrameTiming(
          typeof msg.seq === "number" ? msg.seq : -1,
          typeof msg.ts === "number" ? msg.ts : 0,
          arrival,
          rendered,
        );
      });
    };
    img.src = "data:image/" + (msg.format || "jpeg") + ";base64," + msg.data;
  }

  // --- Capability handshake + binary decode (Phase 9, T1/T2 / XPORT-05) -----
  // handleCaps reacts to the server's connect-time caps control message
  // ({type:"caps", binary, base64, webrtc, ...}). We select the binary wire
  // format whenever the server offers it: decoding no longer needs
  // createImageBitmap (see bytesToBase64's doc comment — the binary payload is
  // re-encoded to base64 and decoded via the same Image/data-URI path as the
  // base64 transport, universally supported), so there is no meaningful
  // capability gate left to check. Forward-compatible per the handshake
  // discipline: unknown caps keys (webrtc, future codecs) are ignored, never a
  // hard-fail.
  function handleCaps(msg) {
    // The operator's configured wire-format preference, injected by the server
    // into window.__ggConfig.transport (browser.html): "tile" | "ws-binary" |
    // "ws-base64" | "auto". The fallback chain is tile → ws-binary → ws-base64:
    // select tile only when configured AND offered; else binary when offered;
    // else base64 (the always-working fallback). Forward-compatible — unknown
    // caps keys (future codecs) are ignored, never a hard-fail.
    const pref = (window.__ggConfig && window.__ggConfig.transport) || "auto";
    // DOM transport (opt-in): FIRST rung, before the pixel
    // chain. When the server advertises dom AND the operator configured it AND
    // the dom glue loaded, hand rendering to the sandboxed-iframe rrweb rebuild
    // and return — the canvas/webrtc pixel rungs are skipped (dom is a forced,
    // pixel-exclusive transport). If dom is advertised but the glue is missing,
    // fall through to the pixel rungs (graceful degrade).
    if (msg.dom === true && pref === "dom" && window.__ggDomClient) {
      window.__ggTransport = "dom";
      // LOAD-01 (Phase 36): ack whether we can inflate a compressed dom_snapshot.
      // The server compresses the payload ONLY when it advertised caps.domDeflate
      // AND we ack support here (feature-detected DecompressionStream). An old
      // client that never sends this ack always receives uncompressed snapshots.
      var canDeflate =
        msg.domDeflate === true &&
        typeof window.__ggDomClient.canDecompress === "function" &&
        window.__ggDomClient.canDecompress();
      send({ type: "select_transport", mode: "dom", domDeflate: canDeflate });
      window.__ggDomClient.start();
      // REL-05 (Phase 38): wire the bounded drift-recovery requester. On a client
      // rrweb drift-throw the dom client asks the server (debounced + capped) for
      // a fresh FullSnapshot via this dom_resnapshot control message → the server's
      // dom.Resync re-syncs the mirror. No-op if the glue predates this method.
      if (typeof window.__ggDomClient.setResnapshotRequester === "function") {
        window.__ggDomClient.setResnapshotRequester(function () {
          send({ type: "dom_resnapshot" });
        });
      }
      // CLIP-06 (Phase 37): arm paste-in in DOM mode too. This rung returns early
      // (below), so without this the shared clipboard-cap block never ran in DOM
      // mode and Ctrl/Cmd-V never drove a paste. Paste-in stays gated on
      // caps.clipboard (ClipboardEffective) — inert under shared isolation;
      // copy-out (CLIP-05) is separately gated on the DOM transport being active.
      applyClipboardCap(msg);
      return;
    }
    if (msg.tile === true && pref === "tile") {
      // Dirty-tile transport (WIRE-03): tile_frame messages composite decoded
      // tiles onto the canvas. A forced-tile server already installed the tile
      // Sink at connect and ignores this select; sending it keeps __ggTransport
      // truthful and drives the auto-mode select path.
      window.__ggTransport = "tile";
      send({ type: "select_transport", mode: "tile" });
    } else if (msg.binary === true) {
      window.__ggTransport = "ws-binary";
      send({ type: "select_transport", mode: "ws-binary" });
    } else {
      // Stay on base64 (Option A). No select_transport sent: the server's auto
      // default already serves base64, and a forced ws-base64 server ignores it.
      window.__ggTransport = "ws-base64";
    }
    // WebRTC (Phase 13): opt in when the server offers it AND this browser
    // supports RTCPeerConnection. The WS canvas path above (tile/binary/base64)
    // stays active as the fallback until (and unless) WebRTC actually connects —
    // so a WebRTC failure never leaves a blank screen. (A forced-tile server
    // suppresses the webrtc cap so the video path can't steal the tile canvas.)
    if (msg.webrtc === true && typeof RTCPeerConnection === "function") {
      startWebRTC();
    }
    // Clipboard bridge (Phase 27, CLIP-01): gate ALL local-clipboard access on
    // the server's flag. It is advertised only when EFFECTIVE (process isolation);
    // a shared-mode / clipboard-disabled server sends clipboard:false and the
    // client never touches navigator.clipboard. Degrade LOUDLY if advertised but
    // the platform can't honor it (no secure context / no navigator.clipboard).
    applyClipboardCap(msg);
  }

  // applyClipboardCap arms the local-clipboard bridge from caps.clipboard (Phase
  // 27, CLIP-01) — the EFFECTIVE-clipboard flag (process isolation only). It gates
  // ALL local-clipboard access; a shared-mode / clipboard-disabled server sends
  // clipboard:false and the client never touches navigator.clipboard. Degrades
  // LOUDLY if advertised but the platform can't honor it. Called from BOTH the
  // pixel rungs AND the DOM rung of handleCaps (the DOM rung returns early before
  // the pixel-path call, so paste-in would never arm in DOM mode without this).
  function applyClipboardCap(msg) {
    if (msg.clipboard !== true) return;
    ggClipboard.available = clipboardAvailable();
    if (ggClipboard.available) {
      clipboardEnabled = true;
      ggClipboard.enabled = true;
    } else {
      ggClipboard.unavailable = true;
      console.warn(
        "GlassGate: clipboard advertised by the server but unavailable here " +
          "(needs a secure context + navigator.clipboard). Local paste disabled.",
      );
      setStatus("clipboard unavailable (needs secure context)");
    }
  }

  // --- Tile transport telemetry (Phase 23, WIRE-02) ------------------------
  // __ggTileStats is read OUT-OF-BAND (like __ggMetrics; UI-01-safe, no DOM
  // injection): composited tile frames, composited tiles, and manifests REJECTED
  // by the bounds-check. `rejected` proves the client refuses a crafted/
  // out-of-bounds tile_frame instead of compositing garbage (security gate).
  const ggTileStats = { frames: 0, tiles: 0, rejected: 0 };
  window.__ggTileStats = ggTileStats;

  // --- Clipboard bridge (Phase 27, CLIP-01 / PASTE-01) ---------------------
  // clipboardEnabled gates ALL local-clipboard access on the server's caps flag
  // (folded MINOR-3): a shared-mode or clipboard-disabled server ⇒ the client
  // NEVER reads/writes navigator.clipboard. __ggClipboard is out-of-band
  // telemetry (UI-01-safe, no DOM injection) the manual UAT + tests read: the
  // enabled/unavailable flags plus paste-sent and suppressed-keydown counters
  // that prove the sole-paste-driver suppression fired.
  let clipboardEnabled = false;
  const ggClipboard = {
    enabled: false,
    available: false,
    unavailable: false, // advertised by the server but the platform lacks it
    pasteSent: 0,
    keydownSuppressed: 0,
    overCap: 0,
    contentWritten: 0, // COPY-02: clipboard_content values written to the local clipboard
    writeQueued: 0, // COPY-02: writes deferred (document not focused), awaiting retry
    writeRetries: 0, // COPY-02: focus/visibilitychange retry attempts
    copyOut: 0, // CLIP-05 (Phase 37): DOM-mode copy-out writes to the local clipboard
  };
  window.__ggClipboard = ggClipboard;

  // CLIP_MAX_BYTES is the client-side paste cap (CLIP-02), matched to the server's
  // clipboardMaxBytes (256 KiB). An oversize local paste is dropped before send
  // (logged) so it never trips the uplink read limit / wedges the socket; the
  // server enforces the same bound defensively.
  const CLIP_MAX_BYTES = 256 * 1024;

  // isPasteCombo reports whether a key event is the paste accelerator (Ctrl+V on
  // Windows/Linux, Cmd+V on macOS) — and ONLY that. Ctrl+C (copy) and every other
  // key return false, so copy forwarding (Phase 28) and normal typing are never
  // suppressed.
  function isPasteCombo(e) {
    if (e.altKey) return false;
    if (!(e.ctrlKey || e.metaKey)) return false;
    return e.key === "v" || e.key === "V" || e.code === "KeyV";
  }

  // isCopyCombo reports whether a key event is the copy accelerator (Ctrl+C on
  // Windows/Linux, Cmd+C on macOS) — and ONLY that. Used SOLELY by the DOM copy-out
  // arm (CLIP-05, Phase 37); the pixel path never calls it (there Ctrl+C forwards
  // to the server as before, driving the v5.0 server copy hook — INV-11 unchanged).
  function isCopyCombo(e) {
    if (e.altKey) return false;
    if (!(e.ctrlKey || e.metaKey)) return false;
    return e.key === "c" || e.key === "C" || e.code === "KeyC";
  }

  // clipboardAvailable reports whether the local clipboard read path is usable
  // (secure context + navigator.clipboard.readText). Checked at caps time so the
  // client degrades LOUDLY when clipboard is advertised but the platform can't
  // honor it, never silently.
  function clipboardAvailable() {
    return (
      !!window.isSecureContext &&
      !!navigator.clipboard &&
      typeof navigator.clipboard.readText === "function"
    );
  }

  // --- NORM-02: correctly-scoped self-echo guard (defense-in-depth) --------
  // lastSelfWrite records the value + expiry of the most recent REMOTE->local
  // clipboard write (writeLocalClipboard). shouldSuppressSelfEcho returns true
  // only for a NON-gesture read-back of that exact value within a short window —
  // the write->readText self-echo COPY-01's writeText interception could
  // introduce. It is ONE-SHOT (consumed on the first match) and never a persistent
  // value-equality filter (which would false-positive on a genuine re-copy of the
  // same text). A USER-GESTURE paste BYPASSES it entirely (the gesture proves
  // intent), so production pastes (driveLocalPaste, the Ctrl+V handler) are never
  // suppressed. The guard is a latent safety net against a future non-gesture read
  // path; the real self-echo (the server seed) is suppressed at its source by the
  // JS __ggClipSeedGuard.
  let lastSelfWrite = null; // { value: string, expires: number } | null
  const CLIP_SELF_ECHO_WINDOW_MS = 2000;

  function shouldSuppressSelfEcho(text, isGesture) {
    if (isGesture) return false; // a paste gesture always wins (NORM-02 bypass)
    if (lastSelfWrite === null) return false;
    if (Date.now() > lastSelfWrite.expires) {
      lastSelfWrite = null;
      return false;
    }
    if (text === lastSelfWrite.value) {
      lastSelfWrite = null; // one-shot: consumed by the single expected read-back
      return true;
    }
    return false;
  }

  // driveLocalPaste is the SOLE paste driver (PASTE-01, folded BLOCKER-1): on the
  // paste gesture, read the LOCAL clipboard and send exactly one clipboard_paste.
  // The server then seeds the remote page + dispatches the real Ctrl+V, so the
  // page sees ONLY the server's paste (the caller suppresses the forwarded
  // key_down for this combo). Event-driven only — never polling.
  function driveLocalPaste() {
    if (!clipboardEnabled) return;
    navigator.clipboard.readText().then(
      (text) => {
        if (typeof text !== "string" || text.length === 0) return;
        // NORM-02: a paste is always a user gesture (the Ctrl+V keydown), so the
        // self-echo guard is bypassed — a deliberate re-paste of just-copied text
        // still pastes. The guard only suppresses a future non-gesture read-back.
        if (shouldSuppressSelfEcho(text, true)) return;
        // Cap by UTF-8 byte length to match the server's byte cap (CLIP-02).
        const bytes = new TextEncoder().encode(text).length;
        if (bytes > CLIP_MAX_BYTES) {
          ggClipboard.overCap += 1;
          setStatus("clipboard: paste too large, dropped");
          return;
        }
        send({ type: "clipboard_paste", text: text });
        ggClipboard.pasteSent += 1;
      },
      () => {
        // readText rejected (no permission / not focused). Degrade loudly.
        setStatus("clipboard: local read blocked");
      },
    );
  }

  // --- CLIP-05 DOM copy-out (Phase 37) -------------------------------------
  // normalizeClipboardText mirrors internal/session's Go normalize (CLIP-07):
  // canonical LF line endings + C0 control chars stripped (keeping \t and \n). JS
  // strings are UTF-16 and writeText emits valid UTF-8, so no ToValidUTF8 pass is
  // needed; C0 controls (< 0x20) are never surrogate halves, so pairs survive.
  function normalizeClipboardText(s) {
    if (typeof s !== "string") return "";
    s = s.replace(/\r\n/g, "\n").replace(/\r/g, "\n");
    let out = "";
    for (let i = 0; i < s.length; i++) {
      const ch = s.charCodeAt(i);
      if (ch < 0x20 && ch !== 0x09 && ch !== 0x0a) continue; // strip C0 except \t \n
      out += s[i];
    }
    return out;
  }

  // truncateClipboardText mirrors internal/session's rune-safe Go truncate
  // (CLIP-07): keep the largest whole-code-point prefix whose UTF-8 byte length
  // fits maxBytes, then append the marker (also within the cap). Array.from / for..of
  // iterate by code point (surrogate-safe), so a multi-byte rune is never split.
  function truncateClipboardText(s, maxBytes) {
    const enc = new TextEncoder();
    if (enc.encode(s).length <= maxBytes) return s;
    let marker = "\n…[truncated]";
    let budget = maxBytes - enc.encode(marker).length;
    if (budget < 0) {
      budget = 0;
      marker = "";
    }
    let acc = "";
    let accBytes = 0;
    for (const cp of s) {
      const b = enc.encode(cp).length;
      if (accBytes + b > budget) break;
      acc += cp;
      accBytes += b;
    }
    return acc + marker;
  }

  // copyMirrorSelection is the CLIP-05 copy-out driver (DOM transport only). It
  // reads the LIVE programmatic selection from the inert mirror (dom-client.js
  // getSelectionText), normalizes it (CLIP-07: LF / UTF-8-rune-safe / 256 KiB), and
  // writes it to the LOCAL clipboard via navigator.clipboard.writeText. Purely
  // client-side (no server clipboard buffer), so — unlike paste-in — it is NOT
  // gated on caps.clipboard; the caller gates it on the DOM transport being active
  // (window.__ggTransport === "dom"), under EITHER isolation. An empty /
  // whitespace-only selection is a NO-OP (never clobber the local clipboard with
  // "", mirroring the server pushClipboardContent MAJOR-4 guard).
  function copyMirrorSelection() {
    if (!window.__ggDomClient || typeof window.__ggDomClient.getSelectionText !== "function") return;
    let text = normalizeClipboardText(window.__ggDomClient.getSelectionText());
    if (text.trim() === "") return; // empty/whitespace no-op
    text = truncateClipboardText(text, CLIP_MAX_BYTES);
    if (!window.isSecureContext || !navigator.clipboard || typeof navigator.clipboard.writeText !== "function") {
      setStatus("clipboard: copy unavailable (needs secure context)");
      return;
    }
    navigator.clipboard.writeText(text).then(
      () => { ggClipboard.copyOut += 1; },
      () => { setStatus("clipboard: copy blocked (focus the tab)"); },
    );
  }

  // --- Remote -> local copy (COPY-02) --------------------------------------
  // pendingClipboardWrite holds the last clipboard_content value whose writeText
  // rejected because the document was not focused (Chrome throws "Document is not
  // focused"). The focus/visibilitychange retry drains it — last-value-wins, never
  // a silent drop (folded PITFALL: write-on-focus retry). clipboardRetryArmed
  // ensures the retry listeners are wired at most once.
  let pendingClipboardWrite = null;
  let clipboardRetryArmed = false;

  // writeLocalClipboard writes a received clipboard_content value to the local OS
  // clipboard (COPY-02). It is gated on the caps flag (folded MINOR-3): a shared-
  // mode / clipboard-disabled server never advertised clipboard, so the client
  // never touches navigator.clipboard. The text is an OPAQUE string written via
  // navigator.clipboard.writeText ONLY — never innerHTML/DOM insertion (UI-01), no
  // parsing, no rendering. On a not-focused rejection it queues the value and
  // retries on the next focus/visibilitychange.
  function writeLocalClipboard(text) {
    if (!clipboardEnabled) return;
    if (typeof text !== "string" || text.length === 0) return;
    navigator.clipboard.writeText(text).then(
      () => {
        ggClipboard.contentWritten += 1;
        pendingClipboardWrite = null;
        // NORM-02: arm the one-shot self-echo guard for this remote->local write,
        // so a subsequent non-gesture read-back of the same value is suppressed.
        lastSelfWrite = { value: text, expires: Date.now() + CLIP_SELF_ECHO_WINDOW_MS };
      },
      () => {
        // Typically "Document is not focused". Queue the last value + retry on the
        // next focus/visibilitychange rather than dropping it.
        pendingClipboardWrite = text;
        ggClipboard.writeQueued += 1;
        armClipboardRetry();
        setStatus("clipboard: sync pending (focus the tab)");
      },
    );
  }

  // armClipboardRetry wires the focus/visibilitychange listeners (once) that drain
  // a queued clipboard_content write when the document regains focus.
  function armClipboardRetry() {
    if (clipboardRetryArmed) return;
    clipboardRetryArmed = true;
    const retry = () => {
      if (pendingClipboardWrite === null) return;
      if (document.hidden || !document.hasFocus()) return; // still not focused
      const text = pendingClipboardWrite;
      pendingClipboardWrite = null;
      ggClipboard.writeRetries += 1;
      navigator.clipboard.writeText(text).then(
        () => {
          ggClipboard.contentWritten += 1;
        },
        () => {
          pendingClipboardWrite = text; // still failing; keep queued for the next event
        },
      );
    };
    window.addEventListener("focus", retry);
    document.addEventListener("visibilitychange", retry);
  }

  // pendingBinary holds the most recent frame_meta (kind:"frame", the ws-binary
  // Option-B path) or tile_frame (kind:"tile", the dirty-tile path) text control
  // message; the MessageBinary payload the single-writer pump sends immediately
  // after is paired with it in handleBinaryFrame. Only the latest is kept — WS
  // preserves message order, so a binary body always pairs with the meta that
  // just preceded it. Each stash overwrites the other, so a mid-session transport
  // switch never pairs a stale meta with the wrong payload.
  let pendingBinary = null;
  function stashFrameMeta(msg, arrival) {
    pendingBinary = {
      kind: "frame",
      seq: typeof msg.seq === "number" ? msg.seq : -1,
      ts: typeof msg.ts === "number" ? msg.ts : 0,
      width: typeof msg.width === "number" ? msg.width : 0,
      height: typeof msg.height === "number" ? msg.height : 0,
      format: typeof msg.format === "string" ? msg.format : "jpeg",
      arrival: arrival,
    };
  }

  // stashTileFrame stashes a tile_frame manifest (WIRE-02, D-03): the server
  // frame dims (w,h), the full flag, and the per-tile rect+format+byte-window
  // list. Its concatenated-blob MessageBinary payload follows and is composited
  // in compositeTileFrame. The manifest is treated as UNTRUSTED input — every
  // off/len is bounds-checked against the payload before any slice.
  function stashTileFrame(msg, arrival) {
    pendingBinary = {
      kind: "tile",
      seq: typeof msg.seq === "number" ? msg.seq : -1,
      ts: typeof msg.ts === "number" ? msg.ts : 0,
      w: typeof msg.w === "number" ? msg.w : 0,
      h: typeof msg.h === "number" ? msg.h : 0,
      full: msg.full === true,
      tiles: Array.isArray(msg.tiles) ? msg.tiles : [],
      arrival: arrival,
    };
  }

  // stashDomSnapshot stashes a dom_snapshot meta (DOM transport). Its
  // MessageBinary payload — the serialized [Meta,FullSnapshot] event group —
  // follows and is applied to the live Replayer in handleBinaryFrame.
  function stashDomSnapshot(msg, arrival) {
    pendingBinary = {
      kind: "dom_snapshot",
      seq: typeof msg.seq === "number" ? msg.seq : -1,
      ts: typeof msg.ts === "number" ? msg.ts : 0,
      // LOAD-01 (Phase 36): the payload encoding ("" = raw JSON, "deflate-raw" =
      // raw DEFLATE). handleBinaryFrame → applySnapshot decodes per this.
      enc: typeof msg.enc === "string" ? msg.enc : "",
      arrival: arrival,
    };
  }

  // handleBinaryFrame routes the MessageBinary payload to the compositor for the
  // meta that preceded it: a tile_frame → compositeTileFrame, a frame_meta →
  // drawBinaryFrame. Orphan binary (no pending meta) is dropped defensively.
  function handleBinaryFrame(buf) {
    const p = pendingBinary;
    pendingBinary = null;
    if (!p) {
      return; // orphan binary with no preceding meta; drop defensively
    }
    if (p.kind === "tile") {
      compositeTileFrame(p, buf);
    } else if (p.kind === "dom_snapshot") {
      // DOM transport (opt-in): decode the serialized snapshot and
      // feed the sandboxed-iframe rrweb rebuild. No-op if the glue is absent.
      if (window.__ggDomClient) window.__ggDomClient.applySnapshot(buf, p);
    } else {
      drawBinaryFrame(p, buf);
    }
  }

  // compositeTileFrame composites a tile_frame's decoded tiles onto the canvas
  // (WIRE-02, D-03). It PINS the canvas backing store to the server frame dims
  // 1:1 (tile offsets are raw device coords) and draws each decoded tile at its
  // (x,y): a full:true frame's tiles cover every pixel (repaint), a delta frame
  // leaves untouched regions intact (partial redraw). UI-01: tiles are decoded
  // IMAGES only, never remote HTML/DOM.
  //
  // SECURITY (trust boundary): the manifest is attacker-influenceable, so EVERY
  // tile's off/len is bounds-checked against the payload length BEFORE any slice.
  // A single out-of-bounds / negative / overflowing entry REJECTS THE WHOLE FRAME
  // (no partial composite, no OOB read, no giant alloc, no compositing non-image
  // bytes) and leaves the canvas untouched.
  function compositeTileFrame(meta, buf) {
    if (meta.seq >= 0 && meta.seq <= lastSeq) {
      return; // stale frame; a newer one already rendered (shared cursor)
    }
    const bytes = new Uint8Array(buf);
    const total = bytes.length;
    const tiles = meta.tiles;
    // Bounds-check the ENTIRE manifest before compositing anything.
    for (let i = 0; i < tiles.length; i++) {
      const t = tiles[i];
      const off = t.off,
        len = t.len;
      if (
        !Number.isInteger(off) ||
        !Number.isInteger(len) ||
        off < 0 ||
        len < 0 ||
        off > total ||
        off + len > total
      ) {
        ggTileStats.rejected += 1;
        return; // OOB/negative/overflow → reject whole frame, no partial composite
      }
    }
    // Validation passed: advance the shared stale-frame cursor (a rejected frame
    // above never advances it, so it cannot poison later frames).
    if (meta.seq >= 0) {
      lastSeq = meta.seq;
    }
    // Pin the canvas to server dims 1:1. Assigning canvas.width/height CLEARS the
    // surface, so only reassign when dims actually change: a delta at the same
    // dims must NOT be cleared (partial redraw preserves untouched regions); a
    // resize arrives as a full-tile frame at new dims, so its clear+repaint is
    // complete.
    if (meta.w > 0 && meta.h > 0 && (canvas.width !== meta.w || canvas.height !== meta.h)) {
      canvas.width = meta.w;
      canvas.height = meta.h;
    }
    ggTileStats.frames += 1;
    if (tiles.length === 0) {
      // A full frame always carries tiles; an empty manifest is a no-op
      // heartbeat. Record timing so latency stays measurable, then return.
      recordFrameTiming(meta.seq, meta.ts, meta.arrival, performance.now());
      return;
    }
    const decodeStart = performance.now();
    let remaining = tiles.length;
    const done = () => {
      remaining -= 1;
      if (remaining === 0) {
        recordDecode(performance.now() - decodeStart);
        recordFrameTiming(meta.seq, meta.ts, meta.arrival, performance.now());
      }
    };
    for (let i = 0; i < tiles.length; i++) {
      const t = tiles[i];
      const slice = bytes.subarray(t.off, t.off + t.len);
      const b64 = bytesToBase64(slice);
      const img = new Image();
      const x = t.x | 0,
        y = t.y | 0;
      img.onload = () => {
        // Draw the decoded tile at its device-pixel offset inside a rAF so paint
        // tracks the browser's cadence (matches the base64/binary paths).
        requestAnimationFrame(() => {
          ctx.drawImage(img, x, y);
          ggTileStats.tiles += 1;
          done();
        });
      };
      img.onerror = () => {
        // A tile failed to decode (corrupt bytes): skip it, keep compositing the
        // rest; the next full refresh repaints it. Never blocks convergence.
        done();
      };
      img.src = "data:image/" + (t.format || "png") + ";base64," + b64;
    }
  }

  // drawBinaryFrame decodes the raw-JPEG MessageBinary payload paired with the
  // frame_meta that preceded it (the ws-binary Option-B path). Decode is via the
  // SAME base64 data-URI + Image path as the base64 transport (UAT finding,
  // 2026-07-07 — see bytesToBase64's doc comment and docs/benches.md "Client
  // decode cost"): ~14x faster end-to-end than createImageBitmap(Blob) for a
  // typical frame, because data: URIs are parsed inline while Blob-based decode
  // routes through Chromium's Blob-registry/URL-loader machinery. Feeds the SAME
  // __ggMetrics latency hook (PERF-04), shares the stale-seq drop + grow-only
  // canvas resize, and accumulates decode wall-time for the F8 floor-robust
  // aggregate.
  function drawBinaryFrame(meta, buf) {
    if (meta.seq >= 0 && meta.seq <= lastSeq) {
      return; // stale frame; a newer one already rendered (shared cursor)
    }
    if (meta.seq >= 0) {
      lastSeq = meta.seq;
    }
    if (meta.width > 0 && meta.height > 0) {
      if (meta.width > canvas.width || meta.height > canvas.height) {
        canvas.width = meta.width;
        canvas.height = meta.height;
      }
    }
    const decodeStart = performance.now();
    const img = new Image();
    img.onload = () => {
      recordDecode(performance.now() - decodeStart);
      requestAnimationFrame(() => {
        ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
        const rendered = performance.now();
        recordFrameTiming(meta.seq, meta.ts, meta.arrival, rendered);
      });
    };
    img.onerror = () => {
      // Decode failed (corrupt/partial JPEG): drop this frame, keep streaming.
    };
    img.src = "data:image/" + (meta.format || "jpeg") + ";base64," + bytesToBase64(new Uint8Array(buf));
  }

  // --- WebRTC (Phase 13, RTC-04/RTC-05) -------------------------------------
  // Negotiated VP8 video path that COEXISTS with the WS canvas path and FALLS
  // BACK to it. Signaling (offer/answer/trickle ICE) rides the existing WS
  // control channel (server-offer): the server sends webrtc_offer, we answer.
  // On connect we show the <video> (canvas hidden underneath, still receiving
  // frames); on failure/timeout we revert to the canvas. UI-01: <video> plays a
  // decoded media track — no remote HTML ever enters the DOM.
  let rtcPC = null;
  let rtcConnected = false;
  let rtcTimeout = null;
  let rtcRemoteSet = false;
  let rtcPendingICE = [];
  // preVideoTransport remembers the display transport in effect BEFORE a video
  // episode (e.g. "tile"), so reverting restores it rather than defaulting to
  // ws-binary — the server-initiated Phase-24 switch is tile<->video, not
  // ws-binary<->video.
  let preVideoTransport = null;

  // __ggRTCStats is the WebRTC latency/telemetry hook (RTC-05), read OUT-OF-BAND
  // by the perf harness (like __ggMetrics). requestVideoFrameCallback gives
  // per-frame mediaTime vs wall clock; getStats gives inbound-rtp decode stats.
  // Bounded + read-only: no DOM injection (UI-01).
  const ggRTC = { frames: [], stats: null };
  window.__ggRTCStats = ggRTC;

  // __ggVideoMode is the Phase-24 server-initiated display-switch telemetry (O24-1),
  // read OUT-OF-BAND like __ggMetrics — the smallest observable of the client's
  // reaction to a video_mode control message. Bounded scalars, no DOM injection
  // (UI-01): `active` mirrors the last handled msg.active; `pcReady` is whether a
  // PeerConnection is prepared (true after an accepted enter, torn down on revert);
  // `calls` counts handled messages.
  const ggVideoMode = { active: false, pcReady: false, calls: 0 };
  window.__ggVideoMode = ggVideoMode;

  // ensureWebRTC creates and wires the RTCPeerConnection if one does not already
  // exist, returning true when a PC is ready (created or pre-existing) and false
  // when this browser lacks WebRTC. It does NOT signal the server — both the
  // client opt-in (startWebRTC) and the server-initiated Phase-24 path
  // (handleVideoMode / a lazily-handled offer) share this setup; only the former
  // additionally sends select_transport.
  function ensureWebRTC() {
    if (rtcPC) return true;
    if (typeof RTCPeerConnection !== "function") return false;
    try {
      rtcPC = new RTCPeerConnection();
    } catch (e) {
      return false; // no WebRTC support; stay on WS/tile
    }
    rtcPC.addEventListener("track", (ev) => {
      if (!video) return;
      video.srcObject =
        ev.streams && ev.streams[0] ? ev.streams[0] : new MediaStream([ev.track]);
    });
    rtcPC.addEventListener("icecandidate", (ev) => {
      if (ev.candidate) {
        send({ type: "webrtc_ice", candidate: ev.candidate.toJSON() });
      }
    });
    rtcPC.addEventListener("connectionstatechange", () => {
      if (!rtcPC) return;
      const st = rtcPC.connectionState;
      if (st === "connected") {
        rtcConnected = true;
        // Remember the display surface we're switching AWAY from (e.g. "tile")
        // so a revert restores it, then mark the live transport as webrtc.
        if (window.__ggTransport !== "webrtc") {
          preVideoTransport = window.__ggTransport;
        }
        window.__ggTransport = "webrtc";
        if (rtcTimeout) {
          clearTimeout(rtcTimeout);
          rtcTimeout = null;
        }
        showVideo();
        startRTCStats();
      } else if (st === "failed" || st === "disconnected" || st === "closed") {
        fallbackToWS();
      }
    });
    // Fall back to the WS/tile canvas if WebRTC does not connect in time.
    rtcTimeout = setTimeout(() => {
      if (!rtcConnected) fallbackToWS();
    }, 8000);
    return true;
  }

  // startWebRTC is the CLIENT opt-in path (Phase 13, non-tile sessions): set up
  // the PC and ask the server to offer. Not used on a tile session — there the
  // switch is server-initiated (handleVideoMode) and the server rejects a client
  // select_transport{webrtc} (D-02).
  function startWebRTC() {
    if (!ensureWebRTC()) return;
    // Tell the server to start the offer (server-offer signaling).
    send({ type: "select_transport", mode: "webrtc" });
  }

  // handleVideoMode reacts to the server-INITIATED mode switch (Phase 24,
  // ADAPT-01/D-07) on a tile session. The server owns the decision; the client
  // never initiates the video path. active:true prepares the PC so the incoming
  // server offer is accepted (the display flips to <video> on connect via
  // showVideo); active:false reverts to the tile canvas. UI-01 preserved.
  function handleVideoMode(msg) {
    const active = !!(msg && msg.active === true);
    if (active) {
      ensureWebRTC(); // no-op if unsupported; the offer follows over the WS
    } else {
      fallbackToWS(); // revert <video> -> canvas and tear the PC down
    }
    // O24-1 telemetry: expose the reaction (PC-prep on enter, tile-restore on
    // revert) so the regression test can assert it. Out-of-band read, no DOM (UI-01).
    ggVideoMode.active = active;
    ggVideoMode.pcReady = rtcPC !== null;
    ggVideoMode.calls += 1;
  }

  async function handleWebRTCOffer(msg) {
    if (typeof msg.sdp !== "string") return;
    // A server-INITIATED offer (Phase 24 tile session) can arrive before — or
    // without — a video_mode:true prep, and in any WS-message order. Lazily set
    // up the PC so the offer is never dropped for lack of one; this is safe
    // (the client only ever ANSWERS a server offer, never initiates — D-02).
    if (!rtcPC && !ensureWebRTC()) return;
    try {
      await rtcPC.setRemoteDescription({ type: "offer", sdp: msg.sdp });
      const answer = await rtcPC.createAnswer();
      await rtcPC.setLocalDescription(answer);
      send({ type: "webrtc_answer", sdp: answer.sdp });
      rtcRemoteSet = true;
      for (const c of rtcPendingICE) {
        rtcPC.addIceCandidate(c).catch(() => {});
      }
      rtcPendingICE = [];
    } catch (e) {
      fallbackToWS();
    }
  }

  function handleWebRTCICE(msg) {
    if (!rtcPC || !msg.candidate) return;
    if (!rtcRemoteSet) {
      rtcPendingICE.push(msg.candidate); // buffer until the offer is applied
      return;
    }
    rtcPC.addIceCandidate(msg.candidate).catch(() => {});
  }

  function showVideo() {
    if (video) video.style.display = "block";
    // The canvas MUST stay display:block (never "none"): it is the element
    // every mouse listener below is bound to (mousemove/down/up/wheel), and
    // a display:none element is removed from hit-testing entirely — a click
    // landing on the video (pointer-events:none, see style.css's #rtcvideo
    // comment: "mouse input passes through to the canvas underneath") would
    // fall through to nothing instead of the canvas, silently swallowing
    // every click/scroll while WebRTC is active (found via UAT: "in-page
    // navigation doesn't work" — links never receive the click at all).
    // The now-covered canvas keeps receiving frames/input harmlessly; the
    // opaque, full-size video (z-index above it) is all the user ever sees.
    setStatus("connected (webrtc)");
  }

  function fallbackToWS() {
    if (rtcTimeout) {
      clearTimeout(rtcTimeout);
      rtcTimeout = null;
    }
    rtcConnected = false;
    if (video) {
      video.style.display = "none";
      video.srcObject = null;
    }
    if (canvas) canvas.style.display = "block";
    if (window.__ggTransport === "webrtc") {
      // Restore the transport we switched away from (tile for a Phase-24 episode,
      // else the WS fallback). The canvas path kept running underneath, and on a
      // tile revert the server sends a fresh full-tile frame (ForceKeyframe) that
      // repaints the now-visible canvas.
      window.__ggTransport = preVideoTransport || "ws-binary";
      preVideoTransport = null;
      setStatus("connected");
    }
    if (rtcPC) {
      try {
        rtcPC.close();
      } catch (e) {}
      rtcPC = null;
    }
    // The WS canvas path kept running underneath — streaming continues, no gap.
  }

  function startRTCStats() {
    if (video && typeof video.requestVideoFrameCallback === "function") {
      const onFrame = (now, meta) => {
        ggRTC.frames.push({
          now: now,
          mediaTime: meta.mediaTime,
          expectedDisplayTime: meta.expectedDisplayTime,
          presentedFrames: meta.presentedFrames,
        });
        if (ggRTC.frames.length > 600) ggRTC.frames.shift();
        if (rtcConnected && video && video.requestVideoFrameCallback) {
          video.requestVideoFrameCallback(onFrame);
        }
      };
      video.requestVideoFrameCallback(onFrame);
    }
    const poll = setInterval(async () => {
      if (!rtcPC || rtcPC.connectionState !== "connected") {
        clearInterval(poll);
        return;
      }
      try {
        const report = await rtcPC.getStats();
        report.forEach((s) => {
          if (s.type === "inbound-rtp" && s.kind === "video") {
            ggRTC.stats = {
              framesDecoded: s.framesDecoded,
              framesPerSecond: s.framesPerSecond,
              jitterBufferDelay: s.jitterBufferDelay,
              jitterBufferEmittedCount: s.jitterBufferEmittedCount,
              timestamp: s.timestamp,
            };
          }
        });
      } catch (e) {}
    }, 1000);
  }

  // --- Download panel (Phase 6) ---------------------------------------------
  // The server sends metadata-only download_captured / download_blocked events
  // (SPEC §14.6). No file content ever arrives over WS; we render filename +
  // status only, all via textContent (never innerHTML). #downloads is the panel
  // declared in browser.html.
  const downloadsEl = document.getElementById("downloads");

  function downloadRow(downloadId) {
    if (!downloadsEl) return null;
    // Reuse an existing row for the same download_id (status transitions:
    // downloading -> quarantined), else create one.
    let row = downloadsEl.querySelector(`[data-did="${CSS.escape(downloadId)}"]`);
    if (!row) {
      row = document.createElement("div");
      row.setAttribute("data-did", downloadId);
      row.className = "download-row";
      downloadsEl.appendChild(row);
    }
    return row;
  }

  function renderDownload(msg) {
    if (!downloadsEl || typeof msg.download_id !== "string") return;
    const row = downloadRow(msg.download_id);
    if (!row) return;
    // textContent only: no remote or derived HTML is injected.
    const status = typeof msg.status === "string" ? msg.status : "downloading";
    const name = typeof msg.filename === "string" ? msg.filename : "(unknown)";
    row.textContent = `${name} — ${status}`;
  }

  function renderDownloadBlocked(msg) {
    if (!downloadsEl) return;
    const row = document.createElement("div");
    row.className = "download-row download-blocked";
    const url = typeof msg.url === "string" ? msg.url : "(unknown url)";
    const reason = typeof msg.reason === "string" ? msg.reason : "blocked";
    row.textContent = `blocked: ${url} (${reason})`;
    downloadsEl.appendChild(row);
  }

  // --- Input capture (Phase 5) ----------------------------------------------
  // Mouse/keyboard/wheel/resize are captured on the canvas/document and sent as
  // SPEC §12 JSON control messages with client-side coordinate scaling so the
  // dispatched CSS pixels map 1:1 to the remote viewport. The canvas backing
  // store may be larger or smaller than its CSS box (HiDPI, responsive layout),
  // so a mouse coord is scaled by bitmapSize/cssSize before being sent. No
  // remote HTML is ever injected — only the typed key/char and numeric coords.

  // send marshals and sends a control message. Drops silently before open or
  // after close (ws.readyState !== OPEN).
  function send(obj) {
    if (ws.readyState === 1) {
      // 1 === WebSocket.OPEN
      ws.send(JSON.stringify(obj));
    }
  }

  // canvasScale converts a CSS-pixel event coordinate (relative to the canvas
  // bounding box) to the remote viewport's bitmap coordinate space. The remote
  // viewport matches the canvas backing store (canvas.width/height), which is
  // resized to the frame size on draw, so this keeps the 1:1 mapping even when
  // the canvas is CSS-scaled.
  function canvasScale() {
    const rect = canvas.getBoundingClientRect();
    const sx = rect.width > 0 ? canvas.width / rect.width : 1;
    const sy = rect.height > 0 ? canvas.height / rect.height : 1;
    return { sx, sy, rect };
  }

  // toViewport maps a mouse event's clientX/Y to remote-viewport CSS pixels.
  function toViewport(e) {
    const { sx, sy, rect } = canvasScale();
    return { x: (e.clientX - rect.left) * sx, y: (e.clientY - rect.top) * sy };
  }

  function buttonName(e) {
    if (e.button === 1) return "middle";
    if (e.button === 2) return "right";
    return "left";
  }

  // Mouse move/down/up: send viewport coords + button. We preventDefault on
  // down/up so the host page never sees a native context-menu or drag, but we
  // do NOT swallow wheel (allow native scroll on the client? no — forward it).
  canvas.addEventListener("mousemove", (e) => {
    const p = toViewport(e);
    send({ type: "mouse_move", x: p.x, y: p.y });
  });
  canvas.addEventListener("mousedown", (e) => {
    e.preventDefault();
    const p = toViewport(e);
    send({
      type: "mouse_down",
      x: p.x,
      y: p.y,
      button: buttonName(e),
      click_count: e.detail || 1,
    });
  });
  canvas.addEventListener("mouseup", (e) => {
    e.preventDefault();
    const p = toViewport(e);
    send({
      type: "mouse_up",
      x: p.x,
      y: p.y,
      button: buttonName(e),
      click_count: e.detail || 1,
    });
  });
  // Wheel: forward CSS-pixel deltas. preventDefault so the host page does not
  // scroll the document while the remote page scrolls.
  canvas.addEventListener("wheel", (e) => {
    e.preventDefault();
    const p = toViewport(e);
    send({
      type: "wheel",
      x: p.x,
      y: p.y,
      delta_x: e.deltaX,
      delta_y: e.deltaY,
    });
  });
  // Suppress the host context menu over the canvas (right-click is forwarded).
  canvas.addEventListener("contextmenu", (e) => e.preventDefault());

  // Keyboard: keydown/keyup on the document. The canvas cannot receive
  // keyboard focus by default, so we listen on document and forward every key
  // to the remote page. No URL bar in kiosk mode — all keys go to the remote
  // page.
  function keyMods(e) {
    return {
      ctrl: !!e.ctrlKey,
      alt: !!e.altKey,
      shift: !!e.shiftKey,
      meta: !!e.metaKey,
    };
  }
  document.addEventListener("keydown", (e) => {
    // IME composition guard: while an input method editor composes (CJK, dead
    // keys, accents) the browser fires keydown with keyCode 229 / isComposing.
    // Forwarding those as key_down sends premature/duplicate keys — the committed
    // string arrives once via compositionend -> insert_text. Placed BEFORE the
    // paste-combo check so composition never triggers any other keydown logic.
    if (e.isComposing || e.keyCode === 229) return;
    // CLIP-05 copy-out (Phase 37, DOM transport only): intercept Ctrl/Cmd-C and
    // copy the programmatically-selected mirror text to the LOCAL clipboard. Gated
    // on the DOM transport being active (window.__ggTransport === "dom") — NOT on
    // caps.clipboard — because it is purely client-side (no server buffer) and
    // works under EITHER isolation. preventDefault + return so Ctrl+C is NEVER
    // forwarded to the server (copy is client-side; avoids a redundant process-mode
    // server copy-hook push). Non-DOM transports fall through to the pixel Ctrl+C
    // path unchanged (INV-11).
    if (window.__ggTransport === "dom" && window.__ggDomClient && isCopyCombo(e)) {
      e.preventDefault();
      copyMirrorSelection();
      return;
    }
    if (window.__ggTransport === "dom" && isPasteCombo(e)) {
      // DOM-mode paste WITHOUT a permission prompt: let the browser fire the NATIVE
      // `paste` event (its clipboardData is free during the user's paste gesture),
      // caught by the document "paste" listener below — how online editors paste. The
      // async navigator.clipboard.readText() path (driveLocalPaste, pixel mode) is
      // what triggers the one-time permission prompt, so DOM mode skips it. Do NOT
      // preventDefault (that cancels the native paste) and do NOT forward the V
      // key_down (the paste listener sends the text). Works under EITHER isolation —
      // the server routes it (insert_text under shared, real Ctrl+V under process).
      ggClipboard.keydownSuppressed += 1;
      return;
    }
    if (clipboardEnabled && isPasteCombo(e)) {
      // SOLE paste driver (PASTE-01, folded BLOCKER-1): suppress the forwarded
      // key_down for the paste combo so the page sees ONLY the server's post-seed
      // Ctrl+V (no double paste), and drive the local read→clipboard_paste
      // instead. NEVER suppresses Ctrl+C or any other key (isPasteCombo = V only).
      e.preventDefault();
      ggClipboard.keydownSuppressed += 1;
      driveLocalPaste();
      return;
    }
    const mods = keyMods(e);
    send({
      type: "key_down",
      key: e.key,
      code: e.code,
      ctrl: mods.ctrl,
      alt: mods.alt,
      shift: mods.shift,
      meta: mods.meta,
    });
  });
  document.addEventListener("keyup", (e) => {
    // CLIP-05: suppress the copy combo's key_up in DOM mode too, symmetric to the
    // keydown interception, so the server never receives a lone Ctrl+C key event.
    if (window.__ggTransport === "dom" && isCopyCombo(e)) {
      e.preventDefault();
      return;
    }
    if (window.__ggTransport === "dom" && isPasteCombo(e)) {
      // Symmetric to the keydown DOM-paste branch: do not forward the V key_up.
      return;
    }
    if (clipboardEnabled && isPasteCombo(e)) {
      // Suppress the paste combo's key_up too, so the page never sees the client's
      // V key events — only the server's dedicated Ctrl+V.
      e.preventDefault();
      return;
    }
    const mods = keyMods(e);
    send({
      type: "key_up",
      key: e.key,
      code: e.code,
      ctrl: mods.ctrl,
      alt: mods.alt,
      shift: mods.shift,
      meta: mods.meta,
    });
  });

  // DOM-mode paste driver (no permission prompt): read the NATIVE paste event's
  // clipboardData — available synchronously during the user's paste gesture WITHOUT
  // the clipboard-read permission the async readText() API prompts for. Active only
  // on the DOM transport (the pixel path has no local text surface and keeps its
  // readText-based driveLocalPaste). preventDefault so nothing types into the top
  // document, then send the text as clipboard_paste; the server inserts it via
  // insert_text under shared isolation (no --isolation process needed) or a real
  // Ctrl+V under process.
  document.addEventListener("paste", (e) => {
    if (window.__ggTransport !== "dom") return;
    e.preventDefault();
    const cd = e.clipboardData;
    if (!cd) return;
    let text = cd.getData("text/plain");
    if (typeof text !== "string" || text.length === 0) return;
    text = normalizeClipboardText(text);
    text = truncateClipboardText(text, CLIP_MAX_BYTES);
    if (text.length === 0) return;
    send({ type: "clipboard_paste", text: text });
    ggClipboard.pasteSent += 1;
  });

  // IME composition capture: an input method editor commits its composed string
  // (CJK, accents, etc.) via compositionend, NOT via per-keystroke key_down
  // (those are suppressed by the isComposing/229 guard above). Send the committed
  // text once through the existing insert_text path; compositionstart/update
  // carry no committed data, so only the telemetry counter moves. __ggIme is a
  // UI-01-safe counter for UAT (no DOM injection).
  window.__ggIme = { compositions: 0, inserted: 0 };
  document.addEventListener("compositionstart", () => {
    window.__ggIme.compositions += 1;
  });
  document.addEventListener("compositionend", (e) => {
    if (e.data) {
      send({ type: "insert_text", text: e.data });
      window.__ggIme.inserted += 1;
    }
  });

  // Resize: when the browser window changes size, send the new CSS viewport so
  // the server updates the Chromium viewport to match. Send CSS pixels (NOT ×
  // DPR) with device_scale_factor = DPR — same convention as the initial resize.
  window.addEventListener("resize", () => {
    const vp = viewportSize();
    send({
      type: "resize",
      width: vp.width,
      height: vp.height,
      device_scale_factor: 1,
    });
  });
})();
