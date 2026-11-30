package screenshot

import (
	"fmt"
	"image"
)

// swapRB converts a tightly packed BGRA pixel buffer to RGBA in place,
// forcing alpha to opaque. Screen captures have no meaningful alpha.
func swapRB(pix []byte) {
	for i := 0; i+3 < len(pix); i += 4 {
		pix[i], pix[i+2] = pix[i+2], pix[i]
		pix[i+3] = 0xFF
	}
}

// copyBGRA copies a BGRA source buffer (rows of the given stride) into
// img, converting to RGBA.
func copyBGRA(img *image.RGBA, src []byte, stride int) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	for y := 0; y < h; y++ {
		srow := src[y*stride : y*stride+w*4]
		drow := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := 0; x < w; x++ {
			s := srow[x*4:]
			d := drow[x*4:]
			d[0], d[1], d[2], d[3] = s[2], s[1], s[0], 0xFF
		}
	}
}

// cropRGBA returns the sub-image of img at r (image coordinates).
func cropRGBA(img *image.RGBA, r image.Rectangle) (*image.RGBA, error) {
	inter := intersect(r, img.Bounds())
	if inter.Empty() {
		return nil, fmt.Errorf("screenshot: rectangle %v outside captured screen %v", r, img.Bounds())
	}
	out, err := newRGBA(inter.Dx(), inter.Dy())
	if err != nil {
		return nil, err
	}
	for y := 0; y < inter.Dy(); y++ {
		srcOff := img.PixOffset(inter.Min.X, inter.Min.Y+y)
		dstOff := out.PixOffset(0, y)
		copy(out.Pix[dstOff:dstOff+inter.Dx()*4], img.Pix[srcOff:srcOff+inter.Dx()*4])
	}
	return out, nil
}

// padToRect places img (captured for the clipped rectangle) into a new
// image sized for the full requested rectangle, filling the rest with
// transparent black. clipped is the part of full that img covers.
func padToRect(img *image.RGBA, clipped, full image.Rectangle) (*image.RGBA, error) {
	if clipped == full {
		return img, nil
	}
	out, err := newRGBA(full.Dx(), full.Dy())
	if err != nil {
		return nil, err
	}
	dstX := clipped.Min.X - full.Min.X
	dstY := clipped.Min.Y - full.Min.Y
	for y := 0; y < clipped.Dy(); y++ {
		srcOff := img.PixOffset(0, y)
		dstOff := out.PixOffset(dstX, dstY+y)
		copy(out.Pix[dstOff:dstOff+clipped.Dx()*4], img.Pix[srcOff:srcOff+clipped.Dx()*4])
	}
	return out, nil
}
