package output

import (
	"fmt"
	"strings"
	"unicode"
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
	case r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2060 && r <= 0x206f, r == 0xfeff:
		return true // zero width, bidi marks and overrides, invisible operators, BOM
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
