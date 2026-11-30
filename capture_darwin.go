package screenshot

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// macOS capture goes through a small precompiled native helper library
// (libmyscreenshot.dylib, built from native/macos/screenshot.m) loaded at
// runtime with purego, keeping the Go build cgo-free — the same pattern
// as mygo-player's libmpv.
//
// The helper exposes:
//   int  ms_permission(void)
//   int  ms_request_permission(void)
//   int  ms_num_displays(void)
//   int  ms_display_info(int i, int* x, int* y, int* w, int* h, int* pw, int* ph)
//   int  ms_capture_display(int i, uint8_t** out, int* w, int* h, int* stride)
//   int  ms_capture_window(uint32_t id, uint8_t** out, int* w, int* h, int* stride)
//   void ms_free(uint8_t* p)
// Capture functions return 0 on success and a BGRA buffer freed with ms_free.

type nativeLib struct {
	permission        func() int32
	requestPermission func() int32
	numDisplays       func() int32
	displayInfo       func(i int32, x, y, w, h, pw, ph *int32) int32
	captureDisplay    func(i int32, out **byte, w, h, stride *int32) int32
	captureWindow     func(id uint32, out **byte, w, h, stride *int32) int32
	free              func(p *byte)
}

var (
	libOnce sync.Once
	lib     *nativeLib
	libErr  error
)

func loadLib() (*nativeLib, error) {
	libOnce.Do(func() {
		path, err := findLib()
		if err != nil {
			libErr = err
			return
		}
		handle, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			libErr = fmt.Errorf("%w: dlopen %s: %v", ErrNativeLibMissing, path, err)
			return
		}
		// RegisterLibFunc panics on a missing symbol; check first so a
		// stale or wrong library yields an error instead of a crash.
		for _, sym := range []string{
			"ms_permission", "ms_request_permission", "ms_num_displays",
			"ms_display_info", "ms_capture_display", "ms_capture_window", "ms_free",
		} {
			if _, err := purego.Dlsym(handle, sym); err != nil {
				libErr = fmt.Errorf("%w: %s lacks symbol %s: %v", ErrNativeLibMissing, path, sym, err)
				return
			}
		}
		l := &nativeLib{}
		purego.RegisterLibFunc(&l.permission, handle, "ms_permission")
		purego.RegisterLibFunc(&l.requestPermission, handle, "ms_request_permission")
		purego.RegisterLibFunc(&l.numDisplays, handle, "ms_num_displays")
		purego.RegisterLibFunc(&l.displayInfo, handle, "ms_display_info")
		purego.RegisterLibFunc(&l.captureDisplay, handle, "ms_capture_display")
		purego.RegisterLibFunc(&l.captureWindow, handle, "ms_capture_window")
		purego.RegisterLibFunc(&l.free, handle, "ms_free")
		lib = l
	})
	return lib, libErr
}

// findLib locates libmyscreenshot.dylib: $MYGO_SCREENSHOT_LIB first, then
// beside the executable, then the current directory.
func findLib() (string, error) {
	name := "libmyscreenshot.dylib"
	if p := os.Getenv("MYGO_SCREENSHOT_LIB"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
		return "", fmt.Errorf("%w: MYGO_SCREENSHOT_LIB=%s not found", ErrNativeLibMissing, p)
	}
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, name),
			filepath.Join(dir, "..", "Frameworks", name), // .app bundle layout
		)
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		candidates = append(candidates, filepath.Join(filepath.Dir(file), name))
	}
	candidates = append(candidates, name)
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("%w: %s not found beside the executable", ErrNativeLibMissing, name)
}

func displays() ([]displayInfo, error) {
	l, err := loadLib()
	if err != nil {
		return nil, err
	}
	n := int(l.numDisplays())
	out := make([]displayInfo, 0, n)
	for i := 0; i < n; i++ {
		var x, y, w, h, pw, ph int32
		if rc := l.displayInfo(int32(i), &x, &y, &w, &h, &pw, &ph); rc != 0 {
			return nil, fmt.Errorf("screenshot: ms_display_info(%d) failed: %d", i, rc)
		}
		out = append(out, displayInfo{
			OriginX: int(x), OriginY: int(y),
			PointsW: int(w), PointsH: int(h),
			PixelsW: int(pw), PixelsH: int(ph),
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
	if _, err := loadLib(); err != nil {
		return nil, err
	}
	if !permission() {
		return nil, ErrNoPermission
	}
	return captureDisplayNative(i)
}

func captureDisplayNative(i int) (*image.RGBA, error) {
	l, err := loadLib()
	if err != nil {
		return nil, err
	}
	var buf *byte
	var w, h, stride int32
	if rc := l.captureDisplay(int32(i), &buf, &w, &h, &stride); rc != 0 {
		return nil, fmt.Errorf("screenshot: ms_capture_display(%d) failed: %d", i, rc)
	}
	defer l.free(buf)
	return bgraToRGBA(buf, int(w), int(h), int(stride))
}

func captureRect(r image.Rectangle) (*image.RGBA, error) {
	if err := validateRect(r); err != nil {
		return nil, err
	}
	if _, err := loadLib(); err != nil {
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
	l, err := loadLib()
	if err != nil {
		return nil, err
	}
	if !permission() {
		return nil, ErrNoPermission
	}
	var buf *byte
	var w, h, stride int32
	if rc := l.captureWindow(uint32(id), &buf, &w, &h, &stride); rc != 0 {
		return nil, fmt.Errorf("screenshot: ms_capture_window(%d) failed: %d", id, rc)
	}
	defer l.free(buf)
	return bgraToRGBA(buf, int(w), int(h), int(stride))
}

// bgraToRGBA copies a native BGRA buffer into an RGBA image.
func bgraToRGBA(buf *byte, w, h, stride int) (*image.RGBA, error) {
	if buf == nil || w <= 0 || h <= 0 {
		return nil, fmt.Errorf("screenshot: native capture returned empty image (%dx%d)", w, h)
	}
	if w > maxSide || h > maxSide || stride < w*4 || stride > w*4+(1<<20) {
		return nil, fmt.Errorf("screenshot: native capture returned implausible image (%dx%d, stride %d)", w, h, stride)
	}
	img, err := newRGBA(w, h)
	if err != nil {
		return nil, err
	}
	src := unsafe.Slice(buf, stride*h)
	copyBGRA(img, src, stride)
	return img, nil
}

func permission() bool {
	l, err := loadLib()
	if err != nil {
		return false
	}
	return l.permission() != 0
}

func requestPermission() error {
	l, err := loadLib()
	if err != nil {
		return err
	}
	l.requestPermission()
	if !permission() {
		return ErrNoPermission
	}
	return nil
}
