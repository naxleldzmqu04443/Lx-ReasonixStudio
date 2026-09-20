//go:build windows

package main

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	"golang.org/x/sys/windows"
)

const (
	previewClassStyle       = 0x0001 | 0x0002 | 0x0008 // CS_VREDRAW | CS_HREDRAW | CS_DBLCLKS
	previewWindowStyle      = 0x00CF0000               // WS_OVERLAPPEDWINDOW
	previewWindowExStyle    = 0x00040000 | 0x00080000  // WS_EX_APPWINDOW | WS_EX_LAYERED
	previewLayeredAlpha     = 0x00000002               // LWA_ALPHA
	previewShowNormal       = 5
	previewUseDefault       = 0x80000000
	previewArrowCursor      = 32512
	previewWMCreate         = 0x0001
	previewWMDestroy        = 0x0002
	previewWMSize           = 0x0005
	previewWMPaint          = 0x000F
	previewWMClose          = 0x0010
	previewWMEraseBkgnd     = 0x0014
	previewWMKeyDown        = 0x0100
	previewWMTimer          = 0x0113
	previewWMMouseMove      = 0x0200
	previewWMLButtonDown    = 0x0201
	previewWMLButtonUp      = 0x0202
	previewWMLButtonDblClk  = 0x0203
	previewWMRButtonUp      = 0x0205
	previewWMMouseWheel     = 0x020A
	previewWMAppImageLoaded = 0x8001
	previewVKescape         = 0x1B
	previewFadeTimerID      = 1
	previewFadeIntervalMS   = 16
	previewFadeSteps        = 5
	previewIDCcopyImage     = 1
	previewIDCcopyAddress   = 2
	previewMFString         = 0x0000
	previewTPMRightButton   = 0x0002
	previewTPMReturnCmd     = 0x0100
	previewDTCenter         = 0x0001
	previewDTVCenter        = 0x0004
	previewDTSingleLine     = 0x0020
	previewDTWordBreak      = 0x0010
	previewBkTransparent    = 1
	previewDIBRGBColors     = 0
	previewSRCCopy          = 0x00CC0020
	previewStretchHalftone  = 4
	previewDwmDarkMode      = 20
	previewBackgroundR      = 18
	previewBackgroundG      = 20
	previewBackgroundB      = 24
	previewBackgroundAlpha  = 255
)

type previewPoint struct {
	X int32
	Y int32
}

type previewRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type previewMSG struct {
	HWnd     uintptr
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Point    previewPoint
	LPrivate uint32
}

