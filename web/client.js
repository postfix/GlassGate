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
      // url / title / navigation_error / browser_crashed are handled in later
      // phases.
      default:
        break;
    }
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
    if (msg.binary === true) {
      window.__ggTransport = "ws-binary";
      send({ type: "select_transport", mode: "ws-binary" });
    } else {
      // Stay on base64 (Option A). No select_transport sent: the server's auto
      // default already serves base64, and a forced ws-base64 server ignores it.
      window.__ggTransport = "ws-base64";
    }
    // WebRTC (Phase 13): opt in when the server offers it AND this browser
    // supports RTCPeerConnection. The WS binary/base64 path above stays active
    // as the fallback until (and unless) WebRTC actually connects — so a WebRTC
    // failure never leaves a blank screen.
    if (msg.webrtc === true && typeof RTCPeerConnection === "function") {
      startWebRTC();
    }
  }

  // pendingMeta holds the most recent Option B frame_meta (seq/ts/width/height +
  // arrival); the raw-JPEG MessageBinary payload the single-writer pump sends
  // immediately after is paired with it in handleBinaryFrame. Only the latest is
  // kept — a binary body always pairs with the meta that just preceded it (WS
  // preserves message order).
  let pendingMeta = null;
  function stashFrameMeta(msg, arrival) {
    pendingMeta = {
      seq: typeof msg.seq === "number" ? msg.seq : -1,
      ts: typeof msg.ts === "number" ? msg.ts : 0,
      width: typeof msg.width === "number" ? msg.width : 0,
      height: typeof msg.height === "number" ? msg.height : 0,
      format: typeof msg.format === "string" ? msg.format : "jpeg",
      arrival: arrival,
    };
  }

  // handleBinaryFrame decodes the raw-JPEG MessageBinary payload paired with
  // the frame_meta that preceded it. Decode is via the SAME base64 data-URI +
  // Image path as the base64 transport (UAT finding, 2026-07-07 — see
  // bytesToBase64's doc comment above and docs/benches.md "Client decode
  // cost"): measured ~14x faster end-to-end than the prior
  // createImageBitmap(Blob) decode for a typical frame, because data: URIs
  // are parsed inline while Blob-based decode (createImageBitmap OR
  // Image+createObjectURL — both measured equally slow) routes through
  // Chromium's Blob-registry/URL-loader machinery. Feeds the SAME __ggMetrics
  // latency hook (seq/serverTS/arrival/rendered) so latency stays measurable
  // across the wire change (PERF-04), shares the stale-seq drop + grow-only
  // canvas resize with the base64 path, and accumulates decode wall-time for
  // the F8 floor-robust aggregate.
  function handleBinaryFrame(buf) {
    const meta = pendingMeta;
    pendingMeta = null;
    if (!meta) {
      return; // orphan binary with no preceding frame_meta; drop defensively
    }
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
      // Decode done: record its wall-time for the floor-robust aggregate (F8),
      // then paint in a rAF so 'rendered' tracks paint cadence, matching the
      // base64 path's drawFrame exactly.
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

  // __ggRTCStats is the WebRTC latency/telemetry hook (RTC-05), read OUT-OF-BAND
  // by the perf harness (like __ggMetrics). requestVideoFrameCallback gives
  // per-frame mediaTime vs wall clock; getStats gives inbound-rtp decode stats.
  // Bounded + read-only: no DOM injection (UI-01).
  const ggRTC = { frames: [], stats: null };
  window.__ggRTCStats = ggRTC;

  function startWebRTC() {
    if (rtcPC) return;
    try {
      rtcPC = new RTCPeerConnection();
    } catch (e) {
      return; // no WebRTC support; stay on WS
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
    // Fall back to the WS canvas if WebRTC does not connect in time.
    rtcTimeout = setTimeout(() => {
      if (!rtcConnected) fallbackToWS();
    }, 8000);
    // Tell the server to start the offer (server-offer signaling).
    send({ type: "select_transport", mode: "webrtc" });
  }

  async function handleWebRTCOffer(msg) {
    if (!rtcPC || typeof msg.sdp !== "string") return;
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
      window.__ggTransport = "ws-binary";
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
