//go:build linux

package screenshot

import (
	"fmt"
	"image"
	"os"
	"sync"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xinerama"
	"github.com/jezek/xgb/xproto"
)

// Linux has two capture paths: X11 (direct, no permission) and Wayland
// (xdg-desktop-portal, user consent per capture). X11 is tried first;
// when no X server is reachable and a Wayland session is present, the
// portal path is used.
//
// One X connection is shared for the life of the process: opening and
// closing a connection per call is wasteful and can race the server
// reset that happens when the last client disconnects.

var (
	x11Mu sync.Mutex
	x11C  *xgb.Conn
)

// x11Conn returns the shared X connection, dialing on first use. A
// failed dial is not cached: the next call retries, so a server that
// starts after this process still works.
func x11Conn() (*xgb.Conn, error) {
	x11Mu.Lock()
	defer x11Mu.Unlock()
	if x11C != nil {
		return x11C, nil
	}
	c, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("screenshot: connect to X server: %w", err)
	}
	x11C = c
	return c, nil
}

func useWayland() bool {
	waylandOnce.Do(func() {
		if os.Getenv("DISPLAY") != "" {
			if _, err := x11Conn(); err == nil {
				waylandCached = false
				return
			}
		}
		waylandCached = os.Getenv("WAYLAND_DISPLAY") != ""
	})
	return waylandCached
}

var (
	waylandOnce   sync.Once
	waylandCached bool
)

func rootWindow(c *xgb.Conn) xproto.Window {
	return xproto.Setup(c).DefaultScreen(c).Root
}

var (
	xineramaOnce sync.Once
	xineramaOK   bool
)

func x11Displays(c *xgb.Conn) []image.Rectangle {
	// Xinerama gives per-monitor rectangles; fall back to the root size.
	// Extension init runs once for the shared connection.
	xineramaOnce.Do(func() { xineramaOK = xinerama.Init(c) == nil })
	if xineramaOK {
		reply, err := xinerama.QueryScreens(c).Reply()
		if err == nil && len(reply.ScreenInfo) > 0 {
			rects := make([]image.Rectangle, 0, len(reply.ScreenInfo))
			for _, s := range reply.ScreenInfo {
				rects = append(rects, image.Rect(
					int(s.XOrg), int(s.YOrg),
					int(s.XOrg)+int(s.Width), int(s.YOrg)+int(s.Height)))
			}
			return rects
		}
	}
	screen := xproto.Setup(c).DefaultScreen(c)
	return []image.Rectangle{image.Rect(0, 0, int(screen.WidthInPixels), int(screen.HeightInPixels))}
}

func numDisplays() int {
	if useWayland() {
		return 1
	}
	c, err := x11Conn()
	if err != nil {
		return 0
	}
	return len(x11Displays(c))
}

func displayBounds(i int) image.Rectangle {
	if useWayland() {
		if i == 0 {
			// The portal does not expose geometry ahead of capture;
			// bounds are known only after a capture. Report empty.
			return image.Rectangle{}
		}
		return image.Rectangle{}
	}
	c, err := x11Conn()
	if err != nil {
		return image.Rectangle{}
	}
	rects := x11Displays(c)
	if i < 0 || i >= len(rects) {
		return image.Rectangle{}
	}
	return rects[i]
}

func captureDisplay(i int) (*image.RGBA, error) {
	if useWayland() {
		if i != 0 {
			return nil, fmt.Errorf("screenshot: display %d out of range (Wayland portal captures the whole screen)", i)
		}
		return portalCapture()
	}
	b := displayBounds(i)
	if b.Empty() {
		return nil, fmt.Errorf("screenshot: display %d out of range", i)
	}
	return captureRect(b)
}