type previewPaint struct {
	HDC       uintptr
	Erase     int32
	Paint     previewRect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

type previewWndClassEx struct {
	Size        uint32
	Style       uint32
	WndProc     uintptr
	ClassExtra  int32
	WindowExtra int32
	Instance    uintptr
	Icon        uintptr
	Cursor      uintptr
	Background  uintptr
	MenuName    *uint16
	ClassName   *uint16
	IconSmall   uintptr
}

type previewBitmapInfoHeader struct {
	Size            uint32
	Width           int32
	Height          int32
	Planes          uint16
	BitCount        uint16
	Compression     uint32
	SizeImage       uint32
	XPixelsPerM     int32
	YPixelsPerM     int32
	ColorsUsed      uint32
	ColorsImportant uint32
}

type previewBitmapInfo struct {
	Header previewBitmapInfoHeader
	Colors [1]uint32
}

type nativePreviewWindow struct {
	path  string
	title string
	hwnd  uintptr

	mu      sync.RWMutex
	pixels  []byte
	width   int
	height  int
	loadErr string

	zoom     float64
	panX     float64
	panY     float64
	dragging bool
	lastX    int32
	lastY    int32
	fadeStep int
	closed   atomic.Bool
}

var (
	previewUser32 = windows.NewLazySystemDLL("user32.dll")
	previewGDI32  = windows.NewLazySystemDLL("gdi32.dll")
	previewDWMAPI = windows.NewLazySystemDLL("dwmapi.dll")

	procPreviewRegisterClassExW   = previewUser32.NewProc("RegisterClassExW")
	procPreviewCreateWindowExW    = previewUser32.NewProc("CreateWindowExW")
	procPreviewDefWindowProcW     = previewUser32.NewProc("DefWindowProcW")
	procPreviewDestroyWindow      = previewUser32.NewProc("DestroyWindow")
	procPreviewShowWindow         = previewUser32.NewProc("ShowWindow")
	procPreviewUpdateWindow       = previewUser32.NewProc("UpdateWindow")
	procPreviewBringWindowToTop   = previewUser32.NewProc("BringWindowToTop")
	procPreviewSetForeground      = previewUser32.NewProc("SetForegroundWindow")
	procPreviewSetActiveWindow    = previewUser32.NewProc("SetActiveWindow")
	procPreviewSetLayeredAttrs    = previewUser32.NewProc("SetLayeredWindowAttributes")
	procPreviewSetTimer           = previewUser32.NewProc("SetTimer")
	procPreviewKillTimer          = previewUser32.NewProc("KillTimer")
	procPreviewGetMessageW        = previewUser32.NewProc("GetMessageW")
	procPreviewTranslateMessage   = previewUser32.NewProc("TranslateMessage")
	procPreviewDispatchMessageW   = previewUser32.NewProc("DispatchMessageW")
	procPreviewPostQuitMessage    = previewUser32.NewProc("PostQuitMessage")
	procPreviewPostMessageW       = previewUser32.NewProc("PostMessageW")
	procPreviewInvalidateRect     = previewUser32.NewProc("InvalidateRect")
	procPreviewBeginPaint         = previewUser32.NewProc("BeginPaint")
	procPreviewEndPaint           = previewUser32.NewProc("EndPaint")
	procPreviewGetClientRect      = previewUser32.NewProc("GetClientRect")
	procPreviewFillRect           = previewUser32.NewProc("FillRect")
	procPreviewLoadCursorW        = previewUser32.NewProc("LoadCursorW")
	procPreviewSetCapture         = previewUser32.NewProc("SetCapture")
	procPreviewReleaseCapture     = previewUser32.NewProc("ReleaseCapture")
	procPreviewCreatePopupMenu    = previewUser32.NewProc("CreatePopupMenu")
	procPreviewAppendMenuW        = previewUser32.NewProc("AppendMenuW")
	procPreviewTrackPopupMenu     = previewUser32.NewProc("TrackPopupMenu")
	procPreviewDestroyMenu        = previewUser32.NewProc("DestroyMenu")
	procPreviewClientToScreen     = previewUser32.NewProc("ClientToScreen")
	procPreviewSetBkMode          = previewGDI32.NewProc("SetBkMode")
	procPreviewSetTextColor       = previewGDI32.NewProc("SetTextColor")
	procPreviewCreateSolidBrush   = previewGDI32.NewProc("CreateSolidBrush")
	procPreviewCreateCompatibleDC = previewGDI32.NewProc("CreateCompatibleDC")
	procPreviewCreateDIBSection   = previewGDI32.NewProc("CreateDIBSection")
	procPreviewSelectObject       = previewGDI32.NewProc("SelectObject")
	procPreviewBitBlt             = previewGDI32.NewProc("BitBlt")
	procPreviewDeleteDC           = previewGDI32.NewProc("DeleteDC")
	procPreviewDeleteObject       = previewGDI32.NewProc("DeleteObject")
	procPreviewSetStretchMode     = previewGDI32.NewProc("SetStretchBltMode")
	procPreviewStretchDIBits      = previewGDI32.NewProc("StretchDIBits")
	procPreviewDrawTextW          = previewUser32.NewProc("DrawTextW")
	procPreviewDwmSetAttribute    = previewDWMAPI.NewProc("DwmSetWindowAttribute")

	previewClassOnce  sync.Once
	previewClassErr   error
	previewClassName  *uint16
	previewWndProc    uintptr
	previewClassBrush uintptr
	previewWindows    sync.Map // HWND -> *nativePreviewWindow
	previewCascade    atomic.Uint32
)

// openNativeImagePreview creates a real top-level window inside ReasonixStudio.
// Each preview has its own locked UI thread and message pump, while image
// decoding happens in the background so opening the window never waits for a
// PowerShell process, WPF startup, or a large image decode.
func openNativeImagePreview(path, title string) (bool, error) {
	if _, err := os.Stat(path); err != nil {
		return false, err
	}
	ready := make(chan error, 1)
	go runNativeImagePreview(path, title, ready)
	if err := <-ready; err != nil {
		return false, err
	}
	return true, nil
}

func ensurePreviewWindowClass() error {
	previewClassOnce.Do(func() {
		previewClassName, previewClassErr = windows.UTF16PtrFromString("ReasonixStudioImagePreview")
		if previewClassErr != nil {
			return
		}
		instance, _, callErr := procGetModuleHandleW.Call(0)
		if instance == 0 {
			previewClassErr = fmt.Errorf("get Reasonix module handle: %w", callErr)
			return
		}
		cursor, _, _ := procPreviewLoadCursorW.Call(0, previewArrowCursor)
		previewClassBrush, _, callErr = procPreviewCreateSolidBrush.Call(previewColor(previewBackgroundR, previewBackgroundG, previewBackgroundB))
		if previewClassBrush == 0 {
			previewClassErr = fmt.Errorf("create image preview background brush: %w", callErr)
			return
		}
		previewWndProc = syscall.NewCallback(nativePreviewWndProc)
		class := previewWndClassEx{
			Size:       uint32(unsafe.Sizeof(previewWndClassEx{})),
			Style:      previewClassStyle,
			WndProc:    previewWndProc,
			Instance:   instance,
			Cursor:     cursor,
			Background: previewClassBrush,
			ClassName:  previewClassName,
		}
		if atom, _, registerErr := procPreviewRegisterClassExW.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
			previewClassErr = fmt.Errorf("register image preview window: %w", registerErr)
		}
	})
	return previewClassErr
}

