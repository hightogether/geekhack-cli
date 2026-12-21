package safetext

import "testing"

func TestLine(t *testing.T) {
	for in, want := range map[string]string{
		"plain [text] — ñ 🎹":                   "plain [text] — ñ 🎹",
		"a\x1b[31mred\x1b[0m":                  "ared",
		"a\x1b[2J\x1b[Hb":                      "ab",
		"a\x1b]0;title\x07b":                   "ab",
		"a\x1b]8;;https://evil.test\x1b\\link": "alink",
		"a\x1bPq#0\x1b\\b":                     "ab",
		"a\x1bcb\x1b(Bc":                       "abc",
		"a\u009b31mb\u009d0;t\u009cc":          "abc",
		"a\rb\x00c\x08d\x7fe\x07":              "abcde",
		"one\ntwo\tthree\u2028four":            "one two three four",
		"photo\u202egnp.exe \u2066x\u2069":     "photognp.exe x",
		"family \U0001F468\u200d\U0001F469":    "family \U0001F468\u200d\U0001F469",
		"unfinished \x1b]0;rest stays":         "unfinished 0;rest stays",
		"unfinished \x1b[12":                   "unfinished 12",
		"trailing \x1b":                        "trailing ",
		"bad \x9b byte":                        "bad \ufffd byte",
		"\x1b\x1b[31mnested":                   "nested",
	} {
		if got := Line(in); got != want {
			t.Errorf("Line(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBlockKeepsLineBreaks(t *testing.T) {
	if got := Block("one\r\n\x1b[1mtwo"); got != "one\ntwo" {
		t.Errorf("got %q", got)
	}
}
