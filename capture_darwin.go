//go:build darwin

package screenshot

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// macOS capture is pure Go: CoreGraphics is called through purego and
// ScreenCaptureKit through the Objective-C runtime (purego/objc blocks),
// so there is no cgo and no prebuilt helper library.
//
// Capture paths:
//   - macOS 14+: ScreenCaptureKit (SCScreenshotManager).
//   - macOS 13: legacy CGDisplayCreateImage / CGWindowListCreateImage,
//     resolved at runtime (the declarations were obsoleted in the macOS
//     15 SDK, but the symbols still exist on 13).
//
// Permission: macOS Screen Recording (TCC), via
// CGPreflightScreenCaptureAccess / CGRequestScreenCaptureAccess.
//
// Pixels are converted to sRGB (the bitmap context uses the sRGB color
// space, and the ScreenCaptureKit configuration asks for sRGB output),
// so wide-gamut (P3) displays do not leak display-space values into the
// returned image.RGBA.

type cgPoint struct{ X, Y float64 }
type cgSize struct{ Width, Height float64 }
type cgRect struct {
	Origin cgPoint
	Size   cgSize
}

var cgRectNull = cgRect{Origin: cgPoint{math.Inf(1), math.Inf(1)}}

const (
	cgWindowListOptionIncludingWindow = 1 << 3
	cgWindowImageBoundsIgnoreFraming  = 1 << 0

	// kCGImageAlphaPremultipliedFirst | kCGBitmapByteOrder32Little:
	// BGRA byte order in memory.
	cgBitmapInfoBGRA = 2 | (2 << 12)
)

type darwinAPI struct {
	preflightAccess func() bool
	requestAccess   func() bool

	getActiveDisplayList func(max uint32, ids *uint32, count *uint32) int32
	displayBounds        func(id uint32) cgRect
	displayPixelsWide    func(id uint32) uintptr
	displayPixelsHigh    func(id uint32) uintptr

	displayCopyDisplayMode    func(id uint32) uintptr
	displayModeGetPixelWidth  func(mode uintptr) uintptr
	displayModeGetPixelHeight func(mode uintptr) uintptr
	displayModeRelease        func(mode uintptr)

	displayCreateImage    func(id uint32) uintptr // may be nil
	windowListCreateImage func(rect cgRect, option, windowID, imageOption uint32) uintptr

	imageGetWidth  func(img uintptr) uintptr
	imageGetHeight func(img uintptr) uintptr

	colorSpaceCreateWithName func(name uintptr) uintptr
	bitmapContextCreate      func(data *byte, w, h, bitsPerComponent, bytesPerRow uintptr, space uintptr, info uint32) uintptr
	contextDrawImage         func(ctx uintptr, rect cgRect, img uintptr)

	cfRetain  func(p uintptr) uintptr
	cfRelease func(p uintptr)

	cfStringCreateWithCString func(alloc uintptr, cStr *byte, encoding uint32) uintptr

	poolPush func() uintptr
	poolPop  func(pool uintptr)

	msgRect func(obj objc.ID, sel objc.SEL) cgRect

	srgbName uintptr // kCGColorSpaceSRGB (CFStringRef)
	hasSCK   bool    // SCScreenshotManager class present (macOS 14+)
}

var (
	darwinOnce sync.Once
	darwin     *darwinAPI
	darwinErr  error
)

func loadDarwin() (*darwinAPI, error) {
	darwinOnce.Do(func() {
		darwin, darwinErr = loadDarwinOnce()
	})
	return darwin, darwinErr
}

