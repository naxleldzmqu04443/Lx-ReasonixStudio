//go:build windows

package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	flashWStop      = 0x00000000
	flashWTray      = 0x00000002
	flashWTimerNoFG = 0x0000000c
)

var procFlashWindowEx = windowUser32.NewProc("FlashWindowEx")

type flashWindowInfo struct {
	size    uint32
	window  uintptr
	flags   uint32
	count   uint32
	timeout uint32
}

// setTaskbarUnreadCount asks Windows to highlight the existing taskbar button;
// it does not create an overlay or replace either of the application's icons.
// TIMERNOFG lets Windows stop the animation as soon as the app reaches the
// foreground, while an explicit zero also clears it when every item is read.
func setTaskbarUnreadCount(count int) error {
	hwnd, err := reasonixWindowHandle()
	if err != nil {
		return err
	}
	info := flashWindowInfo{
		size:   uint32(unsafe.Sizeof(flashWindowInfo{})),
		window: hwnd,
		flags:  taskbarFlashFlags(count),
	}
	ok, _, callErr := procFlashWindowEx.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return fmt.Errorf("flash Windows taskbar button: %w", callErr)
	}
	return nil
}

func taskbarFlashFlags(count int) uint32 {
	if count <= 0 {
		return flashWStop
	}
	return flashWTray | flashWTimerNoFG
}

func reasonixWindowHandle() (uintptr, error) {
	className, err := windows.UTF16PtrFromString(reasonixWindowClass)
	if err != nil {
		return 0, err
	}
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(className)), 0)
	if hwnd == 0 {
		return 0, fmt.Errorf("Reasonix Studio window was not found")
	}
	return hwnd, nil
}
