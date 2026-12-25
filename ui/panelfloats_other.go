//go:build !linux

package ui

// panelFloats reports whether the desktop keeps the floating panel over the
// other windows.
func panelFloats() bool { return true }