func loadDarwinOnce() (*darwinAPI, error) {
	dlopen := func(path string) (uintptr, error) {
		h, err := purego.Dlopen(path, purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			return 0, fmt.Errorf("screenshot: load %s: %w", path, err)
		}
		return h, nil
	}
	libObjC, err := dlopen("/usr/lib/libobjc.A.dylib")
	if err != nil {
		return nil, err
	}
	libCG, err := dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
	if err != nil {
		return nil, err
	}
	libCF, err := dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
	if err != nil {
		return nil, err
	}
	if _, err := dlopen("/System/Library/Frameworks/Foundation.framework/Foundation"); err != nil {
		return nil, err
	}
	// ScreenCaptureKit exists on macOS 12.3+; SCScreenshotManager on 14+.
	_, _ = purego.Dlopen("/System/Library/Frameworks/ScreenCaptureKit.framework/ScreenCaptureKit", purego.RTLD_GLOBAL|purego.RTLD_NOW)

	a := &darwinAPI{}
	purego.RegisterLibFunc(&a.preflightAccess, libCG, "CGPreflightScreenCaptureAccess")
	purego.RegisterLibFunc(&a.requestAccess, libCG, "CGRequestScreenCaptureAccess")
	purego.RegisterLibFunc(&a.getActiveDisplayList, libCG, "CGGetActiveDisplayList")
	purego.RegisterLibFunc(&a.displayBounds, libCG, "CGDisplayBounds")
	purego.RegisterLibFunc(&a.displayPixelsWide, libCG, "CGDisplayPixelsWide")
	purego.RegisterLibFunc(&a.displayPixelsHigh, libCG, "CGDisplayPixelsHigh")
	purego.RegisterLibFunc(&a.displayCopyDisplayMode, libCG, "CGDisplayCopyDisplayMode")
	purego.RegisterLibFunc(&a.displayModeGetPixelWidth, libCG, "CGDisplayModeGetPixelWidth")
	purego.RegisterLibFunc(&a.displayModeGetPixelHeight, libCG, "CGDisplayModeGetPixelHeight")
	purego.RegisterLibFunc(&a.displayModeRelease, libCG, "CGDisplayModeRelease")
	purego.RegisterLibFunc(&a.imageGetWidth, libCG, "CGImageGetWidth")
	purego.RegisterLibFunc(&a.imageGetHeight, libCG, "CGImageGetHeight")
	purego.RegisterLibFunc(&a.colorSpaceCreateWithName, libCG, "CGColorSpaceCreateWithName")
	purego.RegisterLibFunc(&a.bitmapContextCreate, libCG, "CGBitmapContextCreate")
	purego.RegisterLibFunc(&a.contextDrawImage, libCG, "CGContextDrawImage")
	purego.RegisterLibFunc(&a.cfRetain, libCF, "CFRetain")
	purego.RegisterLibFunc(&a.cfRelease, libCF, "CFRelease")
	purego.RegisterLibFunc(&a.cfStringCreateWithCString, libCF, "CFStringCreateWithCString")

	// Legacy capture entry points: present on macOS 13, not needed (and
	// possibly absent) on newer systems. Register only when resolvable;
	// RegisterLibFunc panics on a missing symbol.
	if _, err := purego.Dlsym(libCG, "CGDisplayCreateImage"); err == nil {
		purego.RegisterLibFunc(&a.displayCreateImage, libCG, "CGDisplayCreateImage")
	}
	if _, err := purego.Dlsym(libCG, "CGWindowListCreateImage"); err == nil {
		purego.RegisterLibFunc(&a.windowListCreateImage, libCG, "CGWindowListCreateImage")
	}

	// The sRGB color space name (kCGColorSpaceSRGB) as a CFString,
	// created once and kept for the process lifetime.
	const cfStringEncodingUTF8 = 0x08000100
	name := append([]byte("kCGColorSpaceSRGB"), 0)
	a.srgbName = a.cfStringCreateWithCString(0, &name[0], cfStringEncodingUTF8)
	if a.srgbName == 0 {
		return nil, fmt.Errorf("screenshot: create sRGB color space name failed")
	}

	// Autorelease pool + a typed objc_msgSend for CGRect returns
	// (objc_msgSend_stret on amd64 for structs over 16 bytes).
	poolPushAddr, err := purego.Dlsym(libObjC, "objc_autoreleasePoolPush")
	if err != nil {
		return nil, err
	}
	poolPopAddr, err := purego.Dlsym(libObjC, "objc_autoreleasePoolPop")
	if err != nil {
		return nil, err
	}
	purego.RegisterFunc(&a.poolPush, poolPushAddr)
	purego.RegisterFunc(&a.poolPop, poolPopAddr)

	msgSendAddr, err := purego.Dlsym(libObjC, "objc_msgSend")
	if err != nil {
		return nil, err
	}
	stret := msgSendAddr
	if runtime.GOARCH == "amd64" {
		stret, err = purego.Dlsym(libObjC, "objc_msgSend_stret")
		if err != nil {
			return nil, err
		}
	}
	purego.RegisterFunc(&a.msgRect, stret)

	a.hasSCK = objc.GetClass("SCScreenshotManager") != 0
	return a, nil
}

