package input

import (
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// mouseButton maps the SPEC §12 button name to a CDP InputMouseButton.
// Unknown names default to "none", which is what CDP expects for a pure move.
func mouseButton(name string) proto.InputMouseButton {
	switch name {
	case "left":
		return proto.InputMouseButtonLeft
	case "middle":
		return proto.InputMouseButtonMiddle
	case "right":
		return proto.InputMouseButtonRight
	default:
		return proto.InputMouseButtonNone
	}
}

// Move dispatches a mouseMoved event at (x, y) in CSS pixels relative to the
// remote viewport. No button is pressed.
func Move(page *rod.Page, x, y float64) error {
	return proto.InputDispatchMouseEvent{
		Type:   proto.InputDispatchMouseEventTypeMouseMoved,
		X:      x,
		Y:      y,
		Button: proto.InputMouseButtonNone,
	}.Call(page)
}

// Down dispatches a mousePressed event at (x, y). clickCount should be 1 for a
// single click, 2 for a double click, etc.
func Down(page *rod.Page, x, y float64, button string, clickCount int) error {
	if clickCount < 1 {
		clickCount = 1
	}
	return proto.InputDispatchMouseEvent{
		Type:       proto.InputDispatchMouseEventTypeMousePressed,
		X:          x,
		Y:          y,
		Button:     mouseButton(button),
		ClickCount: clickCount,
	}.Call(page)
}

// Up dispatches a mouseReleased event at (x, y).
func Up(page *rod.Page, x, y float64, button string, clickCount int) error {
	if clickCount < 1 {
		clickCount = 1
	}
	return proto.InputDispatchMouseEvent{
		Type:       proto.InputDispatchMouseEventTypeMouseReleased,
		X:          x,
		Y:          y,
		Button:     mouseButton(button),
		ClickCount: clickCount,
	}.Call(page)
}

// Wheel dispatches a mouseWheel event at (x, y) with the given CSS-pixel deltas.
func Wheel(page *rod.Page, x, y, dx, dy float64) error {
	return proto.InputDispatchMouseEvent{
		Type:   proto.InputDispatchMouseEventTypeMouseWheel,
		X:      x,
		Y:      y,
		Button: proto.InputMouseButtonNone,
		DeltaX: dx,
		DeltaY: dy,
	}.Call(page)
}