func runNativeImagePreview(path, title string, ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := ensurePreviewWindowClass(); err != nil {
		ready <- err
		return
	}
	instance, _, callErr := procGetModuleHandleW.Call(0)
	if instance == 0 {
		ready <- fmt.Errorf("get Reasonix module handle: %w", callErr)
		return
	}
	windowTitle, err := windows.UTF16PtrFromString(title)
	if err != nil {
		ready <- err
		return
	}
	screenW, _, _ := procGetSystemMetrics.Call(0)
	screenH, _, _ := procGetSystemMetrics.Call(1)
	const width, height = 900, 650
	step := int(previewCascade.Add(1)-1) % 7
	x := max(12, (int(screenW)-width)/2+step*24-72)
	y := max(12, (int(screenH)-height)/2+step*20-40)
	hwnd, _, createErr := procPreviewCreateWindowExW.Call(
		previewWindowExStyle,
		uintptr(unsafe.Pointer(previewClassName)),
		uintptr(unsafe.Pointer(windowTitle)),
		previewWindowStyle,
		uintptr(x), uintptr(y), width, height,
		0, 0, instance, 0,
	)
	if hwnd == 0 {
		ready <- fmt.Errorf("create image preview window: %w", createErr)
		return
	}

	state := &nativePreviewWindow{path: path, title: title, hwnd: hwnd, zoom: 1}
	previewWindows.Store(hwnd, state)
	applyPreviewWindowAppearance(hwnd)
	// A layered window starts fully invisible. Show it so Windows creates the
	// real client surface, synchronously paint that surface dark, then reveal it
	// at full opacity. Painting a hidden window did not guarantee that DWM had a
	// frame ready and could expose its default white backing for one refresh.
	procPreviewSetLayeredAttrs.Call(hwnd, 0, 0, previewLayeredAlpha)
	procPreviewShowWindow.Call(hwnd, previewShowNormal)
	procPreviewInvalidateRect.Call(hwnd, 0, 1)
	procPreviewUpdateWindow.Call(hwnd)
	// This is a one-time activation, not an owner/topmost relationship. The
	// preview opens above the Studio window that launched it, then remains a
	// normal independent window so clicking Studio can move focus back without
	// closing the preview or leaving it pinned over the application.
	procPreviewBringWindowToTop.Call(hwnd)
	procPreviewSetForeground.Call(hwnd)
	procPreviewSetActiveWindow.Call(hwnd)
	// Fade the fully-painted window in over five compositor-only frames. The
	// timer runs on this window's UI thread, so no sleep can stall its message
	// pump or the main Studio window.
	if timer, _, _ := procPreviewSetTimer.Call(hwnd, previewFadeTimerID, previewFadeIntervalMS, 0); timer == 0 {
		procPreviewSetLayeredAttrs.Call(hwnd, 0, 255, previewLayeredAlpha)
	}
	ready <- nil

	go state.load()
	var message previewMSG
	for {
		result, _, _ := procPreviewGetMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(result) <= 0 {
			break
		}
		procPreviewTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
		procPreviewDispatchMessageW.Call(uintptr(unsafe.Pointer(&message)))
	}
}