func sel(name string) objc.SEL { return objc.RegisterName(name) }

func (a *darwinAPI) withPool(fn func()) {
	pool := a.poolPush()
	defer a.poolPop(pool)
	fn()
}

func displayIDs() ([]uint32, error) {
	a, err := loadDarwin()
	if err != nil {
		return nil, err
	}
	var count uint32
	if rc := a.getActiveDisplayList(0, nil, &count); rc != 0 {
		return nil, fmt.Errorf("screenshot: CGGetActiveDisplayList failed: %d", rc)
	}
	if count == 0 {
		return nil, nil
	}
	ids := make([]uint32, count)
	if rc := a.getActiveDisplayList(count, &ids[0], &count); rc != 0 {
		return nil, fmt.Errorf("screenshot: CGGetActiveDisplayList failed: %d", rc)
	}
	return ids[:count], nil
}

// displayPixelSize returns the display's size in physical pixels.
// CGDisplayPixelsWide/High return the mode size in points, not panel
// pixels, so Retina displays would report half resolution; the display
// mode's pixel size is the true one.
func (a *darwinAPI) displayPixelSize(id uint32) (int, int) {
	if mode := a.displayCopyDisplayMode(id); mode != 0 {
		w := int(a.displayModeGetPixelWidth(mode))
		h := int(a.displayModeGetPixelHeight(mode))
		a.displayModeRelease(mode)
		if w > 0 && h > 0 {
			return w, h
		}
	}
	return int(a.displayPixelsWide(id)), int(a.displayPixelsHigh(id))
}

func displays() ([]displayInfo, error) {
	a, err := loadDarwin()
	if err != nil {
		return nil, err
	}
	ids, err := displayIDs()
	if err != nil {
		return nil, err
	}
	out := make([]displayInfo, 0, len(ids))
	for _, id := range ids {
		b := a.displayBounds(id)
		pw, ph := a.displayPixelSize(id)
		out = append(out, displayInfo{
			OriginX: int(b.Origin.X), OriginY: int(b.Origin.Y),
			PointsW: int(b.Size.Width), PointsH: int(b.Size.Height),
			PixelsW: pw, PixelsH: ph,
		})
	}
	return out, nil
}

func numDisplays() int {
	ds, err := displays()
	if err != nil {
		return 0
	}
	return len(ds)
}

func displayBounds(i int) image.Rectangle {
	ds, err := displays()
	if err != nil || i < 0 || i >= len(ds) {
		return image.Rectangle{}
	}
	return ds[i].pixelBounds()
}

func captureDisplay(i int) (*image.RGBA, error) {
	if !permission() {
		return nil, ErrNoPermission
	}
	return captureDisplayNative(i)
}

func captureDisplayNative(i int) (*image.RGBA, error) {
	ids, err := displayIDs()
	if err != nil {
		return nil, err
	}
	if i < 0 || i >= len(ids) {
		return nil, fmt.Errorf("screenshot: display %d out of range", i)
	}
	return captureDisplayID(ids[i])
}

// captureDisplayID captures one display by CGDirectDisplayID.
func captureDisplayID(id uint32) (*image.RGBA, error) {
	a, err := loadDarwin()
	if err != nil {
		return nil, err
	}
	var img uintptr
	a.withPool(func() {
		if a.hasSCK {
			img, err = a.sckCaptureDisplay(id)
		} else if a.displayCreateImage != nil {
			img = a.displayCreateImage(id)
			if img == 0 {
				err = fmt.Errorf("screenshot: CGDisplayCreateImage(%d) returned no image", id)
			}
		} else {
			err = ErrUnsupported
		}
	})
	if err != nil {
		return nil, err
	}
	defer a.cfRelease(img)
	return a.cgImageToRGBA(img)
}

func captureRect(r image.Rectangle) (*image.RGBA, error) {
	if err := validateRect(r); err != nil {
		return nil, err
	}
	if !permission() {
		return nil, ErrNoPermission
	}
	ds, err := displays()
	if err != nil {
		return nil, err
	}
	return stitchRect(r, ds, captureDisplayNative)
}

