package browser

import (
	"log/slog"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// HandleDialogs auto-answers JavaScript dialogs (alert / confirm / prompt /
// beforeunload) that a page opens, so the SERVER-SIDE headless Chromium never
// blocks on a dialog no one can see.
//
// This is REQUIRED, not optional: GlassGate enables the Page domain (for the
// screencast), which makes Chromium hand dialog control to the CDP client. An
// unanswered Page.javascriptDialogOpening then leaves the dialog open and the
// page's renderer WEDGED — the screencast stops and ALL input (mouse/keyboard/
// nav) is ignored until the dialog is answered. The RBI client is a pixel surface
// with no native dialog UI, so nothing would ever answer it → a permanent freeze
// (observed in UAT: a beforeunload "Leave site?" on navigating away from a form
// with unsaved input froze the whole session).
//
// Policy (the pixel client cannot render a dialog, so we answer sensibly):
//   - beforeunload -> ACCEPT (Leave): the user initiated the navigation; never
//     trap them on the page.
//   - alert        -> ACCEPT (OK): dismiss the info popup (alert has no Cancel).
//   - confirm      -> DISMISS (Cancel): never auto-approve a decision the user did
//     not see — avoids confirming destructive actions.
//   - prompt       -> DISMISS (Cancel), no text.
//
// It subscribes page.EachEvent in a background goroutine that ends naturally when
// the page/browser closes at teardown (mirrors wireDownloads' lifecycle). Nil-safe.
func HandleDialogs(page *rod.Page, log *slog.Logger) {
	if page == nil {
		return
	}
	// Enable the Page domain explicitly so javascriptDialogOpening fires even if
	// the screencast has not started yet (belt-and-suspenders; the screencast also
	// enables it).
	_ = proto.PageEnable{}.Call(page)
	wait := page.EachEvent(func(e *proto.PageJavascriptDialogOpening) {
		accept := e.Type == proto.PageDialogTypeBeforeunload || e.Type == proto.PageDialogTypeAlert
		if err := (proto.PageHandleJavaScriptDialog{Accept: accept}).Call(page); err != nil {
			if log != nil {
				log.Debug("js dialog handle failed",
					slog.String("type", string(e.Type)),
					slog.String("err", err.Error()))
			}
			return
		}
		if log != nil {
			// Log the type + a size (NOT the message content — it may carry
			// page/user text) so a wedged-dialog report is diagnosable.
			log.Debug("js dialog auto-handled",
				slog.String("type", string(e.Type)),
				slog.Bool("accepted", accept),
				slog.Int("msg_len", len(e.Message)))
		}
	})
	go func() { wait() }()
}
