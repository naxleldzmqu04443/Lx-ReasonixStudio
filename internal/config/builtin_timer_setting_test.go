package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopBuiltinTimerDefaultsOnAndPersistsOff(t *testing.T) {
	cfg := &Config{}
	if !cfg.DesktopBuiltinTimerEnabled() {
		t.Fatal("built-in timers should default on")
	}
	if err := cfg.SetDesktopBuiltinTimerEnabled(false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "reasonix.toml")
	if err := cfg.SaveToScope(path, RenderScopeUser); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "builtin_timer_enabled = false") {
		t.Fatalf("config missing timer setting:\n%s", body)
	}
	loaded := LoadForEdit(path)
	if loaded.DesktopBuiltinTimerEnabled() {
		t.Fatal("explicit false was not restored")
	}
}