func captureWindow(id uintptr) (*image.RGBA, error) {
	a, err := loadDarwin()
	if err != nil {
		return nil, err
	}
	if !permission() {
		return nil, ErrNoPermission
	}
	var img uintptr
	a.withPool(func() {
		if a.hasSCK {
			img, err = a.sckCaptureWindow(uint32(id))
		} else if a.windowListCreateImage != nil {
			img = a.windowListCreateImage(cgRectNull, cgWindowListOptionIncludingWindow, uint32(id), cgWindowImageBoundsIgnoreFraming)
			if img == 0 {
				err = fmt.Errorf("screenshot: CGWindowListCreateImage(%d) returned no image", id)
			}
		} else {
			err = ErrUnsupported
		}
	})
	if err != nil {
		return nil, err
	}
	defer a.cfRelease(img)
	return a.cgImageToRGBA(img)
}

// cgImageToRGBA renders a CGImage into an RGBA image through an sRGB
// bitmap context, so display-space (e.g. P3) pixels are converted to
// sRGB. The caller keeps ownership of img.
func (a *darwinAPI) cgImageToRGBA(img uintptr) (*image.RGBA, error) {
	w := int(a.imageGetWidth(img))
	h := int(a.imageGetHeight(img))
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("screenshot: native capture returned empty image (%dx%d)", w, h)
	}
	if w > maxSide || h > maxSide {
		return nil, fmt.Errorf("screenshot: native capture returned implausible image (%dx%d)", w, h)
	}
	space := a.colorSpaceCreateWithName(a.srgbName)
	if space == 0 {
		return nil, fmt.Errorf("screenshot: CGColorSpaceCreateWithName(sRGB) failed")
	}
	defer a.cfRelease(space)

	bytesPerRow := w * 4
	buf := make([]byte, bytesPerRow*h)
	ctx := a.bitmapContextCreate(&buf[0], uintptr(w), uintptr(h), 8, uintptr(bytesPerRow), space, cgBitmapInfoBGRA)
	if ctx == 0 {
		return nil, fmt.Errorf("screenshot: CGBitmapContextCreate failed")
	}
	defer a.cfRelease(ctx)
	a.contextDrawImage(ctx, cgRect{Size: cgSize{float64(w), float64(h)}}, img)

	out, err := newRGBA(w, h)
	if err != nil {
		return nil, err
	}
	copyBGRA(out, buf, bytesPerRow)
	return out, nil
}

// --- ScreenCaptureKit (macOS 14+) ---

const sckTimeout = 15 * time.Second

type sckResult struct {
	content objc.ID
	image   uintptr
	err     error
}

func nsErrorString(err objc.ID) string {
	if err == 0 {
		return "unknown error"
	}
	desc := objc.Send[objc.ID](err, sel("localizedDescription"))
	if desc == 0 {
		return "unknown error"
	}
	return objc.Send[string](desc, sel("UTF8String"))
}

// sckShareableContent fetches SCShareableContent synchronously. The
// returned object is retained; the caller releases it.
func (a *darwinAPI) sckShareableContent() (objc.ID, error) {
	ch := make(chan sckResult, 1)
	block := objc.NewBlock(func(_ objc.Block, content objc.ID, err objc.ID) {
		if err != 0 {
			ch <- sckResult{err: fmt.Errorf("screenshot: getShareableContent: %s", nsErrorString(err))}
			return
		}
		objc.Send[objc.ID](content, sel("retain"))
		ch <- sckResult{content: content}
	})
	cls := objc.ID(objc.GetClass("SCShareableContent"))
	objc.Send[objc.ID](cls, sel("getShareableContentWithCompletionHandler:"), block)
	select {
	case r := <-ch:
		block.Release()
		return r.content, r.err
	case <-time.After(sckTimeout):
		// The block may still fire; leak it rather than release memory
		// the system may call into.
		return 0, fmt.Errorf("screenshot: getShareableContent timed out")
	}
}

