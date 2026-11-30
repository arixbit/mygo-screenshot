// Package screenshot captures the screen for MyGo apps: a display, a region,
// or a window, returned as an image.RGBA.
//
// Coordinates are in the virtual desktop space: origin at the top-left of
// the primary display, Y growing downward, in physical pixels. On macOS,
// capture needs the Screen Recording permission; check with Permission and
// ask with RequestPermission. Capture calls return ErrNoPermission when the
// permission is missing instead of a wallpaper-only image.
//
// The mouse cursor is not included in captures.
package screenshot

import (
	"errors"
	"image"
)

// ErrNoPermission reports that the OS has not granted screen capture
// permission (macOS Screen Recording, or a denied Wayland portal request).
var ErrNoPermission = errors.New("screenshot: screen capture permission not granted")

// ErrUnsupported reports that this platform has no capture implementation,
// or that the requested capture kind is not available on it (for example,
// window capture on Wayland).
var ErrUnsupported = errors.New("screenshot: unsupported on this platform")

// ErrNativeLibMissing reports that the precompiled native helper library
// (macOS) could not be found or loaded.
var ErrNativeLibMissing = errors.New("screenshot: native helper library missing")

// NumDisplays returns the number of active displays. It returns 0 when
// the display list cannot be determined (for example, the native helper
// library is missing on macOS, or no X server is reachable on Linux).
func NumDisplays() int { return numDisplays() }

// DisplayBounds returns the bounds of display i in virtual desktop
// coordinates. It returns an empty rectangle for an out-of-range index.
func DisplayBounds(i int) image.Rectangle { return displayBounds(i) }

// CaptureDisplay captures display i.
func CaptureDisplay(i int) (*image.RGBA, error) { return captureDisplay(i) }

// CaptureRect captures a rectangle in virtual desktop coordinates.
// The rectangle must have positive width and height.
func CaptureRect(r image.Rectangle) (*image.RGBA, error) { return captureRect(r) }

// CaptureWindow captures a single window by its platform window id
// (HWND on Windows, CGWindowID on macOS, X window id on X11).
// Not available on Wayland. On X11, parts of the window that are
// obscured by other windows may be undefined; on Windows, some
// hardware-accelerated windows may capture as black.
func CaptureWindow(id uintptr) (*image.RGBA, error) { return captureWindow(id) }

// Permission reports whether screen capture is currently allowed.
// Platforms that need no permission always return true. On Wayland it
// always returns true because consent is asked per capture by the portal.
func Permission() bool { return permission() }

// RequestPermission asks the OS for screen capture permission where that is
// possible. On macOS this shows the one-time system prompt; after a denial
// the user must enable it in System Settings. On platforms without a
// permission concept it is a no-op.
func RequestPermission() error { return requestPermission() }
