//go:build !darwin && !linux

package ui

// terminalSize has no portable implementation off darwin/linux; callers fall
// back to a default size.
func terminalSize(uintptr) (width, height int, ok bool) { return 0, 0, false }
