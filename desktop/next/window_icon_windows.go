//go:build windows

package main

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	imageIcon   = 1
	iconSmall   = 0
	iconBig     = 1
	lrShared    = 0x8000
	wmSetIcon   = 0x0080
	smCXIcon    = 11
	smCYIcon    = 12
	smCXSmIcon  = 49
	smCYSmIcon  = 50
	wailsIconID = 3
)

var (
	windowUser32         = windows.NewLazySystemDLL("user32.dll")
	windowKernel32       = windows.NewLazySystemDLL("kernel32.dll")
	procFindWindowW      = windowUser32.NewProc("FindWindowW")
	procGetSystemMetrics = windowUser32.NewProc("GetSystemMetrics")
	procLoadImageW       = windowUser32.NewProc("LoadImageW")
	procSendMessageW     = windowUser32.NewProc("SendMessageW")
	procSetClassLongPtrW = windowUser32.NewProc("SetClassLongPtrW")
	procGetModuleHandleW = windowKernel32.NewProc("GetModuleHandleW")
)

func applyWindowIconHandles(hwnd, small, big uintptr) {
	// Some Windows 11 taskbar configurations refresh from the registered class
	// icon rather than WM_SETICON. Keep both sources in sync.
	procSetClassLongPtrW.Call(hwnd, ^uintptr(33), small) // GCLP_HICONSM = -34
	procSetClassLongPtrW.Call(hwnd, ^uintptr(13), big)   // GCLP_HICON = -14
	procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, small)
	procSendMessageW.Call(hwnd, wmSetIcon, iconBig, big)
}

// applyWindowIcon supplies both native icon sizes. Wails sets only ICON_SMALL;
// the Windows taskbar normally asks for ICON_BIG and otherwise rescales the
// small handle, which made the running app differ from Explorer and NSIS even
// though every one of them read the same ICO resource.
func applyWindowIcon() error {
	className, err := windows.UTF16PtrFromString(reasonixWindowClass)
	if err != nil {
		return err
	}
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(className)), 0)
	if hwnd == 0 {
		return errors.New("Reasonix Studio window was not found")
	}
	module, _, _ := procGetModuleHandleW.Call(0)
	if module == 0 {
		return errors.New("Reasonix Studio module handle was not found")
	}

	load := func(widthMetric, heightMetric int) (uintptr, error) {
		width, _, _ := procGetSystemMetrics.Call(uintptr(widthMetric))
		height, _, _ := procGetSystemMetrics.Call(uintptr(heightMetric))
		icon, _, _ := procLoadImageW.Call(module, wailsIconID, imageIcon, width, height, lrShared)
		if icon == 0 {
			return 0, errors.New("Windows icon resource 3 could not be loaded")
		}
		return icon, nil
	}
	small, err := load(smCXSmIcon, smCYSmIcon)
	if err != nil {
		return err
	}
	big, err := load(smCXIcon, smCYIcon)
	if err != nil {
		return err
	}
	applyWindowIconHandles(hwnd, small, big)
	return nil
}
