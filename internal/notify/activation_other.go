//go:build !windows

package notify

// SetActivationHandler is a no-op off Windows: notifications there travel the
// OS's own activation paths (or none).
func SetActivationHandler(h func()) {}