func applyPreviewWindowAppearance(hwnd uintptr) {
	dark := int32(1)
	procPreviewDwmSetAttribute.Call(hwnd, previewDwmDarkMode, uintptr(unsafe.Pointer(&dark)), unsafe.Sizeof(dark))

	module, _, _ := procGetModuleHandleW.Call(0)
	if module == 0 {
		return
	}
	load := func(widthMetric, heightMetric int) uintptr {
		width, _, _ := procGetSystemMetrics.Call(uintptr(widthMetric))
		height, _, _ := procGetSystemMetrics.Call(uintptr(heightMetric))
		icon, _, _ := procLoadImageW.Call(module, wailsIconID, imageIcon, width, height, lrShared)
		return icon
	}
	small := load(smCXSmIcon, smCYSmIcon)
	big := load(smCXIcon, smCYIcon)
	if small != 0 && big != 0 {
		applyWindowIconHandles(hwnd, small, big)
	}
}

func (window *nativePreviewWindow) load() {
	pixels, width, height, err := decodePreviewImage(window.path)
	window.mu.Lock()
	if err != nil {
		window.loadErr = err.Error()
	} else {
		window.pixels = pixels
		window.width = width
		window.height = height
	}
	window.mu.Unlock()
	if !window.closed.Load() {
		procPreviewPostMessageW.Call(window.hwnd, previewWMAppImageLoaded, 0, 0)
	}
}

func decodePreviewImage(path string) ([]byte, int, int, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, 0, err
	}
	defer file.Close()
	source, _, err := image.Decode(file)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("decode image: %w", err)
	}
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 || int64(width)*int64(height) > 100_000_000 {
		return nil, 0, 0, fmt.Errorf("image dimensions are too large: %dx%d", width, height)
	}
	nrgba := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(nrgba, nrgba.Bounds(), source, bounds.Min, draw.Src)
	pixels := make([]byte, width*height*4)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			sourceOffset := y*nrgba.Stride + x*4
			targetOffset := (y*width + x) * 4
			alpha := int(nrgba.Pix[sourceOffset+3])
			pixels[targetOffset+0] = compositePreviewChannel(nrgba.Pix[sourceOffset+2], previewBackgroundB, alpha)
			pixels[targetOffset+1] = compositePreviewChannel(nrgba.Pix[sourceOffset+1], previewBackgroundG, alpha)
			pixels[targetOffset+2] = compositePreviewChannel(nrgba.Pix[sourceOffset+0], previewBackgroundR, alpha)
			pixels[targetOffset+3] = 0xff
		}
	}
	return pixels, width, height, nil
}

