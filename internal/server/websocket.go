package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"

	applog "github.com/postfix/GlassGate/internal/log"
	"github.com/postfix/GlassGate/internal/session"
)

// statusMessage is the SPEC §13.1 status control message pushed on connect.
type statusMessage struct {
	Type  string `json:"type"`
	State string `json:"state"`
}

// handleWS upgrades the connection for a known session and runs the two
// per-connection goroutines: a read loop (this goroutine) and the single write
// pump. On disconnect it closes the session.
func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("session_id")
	sess, ok := s.mgr.Get(id)
	if !ok {
		http.NotFound(w, r)
		return
	}

	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// Localhost / trusted-network POC: permit dev cross-origin and Go
		// clients (which send no Origin header). Not a production setting.
		InsecureSkipVerify: true,
	})
	if err != nil {
		s.log.Error("websocket accept failed", "session_id", id, "err", err)
		return
	}
	defer func() { _ = c.CloseNow() }()

	// A per-connection context. It is deliberately NOT derived from
	// r.Context(), which is invalid to use after a hijacked WebSocket upgrade.
	// Canceling it stops the write pump and unblocks the read loop.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	applog.Event(s.log, "client_connected", slog.String("session_id", id))

	// Enqueue the connect status BEFORE the pump starts, so it is the first
	// frame the client receives (SPEC §13.1).
	sess.Send(statusMessage{Type: "status", State: "connected"})

	// The write pump is the ONLY goroutine that ever writes this connection.
	pumpDone := make(chan struct{})
	go func() {
		defer close(pumpDone)
		s.writePump(ctx, c, sess)
	}()

	// Read loop owns reading; it returns when the client closes or errors.
	s.readLoop(ctx, c, sess)

	// Teardown: stop the pump and wait for it to exit (guaranteeing no in-flight
	// write) before the graceful close, then close the session.
	cancel()
	<-pumpDone
	_ = c.Close(websocket.StatusNormalClosure, "session closed")

	applog.Event(s.log, "client_disconnected", slog.String("session_id", id))
	s.mgr.Close(id)
}

// writePump is the single-writer goroutine — the ONLY code that ever calls
// c.Write or c.Ping on this connection (the Pitfall 3 single-writer discipline
// and the §14.5 backpressure seam). Every producer enqueues via session.Send;
// this pump drains the mailbox and emits keepalive pings. It exits on context
// cancellation or the first write/ping error.
func (s *Server) writePump(ctx context.Context, c *websocket.Conn, sess *session.Session) {
	ticker := time.NewTicker(s.pingInterval)
	defer ticker.Stop()

	out := sess.Outbound()
	for {
		select {
		case <-ctx.Done():
			return
		case data := <-out:
			wctx, wcancel := context.WithTimeout(ctx, s.writeTimeout)
			err := c.Write(wctx, websocket.MessageText, data)
			wcancel()
			if err != nil {
				return
			}
		case <-ticker.C:
			pctx, pcancel := context.WithTimeout(ctx, s.pingTimeout)
			err := c.Ping(pctx)
			pcancel()
			if err != nil {
				return
			}
		}
	}
}

// controlMessage is the decoded envelope for the SPEC §12 client→server control
// messages this phase dispatches: navigate{url}, back, forward, reload, stop, and
// close_session (§12.1/§12.10). Input-event fields (mouse/keyboard/resize) arrive
// in later phases; unknown types are logged and ignored.
type controlMessage struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// readLoop is the single reader. It decodes each inbound control message and
// dispatches navigation/history commands to the session (which drives the page
// and emits url/title/status/navigation_error via the write pump). It never
// writes the connection. A dead peer is detected by the pump's ping failing,
// which cancels the context and unblocks this Read.
//
// Navigation commands run in their own goroutine so a slow navigation cannot
// block the read loop from processing a subsequent stop/close_session. session
// methods are safe to call concurrently and no-op after Close.
func (s *Server) readLoop(ctx context.Context, c *websocket.Conn, sess *session.Session) {
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			continue
		}
		var msg controlMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			s.log.Debug("ws control decode failed",
				slog.String("session_id", sess.ID),
				slog.String("err", err.Error()))
			continue
		}
		switch msg.Type {
		case "navigate":
			go sess.Navigate(msg.URL)
		case "back":
			go sess.Back()
		case "forward":
			go sess.Forward()
		case "reload":
			go sess.Reload()
		case "stop":
			go sess.Stop()
		case "close_session":
			applog.Event(s.log, "session_close_requested", slog.String("session_id", sess.ID))
			return
		default:
			s.log.Debug("ws control ignored",
				slog.String("session_id", sess.ID),
				slog.String("msg_type", msg.Type))
		}
	}
}
