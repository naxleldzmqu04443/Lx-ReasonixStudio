//go:build windows

package main

import (
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	clipboardFormatUnicodeText = 13
	clipboardFormatDIBV5       = 17
	globalMemoryMoveable       = 0x0002
	globalMemoryZeroInit       = 0x0040
)

var (
	user32Clipboard              = windows.NewLazySystemDLL("user32.dll")
	kernel32Clipboard            = windows.NewLazySystemDLL("kernel32.dll")
	procOpenClipboard            = user32Clipboard.NewProc("OpenClipboard")
	procCloseClipboard           = user32Clipboard.NewProc("CloseClipboard")
	procEmptyClipboard           = user32Clipboard.NewProc("EmptyClipboard")
	procSetClipboardData         = user32Clipboard.NewProc("SetClipboardData")
	procRegisterClipboardFormatW = user32Clipboard.NewProc("RegisterClipboardFormatW")
	procGlobalAlloc              = kernel32Clipboard.NewProc("GlobalAlloc")
	procGlobalLock               = kernel32Clipboard.NewProc("GlobalLock")
	procGlobalUnlock             = kernel32Clipboard.NewProc("GlobalUnlock")
	procGlobalFree               = kernel32Clipboard.NewProc("GlobalFree")
)

func copyNativeText(value string) error {
	utf16, err := windows.UTF16FromString(value)
	if err != nil {
		return err
	}
	data := unsafe.Slice((*byte)(unsafe.Pointer(&utf16[0])), len(utf16)*2)

	opened := false
	for attempt := 0; attempt < 12; attempt++ {
		if result, _, _ := procOpenClipboard.Call(0); result != 0 {
			opened = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !opened {
		return fmt.Errorf("Windows clipboard is busy")
	}
	defer procCloseClipboard.Call()
	if result, _, callErr := procEmptyClipboard.Call(); result == 0 {
		return fmt.Errorf("clear Windows clipboard: %w", callErr)
	}
	return setClipboardBytes(clipboardFormatUnicodeText, data)
}

func copyNativeImage(path string) (bool, error) {
	pngBytes, dibV5, err := clipboardImagePayloads(path)
	if err != nil {
		return false, err
	}

	opened := false
	for attempt := 0; attempt < 12; attempt++ {
		if result, _, _ := procOpenClipboard.Call(0); result != 0 {
			opened = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !opened {
		return false, fmt.Errorf("Windows clipboard is busy")
	}
	defer procCloseClipboard.Call()

	if result, _, callErr := procEmptyClipboard.Call(); result == 0 {
		return false, fmt.Errorf("clear Windows clipboard: %w", callErr)
	}
	pngName, err := windows.UTF16PtrFromString("PNG")
	if err != nil {
		return false, err
	}
	pngFormat, _, registerErr := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(pngName)))
	if pngFormat == 0 {
		return false, fmt.Errorf("register PNG clipboard format: %w", registerErr)
	}
	if err := setClipboardBytes(uint32(pngFormat), pngBytes); err != nil {
		return false, err
	}
	// PNG is the exact, lossless source representation. CF_DIBV5 is a best-effort
	// fallback for applications that only understand standard bitmap formats.
	_ = setClipboardBytes(clipboardFormatDIBV5, dibV5)
	return true, nil
}

func setClipboardBytes(format uint32, data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("clipboard format %d has no data", format)
	}
	memory, _, allocErr := procGlobalAlloc.Call(globalMemoryMoveable|globalMemoryZeroInit, uintptr(len(data)))
	if memory == 0 {
		return fmt.Errorf("allocate clipboard memory: %w", allocErr)
	}
	owned := true
	defer func() {
		if owned {
			procGlobalFree.Call(memory)
		}
	}()

	target, _, lockErr := procGlobalLock.Call(memory)
	if target == 0 {
		return fmt.Errorf("lock clipboard memory: %w", lockErr)
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(target)), len(data)), data)
	procGlobalUnlock.Call(memory)

	if result, _, setErr := procSetClipboardData.Call(uintptr(format), memory); result == 0 {
		return fmt.Errorf("publish clipboard format %d: %w", format, setErr)
	}
	owned = false // Windows owns the HGLOBAL after SetClipboardData succeeds.
	return nil
}
