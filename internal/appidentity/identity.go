package appidentity

const (
	// AppUserModelID is shared by every current-generation Windows process,
	// shortcut, and toast that users perceive as Reasonix. Keep it
	// version-independent across upgrades.
	AppUserModelID = "Reasonix"

	// StudioAppUserModelID is Studio's own Windows identity, kept apart from
	// the desktop line's. Explorer resolves toast clicks and taskbar grouping
	// through it, so Studio's notification must name this ID or clicking the
	// toast cannot activate this window.
	StudioAppUserModelID = "Reasonix.Studio"

	// legacyTauriAppUserModelID was written to Windows shortcuts by Reasonix
	// Desktop 0.53. Keep the current identity distinct so separately installed
	// Tauri and Wails generations do not merge into one taskbar group.
	legacyTauriAppUserModelID = "dev.reasonix.desktop"
)
