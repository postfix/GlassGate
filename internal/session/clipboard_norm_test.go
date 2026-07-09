package session

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeClipboardTextLineEndings(t *testing.T) {
	cases := map[string]string{
		"a\r\nb\r\nc": "a\nb\nc", // CRLF -> LF
		"a\rb\rc":     "a\nb\nc", // lone CR -> LF
		"\r\n\r\n":     "\n\n",    // double CRLF does not double (order matters)
		"a\nb":        "a\nb",   // already LF unchanged
		"\r\n\r":      "\n\n",   // CRLF then lone CR
	}
	for in, want := range cases {
		if got := normalizeClipboardText(in); got != want {
			t.Errorf("normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeClipboardTextControlChars(t *testing.T) {
	// C0 controls stripped except \t and \n; NUL, BEL, vertical tab, form feed gone.
	in := "a\x00b\ac\td\ne\x0bf\x0cg"
	want := "abc\td\nefg"
	if got := normalizeClipboardText(in); got != want {
		t.Errorf("normalize control chars = %q, want %q", got, want)
	}
}

func TestNormalizeClipboardTextUTF8(t *testing.T) {
	// Valid multi-byte runes preserved byte-exact (emoji + CJK); invalid UTF-8 dropped.
	in := "hello \u00e9 \U0001f600 \u4e2d\u6587 bad\xff\xfe\xff end"
	got := normalizeClipboardText(in)
	if !utf8.ValidString(got) {
		t.Errorf("result not valid UTF-8: %q", got)
	}
	if !strings.Contains(got, "\U0001f600") || !strings.Contains(got, "\u4e2d\u6587") {
		t.Errorf("emoji/CJK not preserved: %q", got)
	}
	if strings.Contains(got, "\xff") {
		t.Errorf("invalid byte not dropped: %q", got)
	}
	// A clean round-trip on already-canonical text is identity.
	clean := "line1\n\tline2 \u4e2d\U0001f600\n"
	if got := normalizeClipboardText(clean); got != clean {
		t.Errorf("identity normalize changed: %q", got)
	}
}

func TestTruncateClipboardTextRuneSafe(t *testing.T) {
	// Fits unchanged.
	if got := truncateClipboardText("abc", 100); got != "abc" {
		t.Errorf("fits changed: %q", got)
	}
	// Truncates on a rune boundary — never splits a multi-byte rune.
	s := "\u4e2d\u6587" // two 3-byte runes = 6 bytes
	// Budget for 1 rune + marker. maxBytes must hold 3 bytes + marker.
	got := truncateClipboardText(s+strings.Repeat("\u4e2d", 10), 3+len(clipboardTruncationMarker))
	if !utf8.ValidString(got) {
		t.Errorf("truncated result not valid UTF-8: %q", got)
	}
	if !strings.HasSuffix(got, clipboardTruncationMarker) {
		t.Errorf("missing marker: %q", got)
	}
	// The prefix before the marker must be whole runes only.
	prefix := strings.TrimSuffix(got, clipboardTruncationMarker)
	if !utf8.ValidString(prefix) {
		t.Errorf("truncated prefix not valid UTF-8: %q", prefix)
	}
}

func TestTruncateClipboardTextWithinByteCap(t *testing.T) {
	// Resulting byte length never exceeds the cap, even with multi-byte runes.
	s := strings.Repeat("\U0001f600", 100000) // ~400 KiB of 4-byte runes
	const cap = 256 << 10
	got := truncateClipboardText(s, cap)
	if len(got) > cap {
		t.Fatalf("truncated result %d bytes > cap %d", len(got), cap)
	}
	if !utf8.ValidString(got) {
		t.Errorf("result not valid UTF-8")
	}
	if !strings.HasSuffix(got, clipboardTruncationMarker) {
		t.Errorf("expected truncation marker")
	}
}

func TestNormalizeRoundTripBothDirections(t *testing.T) {
	// A Windows multi-line + emoji string, normalized, is canonical LF + byte-exact
	// content (the canonical form round-trips through normalize identically).
	win := "row1\r\nrow2\r\nrow3 \u4e2d\U0001f600\r\n"
	want := "row1\nrow2\nrow3 \u4e2d\U0001f600\n"
	got := normalizeClipboardText(win)
	if got != want {
		t.Errorf("round-trip normalize = %q, want %q", got, want)
	}
	// Idempotent: normalizing again is a no-op (canonical form stable).
	if got2 := normalizeClipboardText(got); got2 != got {
		t.Errorf("not idempotent: %q", got2)
	}
}
