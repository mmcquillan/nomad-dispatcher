//go:build darwin || linux

package ui

import (
	"syscall"
	"unsafe"
)

// terminalSize returns the width and height (in character cells) of the
// terminal attached to fd.
func terminalSize(fd uintptr) (width, height int, ok bool) {
	var ws struct {
		Row, Col, Xpixel, Ypixel uint16
	}
	//nolint:staticcheck // syscall.Syscall is the smallest portable ioctl path
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		fd,
		uintptr(tiocgwinsz),
		uintptr(unsafe.Pointer(&ws)),
	)
	if errno != 0 || ws.Col == 0 {
		return 0, 0, false
	}
	return int(ws.Col), int(ws.Row), true
}
