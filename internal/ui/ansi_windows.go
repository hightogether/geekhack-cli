package ui

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableANSI asks the console to read escape sequences, which old versions of
// Windows cannot do.
func enableANSI(f *os.File) bool {
	handle := windows.Handle(f.Fd())
	var mode uint32
	if windows.GetConsoleMode(handle, &mode) != nil {
		return false
	}
	return windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
}
