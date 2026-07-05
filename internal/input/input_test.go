package input

import (
	"encoding/json"
	"testing"
)

func TestCodeToVK(t *testing.T) {
	cases := map[string]int{
		"Enter":      13,
		"Backspace":  8,
		"Tab":        9,
		"Escape":     27,
		"Delete":     46,
		"Home":       36,
		"End":        35,
		"ArrowLeft":  37,
		"ArrowUp":    38,
		"ArrowRight": 39,
		"ArrowDown":  40,
		"KeyA":       0, // printable -> no VK
		"":           0,
	}
	for code, want := range cases {
		if got := vkForCode(code); got != want {
			t.Errorf("vkForCode(%q)=%d want %d", code, got, want)
		}
	}
}

func TestModifiers(t *testing.T) {
	if got := modifiers(false, false, false, false); got != 0 {
		t.Errorf("modifiers()=%d want 0", got)
	}
	if got := modifiers(true, true, true, true); got != 15 {
		t.Errorf("modifiers(all)=%d want 15", got)
	}
	if got := modifiers(true, false, false, false); got != 2 {
		t.Errorf("modifiers(ctrl)=%d want 2", got)
	}
	if got := modifiers(false, true, false, false); got != 1 {
		t.Errorf("modifiers(alt)=%d want 1", got)
	}
	if got := modifiers(false, false, true, false); got != 8 {
		t.Errorf("modifiers(shift)=%d want 8", got)
	}
	if got := modifiers(false, false, false, true); got != 4 {
		t.Errorf("modifiers(meta)=%d want 4", got)
	}
}

func TestIsPrintable(t *testing.T) {
	cases := []struct {
		key, code string
		want      bool
	}{
		{"a", "KeyA", true},
		{"A", "KeyA", true},
		{"1", "Digit1", true},
		{" ", "Space", true},
		{"Enter", "Enter", false},
		{"Tab", "Tab", false},
		{"Shift", "ShiftLeft", false}, // len != 1
		{"", "ControlLeft", false},
		{"ab", "KeyA", false}, // len != 1
	}
	for _, c := range cases {
		if got := isPrintable(c.key, c.code); got != c.want {
			t.Errorf("isPrintable(%q,%q)=%v want %v", c.key, c.code, got, c.want)
		}
	}
}

func TestMouseButtonMap(t *testing.T) {
	if got := mouseButton("left"); got != "left" {
		t.Errorf("mouseButton(left)=%q", got)
	}
	if got := mouseButton("middle"); got != "middle" {
		t.Errorf("mouseButton(middle)=%q", got)
	}
	if got := mouseButton("right"); got != "right" {
		t.Errorf("mouseButton(right)=%q", got)
	}
	if got := mouseButton(""); got != "none" {
		t.Errorf("mouseButton(empty)=%q want none", got)
	}
}

// TestDispatchUnknownType verifies forward-compatible no-op behavior: an
// unknown event type must not error (the page is nil so we never reach CDP).
func TestDispatchUnknownType(t *testing.T) {
	if err := Dispatch(nil, Event{Type: "future_thing"}); err != nil {
		t.Errorf("Dispatch(nil, unknown)=%v want nil", err)
	}
}

// TestEventDecoding confirms the SPEC §12 JSON tags decode into Event fields.
func TestEventDecoding(t *testing.T) {
	in := []byte(`{"type":"mouse_down","x":12.5,"y":34.0,"button":"left","click_count":2,"delta_x":0,"delta_y":0,"key":"","code":"","ctrl":true,"alt":false,"shift":false,"meta":false,"text":"","width":0,"height":0}`)
	var ev Event
	if err := json.Unmarshal(in, &ev); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if ev.Type != "mouse_down" || ev.X != 12.5 || ev.Y != 34 || ev.Button != "left" || ev.ClickCount != 2 || !ev.Ctrl {
		t.Errorf("decoded event mismatch: %+v", ev)
	}
}
