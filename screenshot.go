// Package screenshot captures the screen for MyGo apps: a display, a region,
// or a window, returned as an image.RGBA.
//
// On macOS, capture needs the Screen Recording permission; check with
// Permission and ask with RequestPermission. Capture calls return
// ErrNoPermission when the permission is missing instead of a wallpaper-only
// image.
package screenshot

import (
	"errors"
	"image"
)

// ErrNoPermission reports that the OS has not granted screen capture
// permission (macOS Screen Recording, or a denied Wayland portal request).
var ErrNoPermission = errors.New("screenshot: screen capture permission not granted")

// ErrUnsupported reports that this platform has no capture implementation.
var ErrUnsupported = errors.New("screenshot: unsupported platform")

// NumDisplays returns the number of active displays.
func NumDisplays() int { return numDisplays() }

// DisplayBounds returns the bounds of display i in the virtual desktop
// coordinate space (origin at the top-left of the primary display).
func DisplayBounds(i int) image.Rectangle { return displayBounds(i) }

// CaptureDisplay captures display i.
func CaptureDisplay(i int) (*image.RGBA, error) { return captureDisplay(i) }

// CaptureRect captures a rectangle in virtual desktop coordinates.
func CaptureRect(r image.Rectangle) (*image.RGBA, error) { return captureRect(r) }

// CaptureWindow captures a single window by its platform window id.
func CaptureWindow(id uintptr) (*image.RGBA, error) { return captureWindow(id) }

// Permission reports whether screen capture is currently allowed.
// Platforms that need no permission always return true.
func Permission() bool { return permission() }

// RequestPermission asks the OS for screen capture permission where that is
// possible. On macOS this shows the one-time system prompt; after a denial
// the user must enable it in System Settings.
func RequestPermission() error { return requestPermission() }
