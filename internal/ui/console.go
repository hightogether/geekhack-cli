package ui

import (
	"fmt"

	"github.com/hightogether/geekhack-cli/internal/safetext"
)

// eraseLine returns to the start of the line and clears it.
const eraseLine = "\r\x1b[K"

// Console shows work in progress, usually on stderr. In a terminal, progress
// takes one line that is rewritten and warnings stay above it; otherwise every
// message is a line. Messages may quote the forum, so they are cleaned.
type Console struct {
	Stream
	pending bool // a progress line is on screen
}

// Progress replaces the progress line with brief, or prints message.
func (c *Console) Progress(message, brief string) {
	if !c.Live {
		fmt.Fprintln(c, safetext.Line(message))
		return
	}
	line := safetext.Line(brief)
	if c.Width != nil {
		// A line that wraps could not be erased.
		if runes, width := []rune(line), c.Width(); width > 1 && len(runes) >= width {
			line = string(runes[:width-2]) + "…"
		}
	}
	fmt.Fprint(c, eraseLine+c.Style.Paint(line, Dim))
	c.pending = true
}

// Warn prints a message that stays on screen.
func (c *Console) Warn(message string) {
	c.Clear()
	fmt.Fprintln(c, c.Style.Paint(safetext.Line(message), Yellow))
}

// Fail prints something that could not be done.
func (c *Console) Fail(message string) {
	c.Clear()
	fmt.Fprintln(c, c.Style.Paint("failed:", Red), safetext.Line(message))
}

// Clear removes the progress line, before anything else is printed.
func (c *Console) Clear() {
	if c.pending {
		fmt.Fprint(c, eraseLine)
		c.pending = false
	}
}
