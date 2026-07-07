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
	err := input.Dispatch(s.Page, ev)
	if ev.Type == "resize" && err == nil {
		// A viewport resize invalidates every tile offset (and any codec's
		// reference frame): force the next frame to be a full-tile/keyframe so the
		// resized canvas repaints completely (WIRE-05, D-04). Nil-safe / a no-op
		// for the WS stills sinks (they send complete frames every frame anyway);
		// the tile Sink resets its diff baseline, and WebRTC forces a VP8 keyframe.
		s.ForceKeyframe()
	}
	return err
}
