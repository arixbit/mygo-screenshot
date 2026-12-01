//go:build windows

package screenshot

import (
	"fmt"
	"image"
	"unsafe"

	"github.com/egoist/mygo"
)

var procGetMonitorInfoW = user32.NewProc("GetMonitorInfoW")

type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}

// On Windows, mygo.Display.ID is the HMONITOR. Its pixel rectangle comes
// from GetMonitorInfoW (mygo's own Bounds are in DIPs).
func captureMygoDisplay(d mygo.Display) (*image.RGBA, error) {
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	r, _, errno := procGetMonitorInfoW.Call(uintptr(d.ID), uintptr(unsafe.Pointer(&mi)))
	if r == 0 {
		return nil, fmt.Errorf("screenshot: GetMonitorInfoW failed: %w", errno)
	}
	return captureRect(image.Rect(
		int(mi.Monitor.Left), int(mi.Monitor.Top),
		int(mi.Monitor.Right), int(mi.Monitor.Bottom)))
}

// On Windows, Window.NativeHandle is the HWND.
func captureMygoWindow(w *mygo.Window) (*image.RGBA, error) {
	if w == nil {
		return nil, fmt.Errorf("screenshot: nil window")
	}
	handle := w.NativeHandle()
	if handle == 0 {
		return nil, fmt.Errorf("screenshot: window has no native handle")
	}
	return captureWindow(handle)
}
