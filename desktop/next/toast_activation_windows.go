//go:build windows

package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"

	"reasonix/internal/notify"
)

// bringMainWindowToFront restores and foregrounds the running Studio window.
// It is shared by the two activation paths: the second-process one (toast
// ActivationExe / LocalServer32 launch) and the in-process one (go-toast's
// activation callback, which fires inside this process).
func bringMainWindowToFront() bool {
	className, err := windows.UTF16PtrFromString(reasonixWindowClass)
	if err != nil {
		return false
	}
	hwnd, _, _ := procToastFindWindowW.Call(uintptr(unsafe.Pointer(className)), 0)
	if hwnd == 0 {
		return false
	}
	// SW_RESTORE 会把"最大化/全屏"窗口还原成普通尺寸；从托盘隐藏态回来的窗口
	// 并没有最小化，直接 SW_SHOW 显示即可保持原状态，只有真最小化才需要还原。
	if iconic, _, _ := procToastIsIconic.Call(hwnd); iconic != 0 {
		procToastShowWindow.Call(hwnd, swRestore)
	} else {
		procToastShowWindow.Call(hwnd, swShow)
	}
	procToastBringWindowToTop.Call(hwnd)
	procToastSetForegroundWindow.Call(hwnd)
	return true
}

// toastActivationFocus reports whether this process was launched by clicking
// a Studio notification. go-toast registers this executable as the COM
// LocalServer32 for its toast-activator CLSID, and Windows starts it with
// -Embedding on the command line. The real Studio is already running, so the
// activation process restores its window and exits instead of booting a
// second instance.
func toastActivationFocus() bool {
	embedding := false
	for _, a := range os.Args[1:] {
		if a == "-Embedding" {
			embedding = true
			break
		}
	}
	if !embedding {
		return false
	}
	// Complete the COM activation handshake first: Windows removes the toast
	// from Action Center only after the LocalServer32 process registers the
	// activator class factory and Activate returns. Exiting right after
	// focusing the window used to leave the toast behind.
	activated, windowFound := notify.ServeActivation(bringMainWindowToFront)
	if activated && windowFound {
		return true // window focused; this process's job is done
	}
	if !activated && bringMainWindowToFront() {
		return true // handshake timed out, but a Studio window exists
	}
	// Studio might genuinely be closed (a stale toast); start normally then.
	return false
}

var (
	toastUser32                  = windows.NewLazySystemDLL("user32.dll")
	procToastFindWindowW         = toastUser32.NewProc("FindWindowW")
	procToastShowWindow          = toastUser32.NewProc("ShowWindow")
	procToastIsIconic            = toastUser32.NewProc("IsIconic")
	procToastBringWindowToTop    = toastUser32.NewProc("BringWindowToTop")
	procToastSetForegroundWindow = toastUser32.NewProc("SetForegroundWindow")
)

const (
	swRestore = 9
	swShow    = 5
)
