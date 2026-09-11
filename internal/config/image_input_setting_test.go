package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopImageInputEnabledDefaultsOnAndPersistsOff(t *testing.T) {
	cfg := &Config{}
	if !cfg.DesktopImageInputEnabled() {
		t.Fatal("missing image input preference must default on")
	}
	if err := cfg.SetDesktopImageInputEnabled(false); err != nil {
		t.Fatal(err)
	}
	if cfg.DesktopImageInputEnabled() {
		t.Fatal("explicit image input opt-out still resolves on")
	}

	path := filepath.Join(t.TempDir(), "config.toml")
	if err := cfg.SaveToScope(path, RenderScopeUser); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "image_input_enabled = false") {
		t.Fatalf("rendered config lost image input choice:\n%s", raw)
	}
	loaded := LoadForEdit(path)
	if loaded.DesktopImageInputEnabled() || loaded.Desktop.ImageInputEnabled == nil {
		t.Fatalf("loaded image input = %v (%v), want explicit false", loaded.DesktopImageInputEnabled(), loaded.Desktop.ImageInputEnabled)
	}
}

func TestDesktopShowImageDefaultsOnAndPersistsOff(t *testing.T) {
	cfg := &Config{}
	if !cfg.DesktopShowImageEnabled() {
		t.Fatal("missing show_image preference must default on")
	}
	if err := cfg.SetDesktopShowImageEnabled(false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := cfg.SaveToScope(path, RenderScopeUser); err != nil {
		t.Fatal(err)
	}
	loaded := LoadForEdit(path)
	if loaded.DesktopShowImageEnabled() || loaded.Desktop.ShowImageEnabled == nil {
		t.Fatal("show_image opt-out did not survive reload")
	}
}
