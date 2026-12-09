//go:build windows

package ui

import "golang.org/x/sys/windows"

const utf8CodePage = 65001

// platformInit enables virtual terminal processing on the console handle. The console
// output code page is only checked for redirected output.
func platformInit(fd uintptr, tty bool) (vtOK, unicodeOK bool) {
	if !tty {
		// Redirected output is written as UTF-8 bytes, which a non UTF-8 code page console
		// (e.g. cp932) decodes incorrectly when piped. cp is 0 when there is no console.
		unicodeOK = true
		if cp, err := windows.GetConsoleOutputCP(); err == nil && cp != 0 && cp != utf8CodePage {
			unicodeOK = false
		}
		return false, unicodeOK
	}
	// Go writes to a console with WriteConsoleW (UTF-16), so Unicode glyphs are shown
	// regardless of the console output code page.
	h := windows.Handle(fd)
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return false, false
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING == 0 {
		if err := windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
			return false, false
		}
	}
	return true, true
}
