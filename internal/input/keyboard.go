package input

import (
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// codeToVK maps a DOM code string to its Windows virtual key code. CDP needs
// the VK code for non-printable keys (Enter, Backspace, arrows, etc.) so the
// page receives the correct keydown/keyup; printable characters instead carry
// Text and a VK derived from their rune. Unknown codes fall back to 0, which
// CDP treats as "no VK" — fine for printable keys where Text is set.
var codeToVK = map[string]int{
	"Enter":      13, // VK_RETURN
	"Backspace":  8,  // VK_BACK
	"Tab":        9,  // VK_TAB
	"Escape":     27, // VK_ESCAPE
	"Delete":     46, // VK_DELETE
	"Home":       36, // VK_HOME
	"End":        35, // VK_END
	"ArrowLeft":  37, // VK_LEFT
	"ArrowUp":    38, // VK_UP
	"ArrowRight": 39, // VK_RIGHT
	"ArrowDown":  40, // VK_DOWN
}

// modifiers packs the SPEC §12 modifier booleans into the CDP modifier bit
// field: Alt=1, Ctrl=2, Meta=4, Shift=8.
func modifiers(ctrl, alt, shift, meta bool) int {
	m := 0
	if alt {
		m |= 1
	}
	if ctrl {
		m |= 2
	}
	if meta {
		m |= 4
	}
	if shift {
		m |= 8
	}
	return m
}

// vkForCode returns the Windows virtual key code for a DOM code, falling back
// to 0 when the code is not a known non-printable key.
func vkForCode(code string) int {
	if vk, ok := codeToVK[code]; ok {
		return vk
	}
	return 0
}

// KeyDown dispatches a keyDown event. For non-printable keys (Enter, Tab,
// arrows, …) the Windows VK code is sourced from codeToVK; for printable keys
// the Text field is set so the page receives the character even on layouts
// where Key alone would not produce it.
func KeyDown(page *rod.Page, key, code string, ctrl, alt, shift, meta bool) error {
	ev := proto.InputDispatchKeyEvent{
		Type:                  proto.InputDispatchKeyEventTypeKeyDown,
		Key:                   key,
		Code:                  code,
		WindowsVirtualKeyCode: vkForCode(code),
		Modifiers:             modifiers(ctrl, alt, shift, meta),
	}
	// Printable single-character keys carry Text so the page commits the
	// character. Modifier-only / non-printable keys have no Text.
	if isPrintable(key, code) {
		ev.Text = key
	}
	return ev.Call(page)
}

// KeyUp dispatches a keyUp event. Per CDP docs, Text is not needed for keyUp.
func KeyUp(page *rod.Page, key, code string, ctrl, alt, shift, meta bool) error {
	return proto.InputDispatchKeyEvent{
		Type:                  proto.InputDispatchKeyEventTypeKeyUp,
		Key:                   key,
		Code:                  code,
		WindowsVirtualKeyCode: vkForCode(code),
		Modifiers:             modifiers(ctrl, alt, shift, meta),
	}.Call(page)
}

// InsertText emulates inserting text that does not come from a key press — the
// reliable path for non-US / multi-byte input (SPEC §12). It is what makes
// Cyrillic, CJK, and emoji entry work without a physical layout.
func InsertText(page *rod.Page, text string) error {
	return proto.InputInsertText{Text: text}.Call(page)
}

// Paste dispatches a dedicated Ctrl+V paste accelerator (PASTE-02) — deliberately
// NOT the printable-key KeyDown path. KeyDown sets Text=key for a printable 'v'
// (isPrintable), so routing 'v' through it inserts a literal character instead of
// triggering the paste accelerator (folded red-team MAJOR-2). Paste instead sends:
// Control keydown (engaging the Ctrl modifier), then a V keydown with
// WindowsVirtualKeyCode=0x56, Code="KeyV", Modifiers=Ctrl and NO Text — so
// Chromium fires the real paste against whatever the page clipboard was just
// seeded with — then the matching V and Control keyups. The target site's own
// paste handler fires with isTrusted:true and the correct clipboardData,
// indistinguishable from a native paste. The page must have a focused editable
// (the E2E clicks-to-focus first, folded MINOR-4). It never touches the WS.
func Paste(page *rod.Page) error {
	if page == nil {
		return nil
	}
	const (
		ctrlMod = 2  // CDP modifier bit for Ctrl (matches modifiers(): Ctrl=2)
		vkV     = 86 // 0x56, Windows virtual key code for V
		vkCtrl  = 17 // 0x11, VK_CONTROL
	)
	// Control down: engage the Ctrl modifier for the subsequent V.
	if err := (proto.InputDispatchKeyEvent{
		Type:                  proto.InputDispatchKeyEventTypeKeyDown,
		Key:                   "Control",
		Code:                  "ControlLeft",
		WindowsVirtualKeyCode: vkCtrl,
		Modifiers:             ctrlMod,
	}).Call(page); err != nil {
		return err
	}
	// V down WITH Ctrl held and NO Text -> the paste accelerator (not a 'v' char).
	if err := (proto.InputDispatchKeyEvent{
		Type:                  proto.InputDispatchKeyEventTypeKeyDown,
		Key:                   "v",
		Code:                  "KeyV",
		WindowsVirtualKeyCode: vkV,
		Modifiers:             ctrlMod,
	}).Call(page); err != nil {
		return err
	}
	// V up (Ctrl still held), then Control up.
	if err := (proto.InputDispatchKeyEvent{
		Type:                  proto.InputDispatchKeyEventTypeKeyUp,
		Key:                   "v",
		Code:                  "KeyV",
		WindowsVirtualKeyCode: vkV,
		Modifiers:             ctrlMod,
	}).Call(page); err != nil {
		return err
	}
	return (proto.InputDispatchKeyEvent{
		Type:                  proto.InputDispatchKeyEventTypeKeyUp,
		Key:                   "Control",
		Code:                  "ControlLeft",
		WindowsVirtualKeyCode: vkCtrl,
		Modifiers:             0,
	}).Call(page)
}

// isPrintable reports whether key represents a single printable character that
// should be committed as Text on keyDown. Non-printable keys (Enter, Tab,
// arrows, modifier-only keys, dead keys) return false.
func isPrintable(key, code string) bool {
	if len(key) != 1 {
		return false
	}
	if _, ok := codeToVK[code]; ok {
		return false // non-printable control key
	}
	r := key[0]
	return r >= 0x20 && r < 0x7F
}
