package ui

import (
	"strings"
	"testing"
)

func report(c *Console) {
	c.Progress("downloading https://x.test/a\x1b[2J", "1/2  a\x1b[2J")
	c.Warn("careful")
	c.Progress("downloading https://x.test/b", "2/2  b")
	c.Fail("b: HTTP 404")
	c.Progress("downloading https://x.test/c", "a very long line")
	c.Clear()
	c.Clear()
}

func TestConsoleRedirected(t *testing.T) {
	var out strings.Builder
	report(&Console{Stream: Stream{Writer: &out}})
	want := "downloading https://x.test/a\ncareful\ndownloading https://x.test/b\nfailed: b: HTTP 404\ndownloading https://x.test/c\n"
	if out.String() != want {
		t.Errorf("got %q", out.String())
	}
}

func TestConsoleLive(t *testing.T) {
	for _, color := range []bool{false, true} {
		var out strings.Builder
		report(&Console{Stream: Stream{Writer: &out, Live: true, Style: Style{Color: color}, Width: func() int { return 10 }}})
		s := Style{Color: color}
		want := eraseLine + s.Paint("1/2  a", Dim) +
			eraseLine + s.Paint("careful", Yellow) + "\n" +
			// No progress line is on screen, so none is erased twice.
			eraseLine + s.Paint("2/2  b", Dim) +
			eraseLine + s.Paint("failed:", Red) + " b: HTTP 404\n" +
			eraseLine + s.Paint("a very l…", Dim) + eraseLine
		if out.String() != want {
			t.Errorf("color %v: got %q, want %q", color, out.String(), want)
		}
	}
}
