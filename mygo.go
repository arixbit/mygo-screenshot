package screenshot

import (
	"image"

	"github.com/egoist/mygo"
)

// CaptureDisplayMygo captures the display described by d, as returned by
// mygo.Screen.Displays(). The display is matched by its platform id
// (CGDirectDisplayID on macOS, HMONITOR on Windows); on Linux it is
// matched by bounds. The returned image is in physical pixels.
func CaptureDisplayMygo(d mygo.Display) (*image.RGBA, error) { return captureMygoDisplay(d) }

// CaptureWindowMygo captures the mygo window w. The window must be live.
// On macOS the window's own content is captured even when other windows
// overlap it; on X11 obscured parts may be undefined, and on Windows
// some hardware-accelerated windows may capture as black. Not available
// on Wayland.
func CaptureWindowMygo(w *mygo.Window) (*image.RGBA, error) { return captureMygoWindow(w) }
