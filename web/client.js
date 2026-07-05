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

  // --- Canvas ---------------------------------------------------------------
  // Draw a neutral background so the viewport is visibly present until the first
  // screencast frame arrives, at which point frames are drawn via drawImage().
  canvas.width = 1366;
  canvas.height = 768;
  ctx.fillStyle = "#1e1e1e";
  ctx.fillRect(0, 0, canvas.width, canvas.height);

  // --- WebSocket ------------------------------------------------------------
  const wsProto = window.location.protocol === "https:" ? "wss:" : "ws:";
  const wsURL = `${wsProto}//${window.location.host}/ws/${sessionId}`;

  const ws = new WebSocket(wsURL);
  ws.binaryType = "arraybuffer";

  ws.addEventListener("open", () =>
    setStatus("connected (waiting for browser)")
  );
  ws.addEventListener("close", () => setStatus("disconnected"));
  ws.addEventListener("error", () => setStatus("connection error"));

  ws.addEventListener("message", (ev) => {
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
    handleMessage(msg);
  });

  function handleMessage(msg) {
    switch (msg.type) {
      case "status":
        setStatus(`status: ${msg.state}`);
        break;
      case "frame":
        drawFrame(msg);
        break;
      // url / title / navigation_error / download_* / browser_crashed are
      // handled in later phases.
      default:
        break;
    }
  }

  // drawFrame renders a base64 JPEG screencast frame into the canvas. The frame
  // is decoded as an image (never injected as HTML), and the canvas backing
  // store is resized to the frame dimensions when they change so the remote
  // viewport maps 1:1. Frames arriving out of order are ignored via the seq.
  let lastSeq = -1;
  function drawFrame(msg) {
    if (typeof msg.seq === "number" && msg.seq <= lastSeq) {
      return; // stale frame; a newer one already rendered
    }
    if (typeof msg.seq === "number") {
      lastSeq = msg.seq;
    }
    if (msg.width > 0 && msg.height > 0) {
      if (canvas.width !== msg.width) {
        canvas.width = msg.width;
      }
      if (canvas.height !== msg.height) {
        canvas.height = msg.height;
      }
    }
    const img = new Image();
    img.onload = () => {
      ctx.drawImage(img, 0, 0);
    };
    // Image src is a data: URL of the decoded JPEG bytes — no HTML injection.
    img.src = "data:image/jpeg;base64," + msg.data;
  }

  // --- Input capture (stub) -------------------------------------------------
  // Mouse/keyboard/wheel/resize capture is intentionally NOT wired in Phase 1.
  // Later phases attach listeners here and send JSON input events with
  // client-side coordinate scaling to preserve the 1:1 viewport mapping.
})();
