// Package ui decides how ghk looks in a terminal: colors, and the progress
// line. Commands say what a text is; nothing here changes what it says.
package ui

import "strings"

// Attributes and the basic colors, which follow the theme of the terminal and
// so stay readable on light and dark backgrounds.
const (
	Bold      = "1"
	Dim       = "2"
	Underline = "4"
	Red       = "31"
	Green     = "32"
	Yellow    = "33"
	Magenta   = "35"
	Cyan      = "36"
)

// Style paints text. The zero value leaves it as it is.
type Style struct{ Color bool }

// Paint returns text with the given attributes, or unchanged without color.
func (s Style) Paint(text string, attributes ...string) string {
	if !s.Color || text == "" {
		return text
	}
	return "\x1b[" + strings.Join(attributes, ";") + "m" + text + "\x1b[0m"
}
