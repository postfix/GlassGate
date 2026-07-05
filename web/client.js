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

  function setStatus(text) {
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
    // All frames this phase are JSON text (SPEC §11 Option A). Binary transport
    // is a v2 concern; ignore any non-string message defensively.
    if (typeof ev.data !== "string") {
      return;
    }
    let msg;
    try {
      msg = JSON.parse(ev.data);
    } catch {
      return;
    }
    handleMessage(msg, arrival);
  });

  function handleMessage(msg, arrival) {
    switch (msg.type) {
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
    img.src = "data:image/jpeg;base64," + msg.data;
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