func compositePreviewChannel(foreground byte, background, alpha int) byte {
	return byte((int(foreground)*alpha + background*(255-alpha) + 127) / 255)
}

func nativePreviewWndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	value, found := previewWindows.Load(hwnd)
	if !found {
		result, _, _ := procPreviewDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
		return result
	}
	window := value.(*nativePreviewWindow)

	switch message {
	case previewWMCreate:
		return 0
	case previewWMClose:
		procPreviewDestroyWindow.Call(hwnd)
		return 0
	case previewWMDestroy:
		window.closed.Store(true)
		procPreviewKillTimer.Call(hwnd, previewFadeTimerID)
		previewWindows.Delete(hwnd)
		procPreviewPostQuitMessage.Call(0)
		return 0
	case previewWMEraseBkgnd:
		// Returning 1 without drawing left the newly-created DWM client surface
		// untouched, which is white. Always make the erase itself a dark frame;
		// WM_PAINT will replace it atomically with the buffered image frame.
		if wParam != 0 && previewClassBrush != 0 {
			var rect previewRect
			procPreviewGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
			procPreviewFillRect.Call(wParam, uintptr(unsafe.Pointer(&rect)), previewClassBrush)
			return 1
		}
		return 0
	case previewWMPaint:
		window.paint()
		return 0
	case previewWMTimer:
		if wParam != previewFadeTimerID {
			break
		}
		window.fadeStep++
		progress := math.Min(1, float64(window.fadeStep)/previewFadeSteps)
		// Smoothstep starts and ends gently, avoiding both a hard pop and a
		// sluggish tail at the end of the roughly 80 ms reveal.
		eased := progress * progress * (3 - 2*progress)
		alpha := uintptr(math.Round(255 * eased))
		procPreviewSetLayeredAttrs.Call(hwnd, 0, alpha, previewLayeredAlpha)
		if window.fadeStep >= previewFadeSteps {
			procPreviewKillTimer.Call(hwnd, previewFadeTimerID)
			procPreviewSetLayeredAttrs.Call(hwnd, 0, 255, previewLayeredAlpha)
		}
		return 0
	case previewWMSize, previewWMAppImageLoaded:
		window.clampPan()
		procPreviewInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case previewWMMouseWheel:
		delta := int16(uint16(wParam >> 16))
		if delta > 0 {
			window.zoom = math.Min(8, window.zoom*1.18)
		} else {
			window.zoom = math.Max(.25, window.zoom/1.18)
		}
		window.clampPan()
		procPreviewInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case previewWMLButtonDown:
		window.dragging = true
		window.lastX, window.lastY = previewMousePoint(lParam)
		procPreviewSetCapture.Call(hwnd)
		return 0
	case previewWMMouseMove:
		if window.dragging {
			x, y := previewMousePoint(lParam)
			window.panX += float64(x - window.lastX)
			window.panY += float64(y - window.lastY)
			window.lastX, window.lastY = x, y
			window.clampPan()
			procPreviewInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case previewWMLButtonUp:
		window.dragging = false
		procPreviewReleaseCapture.Call()
		return 0
	case previewWMLButtonDblClk:
		window.zoom, window.panX, window.panY = 1, 0, 0
		procPreviewInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case previewWMRButtonUp:
		window.showMenu(lParam)
		return 0
	case previewWMKeyDown:
		if wParam == previewVKescape {
			procPreviewDestroyWindow.Call(hwnd)
			return 0
		}
	}
	result, _, _ := procPreviewDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return result
}

func previewMousePoint(lParam uintptr) (int32, int32) {
	return int32(int16(uint16(lParam))), int32(int16(uint16(lParam >> 16)))
}

