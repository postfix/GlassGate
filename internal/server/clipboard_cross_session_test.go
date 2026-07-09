package server

import (
	"context"
	"testing"
	"time"
)

// TestClipboardCopyCrossSessionIsolationE2E is the INV-07 cross-session isolation
// gate under the only mode where clipboard is effective (process isolation). It
// proves the COPY-01 capture is SESSION-SCOPED at the integration level: a copy in
// session A pushes exactly ONE clipboard_content to A's WS, and session B's WS
// receives NONE of it — the per-page page.Expose binding + per-BrowserContext
// permission scoping (not merely "A can't read B") confine a copy to its owning
// session. The CLIP-04 buffer-isolation unit (internal/browser) proves the
// underlying per-context clipboard buffers; this proves the end-to-end WS path.
func TestClipboardCopyCrossSessionIsolationE2E(t *testing.T) {
	ts, mgr := newClipboardCopyBrowserServer(t, "process")

	sessA, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session A: %v", err)
	}
	sessB, err := mgr.Create()
	if err != nil {
		t.Fatalf("create session B: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cA := dialRaw(t, ctx, ts, sessA.ID)
	defer func() { _ = cA.CloseNow() }()
	cB := dialRaw(t, ctx, ts, sessB.ID)
	defer func() { _ = cB.CloseNow() }()

	if cm := readCapsMsg(t, ctx, cA); !cm.Clipboard {
		t.Fatalf("A caps.clipboard = false under process isolation, want true")
	}
	if cm := readCapsMsg(t, ctx, cB); !cm.Clipboard {
		t.Fatalf("B caps.clipboard = false under process isolation, want true")
	}

	copiesA := captureCopies(ctx, cA)
	copiesB := captureCopies(ctx, cB)

	waitCopyProbeReady(t, sessA.Page, time.Now().Add(20*time.Second))
	waitCopyProbeReady(t, sessB.Page, time.Now().Add(20*time.Second))
	focusPage(t, sessA.Page)

	// Copy a DISTINCT secret in session A via a real DOM selection + Ctrl+C.
	const secretA = "GG-XSESSION-A-only-secret-\u4e2d\u6587"
	selectSrc(t, sessA.Page, secretA)
	dispatchCtrlC(t, sessA.Page)

	// A must receive exactly one clipboard_content carrying its own secret...
	if got := expectOneCopy(t, copiesA, 15*time.Second); got != secretA {
		t.Errorf("A received %q, want its own secret %q", got, secretA)
	}
	// ...and B must receive NONE of it (cross-session confinement).
	expectNoCopy(t, copiesB, 3*time.Second)
}
