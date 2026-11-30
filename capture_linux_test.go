//go:build linux

package screenshot

import (
	"image"
	"os"
	"testing"
)

// TestX11Capture runs against a real X server (Xvfb in CI). It is skipped
// when DISPLAY is unset.
func TestX11Capture(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("no DISPLAY")
	}
	if useWayland() {
		t.Skip("Wayland session")
	}
	if n := NumDisplays(); n < 1 {
		t.Fatalf("NumDisplays = %d, want >= 1", n)
	}
	b := DisplayBounds(0)
	if b.Empty() {
		t.Fatal("DisplayBounds(0) is empty")
	}
	img, err := CaptureDisplay(0)
	if err != nil {
		t.Fatalf("CaptureDisplay: %v", err)
	}
	if img.Bounds() != b {
		t.Errorf("captured size %v, want %v", img.Bounds(), b)
	}
	// A small rect capture must succeed and have the requested size.
	small, err := CaptureRect(b.Intersect(b))
	if err != nil {
		t.Fatalf("CaptureRect: %v", err)
	}
	if small.Bounds().Dx() != b.Dx() || small.Bounds().Dy() != b.Dy() {
		t.Errorf("CaptureRect size = %v, want %v", small.Bounds(), b)
	}
	if !Permission() {
		t.Error("Permission() = false on X11, want true")
	}
}

func TestX11InvalidRect(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("no DISPLAY")
	}
	if _, err := CaptureRect(image.Rectangle{}); err == nil {
		t.Error("expected error for empty rect")
	}
}
