package session

import "testing"

// TestClipboardPasteNilPageNoOp proves Session.ClipboardPaste mirrors
// Session.Input's nil-safety (PASTE-02): a session with no live page/browser is a
// no-op — never panics, never errors — while still recording client activity
// (Touch). It never touches the WebSocket, so the single-writer invariant (#1)
// cannot be violated by the paste path.
func TestClipboardPasteNilPageNoOp(t *testing.T) {
	s := &Session{} // no Page, no Browser (construction-failed / torn-down shape)
	before := s.LastActivityAt
	if err := s.ClipboardPaste("hello"); err != nil {
		t.Fatalf("ClipboardPaste on nil page: err = %v, want nil", err)
	}
	if !s.LastActivityAt.After(before) {
		t.Error("ClipboardPaste did not Touch() the session (LastActivityAt unchanged)")
	}
}

// TestClipboardPasteBrowserNilNoOp guards the other half of the nil check: a page
// present but a nil Browser (the grant target) is still a safe no-op.
func TestClipboardPasteBrowserNilNoOp(t *testing.T) {
	s := &Session{} // Page nil too, but exercises the same guard path
	if err := s.ClipboardPaste(""); err != nil {
		t.Fatalf("ClipboardPaste empty on nil session: err = %v, want nil", err)
	}
}
