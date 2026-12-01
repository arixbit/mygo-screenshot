//go:build darwin

package screenshot

import (
	"fmt"
	"image"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// On macOS, mygo.Display.ID is the CGDirectDisplayID.
func captureMygoDisplay(d mygo.Display) (*image.RGBA, error) {
	if !permission() {
		return nil, ErrNoPermission
	}
	return captureDisplayID(uint32(d.ID))
}

// On macOS, Window.NativeHandle is an NSWindow*; its windowNumber is
// the CGWindowID. The lookup touches a UI object, so it runs on the
// main thread; the capture itself stays on the caller's goroutine.
func captureMygoWindow(w *mygo.Window) (*image.RGBA, error) {
	if w == nil {
		return nil, fmt.Errorf("screenshot: nil window")
	}
	handle := w.NativeHandle()
	if handle == 0 {
		return nil, fmt.Errorf("screenshot: window has no native handle")
	}
	var id uintptr
	mygo.RunOnMain(func() {
		id = objc.Send[uintptr](objc.ID(handle), sel("windowNumber"))
	})
	if id == 0 {
		return nil, fmt.Errorf("screenshot: window has no window number")
	}
	return captureWindow(id)
}
