package screenshot

import (
	"fmt"
	"image"
)

// maxSide caps a single capture dimension. Real displays are far below
// this; the cap exists so a bogus rectangle fails with an error instead of
// an out-of-memory panic.
const maxSide = 32768

// validateRect checks that r has positive, sane dimensions.
func validateRect(r image.Rectangle) error {
	w, h := r.Dx(), r.Dy()
	if w <= 0 || h <= 0 {
		return fmt.Errorf("screenshot: invalid rectangle %v: width and height must be positive", r)
	}
	if w > maxSide || h > maxSide {
		return fmt.Errorf("screenshot: rectangle %v too large: side over %d pixels", r, maxSide)
	}
	return nil
}

// newRGBA allocates an image.RGBA of the given size, converting an
// allocation panic (out of memory) into an error.
func newRGBA(w, h int) (img *image.RGBA, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			img = nil
			err = fmt.Errorf("screenshot: allocate %dx%d image: %v", w, h, rec)
		}
	}()
	return image.NewRGBA(image.Rect(0, 0, w, h)), nil
}

// intersect returns the overlap of a and b, or an empty rectangle.
func intersect(a, b image.Rectangle) image.Rectangle {
	r := a.Intersect(b)
	if r.Empty() {
		return image.Rectangle{}
	}
	return r
}
