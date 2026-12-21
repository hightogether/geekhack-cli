//go:build !windows

package ui

import "os"

// enableANSI reports whether the terminal reads escape sequences.
func enableANSI(*os.File) bool { return true }
