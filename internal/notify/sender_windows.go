//go:build windows

package notify

import (
	"os"

	"git.sr.ht/~jackmordaunt/go-toast/v2"
	"golang.org/x/sys/windows/registry"

	"reasonix/internal/appidentity"
)

// toastActivationGUID is Studio's own notification-activation identity.
// go-toast's default GUID is shared by every application built on it, so two
// installs would fight over the same CustomActivator; Studio pins its own.
const toastActivationGUID = "{B5F2A1E9-7C4D-4A8F-9E31-2D6B8CA1F470}"

// PlatformSender delivers notifications through the Windows Toast API.
type PlatformSender struct{}

// NewPlatformSender returns the best-effort sender for the current platform.
func NewPlatformSender() PlatformSender {
	// ActivationExe names this executable as the COM LocalServer32 Windows
	// starts when the user clicks the toast: without it a click only dismisses
	// the notification. The path is quoted because Program Files has a space,
	// and COM would otherwise try to run "C:\Program".
	appData := toast.AppData{
		AppID: appidentity.StudioAppUserModelID,
		GUID:  toastActivationGUID,
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		appData.ActivationExe = `"` + exe + `"`
		// go-toast refuses to refresh a value that already exists, so a stale
		// install keeps pointing Windows at the old activator CLSID and clicks
		// do nothing. Make the running copy authoritative instead.
		ensureToastActivation(exe)
	}
	_ = toast.SetAppData(appData)
	return PlatformSender{}
}

// ensureToastActivation rewrites the two registration entries Windows consults
// when a notification is clicked: the AppUserModelID's CustomActivator CLSID,
// and that CLSID's LocalServer32 (the executable COM starts with -Embedding).
// go-toast's SetAppData skips either once set, which is exactly the staleness
// this exists to override.
func ensureToastActivation(exe string) {
	write := func(path, name, value string) {
		key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if err != nil {
			return
		}
		_ = key.SetStringValue(name, value)
		key.Close()
	}
	write(`SOFTWARE\Classes\AppUserModelId\`+appidentity.StudioAppUserModelID,
		"CustomActivator", toastActivationGUID)
	write(`SOFTWARE\Classes\CLSID\`+toastActivationGUID+`\LocalServer32`,
		"", `"`+exe+`"`)
}

func (PlatformSender) Send(m Message) error {
	notification := toast.Notification{
		AppID: appidentity.StudioAppUserModelID,
		Title: m.Title,
		Body:  m.Body,
	}
	return notification.Push()
}