func (a *darwinAPI) sckCapture(filter objc.ID, width, height int) (uintptr, error) {
	if width <= 0 || height <= 0 {
		return 0, fmt.Errorf("screenshot: capture size is empty (%dx%d)", width, height)
	}
	config := objc.Send[objc.ID](objc.ID(objc.GetClass("SCStreamConfiguration")), sel("new"))
	defer objc.Send[objc.ID](config, sel("release"))
	objc.Send[objc.ID](config, sel("setWidth:"), uintptr(width))
	objc.Send[objc.ID](config, sel("setHeight:"), uintptr(height))
	objc.Send[objc.ID](config, sel("setShowsCursor:"), false)
	objc.Send[objc.ID](config, sel("setColorSpaceName:"), objc.ID(a.srgbName))

	ch := make(chan sckResult, 1)
	block := objc.NewBlock(func(_ objc.Block, image uintptr, err objc.ID) {
		if err != 0 {
			ch <- sckResult{err: fmt.Errorf("screenshot: captureImage: %s", nsErrorString(err))}
			return
		}
		if image == 0 {
			ch <- sckResult{err: fmt.Errorf("screenshot: captureImage returned no image")}
			return
		}
		a.cfRetain(image)
		ch <- sckResult{image: image}
	})
	mgr := objc.ID(objc.GetClass("SCScreenshotManager"))
	objc.Send[objc.ID](mgr, sel("captureImageWithFilter:configuration:completionHandler:"), filter, config, block)
	select {
	case r := <-ch:
		block.Release()
		return r.image, r.err
	case <-time.After(sckTimeout):
		return 0, fmt.Errorf("screenshot: captureImage timed out")
	}
}

func (a *darwinAPI) sckCaptureDisplay(id uint32) (uintptr, error) {
	content, err := a.sckShareableContent()
	if err != nil {
		return 0, err
	}
	defer objc.Send[objc.ID](content, sel("release"))

	displays := objc.Send[objc.ID](content, sel("displays"))
	n := objc.Send[uintptr](displays, sel("count"))
	for i := uintptr(0); i < n; i++ {
		d := objc.Send[objc.ID](displays, sel("objectAtIndex:"), i)
		if objc.Send[uint32](d, sel("displayID")) != id {
			continue
		}
		empty := objc.Send[objc.ID](objc.ID(objc.GetClass("NSArray")), sel("array"))
		filter := objc.Send[objc.ID](objc.ID(objc.GetClass("SCContentFilter")), sel("alloc"))
		filter = objc.Send[objc.ID](filter, sel("initWithDisplay:excludingWindows:"), d, empty)
		defer objc.Send[objc.ID](filter, sel("release"))
		pw, ph := a.displayPixelSize(id)
		return a.sckCapture(filter, pw, ph)
	}
	return 0, fmt.Errorf("screenshot: display %d not in shareable content", id)
}

func (a *darwinAPI) sckCaptureWindow(id uint32) (uintptr, error) {
	content, err := a.sckShareableContent()
	if err != nil {
		return 0, err
	}
	defer objc.Send[objc.ID](content, sel("release"))

	windows := objc.Send[objc.ID](content, sel("windows"))
	n := objc.Send[uintptr](windows, sel("count"))
	for i := uintptr(0); i < n; i++ {
		win := objc.Send[objc.ID](windows, sel("objectAtIndex:"), i)
		if objc.Send[uint32](win, sel("windowID")) != id {
			continue
		}
		filter := objc.Send[objc.ID](objc.ID(objc.GetClass("SCContentFilter")), sel("alloc"))
		filter = objc.Send[objc.ID](filter, sel("initWithDesktopIndependentWindow:"), win)
		defer objc.Send[objc.ID](filter, sel("release"))
		scale := objc.Send[float64](filter, sel("pointPixelScale"))
		frame := a.msgRect(win, sel("frame"))
		return a.sckCapture(filter, int(frame.Size.Width*scale), int(frame.Size.Height*scale))
	}
	return 0, fmt.Errorf("screenshot: window %d not in shareable content", id)
}

func permission() bool {
	a, err := loadDarwin()
	if err != nil {
		return false
	}
	return a.preflightAccess()
}

func requestPermission() error {
	a, err := loadDarwin()
	if err != nil {
		return err
	}
	a.requestAccess()
	if !permission() {
		return ErrNoPermission
	}
	return nil
}
