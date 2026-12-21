package ui

import (
	"io"
	"os"

	"golang.org/x/term"
)

// Stream is an output of ghk and what can be done on it.
type Stream struct {
	io.Writer
	Style Style
	Live  bool       // a terminal where a line can be rewritten
	Width func() int // columns, or 0 if unknown; only set when Live
}

// Open looks at w. Color needs a terminal and can be turned off with noColor or
// the NO_COLOR environment variable.
func Open(w io.Writer, noColor bool) Stream {
	s := Stream{Writer: w}
	f, ok := w.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) || os.Getenv("TERM") == "dumb" || !enableANSI(f) {
		return s
	}
	s.Live = true
	s.Width = func() int {
		width, _, err := term.GetSize(int(f.Fd()))
		if err != nil {
			return 0
		}
		return width
	}
	s.Style.Color = !noColor && os.Getenv("NO_COLOR") == ""
	return s
}
