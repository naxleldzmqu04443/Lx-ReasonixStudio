package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// BundledExecutable returns the Chromium binary shipped beside Reasonix Studio.
// The environment override is for development and packaging smoke tests only.
func BundledExecutable() string {
	if override := strings.TrimSpace(os.Getenv("REASONIX_BUILTIN_BROWSER_EXECUTABLE")); override != "" {
		return override
	}
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	root := filepath.Join(filepath.Dir(executable), "browser")
	base := filepath.Join(root, "chromium-"+runtime.GOARCH)
	if _, err := os.Stat(base); err != nil {
		// Compatibility with developer and older hand-staged layouts.
		base = filepath.Join(root, "chromium")
	}
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(base, "chrome.exe")
	case "darwin":
		return filepath.Join(base, "Google Chrome for Testing.app", "Contents", "MacOS", "Google Chrome for Testing")
	default:
		return filepath.Join(base, "chrome")
	}
}
