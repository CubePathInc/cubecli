package output

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SafeText returns s as text that is safe to print to a terminal: control characters
// (C0, DEL, C1, so no escape sequence can start), line and paragraph separators and
// the bidirectional and invisible formatting characters are written as \n, \r, \t,
// \xNN or \u{XXXX} instead of being sent as they are. Use it for anything a third
// party wrote: paths, User-Agent, referers, hostnames, names, error messages that
// echo input.
//
// With escapeBackslash a backslash is doubled too, so that the output is
// unambiguous (a literal \n in a path and a newline do not look the same).
func SafeText(s string, escapeBackslash bool) string {
	clean := true
	for _, r := range s {
		if needsEscape(r) || (escapeBackslash && r == '\\') {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\\' && escapeBackslash:
			b.WriteString(`\\`)
		case needsEscape(r) && r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		case needsEscape(r):
			fmt.Fprintf(&b, `\u{%x}`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func needsEscape(r rune) bool {
	switch {
	case r == unicode.ReplacementChar:
		return false
	case unicode.IsControl(r): // C0, DEL and C1
		return true
	case r == 0x2028 || r == 0x2029: // line and paragraph separators
		return true
	case r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2060 && r <= 0x206f, r == 0xfeff,
		r == 0x061c, r == 0x180e, r >= 0xfff9 && r <= 0xfffb, r >= 0xe0000 && r <= 0xe007f:
		return true // zero width, bidi marks and overrides, invisible operators, BOM, Arabic letter mark, Mongolian vowel separator, interlinear annotations, tags
	}
	return false
}

// SafeExport is SafeText for a whole CSV or NDJSON document: it keeps line breaks and tabs
// (they are the format) and escapes the rest of the control characters.
func SafeExport(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' || !needsEscape(r) {
			b.WriteRune(r)
			continue
		}
		if r < 0x100 {
			fmt.Fprintf(&b, `\x%02x`, r)
		} else {
			fmt.Fprintf(&b, `\u{%x}`, r)
		}
	}
	return b.String()
}

// SafeJSON rewrites a JSON document so that the characters SafeText escapes can only appear as
// JSON \uXXXX escapes: the result is still the same JSON value, valid for any parser, and a terminal
// never gets a raw C1, DEL or bidi character. Those characters are only legal inside strings, where
// the escape is the same character; bytes that are not valid UTF-8 are copied as they are.
func SafeJSON(b []byte) []byte {
	var out []byte
	last := 0
	for i := 0; i < len(b); {
		r, w := utf8.DecodeRune(b[i:])
		if w == 1 && r == utf8.RuneError || r == '\n' || r == '\r' || r == '\t' || !needsEscape(r) {
			i += w
			continue
		}
		out = append(out, b[last:i]...)
		if r >= 0x10000 {
			r -= 0x10000
			out = append(out, fmt.Sprintf(`\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))...)
		} else {
			out = append(out, fmt.Sprintf(`\u%04x`, r)...)
		}
		i += w
		last = i
	}
	if out == nil {
		return b
	}
	return append(out, b[last:]...)
}
