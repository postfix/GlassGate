package session

import "github.com/postfix/GlassGate/internal/input"

// Input forwards a SPEC §12 input event (mouse/keyboard/wheel/resize) to the
// remote page via internal/input. It mirrors Navigate's browser-boundary
// discipline: the server calls a session method, the session forwards to the
// input package, which drives CDP on the page. It records client activity
// (Touch) and is a no-op on a closed/nil page. It never touches the WebSocket
// connection (input is read-side only), preserving the single-writer
// invariant.
func (s *Session) Input(ev input.Event) error {
	s.Touch()
	if s.Page == nil {
		return nil
	}
	return input.Dispatch(s.Page, ev)
}
