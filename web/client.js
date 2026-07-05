"use strict";

// GlassGate thin client (Phase 1).
//
// Responsibility: open the session WebSocket and render server-sent STATUS
// updates. Per UI-01 the client renders image frames + status ONLY and NEVER
// injects remote page HTML into the DOM (all text goes through textContent).
// Canvas drawing and input capture are intentionally stubbed here; later phases
// wire the screencast frame decode/ack and mouse/keyboard/wheel/resize capture.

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

  // --- Canvas placeholder (stub) --------------------------------------------
  // Draw a neutral background so the viewport is visibly present. No remote
  // content is rendered this phase; later phases drawImage() decoded frames.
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
    if (typeof ev.data !== "string") {
      // STUB: binary image frames arrive in a later phase; ignore for now.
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
      // url / title / navigation_error / download_* / browser_crashed are
      // handled in later phases.
      default:
        break;
    }
  }

  // --- Input capture (stub) -------------------------------------------------
  // Mouse/keyboard/wheel/resize capture is intentionally NOT wired in Phase 1.
  // Later phases attach listeners here and send JSON input events with
  // client-side coordinate scaling to preserve the 1:1 viewport mapping.
})();
