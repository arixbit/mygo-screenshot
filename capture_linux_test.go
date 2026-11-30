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

func TestDecodeXImage(t *testing.T) {
	// 2x1, LSBFirst BGRX: pixel0 = B1 G2 R3, pixel1 = B5 G6 R7.
	data := []byte{1, 2, 3, 0, 5, 6, 7, 0}
	img, err := decodeXImage(data, 2, 1, 24, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := img.RGBAAt(0, 0); got.R != 3 || got.G != 2 || got.B != 1 {
		t.Errorf("LSB pixel0 = %v, want {3 2 1}", got)
	}
	// MSBFirst XRGB: pixel0 = X R2 G3 B4.
	dataMSB := []byte{0, 2, 3, 4, 0, 6, 7, 8}
	img, err = decodeXImage(dataMSB, 2, 1, 32, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := img.RGBAAt(0, 0); got.R != 2 || got.G != 3 || got.B != 4 {
		t.Errorf("MSB pixel0 = %v, want {2 3 4}", got)
	}
	if _, err := decodeXImage(data, 2, 1, 16, false); err == nil {
		t.Error("expected error for depth 16")
	}
	if _, err := decodeXImage(data[:4], 2, 1, 24, false); err == nil {
		t.Error("expected error for short data")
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
