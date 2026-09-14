//go:build windows

package notify

import (
	"time"
	"unsafe"

	"git.sr.ht/~jackmordaunt/go-toast/v2"
	"git.sr.ht/~jackmordaunt/go-toast/v2/wintoast"
	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"

	"reasonix/internal/appidentity"
)

// activationWait bounds how long the LocalServer32 process waits for Windows
// to call Activate. The OS launches and handshakes within seconds; the cap
// only stops a stale activation process from lingering as a zombie.
const activationWait = 30 * time.Second

var (
	combaseDll     = windows.NewLazySystemDLL("combase.dll")
	procCoRegister = combaseDll.NewProc("CoRegisterClassObject")
	procCoRevoke   = combaseDll.NewProc("CoRevokeClassObject")
)

// SetActivationHandler registers the callback go-toast invokes when the user
// clicks one of Studio's toasts while this process is alive (the COM
// in-process activation path; go-toast registers its class factory on every
// Push). The app is already running, so the handler brings its window forward
// rather than booting a second instance. It is a no-op when the PowerShell
// fallback delivered the toast — LocalServer32 activation covers that case.
func SetActivationHandler(h func()) {
	toast.SetActivationCallback(func(_ string, _ []toast.UserData) {
		if h != nil {
			h()
		}
	})
}

// ServeActivation runs the LocalServer32 COM activation handshake for a toast
// click that a running Studio could not service in-process (PowerShell
// fallback delivery, or no running instance). Windows dismisses the toast
// from Action Center only after the activator class factory is registered and
// Activate returns; a process that exits without that handshake leaves the
// toast behind. bringToFront runs when Activate fires and reports whether a
// Studio window existed to focus.
func ServeActivation(bringToFront func() bool) (activated, windowFound bool) {
	// Match the CLSID the sender wired into CustomActivator, or the class
	// factory would register under go-toast's default GUID and the OS would
	// never call it for Studio's toasts.
	_ = toast.SetAppData(toast.AppData{
		AppID: appidentity.StudioAppUserModelID,
		GUID:  toastActivationGUID,
	})
	var cookie int64
	hr, _, _ := procCoRegister.Call(
		uintptr(unsafe.Pointer(wintoast.GUID_ImplNotificationActivationCallback)),
		uintptr(unsafe.Pointer(wintoast.ClassFactory)),
		uintptr(ole.CLSCTX_LOCAL_SERVER),
		uintptr(1), // REGCLS_MULTIPLEUSE
		uintptr(unsafe.Pointer(&cookie)),
	)
	if hr != ole.S_OK {
		return false, false
	}
	defer procCoRevoke.Call(uintptr(cookie))
	done := make(chan struct{})
	toast.SetActivationCallback(func(_ string, _ []toast.UserData) {
		if bringToFront != nil {
			windowFound = bringToFront()
		}
		activated = true
		close(done)
	})
	select {
	case <-done:
	case <-time.After(activationWait):
	}
	return activated, windowFound
}
