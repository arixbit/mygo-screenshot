//go:build linux

package screenshot

import (
	"fmt"
	"image"
	"math"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

// On Linux, mygo.Display.Bounds are in GDK application pixels; device
// pixels are Bounds scaled by ScaleFactor.
func captureMygoDisplay(d mygo.Display) (*image.RGBA, error) {
	s := d.ScaleFactor
	if s <= 0 {
		s = 1
	}
	r := image.Rect(
		int(math.Round(float64(d.Bounds.X)*s)),
		int(math.Round(float64(d.Bounds.Y)*s)),
		int(math.Round(float64(d.Bounds.X+d.Bounds.Width)*s)),
		int(math.Round(float64(d.Bounds.Y+d.Bounds.Height)*s)),
	)
	return captureRect(r)
}

// On Linux, Window.NativeHandle is a GtkWindow*. Its X11 window id comes
// from gdk_x11_window_get_xid on the widget's GdkWindow. Not available
// on Wayland. GTK is not thread-safe, so the id lookup runs on the main
// thread; the capture itself stays on the caller's goroutine.
func captureMygoWindow(w *mygo.Window) (*image.RGBA, error) {
	if w == nil {
		return nil, fmt.Errorf("screenshot: nil window")
	}
	if useWayland() {
		return nil, ErrUnsupported
	}
	handle := w.NativeHandle()
	if handle == 0 {
		return nil, fmt.Errorf("screenshot: window has no native handle")
	}
	gtk, err := loadGTK()
	if err != nil {
		return nil, err
	}
	var xid uintptr
	mygo.RunOnMain(func() {
		if gdkWin := gtk.widgetGetWindow(handle); gdkWin != 0 {
			xid = gtk.x11WindowGetXID(gdkWin)
		}
	})
	if xid == 0 {
		return nil, fmt.Errorf("screenshot: window is not realized yet or has no X11 id")
	}
	return captureWindow(xid)
}

type gtkAPI struct {
	widgetGetWindow func(widget uintptr) uintptr
	x11WindowGetXID func(window uintptr) uintptr
}

var (
	gtkOnce sync.Once
	gtk     *gtkAPI
	gtkErr  error
)

func loadGTK() (*gtkAPI, error) {
	gtkOnce.Do(func() {
		libGTK, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			gtkErr = fmt.Errorf("screenshot: load libgtk-3: %w", err)
			return
		}
		libGDK, err := purego.Dlopen("libgdk-3.so.0", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			gtkErr = fmt.Errorf("screenshot: load libgdk-3: %w", err)
			return
		}
		g := &gtkAPI{}
		purego.RegisterLibFunc(&g.widgetGetWindow, libGTK, "gtk_widget_get_window")
		purego.RegisterLibFunc(&g.x11WindowGetXID, libGDK, "gdk_x11_window_get_xid")
		gtk = g
	})
	return gtk, gtkErr
}
