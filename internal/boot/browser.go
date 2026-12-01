package boot

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"

	"reasonix/internal/browser"
	"reasonix/internal/config"
	"reasonix/internal/tool"
	"reasonix/internal/tool/builtin"
)

func bindBuiltinBrowser(reg *tool.Registry, cfg *config.Config, root string, pool *browser.Pool, scope string, previous *browser.Session) *browser.Session {
	if !desktopBuiltinBrowser || cfg == nil || !cfg.DesktopBuiltinBrowserEnabled() || root == "" {
		return nil
	}
	profileKey := filepath.Clean(root)
	if scope != "" {
		profileKey += "\x00" + scope
	}
	sum := sha256.Sum256([]byte(profileKey))
	browserConfig := browser.Config{
		Launch: browser.LaunchSpec{
			Executable: browser.BundledExecutable(),
			Headless:   true,
			NoSandbox:  true,
			ProfileDir: filepath.Join(config.MemoryUserDir(), "browser-profiles", fmt.Sprintf("%x", sum[:12])),
		},
		Roots:                    []string{root},
		Pool:                     pool,
		Scope:                    scope,
		AllowInvalidCertificates: cfg.DesktopBuiltinBrowserAllowInvalidCertificates(),
	}
	session := previous
	if !session.RetainIfCompatible(browserConfig) {
		session = browser.NewSession(browserConfig)
	}
	for _, browserTool := range builtin.BrowserTools(session, root, scope) {
		reg.Add(browserTool)
	}
	return session
}
