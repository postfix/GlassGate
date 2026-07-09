package session

import (
	"strings"
	"unicode/utf8"
)

// clipboardTruncationMarker is appended (within the byte cap) when a copy/paste
// payload is rune-safe-truncated at the CLIP-02 cap (NORM-01). It signals to the
// user that content was cut, so a truncated paste/copy is never mistaken for the
// whole thing. Leading newline keeps it on its own line for multi-line text.
const clipboardTruncationMarker = "\n…[truncated]"

// normalizeClipboardText canonicalizes clipboard text for the wire on BOTH
// directions (NORM-01):
//
//   - canonical LF line endings: "\r\n" -> "\n", then lone "\r" -> "\n" (order
//     matters so CRLF does not double across the Windows-client / Linux-Chromium
//     boundary);
//   - invalid UTF-8 sequences dropped (strings.ToValidUTF8 — rune-safe by
//     construction, never a byte-slice);
//   - C0 control characters stripped (0x00-0x08, 0x0B, 0x0C, 0x0E-0x1F), keeping
//     \t (0x09) and \n (0x0A). Bytes >= 0x80 are multi-byte UTF-8 runes and are
//     left untouched here (handled by ToValidUTF8 / the rune walker). DEL (0x7F)
//     and above-ASCII C1 are left alone (rare; not a wire hazard).
//
// It is pure + allocation-light; the two ReplaceAll calls plus ToValidUTF8 are the
// whole cost. The control-char strip walks runes so it never splits a multi-byte
// sequence. The empty/whitespace no-op (MAJOR-4) is enforced by the caller AFTER
// normalize so a control-char-only string collapses to "" and is dropped.
func normalizeClipboardText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 && r != '\t' && r != '\n' {
			continue // strip C0 control chars except \t and \n
		}
		b.WriteRune(r)
	}
	return b.String()
}

// truncateClipboardText rune-safe-truncates s so its byte length is <= maxBytes
// (NORM-01). It walks by rune (range over string yields decoded runes) and keeps
// the largest rune-boundary prefix that fits; if anything is dropped it appends
// clipboardTruncationMarker (also within maxBytes). It NEVER splits a multi-byte
// rune. If the whole string fits, it returns s unchanged (no allocation). If
// maxBytes is too small to hold even the first rune, it returns the marker alone
// (best effort). maxBytes is the CLIP-02 byte cap (clipboardMaxBytes).
func truncateClipboardText(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	marker := clipboardTruncationMarker
	budget := maxBytes - len(marker)
	if budget < 0 {
		// maxBytes smaller than the marker: truncate the marker itself.
		budget = 0
		marker = marker[:maxBytes]
	}
	// Walk runes, accumulate whole-rune bytes up to the budget.
	end := 0
	for i := 0; i < len(s); {
		_, size := utf8.DecodeRuneInString(s[i:])
		if end+size > budget {
			break
		}
		end += size
		i += size
	}
	if end >= len(s) {
		return s // the marker budget was enough for the whole string after all
	}
	return s[:end] + marker
}
