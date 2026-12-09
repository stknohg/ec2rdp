//go:build !windows

package ui

// platformInit prepares the terminal. It reports whether ANSI escape sequences
// and Unicode glyphs can be used.
func platformInit(fd uintptr, tty bool) (vtOK, unicodeOK bool) {
	return true, true
}
