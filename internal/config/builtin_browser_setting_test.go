package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopBuiltinBrowserInvalidCertificatesDefaultOffAndPersistsOn(t *testing.T) {
	cfg := &Config{}
	if cfg.DesktopBuiltinBrowserAllowInvalidCertificates() {
		t.Fatal("invalid browser certificates must default off")
	}
	if err := cfg.SetDesktopBuiltinBrowserAllowInvalidCertificates(true); err != nil {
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
	if !strings.Contains(string(body), "builtin_browser_allow_invalid_certificates = true") {
		t.Fatalf("config missing browser certificate authorization:\n%s", body)
	}
	if !LoadForEdit(path).DesktopBuiltinBrowserAllowInvalidCertificates() {
		t.Fatal("certificate authorization was not restored")
	}
}

func TestDesktopBuiltinBrowserDefaultsOnAndPersistsOff(t *testing.T) {
	cfg := &Config{}
	if !cfg.DesktopBuiltinBrowserEnabled() {
		t.Fatal("built-in browser should default on")
	}
	if err := cfg.SetDesktopBuiltinBrowserEnabled(false); err != nil {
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
	if !strings.Contains(string(body), "builtin_browser_enabled = false") {
		t.Fatalf("config missing browser setting:\n%s", body)
	}
	if LoadForEdit(path).DesktopBuiltinBrowserEnabled() {
		t.Fatal("explicit false was not restored")
	}
}
