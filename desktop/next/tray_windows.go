//go:build windows

package main

import (
	_ "embed"
	"encoding/binary"
	"runtime"
	"sync"
	"time"

	"fyne.io/systray"
)

//go:embed build/windows/appicon.ico
var trayIcon []byte

type windowsTray struct {
	shell   *App
	once    sync.Once
	mu      sync.Mutex
	started bool
	stop    chan struct{}
	active  bool
	count   int
}

func startTray(shell *App) statusIcon {
	t := &windowsTray{shell: shell}
	go func() {
		runtime.LockOSThread()
		systray.Run(t.ready, func() {})
	}()
	return t
}

func (t *windowsTray) ready() {
	systray.SetIcon(trayIcon)
	systray.SetTitle("Reasonix")
	systray.SetTooltip("Reasonix Studio")
	systray.SetOnTapped(t.shell.showWindow)
	t.mu.Lock()
	t.started = true
	active, count := t.active, t.count
	t.mu.Unlock()
	if active {
		t.setAttention(true, count)
	}
	open := systray.AddMenuItem(t.shell.say.TrayOpen, "")
	systray.AddSeparator()
	quit := systray.AddMenuItem(t.shell.say.TrayQuit, "")
	go func() {
		for {
			select {
			case _, ok := <-open.ClickedCh:
				if !ok {
					return
				}
				t.shell.showWindow()
			case _, ok := <-quit.ClickedCh:
				if !ok {
					return
				}
				t.shell.quitFromTray()
				return
			}
		}
	}()
}

// setAttention alternates the ordinary tray icon with a transparent icon. The
// Shell notification slot stays in place, so the taskbar does not reflow while
// the icon blinks. A new count restarts the pulse and updates the tooltip.
func (t *windowsTray) setAttention(active bool, count int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.active = active
	t.count = count
	if t.stop != nil {
		close(t.stop)
		t.stop = nil
	}
	if !t.started {
		return
	}
	if !active {
		systray.SetIcon(trayIcon)
		systray.SetTooltip("Reasonix Studio")
		return
	}
	stop := make(chan struct{})
	t.stop = stop
	systray.SetTooltip(completionTooltip(count))
	go blinkTrayIcon(stop)
}

func completionTooltip(count int) string {
	if count <= 1 {
		return "Reasonix Studio · 有任务已完成"
	}
	return "Reasonix Studio · 有多个任务已完成"
}

func blinkTrayIcon(stop <-chan struct{}) {
	ticker := time.NewTicker(650 * time.Millisecond)
	defer ticker.Stop()
	visible := true
	for {
		if visible {
			systray.SetIcon(trayIcon)
		} else {
			systray.SetIcon(transparentTrayIcon)
		}
		visible = !visible
		select {
		case <-stop:
			systray.SetIcon(trayIcon)
			return
		case <-ticker.C:
		}
	}
}

// Windows accepts a 32-bit DIB inside an ICO. Alpha and mask are both fully
// transparent here; using a real icon instead of removing the tray entry keeps
// neighbouring notification icons from jumping left and right during a blink.
var transparentTrayIcon = func() []byte {
	const (
		size       = 16
		pixelBytes = size * size * 4
		maskBytes  = size * 4
		imageBytes = 40 + pixelBytes + maskBytes
	)
	icon := make([]byte, 6+16+imageBytes)
	binary.LittleEndian.PutUint16(icon[2:4], 1) // icon
	binary.LittleEndian.PutUint16(icon[4:6], 1) // one image
	icon[6], icon[7] = size, size
	binary.LittleEndian.PutUint16(icon[10:12], 1)
	binary.LittleEndian.PutUint16(icon[12:14], 32)
	binary.LittleEndian.PutUint32(icon[14:18], imageBytes)
	binary.LittleEndian.PutUint32(icon[18:22], 22)
	dib := icon[22:]
	binary.LittleEndian.PutUint32(dib[0:4], 40)
	binary.LittleEndian.PutUint32(dib[4:8], size)
	binary.LittleEndian.PutUint32(dib[8:12], size*2)
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 32)
	binary.LittleEndian.PutUint32(dib[20:24], pixelBytes)
	for i := 40 + pixelBytes; i < len(dib); i++ {
		dib[i] = 0xff
	}
	return icon
}()

func (t *windowsTray) close() {
	t.once.Do(func() {
		t.mu.Lock()
		if t.stop != nil {
			close(t.stop)
			t.stop = nil
		}
		t.mu.Unlock()
		systray.Quit()
	})
}
