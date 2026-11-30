//go:build windows

package screenshot

import (
	"fmt"
	"image"
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")

	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	procEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procPrintWindow         = user32.NewProc("PrintWindow")

	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDIBits              = gdi32.NewProc("GetDIBits")
)

const (
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79

	srccopy    = 0x00CC0020
	captureblt = 0x40000000

	pwRenderFullContent = 0x00000002

	dibRGBColors = 0
)

type rect struct {
	Left, Top, Right, Bottom int32
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// The EnumDisplayMonitors callback is created once at package level:
// Windows callback slots are a scarce, non-reclaimable resource, so
// creating one per call would eventually exhaust them. Enumeration is
// synchronous, so a mutex-guarded package slice is safe.
var (
	enumMu    sync.Mutex
	enumRects []image.Rectangle
	enumCB    = syscall.NewCallback(func(hMonitor, hdc uintptr, lprc *rect, dwData uintptr) uintptr {
		if lprc != nil {
			enumRects = append(enumRects, image.Rect(
				int(lprc.Left), int(lprc.Top), int(lprc.Right), int(lprc.Bottom)))
		}
		return 1 // continue enumeration
	})
)

// displayRects enumerates monitors via EnumDisplayMonitors.
func displayRects() []image.Rectangle {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumRects = enumRects[:0]
	r, _, _ := procEnumDisplayMonitors.Call(0, 0, enumCB, 0)
	if r == 0 || len(enumRects) == 0 {
		// Fall back to the virtual screen as a single display.
		x, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
		y, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
		w, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
		h, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
		return []image.Rectangle{image.Rect(int(int32(x)), int(int32(y)), int(int32(x))+int(int32(w)), int(int32(y))+int(int32(h)))}
	}
	out := make([]image.Rectangle, len(enumRects))
	copy(out, enumRects)
	return out
}

func numDisplays() int { return len(displayRects()) }

func displayBounds(i int) image.Rectangle {
	rects := displayRects()
	if i < 0 || i >= len(rects) {
		return image.Rectangle{}
	}
	return rects[i]
}

func captureDisplay(i int) (*image.RGBA, error) {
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
	// Clip to the virtual screen; BitBlt outside it yields garbage.
	vs := virtualScreen()
	clipped := intersect(r, vs)
	if clipped.Empty() {
		return nil, fmt.Errorf("screenshot: rectangle %v outside the virtual screen %v", r, vs)
	}
	screenDC, _, errno := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("screenshot: GetDC failed: %w", errno)
	}
	defer procReleaseDC.Call(0, screenDC)
	img, err := withBitmap(screenDC, clipped.Dx(), clipped.Dy(), func(memDC uintptr) error {
		r, _, errno := procBitBlt.Call(memDC, 0, 0, uintptr(clipped.Dx()), uintptr(clipped.Dy()), screenDC,
			uintptr(int32(clipped.Min.X)), uintptr(int32(clipped.Min.Y)), srccopy|captureblt)
		if r == 0 {
			return fmt.Errorf("screenshot: BitBlt failed: %w", errno)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return padToRect(img, clipped, r)
}

func virtualScreen() image.Rectangle {
	x, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	y, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	w, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	h, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	return image.Rect(int(int32(x)), int(int32(y)), int(int32(x))+int(int32(w)), int(int32(y))+int(int32(h)))
}

func captureWindow(id uintptr) (*image.RGBA, error) {
	var rc rect
	r, _, errno := procGetWindowRect.Call(id, uintptr(unsafe.Pointer(&rc)))
	if r == 0 {
		return nil, fmt.Errorf("screenshot: GetWindowRect failed: %w", errno)
	}
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("screenshot: window has no area (%dx%d)", w, h)
	}
	if w > maxSide || h > maxSide {
		return nil, fmt.Errorf("screenshot: window too large (%dx%d)", w, h)
	}

	screenDC, _, errno := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("screenshot: GetDC failed: %w", errno)
	}
	defer procReleaseDC.Call(0, screenDC)

	return withBitmap(screenDC, w, h, func(memDC uintptr) error {
		r, _, errno := procPrintWindow.Call(id, memDC, pwRenderFullContent)
		if r == 0 {
			return fmt.Errorf("screenshot: PrintWindow failed: %w", errno)
		}
		return nil
	})
}

// withBitmap creates a compatible DC and bitmap of w x h, runs draw into
// it, then reads the pixels back as RGBA. All GDI objects are released.
func withBitmap(screenDC uintptr, w, h int, draw func(memDC uintptr) error) (*image.RGBA, error) {
	memDC, _, errno := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("screenshot: CreateCompatibleDC failed: %w", errno)
	}
	defer procDeleteDC.Call(memDC)

	bmp, _, errno := procCreateCompatibleBitmap.Call(screenDC, uintptr(w), uintptr(h))
	if bmp == 0 {
		return nil, fmt.Errorf("screenshot: CreateCompatibleBitmap failed: %w", errno)
	}
	defer procDeleteObject.Call(bmp)

	old, _, _ := procSelectObject.Call(memDC, bmp)
	defer procSelectObject.Call(memDC, old)

	if err := draw(memDC); err != nil {
		return nil, err
	}
	return dibToRGBA(memDC, bmp, w, h)
}

// dibToRGBA reads a bitmap's pixels via GetDIBits and converts BGRA to RGBA.
func dibToRGBA(dc, bmp uintptr, w, h int) (*image.RGBA, error) {
	img, err := newRGBA(w, h)
	if err != nil {
		return nil, err
	}
	// Negative height: top-down DIB, rows in display order.
	bi := bitmapInfoHeader{
		Size:     uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		Width:    int32(w),
		Height:   -int32(h),
		Planes:   1,
		BitCount: 32,
	}
	r, _, errno := procGetDIBits.Call(dc, bmp, 0, uintptr(h),
		uintptr(unsafe.Pointer(&img.Pix[0])),
		uintptr(unsafe.Pointer(&bi)), dibRGBColors)
	if r == 0 {
		return nil, fmt.Errorf("screenshot: GetDIBits failed: %w", errno)
	}
	if int(r) != h {
		return nil, fmt.Errorf("screenshot: GetDIBits copied %d of %d scan lines", r, h)
	}
	// Windows gives BGRA; swap R and B in place.
	swapRB(img.Pix)
	return img, nil
}

func permission() bool { return true }

func requestPermission() error { return nil }
