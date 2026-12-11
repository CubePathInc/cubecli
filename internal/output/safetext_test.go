package output

import (
	"encoding/json"
	"testing"
)

func TestSafeText(t *testing.T) {
	cases := []struct {
		in        string
		backslash bool
		want      string
	}{
		{"/plain/path?x=1", false, "/plain/path?x=1"},
		{"ünï/日本", false, "ünï/日本"},
		{"a\nb\rc\td", false, `a\nb\rc\td`},
		{"\x1b[31mred\x1b[0m", false, `\x1b[31mred\x1b[0m`},
		{"\x1b]0;title\x07", false, `\x1b]0;title\x07`},
		{"del\x7f", false, `del\x7f`},
		{"c1\u009b31m", false, `c1\x9b31m`},
		{"rtl‮evil", false, `rtl\u{202e}evil`},
		{"sep x", false, `sep\u{2028}x`},
		{"bom\uFEFFx", false, `bom\u{feff}x`},
		{`a\nb`, false, `a\nb`},
		{`a\nb`, true, `a\\nb`},
		{"a\\\nb", true, `a\\\nb`},
	}
	for _, c := range cases {
		if got := SafeText(c.in, c.backslash); got != c.want {
			t.Errorf("SafeText(%q, %v) = %q, want %q", c.in, c.backslash, got, c.want)
		}
	}
}

func TestSafeExportKeepsTheFormat(t *testing.T) {
	in := "host,path\r\na,\"x\ty\"\n\x1b[2Jb,‮c\n"
	want := "host,path\r\na,\"x\ty\"\n" + `\x1b[2Jb,\u{202e}c` + "\n"
	if got := SafeExport(in); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSafeTextCoversMoreInvisibles(t *testing.T) {
	for _, r := range []rune{0x061c, 0x180e, 0xfff9, 0xfffb, 0xe0001, 0xe007f} {
		if !needsEscape(r) {
			t.Errorf("U+%04X is not escaped", r)
		}
	}
	if got := SafeText("a\U000e0041b", false); got != `a\u{e0041}b` {
		t.Errorf("tag char: %q", got)
	}
}

func TestSafeJSONKeepsTheDocumentValid(t *testing.T) {
	in := "{\"path\":\"/a‮b\u0085c\x7fd\u009be\U000e0041f​\",\"n\":1,\"bad\":\"x\"}\n"
	got := SafeJSON([]byte(in))
	if !json.Valid(got) {
		t.Fatalf("invalid: %s", got)
	}
	for _, r := range string(got) {
		if needsEscape(r) && r != '\n' {
			t.Fatalf("raw U+%04X left in %s", r, got)
		}
	}
	var a, b map[string]any
	if json.Unmarshal([]byte(in), &a) != nil || json.Unmarshal(got, &b) != nil || a["path"] != b["path"] {
		t.Fatalf("value changed: %v vs %v", a, b)
	}
	if string(SafeJSON([]byte(`{"a":"ñ"}`))) != `{"a":"ñ"}` {
		t.Fatal("clean input changed")
	}
}
