package session

import (
	"log/slog"
	"strings"
	"time"

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/input"
)

// clipboardPasteTimeout bounds the whole grant→seed→dispatch CDP sequence so a
// hung navigator.clipboard.writeText (a heavy/misbehaving page like a login form)
// can never linger. The paste is ALSO dispatched OFF the server read loop
// (websocket.go), so even this bounded stall never blocks input forwarding; the
// timeout is the belt-and-suspenders that reaps a stuck CDP call instead of
// leaking a goroutine on a wedged page.
const clipboardPasteTimeout = 5 * time.Second

// ClipboardPaste seeds the remote page's clipboard with text and dispatches a
// real, dedicated Ctrl+V so the isolated page's OWN paste handler fires with
// isTrusted:true (PASTE-02). It mirrors Session.Input's browser-boundary
// discipline: it records client activity (Touch), is a no-op on a closed/nil
// page or browser, forwards to internal/browser (grant + seed) and internal/input
// (the Ctrl+V), and NEVER touches the WebSocket connection (paste is read-side
// only), preserving the single-writer invariant (#1).
//
// The three CDP steps are: (1) grant this session's browser context
// clipboard-read+clipboard-write scoped to its BrowserContextID; (2) seed the
// page clipboard via navigator.clipboard.writeText; (3) dispatch the dedicated
// Ctrl+V. It is the caller's (the server readLoop's) responsibility to invoke
// this ONLY when the clipboard is effective (Config.ClipboardEffective —
// clipboard.enabled && browser.isolation=="process"); the effective-clipboard
// gate confines the seed to process isolation, where per-process clipboard
// buffers are proven ISOLATED (CLIP-04), so no seed ever enters the shared
// process-global buffer (INV-07). This method is safe to call regardless and
// simply no-ops on a nil page.
func (s *Session) ClipboardPaste(text string) error {
	s.Touch()
	if s.Page == nil || s.Browser == nil {
		return nil
	}
	// NORM-01: canonicalize the paste text on the wire (LF / valid UTF-8 / control-
	// char stripped) before it is seeded into the remote page, so the isolated site
	// receives canonical text regardless of the client OS's line endings.
	text = normalizeClipboardText(text)
	// Bound every CDP step with a shared deadline so a stuck writeText/dispatch on
	// a heavy page returns an error instead of hanging (the paste-freeze fix).
	b := s.Browser.Timeout(clipboardPasteTimeout)
	p := s.Page.Timeout(clipboardPasteTimeout)
	if err := browser.GrantClipboard(b); err != nil {
		return err
	}
	if err := browser.SeedClipboard(p, text); err != nil {
		return err
	}
	return input.Paste(p)
}

// clipboardMaxBytes mirrors internal/server's inbound clipboard_paste cap
// (CLIP-02): the server->client clipboard_content push obeys the same 256 KiB
// bound. It is duplicated here (not imported — internal/session must not import
// internal/server) with the identical value; NORM-01 (Phase 29) makes any
// truncation rune-safe (Phase 28 drops over-cap, never truncates a partial secret).
const clipboardMaxBytes = 256 << 10 // 256 KiB

// clipboardContentEvent is the server->client copy push (COPY-01 / CLIP-01, the
// remote->local direction). The copy hook's binding produces it and it rides the
// single write pump via Session.Send — never a second socket writer (invariant
// #1). text is text/plain, empty-checked + size-capped before send.
type clipboardContentEvent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// InstallCopyHook wires the COPY-01 per-page copy/cut + writeText observation hook
// on the session's page and records its teardown for Manager.Close. Each captured
// copy is forwarded to pushClipboardContent (the single chokepoint) which pushes
// one clipboard_content via Send. It mirrors the browser-boundary discipline of
// ClipboardPaste: nil-page no-op, forwards to internal/browser, never touches the
// WS. The caller (Manager.Create) installs this ONLY when clipboard is effective
// (process isolation); under shared isolation no hook is installed and nothing
// pushes (D-27-clip04-fork Option 1 / INV-07). A failure is returned for the
// caller to log non-fatally.
func (s *Session) InstallCopyHook(log *slog.Logger) error {
	if s.Page == nil {
		return nil
	}
	stop, err := browser.InstallCopyHook(s.Page, func(text string) {
		s.pushClipboardContent(text, log)
	})
	if err != nil {
		return err
	}
	s.SetCopyHookStop(stop)
	return nil
}

// pushClipboardContent is the SINGLE Go chokepoint every captured copy funnels
// through (a copy/cut selection or an intercepted writeText/ClipboardItem). It
// enforces the wire policy and pushes via the single write pump:
//
//   - NORM-01: the text is normalized (canonical LF / valid UTF-8 / control-char
//     stripped) on the wire. An empty/whitespace-only result is a NO-OP — never
//     push "" (folded MAJOR-4, so a copy cannot clobber the local clipboard).
//   - NORM-01: over the 256 KiB cap is RUNE-SAFE-TRUNCATED with a marker (evolving
//     the P28 drop-with-log) — never wedges the socket, never splits a rune.
//
// It calls Send (enqueue onto the write-pump mailbox — never a direct socket
// write, so invariant #1 holds) and is safe from the copy-hook binding goroutine
// (Send is concurrency-safe and a no-op after Close).
//
// NORM-02: there is deliberately NO server-side value-equality dedup here. A
// persistent last-value filter would FALSE-POSITIVE on a genuine re-copy of the
// same text within the window (PITFALLS §5 anti-pattern). The only self-echo —
// the PASTE-02 seed's own writeText — is suppressed at its true source by the JS
// self-seed guard (browser.SeedClipboard sets window.__ggClipSeedGuard), which is
// correct because the guard check runs synchronously inside the wrapper before the
// finally clears it. Every clipboard_content that reaches the wire is therefore
// genuine remote-origin content.
func (s *Session) pushClipboardContent(text string, log *slog.Logger) {
	text = normalizeClipboardText(text)
	if strings.TrimSpace(text) == "" {
		return
	}
	if len(text) > clipboardMaxBytes {
		text = truncateClipboardText(text, clipboardMaxBytes)
		if log != nil {
			log.Debug("clipboard_content truncated: over payload cap",
				slog.String("session_id", s.ID),
				slog.Int("cap", clipboardMaxBytes))
		}
	}
	s.Send(clipboardContentEvent{Type: "clipboard_content", Text: text})
}
