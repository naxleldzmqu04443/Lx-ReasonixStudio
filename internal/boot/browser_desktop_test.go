//go:build desktop

package boot

import (
	"testing"

	"reasonix/internal/config"
	"reasonix/internal/tool"
)

func TestBuiltinBrowserSettingControlsProviderTools(t *testing.T) {
	cfg := &config.Config{}
	reg := tool.NewRegistry()
	session := bindBuiltinBrowser(reg, cfg, t.TempDir(), nil, "", nil)
	if session == nil {
		t.Fatal("default-on browser did not bind")
	}
	defer session.Close()
	applyUnifiedProviderToolSurface(reg, false)
	for _, name := range []string{"browser_open", "browser_read", "browser_find", "browser_act"} {
		if _, ok := reg.Get(name); !ok {
			t.Fatalf("%s was not registered", name)
		}
		found := false
		for _, schema := range reg.Schemas() {
			if schema.Name == name {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s was not provider-visible", name)
		}
	}

	if err := cfg.SetDesktopBuiltinBrowserEnabled(false); err != nil {
		t.Fatal(err)
	}
	off := tool.NewRegistry()
	if got := bindBuiltinBrowser(off, cfg, t.TempDir(), nil, "", nil); got != nil {
		got.Close()
		t.Fatal("disabled browser still created a session")
	}
	for _, name := range []string{"browser_open", "browser_read", "browser_find", "browser_act"} {
		if _, ok := off.Get(name); ok {
			t.Fatalf("%s remained visible while disabled", name)
		}
	}
}
