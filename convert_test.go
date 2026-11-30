package screenshot

import (
	"image"
	"testing"
)

func TestSwapRB(t *testing.T) {
	pix := []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88}
	swapRB(pix)
	want := []byte{0x33, 0x22, 0x11, 0xFF, 0x77, 0x66, 0x55, 0xFF}
	for i := range want {
		if pix[i] != want[i] {
			t.Fatalf("pix[%d] = %#x, want %#x", i, pix[i], want[i])
		}
	}
}

func TestCopyBGRA(t *testing.T) {
	// 2x2 BGRA with 4 bytes of row padding (stride 12).
	src := []byte{
		1, 2, 3, 4, 5, 6, 7, 8, 0, 0, 0, 0,
		9, 10, 11, 12, 13, 14, 15, 16, 0, 0, 0, 0,
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	copyBGRA(img, src, 12)
	if got := img.RGBAAt(0, 0); got.R != 3 || got.G != 2 || got.B != 1 || got.A != 0xFF {
		t.Errorf("pixel(0,0) = %v, want {3 2 1 255}", got)
	}
	if got := img.RGBAAt(1, 1); got.R != 15 || got.G != 14 || got.B != 13 || got.A != 0xFF {
		t.Errorf("pixel(1,1) = %v, want {15 14 13 255}", got)
	}
}

func TestPadToRect(t *testing.T) {
	img := solidImage(50, 50, 255, 0, 0)
	clipped := image.Rect(25, 25, 75, 75)
	full := image.Rect(0, 0, 100, 100)
	out, err := padToRect(img, clipped, full)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.RGBAAt(30, 30); got.R != 255 {
		t.Errorf("inside = %v, want red", got)
	}
	if got := out.RGBAAt(0, 0); got.R != 0 || got.A != 0 {
		t.Errorf("outside = %v, want transparent black", got)
	}
	// No-op when clipped == full.
	same, err := padToRect(img, full, full)
	if err != nil || same != img {
		t.Errorf("padToRect(full,full) = %v, %v; want same image", same, err)
	}
}

func TestCropRGBA(t *testing.T) {
	img := solidImage(100, 100, 0, 255, 0)
	out, err := cropRGBA(img, image.Rect(10, 10, 60, 60))
	if err != nil {
		t.Fatal(err)
	}
	if out.Bounds() != image.Rect(0, 0, 50, 50) {
		t.Errorf("bounds = %v, want 50x50", out.Bounds())
	}
	if _, err := cropRGBA(img, image.Rect(200, 200, 300, 300)); err == nil {
		t.Error("expected error for rect outside image")
	}
}
