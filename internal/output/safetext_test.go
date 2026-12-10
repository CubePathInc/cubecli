package output

import "testing"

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
