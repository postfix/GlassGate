package server

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestClipboardCopyNoStormAndNormalizationE2E is the NORM-01/NORM-02 regression
// under the only mode where clipboard is effective (process isolation):
//
//   - a page-initiated navigator.clipboard.writeText carrying CRLF + CJK/emoji
//     ⇒ exactly ONE clipboard_content on the wire, with CRLF canonicalized to LF
//     (NORM-01) and the multi-byte runes byte-exact;
//   - a single copy produces NO second/echo push within a settle window — no echo
//     storm, no idle-CPU climb (NORM-02; the storm is structurally impossible in
//     the gesture-driven architecture, this pins it).
//
// The writeText-button path forwards the raw arg verbatim through the COPY-01
// wrapper (unlike a DOM selection, which the browser itself LF-normalizes), so it
// is the faithful probe for server-side wire normalization.
func TestClipboardCopyNoStormAndNormalizationE2E(t *testing.T) {
	ts, mgr := newClipboardCopyBrowserServer(t, "process")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c := dialRaw(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	if cm := readCapsMsg(t, ctx, c); !cm.Clipboard {
		t.Fatalf("caps.clipboard = false under process isolation, want true")
	}
	copies := captureCopies(ctx, c)

	waitCopyProbeReady(t, sess.Page, time.Now().Add(20*time.Second))
	focusPage(t, sess.Page)

	// CRLF on the wire must arrive canonicalized to LF; CJK + emoji byte-exact.
	const raw = "line1\r\nline2 \u4e2d\u6587 \U0001f600\r\n"
	const want = "line1\nline2 \u4e2d\u6587 \U0001f600\n"
	setBtnText(t, sess.Page, raw)
	clickBtn(t, ctx, c)
	got := expectOneCopy(t, copies, 15*time.Second)
	if got != want {
		t.Errorf("normalized copy push = %q, want %q (CRLF->LF, CJK/emoji byte-exact)", got, want)
	}
	if strings.Contains(got, "\r") {
		t.Errorf("CR survived normalization: %q", got)
	}

	// No-storm: no second/echo clipboard_content within a settle window.
	expectNoCopy(t, copies, 2*time.Second)
}

// TestClipboardPasteSeedNoEchoE2E is the NORM-02 seed-suppression regression: a
// clipboard_paste (server grant + seed writeText + dedicated Ctrl+V) must NOT emit
// a clipboard_content. The PASTE-02 seed calls navigator.clipboard.writeText, which
// the COPY-01 wrapper would otherwise forward as a copy; the synchronous
// window.__ggClipSeedGuard (set around the seed's writeText) suppresses it. Proves
// the server seed never echoes back as a copy (the one real self-echo path).
func TestClipboardPasteSeedNoEchoE2E(t *testing.T) {
	ts, mgr := newClipboardCopyBrowserServer(t, "process")
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c := dialRaw(t, ctx, ts, sess.ID)
	defer func() { _ = c.CloseNow() }()

	if cm := readCapsMsg(t, ctx, c); !cm.Clipboard {
		t.Fatalf("caps.clipboard = false under process isolation, want true")
	}
	copies := captureCopies(ctx, c)

	waitCopyProbeReady(t, sess.Page, time.Now().Add(20*time.Second))
	focusPage(t, sess.Page)

	// Drive a real paste: the server seeds the page clipboard (writeText) + Ctrl+V.
	// The seed's writeText runs under __ggClipSeedGuard, so the COPY-01 wrapper does
	// NOT forward it — no clipboard_content may result.
	writeCtl(t, ctx, c, ctlJSON(map[string]any{"type": "clipboard_paste", "text": "GG-SEED-NO-ECHO-\u4e2d"}))

	// Hold a window open: the seed must not echo as a copy.
	expectNoCopy(t, copies, 3*time.Second)
}
