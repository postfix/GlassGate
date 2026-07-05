// Package input forwards client input events to a remote Chromium page via raw
// CDP input dispatch (SPEC §12). It uses proto directly — not page.Mouse /
// page.Keyboard — so the dispatched coordinates map 1:1 to the remote viewport
// in CSS pixels, with no client-side interpolation.
package input

import "github.com/go-rod/rod"

// Event is the decoded SPEC §12 input control message. The Type field selects
// the dispatch branch; the rest carry mouse, keyboard, and resize payloads.
// Fields unused by a given Type are simply zero.
type Event struct {
	Type              string  `json:"type"`
	X                 float64 `json:"x"`
	Y                 float64 `json:"y"`
	Button            string  `json:"button"`
	ClickCount        int     `json:"click_count"`
	DeltaX            float64 `json:"delta_x"`
	DeltaY            float64 `json:"delta_y"`
	Key               string  `json:"key"`
	Code              string  `json:"code"`
	Ctrl              bool    `json:"ctrl"`
	Alt               bool    `json:"alt"`
	Shift             bool    `json:"shift"`
	Meta              bool    `json:"meta"`
	Text              string  `json:"text"`
	Width             int     `json:"width"`
	Height            int     `json:"height"`
	DeviceScaleFactor float64 `json:"device_scale_factor"`
}

// Dispatch maps an Event to the appropriate CDP input call on page. Unknown
// types are a no-op (the caller logs them; this function must not panic on a
// forward-compatible field set). It is safe to call concurrently on the same
// page: each CDP dispatch is independent.
func Dispatch(page *rod.Page, ev Event) error {
	if page == nil {
		return nil
	}
	switch ev.Type {
	case "mouse_move":
		return Move(page, ev.X, ev.Y)
	case "mouse_down":
		return Down(page, ev.X, ev.Y, ev.Button, ev.ClickCount)
	case "mouse_up":
		return Up(page, ev.X, ev.Y, ev.Button, ev.ClickCount)
	case "wheel":
		return Wheel(page, ev.X, ev.Y, ev.DeltaX, ev.DeltaY)
	case "key_down":
		return KeyDown(page, ev.Key, ev.Code, ev.Ctrl, ev.Alt, ev.Shift, ev.Meta)
	case "key_up":
		return KeyUp(page, ev.Key, ev.Code, ev.Ctrl, ev.Alt, ev.Shift, ev.Meta)
	case "insert_text":
		return InsertText(page, ev.Text)
	case "resize":
		return Resize(page, ev.Width, ev.Height, ev.DeviceScaleFactor)
	default:
		return nil
	}
}
