package screenshot

import (
	"fmt"
	"image"
)

// displayInfo describes one display in both point space (the OS layout
// space, e.g. macOS Quartz points) and pixel space (physical pixels).
// Origin is in points; the pixel origin is derived by scaling.
type displayInfo struct {
	OriginX, OriginY int // points, top-left origin, Y down
	PointsW, PointsH int
	PixelsW, PixelsH int
}

// scale returns the pixel-per-point factor for this display.
func (d displayInfo) scale() float64 {
	if d.PointsW == 0 {
		return 1
	}
	return float64(d.PixelsW) / float64(d.PointsW)
}

// pixelBounds returns the display bounds in virtual-desktop pixel space.
// The origin is scaled by this display's own factor, which is exact for
// single-display and uniform-scale setups. In mixed-scale multi-display
// layouts the origin can be off; v1 documents this limitation.
func (d displayInfo) pixelBounds() image.Rectangle {
	s := d.scale()
	x := int(float64(d.OriginX) * s)
	y := int(float64(d.OriginY) * s)
	return image.Rect(x, y, x+d.PixelsW, y+d.PixelsH)
}

// stitchRect builds the image for rectangle r (virtual-desktop pixel
// space) by capturing each intersecting display through captureDisplayFn
// and copying the overlapping regions into place. Areas of r not covered
// by any display stay transparent black.
func stitchRect(r image.Rectangle, displays []displayInfo, captureDisplayFn func(i int) (*image.RGBA, error)) (*image.RGBA, error) {
	if err := validateRect(r); err != nil {
		return nil, err
	}
	out, err := newRGBA(r.Dx(), r.Dy())
	if err != nil {
		return nil, err
	}
	covered := false
	for i, d := range displays {
		db := d.pixelBounds()
		inter := intersect(r, db)
		if inter.Empty() {
			continue
		}
		img, err := captureDisplayFn(i)
		if err != nil {
			return nil, fmt.Errorf("screenshot: capture display %d: %w", i, err)
		}
		if img.Bounds().Dx() != d.PixelsW || img.Bounds().Dy() != d.PixelsH {
			return nil, fmt.Errorf("screenshot: display %d image is %dx%d, want %dx%d",
				i, img.Bounds().Dx(), img.Bounds().Dy(), d.PixelsW, d.PixelsH)
		}
		// Copy the intersection: source offset within the display image,
		// destination offset within the output.
		srcX := inter.Min.X - db.Min.X
		srcY := inter.Min.Y - db.Min.Y
		dstX := inter.Min.X - r.Min.X
		dstY := inter.Min.Y - r.Min.Y
		for y := 0; y < inter.Dy(); y++ {
			srcOff := img.PixOffset(srcX, srcY+y)
			dstOff := out.PixOffset(dstX, dstY+y)
			copy(out.Pix[dstOff:dstOff+inter.Dx()*4], img.Pix[srcOff:srcOff+inter.Dx()*4])
		}
		covered = true
	}
	if !covered {
		return nil, fmt.Errorf("screenshot: rectangle %v does not intersect any display", r)
	}
	return out, nil
}
