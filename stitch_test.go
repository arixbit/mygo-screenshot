package screenshot

import (
	"image"
	"testing"
)

func TestValidateRect(t *testing.T) {
	cases := []struct {
		r    image.Rectangle
		ok   bool
		name string
	}{
		{image.Rect(0, 0, 100, 100), true, "normal"},
		{image.Rect(-50, -50, 50, 50), true, "negative origin"},
		{image.Rect(0, 0, 0, 100), false, "zero width"},
		{image.Rect(0, 0, 100, 0), false, "zero height"},
		{image.Rectangle{Min: image.Pt(10, 10), Max: image.Pt(5, 20)}, false, "inverted"},
		{image.Rect(0, 0, maxSide+1, 10), false, "too wide"},
		{image.Rect(0, 0, 10, maxSide+1), false, "too tall"},
	}
	for _, tc := range cases {
		err := validateRect(tc.r)
		if tc.ok && err != nil {
			t.Errorf("%s: unexpected error: %v", tc.name, err)
		}
		if !tc.ok && err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
		}
	}
}

func TestPixelBounds(t *testing.T) {
	// Retina display: 1512x982 points at 2x = 3024x1964 pixels.
	d := displayInfo{OriginX: 0, OriginY: 0, PointsW: 1512, PointsH: 982, PixelsW: 3024, PixelsH: 1964}
	if got, want := d.pixelBounds(), image.Rect(0, 0, 3024, 1964); got != want {
		t.Errorf("pixelBounds = %v, want %v", got, want)
	}
	// Second display to the left (negative origin), 1x.
	d2 := displayInfo{OriginX: -1920, OriginY: 0, PointsW: 1920, PointsH: 1080, PixelsW: 1920, PixelsH: 1080}
	if got, want := d2.pixelBounds(), image.Rect(-1920, 0, 0, 1080); got != want {
		t.Errorf("pixelBounds = %v, want %v", got, want)
	}
	// Second display right of a Retina main display: origin in points
	// scales by the display's own factor (1x here).
	d3 := displayInfo{OriginX: 1512, OriginY: 0, PointsW: 1920, PointsH: 1080, PixelsW: 1920, PixelsH: 1080}
	if got, want := d3.pixelBounds(), image.Rect(1512, 0, 3432, 1080); got != want {
		t.Errorf("pixelBounds = %v, want %v", got, want)
	}
}

func solidImage(w, h int, r, g, b uint8) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = r, g, b, 0xFF
	}
	return img
}

func TestStitchRectTwoDisplays(t *testing.T) {
	displays := []displayInfo{
		{OriginX: 0, OriginY: 0, PointsW: 100, PointsH: 100, PixelsW: 100, PixelsH: 100},
		{OriginX: 100, OriginY: 0, PointsW: 100, PointsH: 100, PixelsW: 100, PixelsH: 100},
	}
	imgs := []*image.RGBA{solidImage(100, 100, 255, 0, 0), solidImage(100, 100, 0, 0, 255)}
	capture := func(i int) (*image.RGBA, error) { return imgs[i], nil }

	// Rect spanning both displays.
	out, err := stitchRect(image.Rect(50, 0, 150, 100), displays, capture)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.RGBAAt(0, 50); got.R != 255 || got.B != 0 {
		t.Errorf("left half = %v, want red", got)
	}
	if got := out.RGBAAt(99, 50); got.R != 0 || got.B != 255 {
		t.Errorf("right half = %v, want blue", got)
	}
}

func TestStitchRectNegativeOrigin(t *testing.T) {
	displays := []displayInfo{
		{OriginX: -100, OriginY: 0, PointsW: 100, PointsH: 100, PixelsW: 100, PixelsH: 100},
		{OriginX: 0, OriginY: 0, PointsW: 100, PointsH: 100, PixelsW: 100, PixelsH: 100},
	}
	imgs := []*image.RGBA{solidImage(100, 100, 0, 255, 0), solidImage(100, 100, 255, 0, 0)}
	capture := func(i int) (*image.RGBA, error) { return imgs[i], nil }

	out, err := stitchRect(image.Rect(-50, 0, 50, 100), displays, capture)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.RGBAAt(0, 50); got.G != 255 {
		t.Errorf("left half = %v, want green", got)
	}
	if got := out.RGBAAt(99, 50); got.R != 255 {
		t.Errorf("right half = %v, want red", got)
	}
}

func TestStitchRectOutsideAllDisplays(t *testing.T) {
	displays := []displayInfo{
		{OriginX: 0, OriginY: 0, PointsW: 100, PointsH: 100, PixelsW: 100, PixelsH: 100},
	}
	capture := func(i int) (*image.RGBA, error) { return solidImage(100, 100, 0, 0, 0), nil }
	if _, err := stitchRect(image.Rect(500, 500, 600, 600), displays, capture); err == nil {
		t.Error("expected error for rect outside all displays")
	}
}

func TestStitchRectSizeMismatch(t *testing.T) {
	displays := []displayInfo{
		{OriginX: 0, OriginY: 0, PointsW: 100, PointsH: 100, PixelsW: 100, PixelsH: 100},
	}
	capture := func(i int) (*image.RGBA, error) { return solidImage(50, 50, 0, 0, 0), nil }
	if _, err := stitchRect(image.Rect(0, 0, 100, 100), displays, capture); err == nil {
		t.Error("expected error for display image size mismatch")
	}
}