func (window *nativePreviewWindow) clientSize() (int, int) {
	var rect previewRect
	procPreviewGetClientRect.Call(window.hwnd, uintptr(unsafe.Pointer(&rect)))
	return max(1, int(rect.Right-rect.Left)), max(1, int(rect.Bottom-rect.Top))
}

func (window *nativePreviewWindow) clampPan() {
	window.mu.RLock()
	width, height := window.width, window.height
	window.mu.RUnlock()
	if width <= 0 || height <= 0 {
		window.panX, window.panY = 0, 0
		return
	}
	clientW, clientH := window.clientSize()
	fit := math.Min(float64(clientW)/float64(width), float64(clientH)/float64(height))
	scale := fit * window.zoom
	maxX := math.Max(0, (float64(width)*scale-float64(clientW))/2)
	maxY := math.Max(0, (float64(height)*scale-float64(clientH))/2)
	window.panX = math.Max(-maxX, math.Min(maxX, window.panX))
	window.panY = math.Max(-maxY, math.Min(maxY, window.panY))
}

func (window *nativePreviewWindow) paint() {
	var paint previewPaint
	hdc, _, _ := procPreviewBeginPaint.Call(window.hwnd, uintptr(unsafe.Pointer(&paint)))
	if hdc == 0 {
		return
	}
	defer procPreviewEndPaint.Call(window.hwnd, uintptr(unsafe.Pointer(&paint)))

	var rect previewRect
	procPreviewGetClientRect.Call(window.hwnd, uintptr(unsafe.Pointer(&rect)))
	clientW, clientH := int(rect.Right-rect.Left), int(rect.Bottom-rect.Top)
	if clientW <= 0 || clientH <= 0 {
		return
	}

	// Compose one opaque BGRA frame off-screen. A single BitBlt avoids
	// intermediate clear/image frames while dragging and zooming.
	drawDC := hdc
	bufferDC, _, _ := procPreviewCreateCompatibleDC.Call(hdc)
	bufferBitmap := uintptr(0)
	oldBitmap := uintptr(0)
	bufferBits := uintptr(0)
	if bufferDC != 0 {
		bufferInfo := previewBitmapInfo{Header: previewBitmapInfoHeader{
			Size:  uint32(unsafe.Sizeof(previewBitmapInfoHeader{})),
			Width: int32(clientW), Height: -int32(clientH), Planes: 1, BitCount: 32,
			SizeImage: uint32(clientW * clientH * 4),
		}}
		bufferBitmap, _, _ = procPreviewCreateDIBSection.Call(
			hdc, uintptr(unsafe.Pointer(&bufferInfo)), previewDIBRGBColors,
			uintptr(unsafe.Pointer(&bufferBits)), 0, 0,
		)
		if bufferBitmap != 0 && bufferBits != 0 {
			oldBitmap, _, _ = procPreviewSelectObject.Call(bufferDC, bufferBitmap)
			drawDC = bufferDC
			frame := unsafe.Slice((*byte)(unsafe.Pointer(bufferBits)), clientW*clientH*4)
			for offset := 0; offset < len(frame); offset += 4 {
				frame[offset+0] = previewBackgroundB
				frame[offset+1] = previewBackgroundG
				frame[offset+2] = previewBackgroundR
				frame[offset+3] = previewBackgroundAlpha
			}
		}
	}
	if drawDC != hdc {
		defer func() {
			procPreviewBitBlt.Call(hdc, 0, 0, uintptr(clientW), uintptr(clientH), drawDC, 0, 0, previewSRCCopy)
			procPreviewSelectObject.Call(bufferDC, oldBitmap)
			procPreviewDeleteObject.Call(bufferBitmap)
			procPreviewDeleteDC.Call(bufferDC)
		}()
	} else {
		if bufferDC != 0 {
			procPreviewDeleteDC.Call(bufferDC)
		}
		brush, _, _ := procPreviewCreateSolidBrush.Call(previewColor(previewBackgroundR, previewBackgroundG, previewBackgroundB))
		if brush != 0 {
			procPreviewFillRect.Call(drawDC, uintptr(unsafe.Pointer(&rect)), brush)
			procPreviewDeleteObject.Call(brush)
		}
	}

	window.mu.RLock()
	pixels := window.pixels
	width, height := window.width, window.height
	loadErr := window.loadErr
	window.mu.RUnlock()
	if len(pixels) == 0 || width <= 0 || height <= 0 {
		text := "正在加载图片…"
		color := previewColor(185, 191, 201)
		if loadErr != "" {
			text = loadErr
			color = previewColor(244, 118, 118)
		}
		drawPreviewText(drawDC, &rect, text, color, loadErr != "")
		return
	}

	fit := math.Min(float64(clientW)/float64(width), float64(clientH)/float64(height))
	scale := fit * window.zoom
	drawW := max(1, int(math.Round(float64(width)*scale)))
	drawH := max(1, int(math.Round(float64(height)*scale)))
	x := (clientW-drawW)/2 + int(math.Round(window.panX))
	y := (clientH-drawH)/2 + int(math.Round(window.panY))
	info := previewBitmapInfo{Header: previewBitmapInfoHeader{
		Size:  uint32(unsafe.Sizeof(previewBitmapInfoHeader{})),
		Width: int32(width), Height: -int32(height), Planes: 1, BitCount: 32,
		SizeImage: uint32(len(pixels)),
	}}
	procPreviewSetStretchMode.Call(drawDC, previewStretchHalftone)
	procPreviewStretchDIBits.Call(
		drawDC, uintptr(x), uintptr(y), uintptr(drawW), uintptr(drawH),
		0, 0, uintptr(width), uintptr(height),
		uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&info)),
		previewDIBRGBColors, previewSRCCopy,
	)
	runtime.KeepAlive(pixels)
}

