//go:build !windows

package main

// bringMainWindowToFront is a no-op off Windows.
func bringMainWindowToFront() bool { return false }

// toastActivationFocus is a no-op off Windows: notifications there travel the
// OS's own activation paths (or none), and this shell is never re-entered by
// a toast click.
func toastActivationFocus() bool { return false }