func captureRect(r image.Rectangle) (*image.RGBA, error) {
	if err := validateRect(r); err != nil {
		return nil, err
	}
	if useWayland() {
		full, err := portalCapture()
		if err != nil {
			return nil, err
		}
		return cropRGBA(full, r)
	}
	c, err := x11Conn()
	if err != nil {
		return nil, err
	}
	// GetImage outside the root window fails with BadMatch, so clip to
	// the root bounds and pad the rest with transparent black.
	screen := xproto.Setup(c).DefaultScreen(c)
	rootBounds := image.Rect(0, 0, int(screen.WidthInPixels), int(screen.HeightInPixels))
	clipped := intersect(r, rootBounds)
	if clipped.Empty() {
		return nil, fmt.Errorf("screenshot: rectangle %v outside the screen %v", r, rootBounds)
	}
	img, err := x11Capture(c, xproto.Drawable(rootWindow(c)), clipped)
	if err != nil {
		return nil, err
	}
	return padToRect(img, clipped, r)
}

func captureWindow(id uintptr) (*image.RGBA, error) {
	if useWayland() {
		return nil, ErrUnsupported
	}
	c, err := x11Conn()
	if err != nil {
		return nil, err
	}
	win := xproto.Window(id)
	geo, err := xproto.GetGeometry(c, xproto.Drawable(win)).Reply()
	if err != nil {
		return nil, fmt.Errorf("screenshot: GetGeometry for window %#x: %w", id, err)
	}
	r := image.Rect(0, 0, int(geo.Width), int(geo.Height))
	if err := validateRect(r); err != nil {
		return nil, err
	}
	return x11Capture(c, xproto.Drawable(win), r)
}

// x11Capture reads pixels from drawable d at rectangle r (drawable-local
// coordinates) using GetImage with ZPixmap. Large images are fetched in
// row bands so no single reply is huge.
func x11Capture(c *xgb.Conn, d xproto.Drawable, r image.Rectangle) (*image.RGBA, error) {
	w, h := r.Dx(), r.Dy()
	msbFirst := xproto.Setup(c).ImageByteOrder == 1 // 1 = MSBFirst

	const maxBandBytes = 4 << 20 // 4 MiB per GetImage reply
	rowsPerBand := maxBandBytes / (w * 4)
	if rowsPerBand < 1 {
		rowsPerBand = 1
	}

	img, err := newRGBA(w, h)
	if err != nil {
		return nil, err
	}
	for y0 := 0; y0 < h; y0 += rowsPerBand {
		bandH := rowsPerBand
		if y0+bandH > h {
			bandH = h - y0
		}
		reply, err := xproto.GetImage(c, xproto.ImageFormatZPixmap, d,
			int16(r.Min.X), int16(r.Min.Y+y0), uint16(w), uint16(bandH), 0xFFFFFFFF).Reply()
		if err != nil {
			return nil, fmt.Errorf("screenshot: GetImage: %w", err)
		}
		band, err := decodeXImage(reply.Data, w, bandH, int(reply.Depth), msbFirst)
		if err != nil {
			return nil, err
		}
		for y := 0; y < bandH; y++ {
			copy(img.Pix[(y0+y)*img.Stride:(y0+y)*img.Stride+w*4], band.Pix[y*band.Stride:y*band.Stride+w*4])
		}
	}
	return img, nil
}

// decodeXImage converts raw X11 ZPixmap data to RGBA. It handles the
// common 24/32-bit formats: BGRX byte order on LSBFirst servers, XRGB on
// MSBFirst servers.
func decodeXImage(data []byte, w, h, depth int, msbFirst bool) (*image.RGBA, error) {
	if depth != 24 && depth != 32 {
		return nil, fmt.Errorf("screenshot: unsupported X11 depth %d", depth)
	}
	bpp := 4 // ZPixmap at depth 24/32 is padded to 32 bits per pixel
	stride := w * bpp
	if len(data) < stride*h {
		return nil, fmt.Errorf("screenshot: short X11 image data: got %d bytes, want %d", len(data), stride*h)
	}
	img, err := newRGBA(w, h)
	if err != nil {
		return nil, err
	}
	for y := 0; y < h; y++ {
		src := data[y*stride : y*stride+w*bpp]
		dst := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := 0; x < w; x++ {
			s := src[x*bpp:]
			d := dst[x*4:]
			if msbFirst {
				d[0], d[1], d[2], d[3] = s[1], s[2], s[3], 0xFF
			} else {
				d[0], d[1], d[2], d[3] = s[2], s[1], s[0], 0xFF
			}
		}
	}
	return img, nil
}

func permission() bool { return true }

func requestPermission() error { return nil }