func drawPreviewText(hdc uintptr, rect *previewRect, text string, color uintptr, wrap bool) {
	value, err := windows.UTF16FromString(text)
	if err != nil || len(value) == 0 {
		return
	}
	procPreviewSetBkMode.Call(hdc, previewBkTransparent)
	procPreviewSetTextColor.Call(hdc, color)
	flags := uintptr(previewDTCenter | previewDTVCenter | previewDTSingleLine)
	if wrap {
		flags = previewDTCenter | previewDTVCenter | previewDTWordBreak
		rect.Left += 32
		rect.Right -= 32
	}
	procPreviewDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)-1), uintptr(unsafe.Pointer(rect)), flags)
}

func (window *nativePreviewWindow) showMenu(lParam uintptr) {
	menu, _, _ := procPreviewCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procPreviewDestroyMenu.Call(menu)
	copyImage, _ := windows.UTF16PtrFromString("复制图片")
	copyAddress, _ := windows.UTF16PtrFromString("复制图片地址")
	procPreviewAppendMenuW.Call(menu, previewMFString, previewIDCcopyImage, uintptr(unsafe.Pointer(copyImage)))
	procPreviewAppendMenuW.Call(menu, previewMFString, previewIDCcopyAddress, uintptr(unsafe.Pointer(copyAddress)))
	x, y := previewMousePoint(lParam)
	point := previewPoint{X: x, Y: y}
	procPreviewClientToScreen.Call(window.hwnd, uintptr(unsafe.Pointer(&point)))
	command, _, _ := procPreviewTrackPopupMenu.Call(
		menu, previewTPMRightButton|previewTPMReturnCmd,
		uintptr(point.X), uintptr(point.Y), 0, window.hwnd, 0,
	)
	switch command {
	case previewIDCcopyImage:
		_, _ = copyNativeImage(window.path)
	case previewIDCcopyAddress:
		_ = copyNativeText(window.path)
	}
}

func previewColor(red, green, blue int) uintptr {
	return uintptr(red | green<<8 | blue<<16)
}
