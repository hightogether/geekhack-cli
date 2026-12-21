package ui

import (
	"strings"
	"testing"
)

func TestPaint(t *testing.T) {
	if got := (Style{}).Paint("a", Bold, Red); got != "a" {
		t.Errorf("without color: %q", got)
	}
	if got := (Style{Color: true}).Paint("a", Bold, Red); got != "\x1b[1;31ma\x1b[0m" {
		t.Errorf("with color: %q", got)
	}
}

func TestOpenPlainWriter(t *testing.T) {
	s := Open(&strings.Builder{}, false)
	if s.Live || s.Style.Color {
		t.Errorf("not a terminal: %+v", s)
	}
}
